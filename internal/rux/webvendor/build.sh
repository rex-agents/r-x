#!/usr/bin/env bash
# build.sh: builds the composer's editor, ../web/vendor/prosemirror.js (one minified IIFE that
# sets the global PM; entry.js lists what it exports), and its license notices,
# ../web/vendor/prosemirror.LICENSE.txt. The packages' versions are pinned by package.json and
# package-lock.json; the build runs in a temporary directory (npm ci there), so nothing here or
# in ../web (which is embedded into the rux binary) gets a node_modules. Needs node and npm.
#
#   ./build.sh          rebuild both files and update prosemirror.sha256
#   ./build.sh --check  rebuild into the temporary directory and fail if it differs from the
#                       committed files
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd)
out="$here/../web/vendor"
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT

cp "$here/package.json" "$here/package-lock.json" "$here/entry.js" "$tmp/"
cd "$tmp"
npm ci --no-audit --no-fund --loglevel=error >/dev/null
./node_modules/.bin/esbuild entry.js --bundle --format=iife --global-name=PM --minify \
  --target=es2020 --legal-comments=none --metafile=meta.json --log-level=warning \
  --banner:js="/* prosemirror and markdown-it for the rux composer, built by internal/rux/webvendor/build.sh. MIT and BSD-2-Clause licensed: see prosemirror.LICENSE.txt */" \
  --outfile=prosemirror.js

# The notices: every package that ended up in the bundle, by the metafile's inputs.
node -e '
  const fs = require("fs"), path = require("path");
  const meta = JSON.parse(fs.readFileSync("meta.json", "utf8"));
  const pkgs = new Set();
  for (const f of Object.keys(meta.inputs)) {
    const m = f.match(/node_modules\/((?:@[^/]+\/)?[^/]+)\//);
    if (m) pkgs.add(m[1]);
  }
  let txt = "Third-party software in prosemirror.js (built by internal/rux/webvendor/build.sh)\n";
  for (const p of [...pkgs].sort()) {
    const dir = path.join("node_modules", p), pj = JSON.parse(fs.readFileSync(path.join(dir, "package.json"), "utf8"));
    const lic = fs.readdirSync(dir).find(f => /^licen[cs]e/i.test(f));
    if (!lic) throw new Error("no license file in " + p);
    txt += "\n" + "=".repeat(78) + "\n" + p + "@" + pj.version + " (" + pj.license + ")\n" + "=".repeat(78) + "\n\n" + fs.readFileSync(path.join(dir, lic), "utf8").trim() + "\n";
  }
  fs.writeFileSync("prosemirror.LICENSE.txt", txt);
'

sum() { (cd "$1" && sha256sum prosemirror.js prosemirror.LICENSE.txt); }
if [[ "${1:-}" == "--check" ]]; then
  if [[ "$(sum "$tmp")" != "$(sum "$out")" ]]; then
    echo "web/vendor/prosemirror.js is out of date: run internal/rux/webvendor/build.sh" >&2
    exit 1
  fi
  echo "web/vendor is up to date"
  exit 0
fi
mkdir -p "$out"
cp prosemirror.js prosemirror.LICENSE.txt "$out/"
sum "$out" >"$here/prosemirror.sha256"
min=$(wc -c <prosemirror.js) gz=$(gzip -9c prosemirror.js | wc -c)
echo "prosemirror.js: $min bytes minified, $gz gzipped"
