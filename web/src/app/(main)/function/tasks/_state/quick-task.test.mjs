import { ensureQuickTaskGoal, normalizeQuickTaskTarget, quickTaskGoalLength } from "./quick-task.ts";
import assert from "node:assert/strict";
import test from "node:test";

test("quick task normalizes bare and fully-qualified websites", () => {
  assert.deepEqual(normalizeQuickTaskTarget("example.com"), {
    url: "https://example.com/",
    host: "example.com",
  });
  assert.deepEqual(normalizeQuickTaskTarget("  http://example.com:8080/app?tab=1#top  "), {
    url: "http://example.com:8080/app?tab=1",
    host: "example.com:8080",
  });
  assert.deepEqual(normalizeQuickTaskTarget("localhost:3000"), {
    url: "https://localhost:3000/",
    host: "localhost:3000",
  });
});

test("quick task rejects credentials, other protocols and empty input", () => {
  for (const input of [
    "",
    "   ",
    "ftp://example.com",
    "javascript:alert(1)",
    "https://user:secret@example.com",
    "http://",
    `https://example.com/${"a".repeat(3000)}`,
  ]) {
    assert.equal(normalizeQuickTaskTarget(input), null, input);
  }
});

test("generated quick task goal always meets the backend length floor", () => {
  const short = ensureQuickTaskGoal("Assess https://example.com/ for security weaknesses.");
  assert.ok(quickTaskGoalLength(short) >= 80);
  assert.ok(short.includes("https://example.com/"));
  const long = `Assess https://example.com/ for security weaknesses. ${"Verify each finding with reproducible evidence. ".repeat(4)}`;
  assert.equal(ensureQuickTaskGoal(long), long.trim());
});
