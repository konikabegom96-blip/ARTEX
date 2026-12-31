import { parsePocPackFile, pocPackFilename, serializePocPack } from "./poc-transfer.ts";

import assert from "node:assert/strict";
import test from "node:test";

const entry = {
  title: "Transfer entry",
  category: "web",
  tags: ["jwt", "auth"],
  summary: "A transfer test entry",
  content: "## Steps\n\nbody",
  source: "notes",
};

const pack = {
  format: "artex-poc-pack",
  version: 1,
  exported_at: "2026-12-31T00:00:00Z",
  entries: [entry],
};

test("parses a valid POC pack envelope", () => {
  const parsed = parsePocPackFile(JSON.stringify(pack));
  assert.equal(parsed.ok, true);
  if (!parsed.ok) return;
  assert.equal(parsed.pack.format, "artex-poc-pack");
  assert.equal(parsed.pack.version, 1);
  assert.equal(parsed.pack.exported_at, "2026-12-31T00:00:00Z");
  assert.deepEqual(parsed.pack.entries, [entry]);
});

test("rejects malformed JSON and foreign envelopes", () => {
  assert.deepEqual(parsePocPackFile("{"), { ok: false, reason: "not_json" });
  assert.deepEqual(parsePocPackFile("[]"), { ok: false, reason: "not_poc_pack" });
  assert.deepEqual(parsePocPackFile(JSON.stringify({ ...pack, format: "other" })), {
    ok: false,
    reason: "not_poc_pack",
  });
  assert.deepEqual(parsePocPackFile(JSON.stringify({ ...pack, version: 2 })), {
    ok: false,
    reason: "unsupported_version",
  });
});

test("requires a non-empty entries array with every field typed", () => {
  assert.deepEqual(parsePocPackFile(JSON.stringify({ format: "artex-poc-pack", version: 1 })), {
    ok: false,
    reason: "missing_entries",
  });
  assert.deepEqual(parsePocPackFile(JSON.stringify({ ...pack, entries: [] })), {
    ok: false,
    reason: "empty_entries",
  });
  assert.deepEqual(parsePocPackFile(JSON.stringify({ ...pack, entries: [{ ...entry, tags: "jwt" }] })), {
    ok: false,
    reason: "invalid_entries",
  });
  assert.deepEqual(parsePocPackFile(JSON.stringify({ ...pack, entries: [{ ...entry, content: 42 }] })), {
    ok: false,
    reason: "invalid_entries",
  });
});

test("serializes a readable pack and a timestamped filename", () => {
  const text = serializePocPack(pack);
  assert.ok(text.endsWith("\n"));
  assert.ok(text.includes('\n  "entries": ['));
  assert.deepEqual(parsePocPackFile(text).ok, true);
  assert.equal(pocPackFilename(new Date("2026-12-31T01:02:03.456Z")), "artex-poc-pack-20261231T010203Z.json");
});
