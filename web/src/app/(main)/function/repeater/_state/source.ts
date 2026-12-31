// Loads one request for the Repeater from either the live traffic store or the
// evidence of a finding. Evidence bodies are paged; the limits here mirror the
// operator replay endpoint so an editable request is never silently shortened.

import { api } from "@/lib/api";
import { joinHeadBody, requestInit, responseIsPreviewOnly } from "@/lib/repeater";
import { parseRawRequest, requestWithHost } from "@/lib/replay";
import type { EvidenceBodyPreview, TrafficDetail } from "@/lib/types";

export const REPLAY_REQUEST_LIMIT_BYTES = 8 * 1024 * 1024;
export const REPLAY_RESPONSE_LIMIT_BYTES = 2 * 1024 * 1024;
const EVIDENCE_PAGE_BYTES = 512 * 1024;

export interface RepeaterSource {
  key: string;
  origin: "capture" | "evidence";
  id: string;
  method: string;
  url: string;
  host: string;
  capturedAt?: number;
  responseStatus?: number;
  requestRaw: string;
  baselineResponseRaw: string;
  streamKind?: string;
  streamCount?: number;
  binaryRequest?: boolean;
  binaryResponse?: boolean;
  responsePreviewOnly?: boolean;
  requestTooLarge?: boolean;
  responseTruncated?: boolean;
  findingId?: string;
  bindingId?: string;
  contextTask?: string;
}

export function captureSourceFromDetail(detail: TrafficDetail, exchangeId: string): RepeaterSource {
  const parsed = requestInit(detail.req);
  const hostHeader =
    parseRawRequest(detail.req).headers.find((header) => header.name.toLowerCase() === "host")?.value ?? "";
  const host = detail.host || hostHeader;
  const method = detail.method || parsed.method;
  let url = detail.url ?? "";
  if (!url && host) {
    const rawTarget = /^\w+\s+(\S+)/.exec(detail.req)?.[1] ?? "/";
    const target = /^https?:\/\//i.test(rawTarget)
      ? rawTarget
      : `http://${host}${rawTarget.startsWith("/") ? "" : "/"}${rawTarget}`;
    url = target;
  }
  return {
    key: `capture:${exchangeId}`,
    origin: "capture",
    id: exchangeId,
    method,
    url,
    host,
    capturedAt: detail.ts,
    responseStatus: detail.status,
    requestRaw: requestWithHost(detail.req, host, url),
    baselineResponseRaw: detail.resp,
    responsePreviewOnly: responseIsPreviewOnly(detail.resp),
    streamKind: detail.stream_kind || undefined,
    streamCount: detail.stream_count,
  };
}

async function readEvidenceBody(
  findingId: string,
  bindingId: string,
  side: "request" | "response",
  first: EvidenceBodyPreview,
  limit: number,
  contextTask?: string,
): Promise<string> {
  let content = first.content;
  let offset = first.next_offset;
  let truncated = first.truncated;
  while (truncated && offset < limit) {
    const page = await api.findingTrafficBody(
      findingId,
      bindingId,
      side,
      offset,
      contextTask,
      Math.min(EVIDENCE_PAGE_BYTES, limit - offset),
    );
    if (page.next_offset <= offset) break;
    content += page.content;
    offset = page.next_offset;
    truncated = page.truncated;
    if (page.binary) break;
  }
  return content;
}

export async function loadEvidenceSource(
  findingId: string,
  bindingId: string,
  contextTask?: string,
): Promise<RepeaterSource> {
  const detail = await api.findingTrafficDetail(findingId, bindingId, contextTask);
  const snapshot = detail.binding.snapshot;
  const requestPreview = detail.request;
  const responsePreview = detail.response;
  const binaryRequest = requestPreview.binary;
  const binaryResponse = responsePreview.binary;
  const requestTooLarge = requestPreview.total > REPLAY_REQUEST_LIMIT_BYTES;
  const responseTruncated = !binaryResponse && responsePreview.total > REPLAY_RESPONSE_LIMIT_BYTES;

  // A binary or oversize request is left as its preview (replay is disabled by
  // the workspace). Everything replayable is read to its final byte.
  const requestBody =
    binaryRequest || requestTooLarge
      ? requestPreview.content
      : await readEvidenceBody(
          findingId,
          bindingId,
          "request",
          requestPreview,
          REPLAY_REQUEST_LIMIT_BYTES,
          contextTask,
        );
  const responseBody = binaryResponse
    ? responsePreview.content
    : await readEvidenceBody(
        findingId,
        bindingId,
        "response",
        responsePreview,
        REPLAY_RESPONSE_LIMIT_BYTES,
        contextTask,
      );

  let host = "";
  let target = "/";
  try {
    const parsedURL = new URL(snapshot.url);
    host = parsedURL.host;
    target = `${parsedURL.pathname}${parsedURL.search}`;
  } catch {
    // A legacy bound snapshot may carry a relative URL.
  }
  const requestHead =
    snapshot.req_head?.trim() || `${snapshot.method || "GET"} ${target} HTTP/1.1\n${host ? `Host: ${host}\n` : ""}`;
  if (!host) {
    host = /^host\s*:\s*(.+)$/im.exec(requestHead)?.[1]?.trim() ?? "";
  }
  const responseHead =
    snapshot.resp_head?.trim() ||
    `HTTP ${snapshot.status}\n${snapshot.content_type ? `Content-Type: ${snapshot.content_type}\n` : ""}`;

  return {
    key: `evidence:${findingId}:${bindingId}:${contextTask ?? ""}`,
    origin: "evidence",
    id: bindingId,
    method: snapshot.method,
    url: snapshot.url,
    host,
    capturedAt: snapshot.captured_at,
    responseStatus: snapshot.status,
    requestRaw: joinHeadBody(requestHead, requestBody),
    baselineResponseRaw: joinHeadBody(responseHead, responseBody),
    binaryRequest,
    binaryResponse,
    requestTooLarge,
    responseTruncated,
    findingId,
    bindingId,
    contextTask,
  };
}
