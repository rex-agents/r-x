#!/usr/bin/env node
// Terminal output as a PNG, to pair with the terminal artboards (TUIVoid, TUIChat, TUICompact,
// TUIKit in docs/design/agentic-os-homescreen): ANSI text → HTML → headless Chrome.
//
//   node scripts/term-shot.mjs IN.ansi OUT.png COLS ROWS [ARTBOARD.png[@Y0:H[:W]]]
//
// IN.ansi is a frame as the terminal UI (rux) draws it (SGR colours: truecolor, 256 and the 16 basics;
// bold, faint, reverse), e.g. a golden from internal/rux/tuinext/testdata or a --file capture.
// With an artboard PNG (an artboard shot from shot.mjs --artboard-only), the output is a pair:
// the artboard left, the terminal right. @Y0:H crops the artboard to H px from Y0 (to pick one
// card of TUIKit); W scales it to that width (default its own width).
import fs from "node:fs";
import path from "node:path";
import { spawnSync } from "node:child_process";

const [inp, out, cols, rows, art] = process.argv.slice(2);
if (!inp || !out || !cols || !rows) {
  console.error("node scripts/term-shot.mjs IN.ansi OUT.png COLS ROWS [ARTBOARD.png[@Y0:H[:W]]]");
  process.exit(2);
}
const src = fs.readFileSync(inp, "utf8");
const esc = (s) => s.replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;");
const BG = "#0F1012", FG = "#E4E4E7";
// The 16 basic colours (xterm defaults) and the 256-colour cube and greys.
const BASIC = ["#000000", "#cd3131", "#0dbc79", "#e5e510", "#2472c8", "#bc3fbc", "#11a8cd", "#e5e5e5",
  "#666666", "#f14c4c", "#23d18b", "#f5f543", "#3b8eea", "#d670d6", "#29b8db", "#ffffff"];
const c256 = (n) => {
  if (n < 16) return BASIC[n];
  if (n >= 232) { const v = 8 + (n - 232) * 10; return `rgb(${v},${v},${v})`; }
  const k = n - 16, f = (x) => (x ? 55 + x * 40 : 0);
  return `rgb(${f(Math.floor(k / 36))},${f(Math.floor(k / 6) % 6)},${f(k % 6)})`;
};
let html = "", st = {};
const span = (t) => {
  if (!t) return;
  let fg = st.fg ?? FG, bg = st.bg;
  if (st.rev) { const f = fg; fg = bg ?? BG; bg = f; }
  const css = [`color:${fg}`, bg ? `background:${bg}` : "", st.bold ? "font-weight:700" : "", st.faint ? "opacity:.55" : "", st.ul ? "text-decoration:underline" : ""].filter(Boolean).join(";");
  html += `<span style="${css}">${esc(t)}</span>`;
};
const rgb = (a) => `rgb(${a[0]},${a[1]},${a[2]})`;
const re = /\x1b\[([0-9;]*)m/g;
let last = 0, m;
// Other escapes (cursor moves, OSC titles, bubblezone markers) are dropped.
const clean = (s) => s.replace(/\x1b\][^\x07]*\x07/g, "").replace(/\x1b\[[0-9;?]*[A-La-ln-z]/g, "");
while ((m = re.exec(src))) {
  span(clean(src.slice(last, m.index)));
  last = re.lastIndex;
  const ps = m[1] === "" ? [0] : m[1].split(";").map(Number);
  for (let i = 0; i < ps.length; i++) {
    const p = ps[i];
    if (p === 0) st = {};
    else if (p === 1) st.bold = true;
    else if (p === 2) st.faint = true;
    else if (p === 4) st.ul = true;
    else if (p === 22) { st.bold = false; st.faint = false; }
    else if (p === 24) st.ul = false;
    else if (p === 7) st.rev = true;
    else if (p === 27) st.rev = false;
    else if (p === 39) delete st.fg;
    else if (p === 49) delete st.bg;
    else if (p >= 30 && p <= 37) st.fg = BASIC[p - 30];
    else if (p >= 90 && p <= 97) st.fg = BASIC[p - 90 + 8];
    else if (p >= 40 && p <= 47) st.bg = BASIC[p - 40];
    else if (p >= 100 && p <= 107) st.bg = BASIC[p - 100 + 8];
    else if ((p === 38 || p === 48) && ps[i + 1] === 2) { st[p === 38 ? "fg" : "bg"] = rgb(ps.slice(i + 2, i + 5)); i += 4; }
    else if ((p === 38 || p === 48) && ps[i + 1] === 5) { st[p === 38 ? "fg" : "bg"] = c256(ps[i + 2]); i += 2; }
  }
}
span(clean(src.slice(last)));
const cw = 7.8, lh = 19;
const tw = Math.ceil(+cols * cw) + 48, th = +rows * lh + 48;
const term = `<div style="flex:none;background:${BG};padding:24px;width:${tw - 48}px;height:${th - 48}px;border-radius:10px;overflow:hidden"><pre style="margin:0;font:13px/${lh}px 'JetBrains Mono','Geist Mono',Menlo,monospace;color:${FG};white-space:pre">${html}</pre></div>`;
let page, W = tw, H = th;
if (art) {
  const [file, crop] = art.split("@");
  const buf = fs.readFileSync(file);
  const nw = buf.readUInt32BE(16), nh = buf.readUInt32BE(20); // PNG IHDR
  const [y0 = 0, ch = nh - y0, aw = nw] = (crop ?? "").split(":").filter(Boolean).map(Number);
  const scale = aw / nw;
  W = aw + tw + 24; H = Math.ceil(Math.max(th, ch * scale));
  page = `<body style="margin:0;background:#06070A;display:flex;gap:24px;align-items:flex-start"><div style="flex:none;width:${aw}px;height:${ch * scale}px;background:url('file://${path.resolve(file)}') 0 ${-y0 * scale}px/${aw}px auto no-repeat"></div>${term}</body>`;
} else page = `<body style="margin:0;background:#06070A">${term}</body>`;
const htmlPath = path.resolve(out).replace(/\.png$/, "") + ".term.html";
fs.writeFileSync(htmlPath, `<!doctype html><meta charset="utf-8"><link rel="stylesheet" href="https://fonts.googleapis.com/css2?family=JetBrains+Mono:wght@400;700&display=swap">${page}`);
const chrome = process.env.CHROME || "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome";
const r = spawnSync(chrome, ["--headless=new", "--disable-gpu", "--hide-scrollbars", `--window-size=${W},${H}`, `--screenshot=${path.resolve(out)}`, "--virtual-time-budget=3000", "--allow-file-access-from-files", "file://" + htmlPath], { stdio: "ignore" });
fs.rmSync(htmlPath, { force: true });
console.log(r.status === 0 ? `term-shot: ${out}` : `term-shot: chrome exit ${r.status}`);
process.exit(r.status === 0 ? 0 : 1);
