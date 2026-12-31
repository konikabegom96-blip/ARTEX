import type { PocPackEntry, PocPackEntryInput } from "@/lib/types";

export interface PocEditorValues {
  title: string;
  category: string;
  tags: string;
  summary: string;
  content: string;
  source: string;
}

export function emptyPocEditorValues(category = "web"): PocEditorValues {
  return { title: "", category, tags: "", summary: "", content: "", source: "" };
}

export function pocEditorValuesFromEntry(entry: PocPackEntry): PocEditorValues {
  return {
    title: entry.title,
    category: entry.category,
    tags: entry.tags.join(", "),
    summary: entry.summary,
    content: entry.content,
    source: entry.source === "manual" ? "" : entry.source,
  };
}

export function parsePocTags(value: string): string[] {
  const seen = new Set<string>();
  const tags: string[] = [];
  for (const part of value.split(/[,，]/)) {
    const tag = part.trim().toLowerCase();
    if (tag && !seen.has(tag)) {
      seen.add(tag);
      tags.push(tag);
    }
  }
  return tags;
}

export function pocEditorPayload(values: PocEditorValues): PocPackEntryInput {
  return {
    title: values.title.trim(),
    category: values.category.trim().toLowerCase(),
    tags: parsePocTags(values.tags),
    summary: values.summary.trim(),
    content: values.content.trim(),
    source: values.source.trim(),
  };
}
