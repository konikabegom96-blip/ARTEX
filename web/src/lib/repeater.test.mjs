import {
  compareResponses,
  joinHeadBody,
  MAX_COMPARED_BODY_LINES,
  parseRawResponse,
  requestInit,
  responseIsPreviewOnly,
} from "@/lib/repeater";

import assert from "node:assert/strict";
import test from "node:test";

function findHeader(changes, name) {
  const found = changes.find((change) => change.name.toLowerCase() === name.toLowerCase());
  assert.ok(found, `header ${name} was not reported as changed`);
  return found;
}

test("parseRawResponse reads status, repeated headers, and the body", () => {
  const raw = [
    "HTTP/1.1 200 OK",
    "Content-Type: application/json",
    "Set-Cookie: sid=one; Path=/",
    "Set-Cookie: sid=two; Path=/",
    "",
    '{"ok":true}',
  ].join("\r\n");
  const parsed = parseRawResponse(raw);
  assert.equal(parsed.status, 200);
  assert.equal(parsed.statusText, "OK");
  assert.deepEqual(parsed.headers, [
    { name: "Content-Type", value: "application/json" },
    { name: "Set-Cookie", value: "sid=one; Path=/" },
    { name: "Set-Cookie", value: "sid=two; Path=/" },
  ]);
  assert.equal(parsed.body, '{"ok":true}');
});

test("parseRawResponse accepts a short status line and rejects a non-response", () => {
  assert.equal(parseRawResponse("HTTP 404\nContent-Type: text/plain\n\nnf").status, 404);
  assert.equal(parseRawResponse("HTTP/1.1 204 No Content\r\nDate: now\r\n\r\n").status, 204);
  const bad = parseRawResponse("not an HTTP response\n\nbody");
  assert.equal(bad.status, 0);
  assert.equal(bad.body, "body");
});

test("joinHeadBody removes trailing head newlines and keeps the body bytes", () => {
  assert.equal(
    joinHeadBody("HTTP 200\nContent-Type: text/plain\n\n", "abc\r\n"),
    "HTTP 200\nContent-Type: text/plain\n\nabc\r\n",
  );
  assert.equal(joinHeadBody(undefined, "body"), "body");
});

test("requestInit filters headers and hides binary bodies", () => {
  const init = requestInit(
    [
      "POST /submit HTTP/1.1",
      "Host: example.test",
      "Content-Length: 3",
      "Connection: keep-alive, X-Hop",
      "X-Hop: 1",
      "Cookie: a=b",
      "Authorization: Bearer demo",
      "",
      "abc",
    ].join("\r\n"),
  );
  assert.equal(init.method, "POST");
  assert.deepEqual(init.headers, [
    { name: "Cookie", value: "a=b" },
    { name: "Authorization", value: "Bearer demo" },
  ]);
  assert.deepEqual(init.dropped, ["Content-Length", "Connection", "X-Hop"]);
  assert.equal(init.body, "abc");
  assert.equal(init.binary, false);

  const binary = requestInit("POST /u HTTP/1.1\nContent-Type: application/octet-stream\n\nab\u0000cd", "post");
  assert.equal(binary.method, "POST");
  assert.equal(binary.binary, true);
  assert.equal(binary.body, "");
});

test("identical responses need no diff", () => {
  const raw = [
    "HTTP/1.1 200 OK",
    "Content-Type: text/plain",
    "Set-Cookie: a=1",
    "Set-Cookie: b=2",
    "",
    "hello",
    "world",
  ].join("\r\n");
  const comparison = compareResponses(raw, raw);
  assert.equal(comparison.identical, true);
  assert.equal(comparison.statusChanged, false);
  assert.deepEqual(comparison.headers, []);
  assert.equal(comparison.bodyChanged, false);
  assert.equal(comparison.addedLines, 0);
  assert.equal(comparison.removedLines, 0);
  assert.equal(comparison.lineLimitReached, false);
  assert.equal(comparison.bodySkipped, false);
});

test("compareResponses reports status, header, and body changes", () => {
  const baseline = [
    "HTTP/1.1 200 OK",
    "Content-Type: text/plain",
    "Set-Cookie: a=1",
    "X-Keep: same",
    "X-Change: before",
    "X-Remove: old",
    "",
    "alpha",
    "beta",
    "gamma",
  ].join("\r\n");
  const replayed = [
    "HTTP/1.1 201 Created",
    "Content-Type: text/plain",
    "Set-Cookie: a=1",
    "Set-Cookie: b=2",
    "X-Keep: same",
    "X-Change: after",
    "X-Add: new",
    "",
    "alpha",
    "BETA",
    "gamma",
    "delta",
  ].join("\r\n");
  const comparison = compareResponses(baseline, replayed);
  assert.equal(comparison.identical, false);
  assert.equal(comparison.statusChanged, true);
  assert.equal(comparison.baselineStatus, 200);
  assert.equal(comparison.replayStatus, 201);

  // Unchanged headers are omitted even though their original order differs.
  assert.equal(
    comparison.headers.some((change) => change.name === "X-Keep"),
    false,
  );
  assert.equal(
    comparison.headers.some((change) => change.name === "Content-Type"),
    false,
  );
  assert.equal(findHeader(comparison.headers, "X-Add").change, "added");
  assert.deepEqual(findHeader(comparison.headers, "X-Add").replayed, ["new"]);
  assert.equal(findHeader(comparison.headers, "X-Remove").change, "removed");
  assert.deepEqual(findHeader(comparison.headers, "X-Change").baseline, ["before"]);
  assert.deepEqual(findHeader(comparison.headers, "X-Change").replayed, ["after"]);
  assert.deepEqual(findHeader(comparison.headers, "Set-Cookie").baseline, ["a=1"]);
  assert.deepEqual(findHeader(comparison.headers, "Set-Cookie").replayed, ["a=1", "b=2"]);

  assert.equal(comparison.bodyChanged, true);
  assert.equal(comparison.addedLines, 2);
  assert.equal(comparison.removedLines, 1);
  assert.deepEqual(
    comparison.body.map((line) => `${line.kind === "same" ? " " : line.kind === "added" ? "+" : "-"}${line.text}`),
    [" alpha", "-beta", "+BETA", " gamma", "+delta"],
  );
});

test("body diff treats CRLF and LF as the same text", () => {
  const baseline = "HTTP/1.1 200 OK\r\nContent-Type: text/plain\r\n\r\none\r\ntwo";
  const replayed = "HTTP/1.1 200 OK\nContent-Type: text/plain\n\none\ntwo";
  const comparison = compareResponses(baseline, replayed);
  assert.equal(comparison.identical, true);
  assert.equal(comparison.bodyChanged, false);
});

test("long bodies and truncated baselines are never claimed identical", () => {
  const lines = Array.from({ length: MAX_COMPARED_BODY_LINES + 1 }, (_, index) => `line-${index}`);
  const raw = `HTTP/1.1 200 OK\nContent-Type: text/plain\n\n${lines.join("\n")}`;
  const limited = compareResponses(raw, raw);
  assert.equal(limited.lineLimitReached, true);
  assert.equal(limited.bodyTruncated, true);
  assert.equal(limited.identical, false);
  assert.equal(limited.addedLines, 0);

  const truncated = compareResponses("HTTP/1.1 200 OK\n\nabc", "HTTP/1.1 200 OK\n\nabc", {
    baselineTruncated: true,
  });
  assert.equal(truncated.bodyTruncated, true);
  assert.equal(truncated.identical, false);
});

test("a binary baseline still compares status and headers", () => {
  const baseline = "HTTP/1.1 200 OK\nContent-Type: application/octet-stream\nX-Same: 1\n\n[binary body]";
  const replayed = "HTTP/1.1 200 OK\nContent-Type: application/octet-stream\nX-Same: 1\nX-New: 2\n\n[binary body]";
  const comparison = compareResponses(baseline, replayed, { baselineBinary: true });
  assert.equal(comparison.bodySkipped, true);
  assert.deepEqual(comparison.body, []);
  assert.equal(comparison.identical, false);
  assert.equal(comparison.headers.length, 1);
  assert.equal(comparison.headers[0].name, "X-New");
});

test("a spilled response body points at a blob and is flagged as preview-only", () => {
  const marker = `\n…[truncated] @blob sha256:${"a".repeat(64)} (len=99999)`;
  assert.equal(responseIsPreviewOnly(`HTTP/1.1 200 OK\n\npreview text${marker}`), true);
  assert.equal(responseIsPreviewOnly("HTTP/1.1 200 OK\n\nfull response body"), false);
});

test("preview-only baselines and truncated replays are never identical", () => {
  const raw = "HTTP/1.1 200 OK\nContent-Type: text/plain\n\nabc";
  const previewOnly = compareResponses(raw, raw, { baselinePreviewOnly: true });
  assert.equal(previewOnly.bodyTruncated, true);
  assert.equal(previewOnly.identical, false);
  const truncated = compareResponses(raw, raw, { replayTruncated: true });
  assert.equal(truncated.bodyTruncated, true);
  assert.equal(truncated.identical, false);
});
