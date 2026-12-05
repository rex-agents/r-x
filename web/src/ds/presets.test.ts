import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { join } from "node:path";
import { WORKSPACE_PRESETS } from "./presets";
import { resolveTheme, themeSpecSchema, THEME_PRESETS } from "./theme";
import { fontDef } from "./fonts";

const NAMES = ["daylight", "dusk", "graphite", "paper", "ink", "cinema", "ember", "void"];

test("the homescreen canvas's workspace themes (seven examples and the void) are presets", () => {
  assert.deepEqual(Object.keys(WORKSPACE_PRESETS), NAMES);
  for (const n of NAMES) assert.equal(THEME_PRESETS[n], WORKSPACE_PRESETS[n as keyof typeof WORKSPACE_PRESETS], n);
  // The old warm paper is kept under another name.
  assert.equal(THEME_PRESETS.parchment.colors?.background, "#f6f3ee");
});

test("each workspace theme is a valid spec whose fonts are all offered", () => {
  for (const [n, spec] of Object.entries(WORKSPACE_PRESETS)) {
    assert.ok(themeSpecSchema.safeParse(spec).success, n);
    for (const [role, name] of Object.entries(spec.fonts)) {
      assert.equal(fontDef(name, role as "sans").family, name, `${n} ${role}`);
    }
  }
});

test("each workspace theme passes the contrast floors as drawn: no color is changed", () => {
  for (const [n, spec] of Object.entries(WORKSPACE_PRESETS)) {
    const r = resolveTheme(spec);
    assert.deepEqual(r.fixes, [], `${n}: ${JSON.stringify(r.fixes)}`);
    for (const c of r.checks) assert.ok(c.ratio >= c.min, `${n}: ${c.pair} ${c.ratio.toFixed(2)} < ${c.min}`);
    // The artboard's own tokens come through verbatim.
    const colors = spec.colors as Record<string, string>;
    assert.equal(r.vars["--bg"].toLowerCase(), colors.background.toLowerCase(), `${n} background`);
    assert.equal(r.vars["--text"].toLowerCase(), colors.text.toLowerCase(), `${n} text`);
    assert.equal(r.vars["--muted"].toLowerCase(), colors.muted.toLowerCase(), `${n} muted`);
    assert.equal(r.vars["--accent"].toLowerCase(), colors.accent.toLowerCase(), `${n} accent`);
    assert.equal(r.mode, spec.mode, `${n} mode`);
    if (colors.agent) assert.equal(r.vars["--agent"].toLowerCase(), colors.agent.toLowerCase(), `${n} agent`);
    if (colors.needs) assert.equal(r.vars["--needs"].toLowerCase(), colors.needs.toLowerCase(), `${n} needs`);
  }
});

test("under more contrast every workspace theme's text resolves to the higher floors", () => {
  for (const [n, spec] of Object.entries(WORKSPACE_PRESETS)) {
    const r = resolveTheme(spec, { moreContrast: true });
    for (const c of r.checks.filter((x) => /^(text|muted|success|warning|danger|info) /.test(x.pair))) {
      assert.ok(c.ratio >= c.min - 0.01, `${n}: ${c.pair} ${c.ratio.toFixed(2)} < ${c.min}`);
    }
  }
});

test("the terminal's built-in preset copy (termui.Presets) has every web preset", () => {
  const go = readFileSync(join(process.cwd(), "..", "internal", "rux", "termui", "theme.go"), "utf8");
  const names = [...go.matchAll(/^\t"([a-z]+)":\s+`/gm)].map((m) => m[1]).sort();
  assert.deepEqual(names, Object.keys(THEME_PRESETS).sort());
  for (const n of NAMES) {
    const line = go.split("\n").find((l) => l.startsWith(`\t"${n}":`))!;
    const spec = JSON.parse(line.slice(line.indexOf("`") + 1, line.lastIndexOf("`")));
    assert.deepEqual(spec.colors, WORKSPACE_PRESETS[n as keyof typeof WORKSPACE_PRESETS].colors, `${n} colors`);
  }
});
