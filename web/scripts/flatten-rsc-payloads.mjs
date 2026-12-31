// Next 16 static export writes nested RSC segment payloads as directories,
// e.g. quick-start/__next.!abc/quick-start/__PAGE__.txt, while the browser
// requests the flattened name quick-start/__next.!abc.quick-start.__PAGE__.txt.
// Static hosts therefore return 404 (or an HTML fallback) for the prefetch,
// and client-side navigation can stay on its loading boundary. Mirror each
// nested payload at the flattened name browsers actually request.
//
// Upstream issue: https://github.com/vercel/next.js/issues/85374

import fs from "node:fs";
import path from "node:path";
import { fileURLToPath, pathToFileURL } from "node:url";

function listFiles(dir) {
  const files = [];
  for (const entry of fs.readdirSync(dir, { withFileTypes: true })) {
    const full = path.join(dir, entry.name);
    if (entry.isDirectory()) files.push(...listFiles(full));
    else if (entry.isFile()) files.push(full);
  }
  return files;
}

export function flattenRscPayloads(outDir) {
  const created = [];
  const targets = new Map();
  for (const file of listFiles(outDir)) {
    if (!file.endsWith(".txt")) continue;
    const parts = path.relative(outDir, file).split(path.sep);
    // The nested __next.* directory is the layout segment payload directory.
    const nestedIndex = parts.findIndex((part, index) => index < parts.length - 1 && part.startsWith("__next."));
    if (nestedIndex < 1) continue;
    const baseParts = parts.slice(0, nestedIndex);
    const targetParts = [...baseParts, parts.slice(nestedIndex).join(".")];
    const targetRel = targetParts.join(path.sep);
    const target = path.join(outDir, targetRel);
    const previous = targets.get(targetRel);
    if (previous && previous !== file) {
      throw new Error(`RSC payload flattening collision: ${previous} and ${file} both map to ${targetRel}`);
    }
    targets.set(targetRel, file);
    if (fs.existsSync(target)) continue;
    fs.copyFileSync(file, target);
    created.push(targetRel);
  }
  return created;
}

const invokedDirectly = process.argv[1] && import.meta.url === pathToFileURL(path.resolve(process.argv[1])).href;
if (invokedDirectly) {
  const webRoot = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "..");
  const outDir = path.join(webRoot, "out");
  if (!fs.existsSync(outDir)) {
    console.error(`RSC payload adapter: static export directory not found: ${outDir}`);
    process.exit(1);
  }
  const created = flattenRscPayloads(outDir);
  console.log(`RSC payload adapter: created ${created.length} flattened payload copies in out/`);
}
