import { emptyPocEditorValues, parsePocTags, pocEditorPayload, pocEditorValuesFromEntry } from "./poc-editor.ts";
import assert from "node:assert/strict";
import test from "node:test";

test("parses comma and Chinese-comma tags, lowercases and deduplicates", () => {
  assert.deepEqual(parsePocTags(" JWT, Auth, jwt，中文标签, , "), ["jwt", "auth", "中文标签"]);
  assert.deepEqual(parsePocTags(""), []);
});

test("builds a normalized payload from editor values", () => {
  const values = emptyPocEditorValues("web");
  values.title = "  Internal   note ";
  values.category = " Web ";
  values.tags = "JWT, auth";
  values.summary = " short summary ";
  values.content = "\n## Steps\n\nbody\n";
  values.source = " internal wiki ";
  assert.deepEqual(pocEditorPayload(values), {
    title: "Internal   note",
    category: "web",
    tags: ["jwt", "auth"],
    summary: "short summary",
    content: "## Steps\n\nbody",
    source: "internal wiki",
  });
});

test("round-trips a saved entry into the editor and back", () => {
  const entry = {
    id: "custom-2",
    title: "Round trip",
    category: "rce",
    tags: ["jwt", "auth"],
    summary: "cached",
    content: "## Body",
    source: "manual",
    content_sha256: "a".repeat(64),
    origin: "custom",
    editable: true,
  };
  const values = pocEditorValuesFromEntry(entry);
  assert.equal(values.source, "");
  assert.equal(values.tags, "jwt, auth");
  assert.deepEqual(pocEditorPayload(values), {
    title: "Round trip",
    category: "rce",
    tags: ["jwt", "auth"],
    summary: "cached",
    content: "## Body",
    source: "",
  });
});
