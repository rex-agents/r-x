// Writes ../internal/rux/web/next/guide.json from the app's catalog (see guide-entry.ts).
import { build } from "esbuild";
import { mkdtempSync, writeFileSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { join, dirname } from "node:path";
import { fileURLToPath, pathToFileURL } from "node:url";

const here = dirname(fileURLToPath(import.meta.url));
const tmp = mkdtempSync(join(tmpdir(), "rux-guide-"));
const out = join(tmp, "guide.mjs");
try {
  await build({
    entryPoints: [join(here, "guide-entry.ts")], bundle: true, platform: "node", format: "esm",
    outfile: out, jsx: "automatic", logLevel: "error", loader: { ".css": "empty" },
    define: { "import.meta.env.DEV": "false" },
  });
  const { guide } = await import(pathToFileURL(out).href);
  const dest = join(here, "..", "..", "internal", "rux", "web", "next", "guide.json");
  writeFileSync(dest, JSON.stringify(guide));
  console.log(`guide.json: ${guide.blocks.length} blocks, ${Object.keys(guide.presets).length} presets, ${guide.guide.length} chars`);
} finally {
  rmSync(tmp, { recursive: true, force: true });
}
