// Writes ../internal/rux/termui/testdata/homescreen.json: the homescreen starter's example
// workspaces (src/shell/starterHomescreen.ts) as a workspace document, so the Go side can check
// them with the server's validator and render their terminal designs (adapt.terminal) as goldens
// (termui/homescreen_test.go). src/shell/starterHomescreen.test.ts fails when it's stale:
// run `npm run examples` after changing a starter.
import { build } from "esbuild";
import { mkdtempSync, writeFileSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { join, dirname } from "node:path";
import { fileURLToPath, pathToFileURL } from "node:url";

const here = dirname(fileURLToPath(import.meta.url));
const tmp = mkdtempSync(join(tmpdir(), "rux-examples-"));
const entry = join(tmp, "entry.ts"), out = join(tmp, "examples.mjs");
try {
  writeFileSync(entry, `export { examplesDoc } from ${JSON.stringify(join(here, "..", "src", "shell", "examplesDoc.ts"))};\n`);
  await build({
    entryPoints: [entry], bundle: true, platform: "node", format: "esm",
    outfile: out, jsx: "automatic", logLevel: "error", loader: { ".css": "empty" },
    define: { "import.meta.env.DEV": "false" },
  });
  const { examplesDoc } = await import(pathToFileURL(out).href);
  const doc = examplesDoc();
  const dest = join(here, "..", "..", "internal", "rux", "termui", "testdata", "homescreen.json");
  writeFileSync(dest, JSON.stringify(doc, null, 1) + "\n");
  console.log(`homescreen.json: ${doc.workspaces.map((x) => x.name).join(", ")}`);
} finally {
  rmSync(tmp, { recursive: true, force: true });
}
