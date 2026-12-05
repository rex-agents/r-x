import { test } from "node:test";
import assert from "node:assert/strict";
import { resolveTheme, THEME_PRESETS, themeSpecSchema } from "./theme";
import { WORKSPACE_PRESETS } from "./presets";
import { seededRegions } from "./libraryTokens";
import { contrast, parseHex } from "./color";

const NEW_TOKENS = [
  "--sidebar-bg", "--sidebar-text", "--sidebar-muted", "--sidebar-line", "--sidebar-active", "--sidebar-agent",
  "--rail-bg", "--rail-text", "--chrome", "--chrome-bg", "--chrome-text",
  "--sel-bg", "--sel-text", "--sel-muted", "--sel-border", "--focus-ring", "--focus-border",
  "--tv-focus-scale", "--tv-focus-lift", "--tv-focus-ring", "--tv-focus-sheen",
  "--syn-keyword", "--syn-string", "--syn-number", "--syn-function", "--syn-type", "--syn-property", "--syn-tag", "--syn-comment",
  "--link", "--link-line", "--agent-ink", "--agent-ring", "--agent-line", "--font-reading", "--measure",
  "--scrim", "--scrim-blur", "--material-popover", "--material-popover-blur", "--shadow-rest", "--shadow-popover", "--shadow-sheet", "--ring-lead",
  "--radius-pill", "--radius-bubble", "--radius-bubble-tail", "--radius-control", "--tint-1", "--tint-2", "--tint-3", "--tint-4",
  "--eyebrow-case", "--eyebrow-tracking", "--eyebrow-weight", "--eyebrow-size",
  "--ambience-grid", "--ambience-line", "--ambience-line-strong", "--ambience-halo", "--ambience-grain", "--ambience-blend", "--ambience-dim",
  "--ambience-pill", "--ambience-chip-bg", "--ambience-ring", "--ambience-tile-bg", "--ambience-tile-shadow", "--ambience-cursor-shadow",
];

test("every theme resolves every library token", () => {
  for (const [n, spec] of Object.entries(THEME_PRESETS)) {
    const r = resolveTheme(spec);
    for (const t of NEW_TOKENS) assert.ok(r.vars[t], `${n} ${t}`);
  }
});

test("a theme that sets none of the new seeds keeps today's look", () => {
  for (const spec of [{}, { mode: "light" as const }, THEME_PRESETS.midnight, THEME_PRESETS.parchment]) {
    const v = resolveTheme(spec).vars;
    assert.equal(v["--focus-ring"], `0 0 0 2px ${v["--bg"]}, 0 0 0 4px ${v["--focus"]}`); // base.css's ring
    assert.equal(v["--sel-bg"], v["--accent-soft"]);
    assert.equal(v["--link"], v["--accent"]);
    assert.equal(v["--syn-keyword"], v["--accent"]);
    assert.equal(v["--syn-string"], v["--series-3"]); // ide-editor.ts's mapping
    assert.equal(v["--syn-comment"], v["--muted"]);
    assert.equal(v["--radius-control"], v["--radius"]);
    assert.equal(v["--sidebar-bg"], v["--surface"]);
    assert.equal(v["--sidebar-text"], v["--text"]);
    assert.equal(v["--chrome-bg"], v["--bg"]);
    assert.equal(v["--font-reading"], v["--font-sans"]);
    assert.equal(v["--measure"], "70ch");
    assert.deepEqual(seededRegions(spec), []);
  }
});

test("the void's ambience tokens are home.css's old --home-* values", () => {
  const dark = resolveTheme({ mode: "dark" }).vars, light = resolveTheme({ mode: "light" }).vars;
  assert.equal(dark["--ambience-grid"], "color-mix(in oklab, var(--text) 10%, transparent)");
  assert.equal(light["--ambience-grid"], "color-mix(in oklab, var(--text) 13%, transparent)");
  assert.equal(dark["--ambience-grain"], ".07");
  assert.equal(resolveTheme({ ambience: "none" }).vars["--ambience-halo"], "none");
  assert.equal(resolveTheme({ ambience: "orbit" }).vars["--ambience-grid"], "transparent");
});

test("the agent ink is the canvas's deep green on its mint", () => {
  const ink = resolveTheme({ mode: "dark" }).vars["--agent-ink"];
  const d = (a: string, b: string) => { const x = parseHex(a)!, y = parseHex(b)!; return Math.max(Math.abs(x.r - y.r), Math.abs(x.g - y.g), Math.abs(x.b - y.b)); };
  assert.ok(d(ink, "#052b1c") < 0.06, ink);
  for (const [n, spec] of Object.entries(THEME_PRESETS)) {
    const v = resolveTheme(spec).vars;
    assert.ok(contrast(parseHex(v["--agent-ink"])!, parseHex(v["--agent"])!) >= 3, n);
  }
});

test("dusk's dark sidebar comes through as drawn, beside its light main area", () => {
  const r = resolveTheme(WORKSPACE_PRESETS.dusk);
  assert.equal(r.mode, "light");
  assert.equal(r.vars["--sidebar-bg"], "#17182b");
  assert.equal(r.vars["--sidebar-text"], "#ececf4");
  assert.equal(r.vars["--sidebar-muted"], "#a3a4bc");
  assert.equal(r.vars["--sidebar-agent"], "#3ee0a0");
  assert.equal(r.vars["--rail-bg"], "#0f1020");
  assert.deepEqual(seededRegions(WORKSPACE_PRESETS.dusk), ["sidebar", "rail"]);
  assert.ok(r.checks.some((c) => c.pair === "sidebar.text on sidebar background"));
  assert.ok(r.checks.some((c) => c.pair === "sidebar.text on sidebar active"));
});

test("a dark sidebar with no text seeds gets readable text derived for it, silently", () => {
  const r = resolveTheme({ mode: "light", colors: { background: "#ffffff", sidebar: { background: "#111122" } } });
  assert.deepEqual(r.fixes, []);
  const bg = parseHex(r.vars["--sidebar-bg"])!;
  assert.ok(contrast(parseHex(r.vars["--sidebar-text"])!, bg) >= 4.5);
  assert.ok(contrast(parseHex(r.vars["--sidebar-muted"])!, bg) >= 4.5);
  assert.ok(contrast(parseHex(r.vars["--sidebar-agent"])!, bg) >= 3);
});

test("seeded library colors that fail their floor are raised and reported", () => {
  const r = resolveTheme({ mode: "light", colors: { background: "#ffffff", sidebar: { background: "#17182b", text: "#30303a" }, link: "#dddddd", syntax: { keyword: "#eeeeee" } } });
  const tokens = r.fixes.map((f) => f.token);
  for (const t of ["sidebar.text", "link", "syntax.keyword"]) assert.ok(tokens.includes(t), `${t} in ${tokens}`);
  for (const c of r.checks) assert.ok(c.ratio >= c.min - 0.01, `${c.pair} ${c.ratio.toFixed(2)} < ${c.min}`);
});

test("the dials: selection fill, glow focus (a ring again under more contrast), TV ring, pill controls", () => {
  const v = resolveTheme(WORKSPACE_PRESETS.daylight).vars;
  assert.equal(v["--sel-bg"], v["--accent"]);
  assert.equal(v["--sel-text"], v["--accent-text"]);
  // A fill theme keeps the fill inside its regions; a tint theme uses the region's own active tint.
  assert.equal(v["--sidebar-sel-bg"], v["--accent"]);
  const dusk = resolveTheme(WORKSPACE_PRESETS.dusk).vars;
  assert.equal(dusk["--sidebar-sel-bg"], dusk["--sidebar-active"]);
  assert.equal(dusk["--sidebar-sel-text"], dusk["--sidebar-text"]);
  assert.equal(v["--radius-control"], "999px");
  assert.match(resolveTheme({ focus: "glow" }).vars["--focus-ring"], /^0 0 0 4px rgb/);
  assert.match(resolveTheme({ focus: "glow" }, { moreContrast: true }).vars["--focus-ring"], /^0 0 0 2px #/);
  assert.equal(resolveTheme(WORKSPACE_PRESETS.ember).vars["--tv-focus-scale"], "1.05");
  assert.equal(resolveTheme(WORKSPACE_PRESETS.cinema).vars["--tv-focus-sheen"], "1");
  assert.equal(resolveTheme(WORKSPACE_PRESETS.ink).vars["--link"], "#8cc2ff");
  assert.ok(themeSpecSchema.safeParse({ selection: "fill", focus: "glow", tvFocus: "ring", ambience: "halo", shape: { controls: "pill" }, type: { measure: 72 }, fonts: { reading: "Source Serif 4" } }).success);
  assert.ok(!themeSpecSchema.safeParse({ selection: "outline" }).success);
});

test("tile tints keep their series hue on a tinted surface (ember's tiles aren't all one colour)", async () => {
  const { WORKSPACE_PRESETS } = await import("./presets");
  const { resolveTheme } = await import("./theme");
  const { parseHex, toOklch } = await import("./color");
  const vars = resolveTheme(WORKSPACE_PRESETS.ember).vars as Record<string, string>;
  const hues = [1, 2, 3, 4].map((n) => toOklch(parseHex(vars[`--tint-${n}`])!).h);
  const spread = Math.max(...hues) - Math.min(...hues);
  assert.ok(spread > 90, `tint hues ${hues.map((h) => h.toFixed(0)).join(", ")}`);
});
