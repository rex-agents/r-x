#!/usr/bin/env node
// Paired screenshots for design fidelity: an artboard from the homescreen canvas
// (docs/design/agentic-os-homescreen) beside the /next app showing the same view, with realistic
// data from the mock authority (scripts/mock-api.mjs). Never talks to a real rux.
//
//   node scripts/shot.mjs --artboard Messages --app "/next/?starter=homescreen&workspace=Messages" --out DIR
//   node scripts/shot.mjs --artboard TUIChat --artboard-only --out DIR
//   node scripts/shot.mjs --serve            # keep the servers up; reuse them with --origin URL
//
// It starts the mock API and a vite dev server (in this process, on free ports) and serves the
// artboards and a small frame page from vite, so everything is one origin. Each page is loaded in
// an iframe of exactly the target size inside that frame page, so sizes under Chrome's ~500 px
// minimum window width (phones) come out exact, and keys can be sent into the app (--lead).
// Headless Chrome runs with a throwaway profile (clean localStorage) per screenshot. Output:
// DIR/<name>-artboard.png, DIR/<name>-app.png, DIR/<name>-pair.png and DIR/<name>-app.console.txt
// (the app's console; errors are also printed, and --strict fails on them).

import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import net from "node:net";
import { spawn } from "node:child_process";
import { fileURLToPath } from "node:url";
import { startMockApi } from "./mock-api.mjs";

const HERE = path.dirname(fileURLToPath(import.meta.url));
const WEB = path.resolve(HERE, "..");
const ARTBOARDS = path.resolve(WEB, "../docs/design/agentic-os-homescreen");
const CHROME = process.env.CHROME || "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome";

const USAGE = `node scripts/shot.mjs [options]
  --artboard NAME        an artboard (Messages or Messages.dc.html) in docs/design/agentic-os-homescreen
  --app PATH             the app view, e.g. "/next/?starter=homescreen&workspace=Messages#nolive"
  --size WxH             viewport (default: --device's, else the artboard's canvas size, else 1440x900)
  --device phone|tv      phone = 390x844, tv = 1920x1080; adds &device= to the app URL
  --appearance light|dark  adds &appearance= to the app URL
  --doc FILE|empty|starter:<id>   the mock's workspace document (default starter:homescreen); a FILE
                         may carry fixture files as its top-level "files" (see --files)
  --files FILE           seed the mock's files: {"<thread id|project id|rx|cm|rm>": {"<path>": "<text>"}}
  --workspace NAME       open this workspace (adds &workspace= to the app URL; works with --doc)
  --lead                 open the lead's hot corner in the app (sends ⌘. / Ctrl+.)
  --key COMBO            send a key to the app, e.g. mod+k, Escape (repeatable)
  --click SELECTOR       click an element in the app (repeatable; after keys)
  --post PATH            POST to the mock after keys and clicks (repeatable), e.g. /api/__mock/drive/demo
  --slow MS              the mock answers the threads and projects lists after MS (loading skeletons)
                         (two agents drive the screen; pair with --wait to catch them mid-action)
  --wait MS              settle time before the screenshot (default 6000)
  --name NAME            file name prefix (default: the artboard's name, else "app")
  --out DIR              where the PNGs go (default ./shots)
  --artboard-only | --app-only
  --strict               exit 1 when the app logs console errors
  --origin URL           reuse servers from a running --serve instead of starting new ones
  --serve                start the mock, vite and the artboards, print the URLs and keep running`;

// ---------- args ----------

function parseArgs(argv) {
  const o = { keys: [], clicks: [], posts: [], wait: 6000, out: "shots", doc: "starter:homescreen" };
  for (let i = 0; i < argv.length; i++) {
    let a = argv[i], v;
    if (a.includes("=") && a.startsWith("--")) { [a, v] = [a.slice(0, a.indexOf("=")), a.slice(a.indexOf("=") + 1)]; }
    const val = () => v ?? argv[++i];
    switch (a) {
      case "--artboard": o.artboard = val(); break;
      case "--app": o.app = val(); break;
      case "--size": o.size = val(); break;
      case "--device": o.device = val(); break;
      case "--appearance": o.appearance = val(); break;
      case "--doc": o.doc = val(); break;
      case "--files": o.files = val(); break;
      case "--workspace": o.workspace = val(); break;
      case "--lead": o.keys.push("mod+."); break;
      case "--key": o.keys.push(val()); break;
      case "--click": o.clicks.push(val()); break;
      case "--post": o.posts.push(val()); break;
      case "--slow": o.slow = Number(val()); break;
      case "--wait": o.wait = Number(val()); break;
      case "--name": o.name = val(); break;
      case "--out": o.out = val(); break;
      case "--artboard-only": o.artboardOnly = true; break;
      case "--app-only": o.appOnly = true; break;
      case "--strict": o.strict = true; break;
      case "--origin": o.origin = val().replace(/\/$/, ""); break;
      case "--serve": o.serve = true; break;
      case "-h": case "--help": console.log(USAGE); process.exit(0); break;
      default: console.error(`shot: unknown argument ${a}\n\n${USAGE}`); process.exit(2);
    }
  }
  return o;
}

const artboardFile = (name) => (name.endsWith(".html") ? name : `${name}.dc.html`);
function artboardSize(name) {
  try {
    const c = JSON.parse(fs.readFileSync(path.join(ARTBOARDS, "canvas.json"), "utf8"));
    const a = c.artboards.find((x) => x.file === artboardFile(name));
    return a ? { w: a.w, h: a.h } : null;
  } catch { return null; }
}

// ---------- servers ----------

const freePort = () => new Promise((resolve, reject) => {
  const s = net.createServer();
  s.once("error", reject);
  s.listen(0, "127.0.0.1", () => { const p = s.address().port; s.close(() => resolve(p)); });
});

const TYPES = { ".html": "text/html; charset=utf-8", ".js": "text/javascript", ".mjs": "text/javascript", ".json": "application/json", ".css": "text/css", ".png": "image/png", ".jpg": "image/jpeg", ".svg": "image/svg+xml", ".woff2": "font/woff2" };

// The frame page: the target page in an iframe of exactly w×h, then keys and clicks sent into it.
// The hidden image holds the page's load event (which headless Chrome screenshots at) for &hold= ms
// of real time, so the app polls, animates and answers the keys before the shot.
const FRAME = `<!doctype html><html><head><meta charset="utf-8"><title>shot</title>
<style>html,body{margin:0;overflow:hidden;background:#000}iframe{border:0;display:block}</style></head><body>
<iframe id="f"></iframe>
<img alt="" hidden src="/__shot/hold?ms=__HOLD__">
<script>
const q = new URLSearchParams(location.search), f = document.getElementById("f");
f.width = q.get("w"); f.height = q.get("h");
const acts = JSON.parse(q.get("acts") || "[]"), after = Number(q.get("after") || 2500);
f.addEventListener("load", () => setTimeout(async () => {
  const w = f.contentWindow;
  for (const a of acts) {
    try {
      if (a.key) {
        const parts = a.key.split("+"), key = parts.pop(), mods = new Set(parts.map((p) => p.toLowerCase()));
        const mod = mods.has("mod");
        const init = { key: key.length === 1 ? key.toLowerCase() : key, bubbles: true, cancelable: true, metaKey: mod || mods.has("meta"), ctrlKey: mod || mods.has("ctrl"), shiftKey: mods.has("shift"), altKey: mods.has("alt") };
        (w.document.activeElement || w.document.body).dispatchEvent(new w.KeyboardEvent("keydown", init));
      } else if (a.click) {
        const el = w.document.querySelector(a.click);
        if (el) el.click(); else console.error("shot: nothing matches " + a.click);
      } else if (a.post) {
        const r = await fetch(a.post, { method: "POST", headers: { "Content-Type": "application/json" }, body: "{}" });
        if (!r.ok) console.error("shot: POST " + a.post + ": " + r.status + " " + (await r.text()));
      }
    } catch (e) { console.error("shot: " + e.message); }
    await new Promise((r) => setTimeout(r, 400));
  }
}, after), { once: true });
f.src = q.get("src");
</script></body></html>`;

function shotPlugin() {
  return {
    name: "rux-shot",
    configureServer(server) {
      server.middlewares.use((req, res, next) => {
        const u = new URL(req.url, "http://x");
        if (u.pathname === "/__shot/frame.html") {
          res.writeHead(200, { "Content-Type": TYPES[".html"], "Cache-Control": "no-store" });
          return res.end(FRAME.replace("__HOLD__", String(Math.min(120_000, Number(u.searchParams.get("hold")) || 0))));
        }
        if (u.pathname === "/__shot/hold") {
          setTimeout(() => { res.writeHead(204, { "Cache-Control": "no-store" }); res.end(); }, Math.min(120_000, Number(u.searchParams.get("ms")) || 0));
          return;
        }
        if (u.pathname.startsWith("/__shot/artboards/")) {
          const rel = decodeURIComponent(u.pathname.slice("/__shot/artboards/".length));
          const file = path.resolve(ARTBOARDS, rel);
          if (!file.startsWith(ARTBOARDS + path.sep) || !fs.existsSync(file) || fs.statSync(file).isDirectory()) { res.writeHead(404); return res.end("no such artboard file"); }
          res.writeHead(200, { "Content-Type": TYPES[path.extname(file)] ?? "application/octet-stream", "Cache-Control": "no-store" });
          return fs.createReadStream(file).pipe(res);
        }
        next();
      });
    },
  };
}

async function startServers(doc, filesPath, slow) {
  const files = filesPath ? JSON.parse(fs.readFileSync(path.resolve(filesPath), "utf8")) : undefined;
  const mock = await startMockApi({ port: await freePort(), doc, files, quiet: true, slow });
  const apiURL = `http://127.0.0.1:${mock.port}`;
  const { createServer } = await import(path.join(WEB, "node_modules/vite/dist/node/index.js"));
  const vite = await createServer({
    root: WEB, configFile: path.join(WEB, "vite.config.ts"), logLevel: "warn", clearScreen: false,
    plugins: [shotPlugin()],
    server: { host: "127.0.0.1", port: await freePort(), strictPort: true, open: false, hmr: false, proxy: { "/api": { target: apiURL, changeOrigin: false, ws: true } } },
  });
  await vite.listen();
  const origin = `http://127.0.0.1:${vite.config.server.port}`;
  // Warm up: the first request makes vite scan and pre-bundle dependencies, so pages don't reload mid-shot.
  await fetch(origin + "/next/").then((r) => r.text()).catch(() => undefined);
  await fetch(origin + "/next/src/main.tsx").then((r) => r.text()).catch(() => undefined);
  return { origin, apiURL, close: async () => { await vite.close(); await mock.close(); } };
}

// ---------- chrome ----------

function chrome(url, size, png, { wait, realTime = false, timeoutMs = wait + 60_000 }) {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), "rux-shot-"));
  const args = [
    "--headless=new", `--user-data-dir=${dir}`, "--no-first-run", "--no-default-browser-check", "--disable-extensions",
    "--hide-scrollbars", "--force-device-scale-factor=1", `--window-size=${size.w},${size.h}`,
    // Real time for the app (its event streams stall virtual time): the frame page's hold image delays the shot.
    ...(realTime ? [] : [`--virtual-time-budget=${wait}`]),
    "--enable-logging=stderr", "--v=0", `--screenshot=${png}`, url,
  ];
  return new Promise((resolve) => {
    if (process.env.SHOT_DEBUG) console.error("shot: chrome " + args.join(" "));
    const p = spawn(CHROME, args, { stdio: ["ignore", "ignore", "pipe"] });
    let err = "";
    p.stderr.on("data", (d) => { err += d; });
    const kill = setTimeout(() => p.kill("SIGKILL"), timeoutMs);
    p.on("close", (code) => {
      clearTimeout(kill);
      fs.rmSync(dir, { recursive: true, force: true });
      const consoleLines = err.split("\n").filter((l) => l.includes(":CONSOLE")).map((l) => l.replace(/^\[[^\]]*\]\s*/, ""));
      resolve({ ok: fs.existsSync(png), code, console: consoleLines, stderr: err });
    });
  });
}

const isError = (l) => /(error|uncaught|failed|warning: each child|cannot|undefined is not|is not a function)/i.test(l) && !/source: chrome-extension/.test(l);

// ---------- the pair ----------

async function pair(dir, name, size, labels) {
  const gap = 24, head = 36;
  const W = size.w * 2 + gap * 3, H = size.h + head + gap;
  const cell = (file, label) => `<figure><figcaption>${label}</figcaption><div class="img" style="width:${size.w}px;height:${size.h}px"><img src="${file}"></div></figure>`;
  const html = `<!doctype html><meta charset="utf-8"><style>
body{margin:0;background:#1b1b1f;font:600 14px system-ui,sans-serif;color:#c9c9cf;display:flex;gap:${gap}px;padding:0 ${gap}px ${gap}px}
figure{margin:0}figcaption{height:${head}px;line-height:${head}px}.img{overflow:hidden;background:#000;outline:1px solid #333}.img img{display:block}
</style>${cell(`${name}-artboard.png`, labels[0])}${cell(`${name}-app.png`, labels[1])}`;
  const htmlPath = path.join(dir, `.${name}-pair.html`);
  fs.writeFileSync(htmlPath, html);
  const r = await chrome("file://" + htmlPath, { w: W, h: H }, path.join(dir, `${name}-pair.png`), { wait: 500 });
  fs.rmSync(htmlPath, { force: true });
  return r.ok;
}

// ---------- main ----------

async function main() {
  const o = parseArgs(process.argv.slice(2));
  if (o.serve) {
    const s = await startServers(o.doc, o.files, o.slow);
    console.log(`shot: servers up (mock doc: ${o.doc})
  app        ${s.origin}/next/
  artboards  ${s.origin}/__shot/artboards/Main.dc.html
  mock api   ${s.apiURL}
Reuse them: node scripts/shot.mjs --origin ${s.origin} …   (Ctrl+C to stop)`);
    return;
  }
  if (!o.artboard && !o.app) { console.error(`shot: give --artboard and/or --app\n\n${USAGE}`); process.exit(2); }
  const doArtboard = !!o.artboard && !o.appOnly, doApp = !!o.app && !o.artboardOnly;
  if (!doArtboard && !doApp) { console.error("shot: nothing to do"); process.exit(2); }
  if (doArtboard && !fs.existsSync(path.join(ARTBOARDS, artboardFile(o.artboard)))) { console.error(`shot: no artboard ${artboardFile(o.artboard)} in ${ARTBOARDS}`); process.exit(2); }

  const [sw, sh] = (o.size ?? "").split("x").map(Number);
  const size = sw && sh ? { w: sw, h: sh }
    : o.device === "phone" ? { w: 390, h: 844 } : o.device === "tv" ? { w: 1920, h: 1080 }
    : (o.artboard && artboardSize(o.artboard)) || { w: 1440, h: 900 };
  const name = o.name ?? (o.artboard ? o.artboard.replace(/\.dc\.html$|\.html$/, "") : "app");
  const out = path.resolve(o.out);
  fs.mkdirSync(out, { recursive: true });

  const servers = o.origin ? { origin: o.origin, close: async () => undefined } : await startServers(o.doc, o.files, o.slow);
  const frame = (src, acts = [], hold = 0) => `${servers.origin}/__shot/frame.html?${new URLSearchParams({ src, w: String(size.w), h: String(size.h), acts: JSON.stringify(acts), after: "2500", hold: String(hold) })}`;
  let failed = false;
  try {
    if (doArtboard) {
      const png = path.join(out, `${name}-artboard.png`);
      const r = await chrome(frame(`/__shot/artboards/${artboardFile(o.artboard)}`), size, png, { wait: Math.min(o.wait, 4000) });
      console.log(r.ok ? `shot: ${png}` : `shot: the artboard screenshot failed (chrome exit ${r.code})`);
      failed ||= !r.ok;
    }
    if (doApp) {
      const u = new URL(o.app, "http://x");
      if (o.appearance && !u.searchParams.has("appearance")) u.searchParams.set("appearance", o.appearance);
      if (o.device && !u.searchParams.has("device")) u.searchParams.set("device", o.device);
      if (o.workspace && !u.searchParams.has("workspace")) u.searchParams.set("workspace", o.workspace);
      const src = u.pathname + u.search + u.hash;
      const acts = [...o.keys.map((key) => ({ key })), ...o.clicks.map((click) => ({ click })), ...o.posts.map((post) => ({ post }))];
      const png = path.join(out, `${name}-app.png`);
      const r = await chrome(frame(src, acts, Math.max(o.wait, 2500 + acts.length * 400 + 1500)), size, png, { wait: o.wait, realTime: true });
      fs.writeFileSync(path.join(out, `${name}-app.console.txt`), r.console.join("\n") + (r.console.length ? "\n" : ""));
      const errors = r.console.filter(isError);
      console.log(r.ok ? `shot: ${png}` : `shot: the app screenshot failed (chrome exit ${r.code})`);
      if (errors.length) console.log(`shot: ${errors.length} console error(s) in the app:\n  ` + errors.slice(0, 10).join("\n  "));
      failed ||= !r.ok || (o.strict && errors.length > 0);
    }
    if (doArtboard && doApp) {
      const ok = await pair(out, name, size, [`Artboard · ${artboardFile(o.artboard)}`, `App · ${o.app}${o.keys.length ? `  [keys: ${o.keys.join(", ")}]` : ""}`]);
      console.log(ok ? `shot: ${path.join(out, `${name}-pair.png`)}` : "shot: the pair failed");
      failed ||= !ok;
    }
  } finally {
    await servers.close();
  }
  process.exit(failed ? 1 : 0);
}

main().catch((e) => { console.error(`shot: ${e.stack || e.message}`); process.exit(1); });
