// Runs the web app's unit tests (src/**/*.test.ts) with node:test: each file is bundled with
// esbuild (as emit-guide does), so tests import the app's TypeScript without a test framework.
import { build } from "esbuild";
import { mkdtempSync, readdirSync, rmSync, statSync } from "node:fs";
import { tmpdir } from "node:os";
import { join, dirname, relative } from "node:path";
import { fileURLToPath } from "node:url";
import { spawnSync } from "node:child_process";

const root = join(dirname(fileURLToPath(import.meta.url)), "..");
const find = (d) => readdirSync(d).flatMap((f) => {
  const p = join(d, f);
  return statSync(p).isDirectory() ? find(p) : p.endsWith(".test.ts") ? [p] : [];
});
const files = find(join(root, "src"));
const tmp = mkdtempSync(join(tmpdir(), "rux-web-test-"));
try {
  const outs = [];
  for (const f of files) {
    const out = join(tmp, relative(root, f).replace(/[\\/]/g, "_").replace(/\.ts$/, ".mjs"));
    await build({
      entryPoints: [f], bundle: true, platform: "node", format: "esm", outfile: out, jsx: "automatic",
      logLevel: "error", loader: { ".css": "empty" }, define: { "import.meta.env.DEV": "false" },
      // CommonJS packages that require node builtins (react-dom/server) need a require in ESM.
      banner: { js: "import { createRequire as __cr } from \"node:module\"; const require = __cr(import.meta.url);" },
    });
    outs.push(out);
  }
  const r = spawnSync(process.execPath, ["--test", ...outs], { stdio: "inherit" });
  process.exitCode = r.status ?? 1;
} finally {
  rmSync(tmp, { recursive: true, force: true });
}
