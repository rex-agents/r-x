// The workspace themes from the Agentic OS homescreen canvas (docs/design/agentic-os-homescreen,
// "Workspaces: one language, a token theme each"): one preset per artboard, its seeds copied from
// the artboard's token table. Spread into THEME_PRESETS (theme.ts), so they're in ⌘K, the theme
// studio, applyThemePreset, guide.json and the terminal's Settings like every other preset.
//
// Mapping, artboard token -> seed: bg -> background, the panel/sidebar tone -> surface, fg -> text,
// muted -> muted, accent/accentFg -> accent/accentText, agentText (the readable agent green) ->
// success, amber -> warning; the signal seeds (signalTokens.ts): the agent green -> agent (the
// readable agentText on light themes), amber -> needs and you -> you where the artboard draws
// them, else the signal defaults. Each set passes resolveTheme's contrast floors unchanged
// (presets.test.ts), so what the canvas shows is what the app paints. Three seeds sat a hair under
// a floor and are nudged: daylight's muted #6B6B70 -> #66666B and accent #2F6BFF -> #2B66F7 (white
// on it was 4.49:1), ink's muted #8E8E97 -> #92929B (on the raised surface).
//
// The library tokens (libraryTokens.ts) carry what the base seeds couldn't: each artboard's
// sidebar, rail (Team's workspace rail, Notebook's ribbon) and chrome tones, dusk's dark channel
// sidebar beside a light main area (with its own text, muted, line, active and agent colors;
// rgba lines and actives from the artboard flattened onto the sidebar), the selection style
// (Messages fills with the accent, the others tint), the editor syntax palettes (Code, Wiki),
// Notebook's link color and Source Serif reading body, the reading measures (Wiki 720px ≈ 80ch,
// Notebook ≈ 76ch at its serif size), pill controls, and the TV focus styles (cinema lifts,
// ember rings).

import type { ThemeSpec } from "./theme";

export const WORKSPACE_PRESETS = {
  // Messages: white canvas, grey sidebar, iMessage blue.
  daylight: {
    name: "Daylight", mode: "light",
    colors: { background: "#FFFFFF", surface: "#F5F5F7", text: "#1D1D1F", muted: "#66666B", accent: "#2B66F7", accentText: "#FFFFFF", success: "#0B7A50", agent: "#0B7A50",
      sidebar: { background: "#F5F5F7" } },
    fonts: { sans: "Inter", display: "Inter", mono: "Geist Mono" },
    type: { size: 15, headingWeight: 700 },
    shape: { radius: 14, borderWidth: 1, gap: 0, controls: "pill" }, density: "cozy", elevation: 0.2,
    selection: "fill",
  },
  // Team: a channel view; indigo accent on white, soft grey panels.
  dusk: {
    name: "Dusk", mode: "light",
    colors: { background: "#FFFFFF", surface: "#F6F6F8", text: "#16161A", muted: "#62626B", accent: "#4F5BD5", accentText: "#FFFFFF", success: "#0B7A50", agent: "#0B7A50",
      sidebar: { background: "#17182B", text: "#ECECF4", muted: "#A3A4BC", line: "#3C3D4D", active: "#313659", agent: "#3EE0A0" },
      rail: { background: "#0F1020", text: "#ECECF4", muted: "#A3A4BC", agent: "#3EE0A0" } },
    fonts: { sans: "Inter", display: "Inter", mono: "Geist Mono" },
    type: { size: 15, headingWeight: 700 },
    shape: { radius: 8, borderWidth: 1, gap: 0, controls: "rounded" }, density: "cozy", elevation: 0.25,
    selection: "tint",
  },
  // Code: a near-black editor with a periwinkle accent and the mint agent green.
  graphite: {
    name: "Graphite", mode: "dark",
    colors: { background: "#0F1012", surface: "#1A1B1F", text: "#E4E4E7", muted: "#8C8D94", accent: "#8EA2FF", accentText: "#0B0B10", success: "#3EE0A0", agent: "#3EE0A0",
      sidebar: { background: "#121316" }, chrome: { background: "#131417" },
      syntax: { keyword: "#C9A3FF", string: "#F2C97D", number: "#F59E7A", type: "#8EA2FF", tag: "#7FC8F8", comment: "#6B6C73", function: "#E4E4E7", property: "#E4E4E7" } },
    fonts: { sans: "Inter", display: "Inter", mono: "Geist Mono" },
    type: { size: 14, headingWeight: 600 }, selection: "tint",
    shape: { radius: 6, borderWidth: 1, gap: 0 }, density: "compact", elevation: 0.3,
  },
  // Wiki: white pages, Newsreader titles, a reading measure.
  paper: {
    name: "Paper", mode: "light",
    colors: { background: "#FFFFFF", surface: "#F6F7F8", text: "#18181B", muted: "#5F5F66", accent: "#2F55D4", accentText: "#FFFFFF", success: "#0B7A50", agent: "#0B7A50",
      sidebar: { background: "#F6F7F8" },
      syntax: { keyword: "#8A3FD1", string: "#A15C00", type: "#2F55D4", property: "#2F55D4", comment: "#6B6B73", function: "#18181B" } },
    fonts: { sans: "Inter", display: "Newsreader", mono: "Geist Mono" },
    type: { size: 16, scale: 1.25, lineHeight: 1.6, headingWeight: 600, measure: 80 }, selection: "tint",
    shape: { radius: 6, borderWidth: 1, gap: 0 }, density: "comfortable", elevation: 0.15,
  },
  // Notebook: a dark writing room with Source Serif titles and sky-blue links.
  ink: {
    name: "Ink", mode: "dark",
    colors: { background: "#18181C", surface: "#1F1F24", text: "#ECECEF", muted: "#92929B", accent: "#7AB8FF", success: "#3EE0A0", agent: "#3EE0A0",
      sidebar: { background: "#141417" }, rail: { background: "#121215" }, link: "#8CC2FF" },
    fonts: { sans: "Inter", display: "Source Serif 4", mono: "Geist Mono", reading: "Source Serif 4" },
    type: { size: 16, scale: 1.25, lineHeight: 1.65, headingWeight: 700, measure: 76 }, selection: "tint",
    shape: { radius: 6, borderWidth: 1, gap: 0 }, density: "cozy", elevation: 0.3,
  },
  // Living Room (tvOS): deep blue-black, glass cards, white focus, lively lifts.
  cinema: {
    name: "Cinema", mode: "dark",
    colors: { background: "#0B0D14", surface: "#1A1C26", text: "#F5F5F7", muted: "#9A9BA6", accent: "#8EA2FF", accentText: "#0B0D14", success: "#3EE0A0", warning: "#F5B94A", agent: "#3EE0A0", needs: "#F5B94A" },
    fonts: { sans: "Inter", display: "Inter", mono: "Geist Mono" },
    type: { size: 17, headingWeight: 800 },
    shape: { radius: 16, borderWidth: 0, gap: 8, controls: "pill" }, density: "comfortable", elevation: 0.8, motion: "lively",
    tvFocus: "lift",
  },
  // Den (Fire TV style): warm plum-black, peach accent, Plus Jakarta Sans.
  ember: {
    name: "Ember", mode: "dark",
    colors: { background: "#141017", surface: "#221C26", text: "#FBF6F2", muted: "#B3A7A2", accent: "#FFB07A", accentText: "#2A1407", success: "#3EE0A0", warning: "#F5B94A", info: "#8EA2FF", agent: "#3EE0A0", needs: "#F5B94A", you: "#8EA2FF" },
    fonts: { sans: "Plus Jakarta Sans", display: "Plus Jakarta Sans", mono: "Geist Mono" },
    type: { size: 17, headingWeight: 800 },
    shape: { radius: 14, borderWidth: 0, gap: 8, controls: "pill" }, density: "comfortable", elevation: 0.7, motion: "subtle",
    tvFocus: "ring",
  },
  // Release Room (Workspace.dc.html) and the void: near-black with the mint agents, periwinkle
  // you and the glow focus; Geist, as on the system boards.
  void: {
    name: "Void", mode: "dark",
    colors: { background: "#08080A", surface: "#141418", text: "#EDEDEF", muted: "#8B8B93", accent: "#8EA2FF", accentText: "#0B0B10", success: "#3EE0A0", warning: "#F5B94A", agent: "#3EE0A0", needs: "#F5B94A", you: "#8EA2FF",
      sidebar: { background: "#0B0B0E", line: "#1E1E23" }, chrome: { background: "#08080A", line: "#1E1E23" } },
    fonts: { sans: "Geist", display: "Geist", mono: "Geist Mono" },
    type: { size: 15, headingWeight: 700 },
    shape: { radius: 14, borderWidth: 1, gap: 0, controls: "pill" }, density: "cozy", elevation: 0.5,
    selection: "tint", focus: "glow",
  },
} satisfies Record<string, ThemeSpec>;

export type WorkspacePreset = keyof typeof WORKSPACE_PRESETS;
