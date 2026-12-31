import assert from "node:assert/strict";
import fs from "node:fs";
import path from "node:path";
import { test } from "node:test";
import { fileURLToPath } from "node:url";

import { flattenRscPayloads } from "./flatten-rsc-payloads.mjs";

const scriptsDir = path.dirname(fileURLToPath(import.meta.url));

function write(root, rel, content) {
  const file = path.join(root, rel);
  fs.mkdirSync(path.dirname(file), { recursive: true });
  fs.writeFileSync(file, content);
  return file;
}

test("nested RSC segment payloads are mirrored at the flattened browser path", () => {
  const root = fs.mkdtempSync(path.join(scriptsDir, ".tmp-rsc-flatten-"));
  try {
    write(root, "quick-start/__next.!abc/quick-start/__PAGE__.txt", "quick-start page");
    write(root, "function/tasks/detail/__next.!abc/function/tasks/detail/__PAGE__.txt", "detail page");
    write(root, "quick-start/__next._tree.txt", "tree");
    write(root, "quick-start/index.txt", "index");

    const created = flattenRscPayloads(root);

    assert.deepEqual(created.sort(), [
      path.join("function/tasks/detail", "__next.!abc.function.tasks.detail.__PAGE__.txt"),
      path.join("quick-start", "__next.!abc.quick-start.__PAGE__.txt"),
    ]);
    assert.equal(
      fs.readFileSync(path.join(root, "quick-start", "__next.!abc.quick-start.__PAGE__.txt"), "utf8"),
      "quick-start page",
    );
    assert.equal(
      fs.readFileSync(
        path.join(root, "function/tasks/detail", "__next.!abc.function.tasks.detail.__PAGE__.txt"),
        "utf8",
      ),
      "detail page",
    );
    assert.ok(fs.existsSync(path.join(root, "quick-start/__next.!abc/quick-start/__PAGE__.txt")));
    assert.equal(fs.readFileSync(path.join(root, "quick-start", "__next._tree.txt"), "utf8"), "tree");
    assert.equal(fs.readFileSync(path.join(root, "quick-start", "index.txt"), "utf8"), "index");
    assert.deepEqual(flattenRscPayloads(root), []);
  } finally {
    fs.rmSync(root, { recursive: true, force: true });
  }
});
