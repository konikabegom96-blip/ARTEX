// Pure helpers for the Repeater workspace: rebuild an editable request from a
// recorded one and compare a replayed response with the recorded baseline.

import { type ParsedHeader, parseRawRequest, splitReplayHeaders } from "@/lib/replay";

export const MAX_COMPARED_BODY_LINES = 2000;

export interface ParsedRawResponse {
  status: number;
  statusText: string;
  headers: ParsedHeader[];
  body: string;
}

export interface RepeaterRequestInit {
  method: string;
  headers: ParsedHeader[];
  body: string;
  dropped: string[];
  binary: boolean;
  bodyPreviewOnly: boolean;
}

export interface ResponseHeaderChange {
  name: string;
  baseline: string[];
  replayed: string[];
  change: "added" | "removed" | "changed";
}

export interface ResponseDiffLine {
  kind: "same" | "added" | "removed";
  text: string;
}

export interface ResponseComparison {
  baselineStatus: number;
  replayStatus: number;
  statusChanged: boolean;
  headers: ResponseHeaderChange[];
  body: ResponseDiffLine[];
  addedLines: number;
  removedLines: number;
  bodyChanged: boolean;
  bodyTruncated: boolean;
  lineLimitReached: boolean;
  bodySkipped: boolean;
  identical: boolean;
}

export interface CompareResponseOptions {
  // The evidence body is binary, so only status and headers can be compared.
  baselineBinary?: boolean;
  // The caller only loaded the first maxReplayResponseBytes of the baseline.
  baselineTruncated?: boolean;
  // A captured baseline spilled its body to the blob store; only the pointer
  // preview is present in the traffic detail.
  baselinePreviewOnly?: boolean;
  // The replay endpoint truncated the response body.
  replayTruncated?: boolean;
}

const RESPONSE_STATUS = /^HTTP(?:\/\S+)?\s+(\d{3})(?:\s+(.*))?$/i;
const RESPONSE_BLOB_MARKER = /\r?\n…\[truncated\] @blob sha256:[0-9a-f]{64} \(len=\d+\)$/;

export function responseIsPreviewOnly(raw: string): boolean {
  return RESPONSE_BLOB_MARKER.test(raw);
}

function splitRaw(raw: string): { head: string; body: string } {
  const separator = /\r?\n\r?\n/.exec(raw);
  if (!separator) return { head: raw, body: "" };
  return { head: raw.slice(0, separator.index), body: raw.slice(separator.index + separator[0].length) };
}

export function parseRawResponse(raw: string): ParsedRawResponse {
  const { head, body } = splitRaw(raw);
  const [startLine = "", ...lines] = head.split(/\r?\n/);
  const match = RESPONSE_STATUS.exec(startLine.trim());
  const headers: ParsedHeader[] = [];
  for (const line of lines) {
    const colon = line.indexOf(":");
    if (colon <= 0) continue;
    headers.push({ name: line.slice(0, colon).trim(), value: line.slice(colon + 1).trim() });
  }
  return {
    status: match ? Number(match[1]) : 0,
    statusText: match?.[2]?.trim() ?? "",
    headers,
    body,
  };
}

// Heads read from evidence carry their own trailing newlines; the body is
// stored separately. Rebuild the raw message used by the editor and display.
export function joinHeadBody(head: string | undefined, body: string): string {
  const trimmed = (head ?? "").replace(/(?:\r?\n)+$/, "");
  return trimmed ? `${trimmed}\n\n${body}` : body;
}

// Turn a recorded request into the fields the replay endpoint accepts. Host and
// hop-by-hop headers are surfaced as "dropped" instead of silently sent.
export function requestInit(rawRequest: string, fallbackMethod = ""): RepeaterRequestInit {
  const parsed = parseRawRequest(rawRequest);
  const { sent, notSent } = splitReplayHeaders(parsed.headers);
  return {
    method: parsed.method || fallbackMethod.toUpperCase(),
    headers: sent,
    body: parsed.binary ? "" : parsed.body,
    dropped: notSent.filter((name) => name.toLowerCase() !== "host"),
    binary: parsed.binary,
    bodyPreviewOnly: parsed.bodyPreviewOnly,
  };
}

type HeaderGroup = { name: string; values: string[] };

function groupHeaders(headers: ParsedHeader[]): Map<string, HeaderGroup> {
  const groups = new Map<string, HeaderGroup>();
  for (const header of headers) {
    const key = header.name.trim().toLowerCase();
    if (!key) continue;
    const current = groups.get(key);
    if (current) current.values.push(header.value);
    else groups.set(key, { name: header.name.trim(), values: [header.value] });
  }
  return groups;
}

// Response header names are case-insensitive and may repeat (Set-Cookie). A
// header counts as changed when its ordered value list differs.
export function compareResponseHeaders(baseline: ParsedHeader[], replayed: ParsedHeader[]): ResponseHeaderChange[] {
  const before = groupHeaders(baseline);
  const after = groupHeaders(replayed);
  const keys = new Set([...before.keys(), ...after.keys()]);
  const changes: ResponseHeaderChange[] = [];
  for (const key of [...keys].sort()) {
    const a = before.get(key);
    const b = after.get(key);
    const baselineValues = a?.values ?? [];
    const replayedValues = b?.values ?? [];
    if (
      baselineValues.length === replayedValues.length &&
      baselineValues.every((value, index) => value === replayedValues[index])
    ) {
      continue;
    }
    changes.push({
      name: a?.name ?? b?.name ?? key,
      baseline: baselineValues,
      replayed: replayedValues,
      change: !a ? "added" : b ? "changed" : "removed",
    });
  }
  return changes;
}

function bodyLines(body: string): string[] {
  return body.replace(/\r\n?/g, "\n").split("\n");
}

// Line-level LCS diff. Bodies are capped before this runs, so the DP table is
// bounded to (MAX_COMPARED_BODY_LINES + 1)^2 cells. Common prefix and suffix
// are stripped first, which keeps comparable responses cheap.
function diffLineSequences(a: string[], b: string[]): ResponseDiffLine[] {
  let prefix = 0;
  while (prefix < a.length && prefix < b.length && a[prefix] === b[prefix]) prefix++;
  let endA = a.length;
  let endB = b.length;
  while (endA > prefix && endB > prefix && a[endA - 1] === b[endB - 1]) {
    endA--;
    endB--;
  }

  const lines: ResponseDiffLine[] = [];
  for (let index = 0; index < prefix; index++) lines.push({ kind: "same", text: a[index] });

  const middleA = a.slice(prefix, endA);
  const middleB = b.slice(prefix, endB);
  const n = middleA.length;
  const m = middleB.length;
  const width = m + 1;
  const dp = new Int32Array((n + 1) * width);
  for (let i = n - 1; i >= 0; i--) {
    for (let j = m - 1; j >= 0; j--) {
      if (middleA[i] === middleB[j]) dp[i * width + j] = dp[(i + 1) * width + j + 1] + 1;
      else dp[i * width + j] = Math.max(dp[(i + 1) * width + j], dp[i * width + j + 1]);
    }
  }

  let i = 0;
  let j = 0;
  while (i < n && j < m) {
    if (middleA[i] === middleB[j]) {
      lines.push({ kind: "same", text: middleA[i] });
      i++;
      j++;
    } else if (dp[(i + 1) * width + j] >= dp[i * width + j + 1]) {
      lines.push({ kind: "removed", text: middleA[i] });
      i++;
    } else {
      lines.push({ kind: "added", text: middleB[j] });
      j++;
    }
  }
  while (i < n) {
    lines.push({ kind: "removed", text: middleA[i] });
    i++;
  }
  while (j < m) {
    lines.push({ kind: "added", text: middleB[j] });
    j++;
  }
  for (let index = endA; index < a.length; index++) lines.push({ kind: "same", text: a[index] });
  return lines;
}

export function compareResponses(
  baselineRaw: string,
  replayRaw: string,
  options: CompareResponseOptions = {},
): ResponseComparison {
  const baseline = parseRawResponse(baselineRaw);
  const replayed = parseRawResponse(replayRaw);
  const headers = compareResponseHeaders(baseline.headers, replayed.headers);
  const baselineBody = bodyLines(baseline.body);
  const replayedBody = bodyLines(replayed.body);
  const lineLimitReached =
    baselineBody.length > MAX_COMPARED_BODY_LINES || replayedBody.length > MAX_COMPARED_BODY_LINES;
  const bodyTruncated =
    Boolean(options.baselineTruncated) ||
    Boolean(options.baselinePreviewOnly) ||
    Boolean(options.replayTruncated) ||
    lineLimitReached;
  const bodySkipped = Boolean(options.baselineBinary);
  let body: ResponseDiffLine[] = [];
  if (!bodySkipped) {
    body = diffLineSequences(
      baselineBody.slice(0, MAX_COMPARED_BODY_LINES),
      replayedBody.slice(0, MAX_COMPARED_BODY_LINES),
    );
  }
  const addedLines = body.filter((line) => line.kind === "added").length;
  const removedLines = body.filter((line) => line.kind === "removed").length;
  const statusChanged = baseline.status !== replayed.status;
  const bodyChanged = addedLines > 0 || removedLines > 0;
  return {
    baselineStatus: baseline.status,
    replayStatus: replayed.status,
    statusChanged,
    headers,
    body,
    addedLines,
    removedLines,
    bodyChanged,
    bodyTruncated,
    lineLimitReached,
    bodySkipped,
    identical: !statusChanged && headers.length === 0 && !bodyChanged && !bodyTruncated && !bodySkipped,
  };
}
