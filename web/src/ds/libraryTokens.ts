// The design library's tokens (docs/design/agentic-os-homescreen/INVENTORY.md §1.10): what the
// homescreen canvas needs that the base roles can't say. resolveTheme (theme.ts) calls
// libraryVars after the signal tokens, with its contrast pass, so every seeded color meets the
// same floors as the base roles and every derived one is pushed until it does (without a "fix"
// note: only what a person wrote is reported as changed).
//
// Every token has a default that keeps today's look, so a theme that sets none of the new seeds
// and dials paints exactly as before.
//
// Regions (colors.sidebar, colors.rail, colors.chrome). Each gives the region its own tones:
//   --{r}-bg --{r}-text --{r}-muted --{r}-line --{r}-active --{r}-agent   (r = sidebar|rail|chrome)
//   --{r}-sel-bg --{r}-sel-text --{r}-sel-muted --{r}-sel-border  (the theme's selection inside the
//   region: accent fill when selection is "fill", else the region's active tint)
//   --chrome is an alias of --chrome-bg.
//   Defaults: sidebar on the surface, rail on the sidebar, chrome on the background; text, muted,
//   line and agent are the main ones when they read on the region, else derived for it; active
//   is an accent tint. Text and muted are checked against the region's bg (and text against
//   --{r}-active too), agent at the UI floor. Mark an element data-region="sidebar" (the Region
//   atom, or ThemedArea's region prop) and atoms.css maps the base roles (--bg, --text, --muted,
//   --border, --agent, --sel-bg, …) to the region's inside it. ThemedArea lists the regions a
//   theme seeds in data-regions ("sidebar rail"), for CSS that should only paint seeded regions.
// Selection (selection: "fill" | "tint", default tint = today's --accent-soft):
//   --sel-bg --sel-text --sel-muted --sel-border
// Focus (focus: "ring" | "glow", default ring = today's --focus-ring; glow falls back to the
// ring under more contrast):
//   --focus-ring --focus-border
// TV focus (tvFocus: "lift" | "ring", default lift):
//   --tv-focus-scale --tv-focus-lift (canvas units: multiply by var(--u)) --tv-focus-ring --tv-focus-sheen (0|1)
// Syntax (colors.syntax{keyword,string,number,function,type,property,tag,comment}, default the
// editor's current mapping: accent and the chart series):
//   --syn-keyword --syn-string --syn-number --syn-function --syn-type --syn-property --syn-tag --syn-comment
// Link (colors.link, default the accent): --link (also a base role) --link-line
// Reading (fonts.reading, type.measure): --font-reading --measure (in ch, default 70ch)
// Shape: --radius-pill (999px) --radius-bubble (radius × 1.4, at least 12px) --radius-bubble-tail
//   (6px) --radius-control (shape.controls: "pill" → 999px, "rounded" (default) → --radius)
// Materials and elevation: --scrim --scrim-blur --material-popover --material-popover-blur
//   --shadow-rest --shadow-popover --shadow-sheet --ring-lead (the faint mint ring on lead surfaces)
// Inks: --needs-ink --danger-ink (text on a needs or danger fill: count badges)
// Tile tints: --tint-1 … --tint-4 (green, amber, blue, purple series mixed into the surface)
// Eyebrow: --eyebrow-case --eyebrow-tracking --eyebrow-weight --eyebrow-size
// Ambience (ambience: "void" (default) | "orbit" | "halo" | "none"): the void's and TV
//   backdrop's art, formerly --home-* in shell/home.css:
//   --ambience-grid --ambience-line --ambience-line-strong --ambience-halo --ambience-grain
//   --ambience-blend --ambience-dim --ambience-pill --ambience-chip-bg --ambience-ring
//   --ambience-tile-bg --ambience-tile-shadow --ambience-cursor-shadow
//   "orbit" drops the grid, "halo" the grid and lines, "none" all of it.

import { contrast, fromOklch, mix, parseHex, rgba, toHex, toOklch, type RGB } from "./color";

export type RegionSeeds = { background?: string; text?: string; muted?: string; line?: string; active?: string; agent?: string };
export type SyntaxSeeds = Partial<Record<(typeof SYNTAX_ROLES)[number], string>>;
export const REGIONS = ["sidebar", "rail", "chrome"] as const;
export type Region = (typeof REGIONS)[number];
export const SYNTAX_ROLES = ["keyword", "string", "number", "function", "type", "property", "tag", "comment"] as const;

export type LibrarySpec = {
  colors?: { sidebar?: RegionSeeds; rail?: RegionSeeds; chrome?: RegionSeeds; link?: string; syntax?: SyntaxSeeds };
  selection?: "fill" | "tint";
  focus?: "ring" | "glow";
  tvFocus?: "lift" | "ring";
  ambience?: "void" | "orbit" | "halo" | "none";
  shape?: { controls?: "pill" | "rounded" };
  type?: { measure?: number };
};

export type LibraryInputs = {
  spec: LibrarySpec;
  dark: boolean;
  more: boolean;
  elevation: number;
  radius: number;
  size: number;          // body text size in px
  bg: RGB; surface: RGB; text: RGB; muted: RGB; accent: RGB; accentText: RGB; border: RGB; borderStrong: RGB;
  agent: RGB;            // the resolved --agent
  needs: RGB;            // the resolved --needs
  danger: RGB;
  series: string[];      // the chart series for this mode
  floors: { text: number; muted: number; ui: number };
  seed: (v: string | undefined, d: string, token: string) => RGB;
  /** theme.ts's pass: pushes a seeded fg to min against each background and reports the fix. */
  pass: (token: string, fg: RGB, against: RGB[], min: number, label: string, names?: string[]) => RGB;
  /** The same for derived colors: pushed silently (nothing the person wrote changed), still checked. */
  derive: (token: string, fg: RGB, against: RGB[], min: number, names?: string[]) => RGB;
  /** Records a check without changing anything. */
  check: (pair: string, ratio: number, min: number) => void;
};

const rem = (px: number) => `${(px / 16).toFixed(4)}rem`;
const isDark = (c: RGB) => toOklch(c).l < 0.6;
const over = (base: RGB, fill: RGB, a: number) => ({ r: base.r + (fill.r - base.r) * a, g: base.g + (fill.g - base.g) * a, b: base.b + (fill.b - base.b) * a });

/** The regions a theme seeds (ThemedArea's data-regions). */
export function seededRegions(spec: LibrarySpec): Region[] {
  return REGIONS.filter((r) => !!spec.colors?.[r]);
}

export function libraryVars(i: LibraryInputs): Record<string, string> {
  const { spec, dark, bg, surface, text, muted, accent, accentText, agent, floors: f } = i;
  const c = spec.colors ?? {};
  const out: Record<string, string> = {};

  // ---- Regions ----
  const region = (name: Region, seeds: RegionSeeds | undefined, fallback: RGB): RGB => {
    const s = seeds ?? {};
    const rbg = s.background ? i.seed(s.background, toHex(fallback), `${name}.background`) : fallback;
    const rdark = isDark(rbg);
    const at = [`${name} background`];
    const textD = contrast(text, rbg) >= f.text ? text : (parseHex(rdark ? "#e8eaf0" : "#16181d") as RGB);
    const rtext = s.text ? i.pass(`${name}.text`, i.seed(s.text, toHex(textD), `${name}.text`), [rbg], f.text, `${name} text contrast`, at)
      : i.derive(`${name}.text`, textD, [rbg], f.text, at);
    const mutedD = contrast(muted, rbg) >= f.muted ? muted : mix(rtext, rbg, 0.38);
    const rmuted = s.muted ? i.pass(`${name}.muted`, i.seed(s.muted, toHex(mutedD), `${name}.muted`), [rbg], f.muted, `${name} muted text contrast`, at)
      : i.derive(`${name}.muted`, mutedD, [rbg], f.muted, at);
    const line = s.line ? i.seed(s.line, "#888", `${name}.line`) : s.background ? mix(rbg, rtext, rdark ? 0.16 : 0.14) : i.border;
    // Active rows: a seeded opaque fill, else an accent tint; the region's text must read on it.
    let active: string, activeFlat: RGB;
    if (s.active) {
      activeFlat = i.seed(s.active, toHex(rbg), `${name}.active`);
      for (let k = 0; k < 20 && contrast(rtext, activeFlat) < f.text; k++) activeFlat = mix(activeFlat, rbg, 0.15);
      active = toHex(activeFlat);
    } else {
      let a = rdark ? 0.22 : 0.12;
      while (a > 0.04 && contrast(rtext, over(rbg, accent, a)) < f.text) a = +(a * 0.8).toFixed(3);
      activeFlat = over(rbg, accent, a);
      active = rgba(accent, a);
    }
    i.check(`${name}.text on ${name} active`, contrast(rtext, activeFlat), f.text);
    const ragent = s.agent ? i.pass(`${name}.agent`, i.seed(s.agent, toHex(agent), `${name}.agent`), [rbg], f.ui, `${name} agent hue against its background`, at)
      : i.derive(`${name}.agent`, agent, [rbg], f.ui, at);
    Object.assign(out, {
      [`--${name}-bg`]: toHex(rbg), [`--${name}-text`]: toHex(rtext), [`--${name}-muted`]: toHex(rmuted),
      [`--${name}-line`]: toHex(line), [`--${name}-active`]: active, [`--${name}-agent`]: toHex(ragent),
    });
    // The region's selection: a "fill" theme keeps accent-filled rows in every region; a tint
    // theme uses the region's own active tint under the region's text.
    Object.assign(out, spec.selection === "fill"
      ? { [`--${name}-sel-bg`]: toHex(accent), [`--${name}-sel-text`]: toHex(accentText), [`--${name}-sel-muted`]: rgba(accentText, 0.85), [`--${name}-sel-border`]: toHex(accentText) }
      : { [`--${name}-sel-bg`]: active, [`--${name}-sel-text`]: toHex(rtext), [`--${name}-sel-muted`]: toHex(rmuted), [`--${name}-sel-border`]: toHex(accent) });
    return rbg;
  };
  const sidebarBg = region("sidebar", c.sidebar, surface);
  region("rail", c.rail, sidebarBg);
  region("chrome", c.chrome, bg);
  out["--chrome"] = out["--chrome-bg"];

  // ---- Selection ----
  if (spec.selection === "fill") {
    Object.assign(out, { "--sel-bg": toHex(accent), "--sel-text": toHex(accentText), "--sel-muted": rgba(accentText, 0.85), "--sel-border": toHex(accentText) });
  } else {
    const a = dark ? 0.18 : 0.12;
    i.check("text on selection", contrast(text, over(surface, accent, a)), f.text);
    Object.assign(out, { "--sel-bg": rgba(accent, a), "--sel-text": toHex(text), "--sel-muted": toHex(muted), "--sel-border": toHex(accent) });
  }

  // ---- Focus ----
  const glow = spec.focus === "glow" && !i.more;
  out["--focus-ring"] = glow ? `0 0 0 4px ${rgba(accent, 0.1)}` : `0 0 0 2px ${toHex(bg)}, 0 0 0 4px ${toHex(accent)}`;
  out["--focus-border"] = toHex(glow ? mix(i.borderStrong, accent, 0.45) : i.borderStrong);
  const ring = spec.tvFocus === "ring";
  Object.assign(out, {
    "--tv-focus-scale": ring ? "1.05" : "1.1", "--tv-focus-lift": ring ? "0" : "-8",
    "--tv-focus-ring": ring ? `0 0 0 5px ${dark ? "#ffffff" : toHex(text)}` : "none", "--tv-focus-sheen": ring ? "0" : "1",
  });

  // ---- Syntax ----
  const synDefault: Record<(typeof SYNTAX_ROLES)[number], string> = {
    keyword: toHex(accent), string: i.series[2], number: i.series[4], function: i.series[1],
    type: i.series[3], property: i.series[5], tag: i.series[0], comment: toHex(muted),
  };
  for (const role of SYNTAX_ROLES) {
    const v = c.syntax?.[role];
    out[`--syn-${role}`] = v ? toHex(i.pass(`syntax.${role}`, i.seed(v, synDefault[role], `syntax.${role}`), [bg, surface], f.ui, `syntax ${role} contrast`)) : synDefault[role];
  }

  // ---- Link ----
  const link = c.link ? i.pass("link", i.seed(c.link, toHex(accent), "link"), [bg, surface], f.text, "link contrast") : accent;
  out["--link"] = toHex(link);
  out["--link-line"] = rgba(link, 0.4);

  // ---- Reading measure ----
  const m = spec.type?.measure;
  out["--measure"] = `${typeof m === "number" && Number.isFinite(m) ? Math.min(100, Math.max(45, Math.round(m))) : 70}ch`;

  // ---- Shape ----
  Object.assign(out, {
    "--radius-pill": "999px",
    "--radius-bubble": `${Math.max(12, Math.round(i.radius * 1.4))}px`,
    "--radius-bubble-tail": "6px",
    "--radius-control": spec.shape?.controls === "pill" ? "999px" : `${i.radius}px`,
  });

  // ---- Materials and elevation ----
  const flat = i.elevation <= 0;
  const k = Math.min(1.6, i.elevation / (dark ? 0.5 : 0.35));
  const sh = (y: number, blur: number, a: number, ink = "0 0 0") => flat ? "none" : `0 ${y}px ${blur}px rgb(${ink} / ${+(a * k).toFixed(3)})`;
  Object.assign(out, {
    "--scrim": dark ? "rgb(4 4 6 / 0.6)" : "rgb(8 8 12 / 0.55)",
    "--scrim-blur": flat ? "0px" : "6px",
    "--material-popover": flat ? toHex(surface) : `color-mix(in oklab, ${toHex(dark ? mix(bg, surface, 0.5) : surface)} 94%, transparent)`,
    "--material-popover-blur": flat ? "0px" : "20px",
    "--shadow-rest": dark ? sh(12, 40, 0.45) : sh(12, 40, 0.06, "17 17 19"),
    "--shadow-popover": dark ? sh(20, 60, 0.55) : sh(18, 40, 0.22),
    "--shadow-sheet": dark ? sh(30, 80, 0.6) : sh(30, 80, 0.3),
    "--ring-lead": `0 0 0 4px ${rgba(agent, 0.05)}`,
  });

  // ---- Inks: text on a --needs or --danger fill (count badges, the needs pill) ----
  const inkOn = (fill: RGB, deep: string, name: string) => {
    const d = parseHex(deep) as RGB, w = { r: 1, g: 1, b: 1 }, k = { r: 0.04, g: 0.04, b: 0.05 };
    const ink = contrast(d, fill) >= f.text ? d : contrast(w, fill) >= contrast(k, fill) ? w : k;
    i.check(`${name}Ink on ${name}`, contrast(ink, fill), f.ui);
    return toHex(ink);
  };
  out["--needs-ink"] = inkOn(i.needs, "#2a1a00", "needs");
  out["--danger-ink"] = inkOn(i.danger, "#2a0606", "danger");

  // ---- Tile tints: green, amber, blue, purple from the series, into the surface ----
  // The tint takes the series colour's hue (mix() would keep a tinted surface's hue, so on a warm or
  // purple theme every tile came out the same colour).
  const tint = (bg: RGB, hue: RGB, t: number): RGB => {
    const x = toOklch(bg), y = toOklch(hue);
    return fromOklch({ l: x.l + (y.l - x.l) * t, c: x.c + (y.c - x.c) * t, h: y.h });
  };
  [2, 3, 0, 6].forEach((s, n) => { out[`--tint-${n + 1}`] = toHex(tint(surface, parseHex(i.series[s]) as RGB, dark ? 0.24 : 0.14)); });

  // ---- Eyebrow ----
  Object.assign(out, { "--eyebrow-case": "uppercase", "--eyebrow-tracking": "0.06em", "--eyebrow-weight": "600", "--eyebrow-size": rem(Math.max(11, i.size * 0.75)) });

  // ---- Ambience (the void's art; was --home-* in shell/home.css, same values) ----
  const amb = spec.ambience ?? "void";
  const none = "transparent";
  const grid = amb === "void", lines = amb === "void" || amb === "orbit", halo = amb !== "none";
  Object.assign(out, dark ? {
    "--ambience-grid": grid ? "color-mix(in oklab, var(--text) 10%, transparent)" : none,
    "--ambience-line": lines ? "color-mix(in oklab, var(--text) 6%, transparent)" : none,
    "--ambience-line-strong": lines ? "color-mix(in oklab, var(--text) 11%, transparent)" : none,
    "--ambience-dim": "color-mix(in oklab, var(--text) 45%, transparent)",
    "--ambience-pill": "color-mix(in oklab, var(--surface) 72%, transparent)",
    "--ambience-chip-bg": "color-mix(in oklab, var(--bg) 55%, transparent)",
    "--ambience-tile-bg": "color-mix(in oklab, var(--surface) 85%, transparent)",
    "--ambience-tile-shadow": "0 4px 18px rgba(0, 0, 0, .5)",
    "--ambience-grain": grid ? ".07" : "0", "--ambience-blend": "screen",
    "--ambience-cursor-shadow": "drop-shadow(0 2px 6px rgba(0, 0, 0, .55))",
  } : {
    "--ambience-grid": grid ? "color-mix(in oklab, var(--text) 13%, transparent)" : none,
    "--ambience-line": lines ? "color-mix(in oklab, var(--text) 8%, transparent)" : none,
    "--ambience-line-strong": lines ? "color-mix(in oklab, var(--text) 14%, transparent)" : none,
    "--ambience-dim": "color-mix(in oklab, var(--text) 35%, transparent)",
    "--ambience-pill": "color-mix(in oklab, var(--surface) 78%, transparent)",
    "--ambience-chip-bg": "color-mix(in oklab, var(--bg) 60%, transparent)",
    "--ambience-tile-bg": "color-mix(in oklab, var(--surface) 90%, transparent)",
    "--ambience-tile-shadow": "0 4px 14px rgba(17, 17, 19, .06)",
    "--ambience-grain": grid ? ".06" : "0", "--ambience-blend": "multiply",
    "--ambience-cursor-shadow": "drop-shadow(0 2px 5px rgba(17, 17, 19, .18))",
  });
  out["--ambience-ring"] = "color-mix(in oklab, var(--accent) 38%, var(--border))";
  out["--ambience-halo"] = halo
    ? "radial-gradient(closest-side, color-mix(in oklab, var(--agent) 9%, transparent), color-mix(in oklab, var(--accent) 4%, transparent) 55%, transparent)"
    : "none";
  return out;
}
