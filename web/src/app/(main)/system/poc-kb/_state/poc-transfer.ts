import type { PocPackEntryInput, PocPackTransfer } from "@/lib/types";

export const POC_PACK_FORMAT = "artex-poc-pack" as const;
export const POC_PACK_VERSION = 1;

export type PocPackParseFailure =
  | "not_json"
  | "not_poc_pack"
  | "unsupported_version"
  | "missing_entries"
  | "empty_entries"
  | "invalid_entries";

export type PocPackParseResult = { ok: true; pack: PocPackTransfer } | { ok: false; reason: PocPackParseFailure };

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

function isEntryInput(value: unknown): value is PocPackEntryInput {
  if (!isRecord(value)) return false;
  return (
    typeof value.title === "string" &&
    typeof value.category === "string" &&
    Array.isArray(value.tags) &&
    value.tags.every((tag) => typeof tag === "string") &&
    typeof value.summary === "string" &&
    typeof value.content === "string" &&
    typeof value.source === "string"
  );
}

// Parses the envelope downloaded from the Export button before it is posted
// back. Entry field rules are enforced by the server; this layer only rejects
// malformed JSON, a foreign envelope, or entries with the wrong shape.
export function parsePocPackFile(text: string): PocPackParseResult {
  let parsed: unknown;
  try {
    parsed = JSON.parse(text);
  } catch {
    return { ok: false, reason: "not_json" };
  }
  if (!isRecord(parsed) || parsed.format !== POC_PACK_FORMAT) {
    return { ok: false, reason: "not_poc_pack" };
  }
  if (parsed.version !== POC_PACK_VERSION) {
    return { ok: false, reason: "unsupported_version" };
  }
  if (!Array.isArray(parsed.entries)) {
    return { ok: false, reason: "missing_entries" };
  }
  if (parsed.entries.length === 0) {
    return { ok: false, reason: "empty_entries" };
  }
  if (!parsed.entries.every(isEntryInput)) {
    return { ok: false, reason: "invalid_entries" };
  }
  const pack: PocPackTransfer = {
    format: POC_PACK_FORMAT,
    version: POC_PACK_VERSION,
    entries: parsed.entries as PocPackEntryInput[],
  };
  if (typeof parsed.exported_at === "string") {
    pack.exported_at = parsed.exported_at;
  }
  return { ok: true, pack };
}

export function serializePocPack(pack: PocPackTransfer): string {
  return `${JSON.stringify(pack, null, 2)}\n`;
}

export function pocPackFilename(now = new Date()): string {
  const stamp = now
    .toISOString()
    .replace(/[-:]/g, "")
    .replace(/\.\d+Z$/, "Z");
  return `artex-poc-pack-${stamp}.json`;
}
