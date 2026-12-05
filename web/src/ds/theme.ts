// The theme engine. A ThemeSpec is what a person or the agent writes: a handful of seeds and
// dials, every one optional. resolveTheme turns it into the full token set, clamping every dial
// to a usable range and pushing colors until they meet WCAG contrast, and reports each fix so the
// UI can say what it changed. Hardcore customization, with the floor of good UX held.

import { z } from "zod";
import { contrast, ensureContrast, mix, parseHex, rgba, toHex, toOklch, withLightness, type RGB } from "./color";
import { FONT_NAMES, fontDef, fontStack, loadFonts } from "./fonts";
import { WORKSPACE_PRESETS } from "./presets";
import { signalVars } from "./signalTokens";
import { libraryVars, SYNTAX_ROLES } from "./libraryTokens";

const hex = z.string().regex(/^#?([0-9a-fA-F]{3}|[0-9a-fA-F]{6})$/, "a hex color like #1a2b3c");
const font = z.enum(FONT_NAMES);
// A region's own tones (libraryTokens.ts): dusk's dark channel list beside a light main area.
const region = (what: string) => z.object({
  background: hex.optional().describe(`The ${what}'s background`),
  text: hex.optional().describe("Its text; derived to read on its background when omitted"),
  muted: hex.optional().describe("Its secondary text; derived when omitted"),
  line: hex.optional().describe("Its dividers and outlines; derived when omitted"),
  active: hex.optional().describe("Its selected row's fill; an accent tint when omitted"),
  agent: hex.optional().describe("The agents' hue on it; the theme's agent hue, made to read, when omitted"),
}).partial();

export const themeSpecSchema = z.object({
  name: z.string().max(60).optional().describe("A short name for the theme"),
  mode: z.enum(["dark", "light", "system"]).optional().describe("Overall lightness; colors are derived to suit it. system follows the device's light/dark setting (then omit background, surface and text, or they pin one look)"),
  colors: z.object({
    background: hex.optional().describe("The canvas behind everything"),
    surface: hex.optional().describe("Panels and cards; derived from background when omitted"),
    text: hex.optional().describe("Body text"),
    muted: hex.optional().describe("Secondary text; derived when omitted"),
    accent: hex.optional().describe("Brand/interactive color: focus rings, primary buttons, selection"),
    accentText: hex.optional().describe("Text on accent-filled controls; derived when omitted"),
    success: hex.optional(), warning: hex.optional(), danger: hex.optional(), info: hex.optional(),
    // Signal hues (signalTokens.ts): the agents' own, separate from accent, and what needs the person.
    agent: hex.optional().describe("The agents' hue: lead, managers, working threads. Separate from accent, which stays the person's"),
    needs: hex.optional().describe("Decisions and anything waiting for the person; the one colored border"),
    you: hex.optional().describe("The person's own cursor, bubbles and avatar; the accent when omitted"),
    // Regions, link and syntax (libraryTokens.ts).
    sidebar: region("sidebar").optional().describe("The sidebar region's own tones; the surface when omitted"),
    rail: region("workspace rail / tool ribbon").optional().describe("The rail beside the sidebar; the sidebar's tones when omitted"),
    chrome: region("chrome (header, tab strip, status bar)").optional().describe("Bars around the content; the background when omitted"),
    link: hex.optional().describe("Links in text, when they shouldn't be the accent"),
    syntax: z.object(Object.fromEntries(SYNTAX_ROLES.map((r) => [r, hex.optional()])) as Record<(typeof SYNTAX_ROLES)[number], z.ZodOptional<typeof hex>>)
      .partial().optional().describe("Code colors: keyword, string, number, function, type, property, tag, comment"),
  }).partial().optional(),
  fonts: z.object({
    sans: font.optional().describe("Body and UI text"),
    display: font.optional().describe("Headings and titles"),
    mono: font.optional().describe("Code, logs, terminals"),
    reading: font.optional().describe("Long-form reading and writing bodies (a serif for a notebook); the sans when omitted"),
  }).partial().optional(),
  type: z.object({
    size: z.number().optional().describe("Base text size in px (13-20)"),
    scale: z.number().optional().describe("Heading size ratio per step (1.1-1.45)"),
    lineHeight: z.number().optional().describe("Body line height (1.3-1.8)"),
    weight: z.number().optional().describe("Body weight (300-500)"),
    headingWeight: z.number().optional().describe("Heading weight (400-850)"),
    tracking: z.number().optional().describe("Letter spacing in em (-0.03 to 0.06)"),
    headingCase: z.enum(["none", "uppercase"]).optional(),
    measure: z.number().optional().describe("Reading column width in characters (45-100, default 70)"),
  }).partial().optional(),
  shape: z.object({
    radius: z.number().optional().describe("Corner radius in px (0-24); 0 is brutalist, 16+ is soft"),
    borderWidth: z.number().optional().describe("Border width in px (0-3)"),
    gap: z.number().optional().describe("Gap between workspace panels in px (0-16)"),
    controls: z.enum(["pill", "rounded"]).optional().describe("Composers, decision options and pill buttons: fully round (pill) or the theme radius (rounded, default)"),
  }).partial().optional(),
  density: z.enum(["compact", "cozy", "comfortable"]).optional().describe("Spacing and control height"),
  elevation: z.number().optional().describe("Shadow strength 0-1; 0 is flat"),
  motion: z.enum(["none", "subtle", "lively"]).optional(),
  selection: z.enum(["fill", "tint"]).optional().describe("Selected rows: filled with the accent and its text color (fill), or an accent tint (tint, default)"),
  focus: z.enum(["ring", "glow"]).optional().describe("Keyboard focus: a 2px ring (default) or a soft accent glow with a tinted border"),
  tvFocus: z.enum(["lift", "ring"]).optional().describe("Focus on a TV: cards lift with a sheen (lift, default) or get a white ring (ring)"),
  ambience: z.enum(["void", "orbit", "halo", "none"]).optional().describe("The home and TV backdrop's art: grid, rings and halo (void, default), rings and halo (orbit), halo only, or none"),
});

export type ThemeSpec = z.infer<typeof themeSpecSchema>;

/** Layer theme specs: later ones win, group by group (colors, fonts, type, shape) and dial by dial. */
export function mergeTheme(...specs: (ThemeSpec | undefined)[]): ThemeSpec {
  const out: ThemeSpec = {};
  for (const s of specs) {
    if (!s) continue;
    for (const [k, v] of Object.entries(s) as [keyof ThemeSpec, unknown][]) {
      if (v === undefined) continue;
      // A new background starts a new palette: text, surface and muted from an older one would clash.
      if (k === "colors" && (v as { background?: string }).background) out.colors = { ...(v as object) };
      else if (v && typeof v === "object" && !Array.isArray(v)) (out as Record<string, unknown>)[k] = { ...((out[k] as object) ?? {}), ...(v as object) };
      else (out as Record<string, unknown>)[k] = v;
    }
  }
  // A workspace that picks a background but not a mode follows the background, not the app's mode.
  const last = [...specs].reverse().find((s) => s?.colors?.background);
  if (last && !last.mode) delete out.mode;
  return out;
}

export type ThemeFix = { token: string; message: string };

export type ResolvedTheme = {
  spec: ThemeSpec;
  mode: "dark" | "light";
  vars: Record<string, string>;
  fixes: ThemeFix[];
  checks: { pair: string; ratio: number; min: number }[];
};

const clamp = (x: number | undefined, lo: number, hi: number, d: number) =>
  typeof x === "number" && Number.isFinite(x) ? Math.min(hi, Math.max(lo, x)) : d;

/** Contrast floors. `more` is used when the person's OS asks for more contrast. */
export function floors(more: boolean) {
  return { text: more ? 7 : 4.5, muted: more ? 7 : 4.5, accentText: more ? 7 : 4.5, ui: more ? 4.5 : 3 };
}

// Validated with the dataviz palette checker against both surfaces (adjacent pairs pass CVD and
// normal-vision floors; three light hues sit under 3:1, so charts always carry labels/a table).
const SERIES_LIGHT = ["#2a78d6", "#eb6834", "#1baf7a", "#eda100", "#e87ba4", "#008300", "#6250d6", "#e34948"];
const SERIES_DARK = ["#3987e5", "#d95926", "#199e70", "#c98500", "#d55181", "#0ca30c", "#9085e9", "#e66767"];

/** Apple-style text styles: [name, size relative to body, line height relative to size, weight]. Body is the theme's text size. */
export const TEXT_STYLES = [
  ["large-title", 34 / 17, 41 / 34, "heading"], ["title-1", 28 / 17, 34 / 28, "heading"], ["title-2", 22 / 17, 28 / 22, "heading"],
  ["title-3", 20 / 17, 25 / 20, "heading"], ["headline", 1, 22 / 17, "600"], ["body", 1, 22 / 17, "body"],
  ["callout", 16 / 17, 21 / 16, "body"], ["subheadline", 15 / 17, 20 / 15, "body"], ["footnote", 13 / 17, 18 / 13, "body"],
  ["caption-1", 12 / 17, 16 / 12, "body"], ["caption-2", 11 / 17, 13 / 11, "body"],
] as const;
export type TextStyle = (typeof TEXT_STYLES)[number][0];

/** px to rem against the browser's 16px default, so sizes follow the person's own font size. */
const rem = (px: number) => `${(px / 16).toFixed(4)}rem`;

export function resolveTheme(spec: ThemeSpec, opts: { moreContrast?: boolean; prefersDark?: boolean } = {}): ResolvedTheme {
  const fixes: ThemeFix[] = [];
  const checks: ResolvedTheme["checks"] = [];
  const f = floors(!!opts.moreContrast);
  let c = spec.colors ?? {};
  // System appearance: the device picks light or dark; seeds that pin the other look are dropped.
  if (spec.mode === "system") {
    const want = opts.prefersDark ? "dark" : "light";
    const pinned = c.background ? parseHex(c.background) : null;
    if (pinned && (toOklch(pinned).l < 0.6 ? "dark" : "light") !== want) {
      fixes.push({ token: "mode", message: `system appearance is ${want}; the ${want === "dark" ? "light" : "dark"} background, surface and text were set aside` });
      c = { ...c, background: undefined, surface: undefined, text: undefined, muted: undefined };
    }
    spec = { ...spec, mode: want };
  }
  const seed = (v: string | undefined, d: string, token: string): RGB => {
    if (v && !parseHex(v)) fixes.push({ token, message: `"${v}" isn't a hex color; used the default` });
    return parseHex(v ?? "") ?? parseHex(d)!;
  };

  // Mode follows the background when one is given, else the stated mode, else dark.
  const bgSeed = c.background ? parseHex(c.background) : null;
  const mode: "dark" | "light" = bgSeed ? (toOklch(bgSeed).l < 0.6 ? "dark" : "light") : spec.mode === "light" ? "light" : "dark";
  if (bgSeed && spec.mode && spec.mode !== mode) fixes.push({ token: "mode", message: `background reads as ${mode}, so mode is ${mode}` });
  const dark = mode === "dark";

  const bg = seed(c.background, dark ? "#0f1115" : "#fafaf9", "background");
  const surface = c.surface ? seed(c.surface, "#000", "surface") : withLightness(bg, toOklch(bg).l + (dark ? 0.045 : -0.025));
  const surface2 = withLightness(surface, toOklch(surface).l + (dark ? 0.04 : -0.035));
  const accentSeed = seed(c.accent, dark ? "#7aa2ff" : "#2f5bd3", "accent");

  const pass = (token: string, fg: RGB, against: RGB[], min: number, label: string, names?: string[]): RGB => {
    let out = fg;
    for (const b of against) out = ensureContrast(out, b, min);
    // A second pass in case fixing for one background broke the other.
    for (const b of against) out = ensureContrast(out, b, min);
    if (toHex(out) !== toHex(fg)) {
      const worst = Math.min(...against.map((b) => contrast(fg, b)));
      fixes.push({ token, message: `${label} was ${worst.toFixed(1)}:1; raised to ${Math.min(...against.map((b) => contrast(out, b))).toFixed(1)}:1 (needs ${min}:1)` });
    }
    against.forEach((b, i) => checks.push({ pair: `${token} on ${names?.[i] ?? (b === bg ? "background" : b === surface ? "surface" : "surface 2")}`, ratio: contrast(out, b), min }));
    return out;
  };
  // Derived colors (nothing the person wrote): pushed to the floor without a fix note, still checked.
  const derive = (token: string, fg: RGB, against: RGB[], min: number, names?: string[]): RGB => {
    let out = fg;
    for (let k = 0; k < 2; k++) for (const b of against) out = ensureContrast(out, b, min);
    against.forEach((b, i) => checks.push({ pair: `${token} on ${names?.[i] ?? (b === bg ? "background" : b === surface ? "surface" : "surface 2")}`, ratio: contrast(out, b), min }));
    return out;
  };

  const text = pass("text", seed(c.text, dark ? "#e8eaf0" : "#16181d", "text"), [bg, surface, surface2], f.text, "text contrast");
  const mutedSeed = c.muted ? seed(c.muted, "#888", "muted") : mix(text, bg, 0.38);
  const muted = pass("muted", mutedSeed, [bg, surface, surface2], f.muted, "muted text contrast");
  const accent = pass("accent", accentSeed, [bg, surface], f.ui, "accent against the background");
  const accentTextSeed = c.accentText ? seed(c.accentText, "#fff", "accentText")
    : contrast({ r: 1, g: 1, b: 1 }, accent) >= contrast({ r: 0.04, g: 0.04, b: 0.05 }, accent) ? { r: 1, g: 1, b: 1 } : { r: 0.04, g: 0.04, b: 0.05 };
  const accentText = pass("accentText", accentTextSeed, [accent], f.accentText, "text on accent");
  const status = (name: "success" | "warning" | "danger" | "info", d: string) =>
    pass(name, seed(c[name], d, name), [bg, surface], f.text, `${name} color contrast`);
  const success = status("success", dark ? "#5fd08a" : "#18794e");
  const warning = status("warning", dark ? "#f0b955" : "#9a5b00");
  const danger = status("danger", dark ? "#ff7a7a" : "#c4232b");
  const info = status("info", dark ? "#6cc4ff" : "#0b6bcb");
  const border = mix(surface, text, dark ? 0.16 : 0.14);
  const borderStrong = mix(surface, text, dark ? 0.3 : 0.28);
  const more = !!opts.moreContrast;
  // Semantic roles (Apple's dynamic system colors, derived from this theme's seeds).
  const label2 = muted;
  const label3 = pass("label3", mix(text, bg, more ? 0.4 : 0.52), [bg, surface], f.ui, "tertiary label contrast");
  const groupedBg = dark ? bg : withLightness(bg, toOklch(bg).l - 0.03);
  const groupedCell = dark ? surface : withLightness(bg, Math.min(1, toOklch(bg).l + 0.03));
  const elevated = withLightness(surface, toOklch(surface).l + (dark ? 0.03 : 0));

  // Type and shape dials, clamped.
  const t = spec.type ?? {};
  const size = clamp(t.size, 13, 20, 15);
  const scale = clamp(t.scale, 1.1, 1.45, 1.2);
  const lineHeight = clamp(t.lineHeight, 1.3, 1.8, 1.5);
  const weight = clamp(t.weight, 300, 500, 400);
  const headingWeight = clamp(t.headingWeight, 400, 850, 650);
  const tracking = clamp(t.tracking, -0.03, 0.06, 0);
  const s = spec.shape ?? {};
  const radius = clamp(s.radius, 0, 24, 8);
  const borderWidth = clamp(s.borderWidth, 0, 3, 1);
  const gap = clamp(s.gap, 0, 16, 4);
  const density = spec.density ?? "cozy";
  const unit = density === "compact" ? 3 : density === "comfortable" ? 5 : 4;
  const control = density === "compact" ? 30 : density === "comfortable" ? 42 : 36;
  const elevation = clamp(spec.elevation, 0, 1, dark ? 0.5 : 0.35);
  const motion = spec.motion ?? "subtle";
  if (t.size !== undefined && t.size !== size) fixes.push({ token: "type.size", message: `text size ${t.size}px kept within 13-20px` });

  const fs = fontDef(spec.fonts?.sans, "sans");
  const fd = fontDef(spec.fonts?.display ?? spec.fonts?.sans, "display");
  const fm = fontDef(spec.fonts?.mono, "mono");
  const fr = fontDef(spec.fonts?.reading ?? spec.fonts?.sans, "sans");
  for (const [role, name, got] of [["sans", spec.fonts?.sans, fs], ["display", spec.fonts?.display, fd], ["mono", spec.fonts?.mono, fm], ["reading", spec.fonts?.reading, fr]] as const) {
    if (name && got.family.toLowerCase() !== name.toLowerCase()) fixes.push({ token: `fonts.${role}`, message: `${name} isn't one of the offered fonts; used ${got.family}` });
  }

  const shadowA = (dark ? 0.55 : 0.18) * elevation;
  const vars: Record<string, string> = {
    "--bg": toHex(bg), "--surface": toHex(surface), "--surface-2": toHex(surface2),
    "--text": toHex(text), "--muted": toHex(muted),
    "--accent": toHex(accent), "--accent-text": toHex(accentText),
    "--accent-soft": rgba(accent, dark ? 0.18 : 0.12), "--accent-softer": rgba(accent, dark ? 0.1 : 0.07),
    "--success": toHex(success), "--warning": toHex(warning), "--danger": toHex(danger), "--info": toHex(info),
    "--success-soft": rgba(success, 0.14), "--warning-soft": rgba(warning, 0.14), "--danger-soft": rgba(danger, 0.14), "--info-soft": rgba(info, 0.14),
    "--border": toHex(border), "--border-strong": toHex(borderStrong),
    "--hover": rgba(text, dark ? 0.07 : 0.05), "--press": rgba(text, dark ? 0.12 : 0.09),
    "--focus": toHex(accent),
    // Semantic roles: labels by emphasis, fills by size of the thing filled, separators, grouped backgrounds.
    "--label": toHex(text), "--label-secondary": toHex(label2), "--label-tertiary": toHex(label3), "--label-quaternary": rgba(text, dark ? 0.28 : 0.24),
    "--fill": rgba(text, dark ? 0.2 : 0.14), "--fill-secondary": rgba(text, dark ? 0.16 : 0.1), "--fill-tertiary": rgba(text, dark ? 0.12 : 0.07), "--fill-quaternary": rgba(text, dark ? 0.08 : 0.045),
    "--separator": more ? toHex(borderStrong) : rgba(text, dark ? 0.16 : 0.13), "--separator-opaque": toHex(more ? borderStrong : border),
    "--bg-grouped": toHex(groupedBg), "--bg-grouped-cell": toHex(groupedCell), "--bg-elevated": toHex(elevated),
    "--tint": toHex(accent), "--link": toHex(accent), "--placeholder": toHex(label3), "--destructive": toHex(danger),
    "--font-sans": fontStack(fs), "--font-display": fontStack(fd), "--font-mono": fontStack(fm), "--font-reading": fontStack(fr),
    "--text-size": rem(size), "--line": String(lineHeight), "--weight": String(weight),
    "--weight-heading": String(headingWeight), "--tracking": `${tracking}em`,
    "--heading-case": t.headingCase ?? "none",
    "--step-1": rem(size * scale), "--step-2": rem(size * scale ** 2),
    "--step-3": rem(size * scale ** 3), "--step--1": rem(Math.max(12, size / scale)),
    // Text styles in rem: they grow with the person's preferred text size, like Dynamic Type.
    ...Object.fromEntries(TEXT_STYLES.flatMap(([name, k, lh, w]) => [
      [`--ts-${name}`, rem(Math.max(11, size * k))], [`--ts-${name}-line`, lh.toFixed(3)],
      [`--ts-${name}-weight`, w === "heading" ? String(headingWeight) : w === "body" ? String(weight) : w],
    ])),
    "--radius": `${radius}px`, "--radius-sm": `${Math.round(radius * 0.6)}px`, "--radius-lg": `${Math.round(radius * 1.5)}px`,
    "--bw": `${borderWidth}px`, "--gap": `${gap}px`,
    "--u": `${unit}px`, "--control": `${control}px`,
    "--shadow-1": elevation ? `0 1px 2px ${rgba({ r: 0, g: 0, b: 0 }, shadowA * 0.6)}, 0 2px 8px ${rgba({ r: 0, g: 0, b: 0 }, shadowA * 0.4)}` : "none",
    "--shadow-2": elevation ? `0 4px 12px ${rgba({ r: 0, g: 0, b: 0 }, shadowA * 0.6)}, 0 16px 40px ${rgba({ r: 0, g: 0, b: 0 }, shadowA)}` : "none",
    // Vibrancy for sidebars: a translucent, blurred material; flat themes (elevation 0) get a solid one.
    "--material": elevation ? `color-mix(in oklab, ${toHex(surface)} 74%, transparent)` : toHex(surface2),
    "--material-blur": elevation ? "24px" : "0px",
    // Materials, thinnest to thickest, plus chrome for bars. Flat themes get solid fills.
    ...Object.fromEntries(([["ultrathin", 45, 12], ["thin", 62, 18], ["regular", 74, 24], ["thick", 86, 30], ["chrome", 80, 20]] as const).map(([n, pct, blur]) => [
      [`--material-${n}`, elevation ? `color-mix(in oklab, ${toHex(n === "chrome" ? bg : surface)} ${pct}%, transparent)` : toHex(n === "chrome" ? bg : surface)],
      [`--material-${n}-blur`, elevation ? `${blur}px` : "0px"],
    ]).flat()),
    "--dur": motion === "none" ? "0ms" : motion === "lively" ? "220ms" : "140ms",
    "--ease": motion === "lively" ? "cubic-bezier(.2,.9,.25,1.15)" : "cubic-bezier(.2,.7,.2,1)",
    "color-scheme": mode,
    // Signals: --agent, --needs and their kin (signalTokens.ts), contrast-checked like the roles above.
    ...signalVars({ dark, more, elevation, bg, surface, text, accent, seeds: c, uiFloor: f.ui, textFloor: f.text, seed, pass, derive }),
    // Chart series: the validated categorical palette (dataviz reference), stepped per mode.
    ...Object.fromEntries((dark ? SERIES_DARK : SERIES_LIGHT).map((c, i) => [`--series-${i + 1}`, c])),
  };
  // The design library's tokens (libraryTokens.ts): regions, selection, focus, syntax, link,
  // reading, pill and bubble radii, scrim and popover, tile tints, eyebrow, ambience.
  Object.assign(vars, libraryVars({
    spec, dark, more, elevation, radius, size, bg, surface, text, muted, accent, accentText, border, borderStrong,
    agent: parseHex(vars["--agent"])!, needs: parseHex(vars["--needs"])!, danger, series: dark ? SERIES_DARK : SERIES_LIGHT,
    floors: f, seed, pass, derive, check: (pair, ratio, min) => checks.push({ pair, ratio, min }),
  }));
  return { spec, mode, vars, fixes, checks };
}

/** Load the fonts a theme uses. */
export function loadThemeFonts(spec: ThemeSpec) {
  loadFonts(themeFonts(spec));
}

/** The fonts a theme uses: sans, display, mono and the reading body. */
function themeFonts(spec: ThemeSpec) {
  return [fontDef(spec.fonts?.sans, "sans"), fontDef(spec.fonts?.display ?? spec.fonts?.sans, "display"), fontDef(spec.fonts?.mono, "mono"), fontDef(spec.fonts?.reading ?? spec.fonts?.sans, "sans")];
}

/** What each kind of screen gets on top of the theme unless a design says otherwise: TVs are read
 *  from across the room, so bigger type and roomier controls. */
export const DEVICE_THEME: Partial<Record<"phone" | "tablet" | "desktop" | "tv" | "terminal", ThemeSpec>> = {
  tv: { type: { size: 20, lineHeight: 1.45 }, density: "comfortable" },
};

/** Apply a resolved theme to the document and load its fonts. */
export function applyTheme(t: ResolvedTheme, el: HTMLElement = document.documentElement) {
  for (const [k, v] of Object.entries(t.vars)) el.style.setProperty(k, v);
  el.dataset.mode = t.mode;
  el.dataset.motion = t.spec.motion ?? "subtle";
  const meta = document.querySelector('meta[name="theme-color"]') ?? Object.assign(document.createElement("meta"), { name: "theme-color" });
  meta.setAttribute("content", t.vars["--bg"]);
  if (!meta.parentNode) document.head.appendChild(meta);
  el.dataset.ambience = t.spec.ambience ?? "void";
  loadFonts(themeFonts(t.spec));
}

export const THEME_PRESETS: Record<string, ThemeSpec> = {
  midnight: {
    name: "Midnight", mode: "dark",
    colors: { background: "#0e1116", accent: "#7aa2ff" },
    fonts: { sans: "Inter", display: "Inter", mono: "JetBrains Mono" },
    shape: { radius: 8, borderWidth: 1, gap: 4 }, density: "cozy",
  },
  // The warm editorial look that was "paper" before the homescreen canvas's paper (presets.ts).
  parchment: {
    name: "Parchment", mode: "light",
    colors: { background: "#f6f3ee", text: "#1d1b18", accent: "#b4441c" },
    fonts: { sans: "Source Serif 4", display: "Fraunces", mono: "IBM Plex Mono" },
    type: { size: 16, scale: 1.25, lineHeight: 1.6 },
    shape: { radius: 4, borderWidth: 1, gap: 8 }, density: "comfortable", elevation: 0.2,
  },
  terminal: {
    name: "Terminal", mode: "dark",
    colors: { background: "#050805", text: "#c8f7c5", accent: "#4ce06b" },
    fonts: { sans: "JetBrains Mono", display: "Space Mono", mono: "JetBrains Mono" },
    type: { size: 14, scale: 1.12, headingCase: "uppercase", tracking: 0.02 },
    shape: { radius: 0, borderWidth: 1, gap: 2 }, density: "compact", elevation: 0, motion: "none",
  },
  soft: {
    name: "Soft", mode: "light",
    colors: { background: "#eef0f7", accent: "#6b5cff" },
    fonts: { sans: "Manrope", display: "Bricolage Grotesque", mono: "Geist Mono" },
    type: { size: 15, headingWeight: 750 },
    shape: { radius: 18, borderWidth: 0, gap: 12 }, density: "comfortable", elevation: 0.6, motion: "lively",
  },
  legible: {
    name: "Hyperlegible", mode: "dark",
    colors: { background: "#000000", text: "#ffffff", accent: "#ffd400" },
    fonts: { sans: "Atkinson Hyperlegible Next", display: "Atkinson Hyperlegible Next", mono: "IBM Plex Mono" },
    type: { size: 18, lineHeight: 1.65, weight: 450 },
    shape: { radius: 6, borderWidth: 2, gap: 6 }, density: "comfortable", elevation: 0,
  },
  // The homescreen canvas's workspace themes: daylight, dusk, graphite, paper, ink, cinema, ember.
  ...WORKSPACE_PRESETS,
};
