// The signal tokens (docs/design/agentic-os-homescreen/Signals.dc.html, "Proposed tokens"):
// the agents' own hue, separate from --accent (which stays the person's), and --needs, the color
// of decisions and anything waiting for the person. resolveTheme (theme.ts) calls signalVars with
// its contrast pass, so both hues meet the UI floor (3:1, 4.5:1 with more contrast) against the
// background and surface like every other role.
//
//   --agent          lead, managers, threads: marks and the working status. Contrast-checked.
//   --agent-text     text on an --agent fill (the filled lead mark, a primary agent button)
//   --agent-soft     agent highlights, suggestions, edits (a translucent fill)
//   --agent-glow     the lead dot's light, a box-shadow; "none" on flat themes (elevation 0).
//                    signals.css also drops it under reduced motion.
//   --needs          decisions and waiting threads (dot, "?" glyph)
//   --needs-soft     a waiting card's fill
//   --needs-border   the only colored border allowed: waiting cards and the Decision card.
//                    Opaque (--needs) when the OS asks for more contrast.
//   --material-leak  the hot corner's light (needs into agent); a flat fill on flat themes
//   --backdrop-orbit the void's rings, a repeating gradient for a scene backdrop
//   --you            the person's cursor, bubbles and avatar: the accent, unless seeded
//   --agent-ink      glyphs and text on a mint fill (the lead button): a deep tint of --agent, or
//                    --agent-text when the tint can't reach the text floor on it (checked at 3:1)
//   --agent-ring     a manager tile's outline and active agent cards (translucent --agent)
//   --agent-line     an agent's edit wash behind changed lines (faint --agent)

import { contrast, fromOklch, mix, rgba, toHex, toOklch, type RGB } from "./color";

/** Defaults per mode (the canvas's mint and amber; the light ones from its paper theme). */
export const SIGNAL_DEFAULTS = {
  dark: { agent: "#3ee0a0", needs: "#f5b94a" },
  light: { agent: "#0b8a5a", needs: "#a86a00" },
} as const;

export type SignalSeeds = { agent?: string; needs?: string; you?: string };

export type SignalInputs = {
  dark: boolean;
  more: boolean;       // the OS asks for more contrast
  elevation: number;   // 0 = flat
  bg: RGB; surface: RGB; text: RGB; accent: RGB;
  seeds: SignalSeeds;
  uiFloor: number;     // floors(more).ui
  textFloor: number;   // floors(more).text
  /** theme.ts's seed: parses a hex (reporting a bad one) or falls back to the default. */
  seed: (v: string | undefined, d: string, token: string) => RGB;
  /** theme.ts's contrast pass: pushes fg until it meets min against each background, reporting the fix. */
  pass: (token: string, fg: RGB, against: RGB[], min: number, label: string) => RGB;
  /** theme.ts's derive: like pass for a derived color (no fix note). */
  derive: (token: string, fg: RGB, against: RGB[], min: number, names?: string[]) => RGB;
};

export function signalVars(i: SignalInputs): Record<string, string> {
  const d = i.dark ? SIGNAL_DEFAULTS.dark : SIGNAL_DEFAULTS.light;
  const agent = i.pass("agent", i.seed(i.seeds.agent, d.agent, "agent"), [i.bg, i.surface], i.uiFloor, "agent hue against the background");
  const needs = i.pass("needs", i.seed(i.seeds.needs, d.needs, "needs"), [i.bg, i.surface], i.uiFloor, "needs hue against the background");
  const you = i.seeds.you
    ? i.pass("you", i.seed(i.seeds.you, toHex(i.accent), "you"), [i.bg, i.surface], i.uiFloor, "your color against the background")
    : i.accent;
  const white = { r: 1, g: 1, b: 1 }, ink = { r: 0.04, g: 0.04, b: 0.05 };
  const agentText = contrast(white, agent) >= contrast(ink, agent) ? white : ink;
  const flat = i.elevation <= 0;
  // Ink on mint: the canvas's #052B1C (dark) / #03261A (light) for its own greens.
  const o = toOklch(agent);
  const tint = fromOklch({ l: i.dark ? 0.27 : 0.25, c: o.c * 0.4, h: o.h });
  const agentInk = i.derive("agentInk", contrast(tint, agent) >= i.textFloor ? tint : agentText, [agent], i.uiFloor, ["agent"]);
  return {
    "--agent": toHex(agent),
    "--agent-text": toHex(agentText),
    "--agent-soft": rgba(agent, i.dark ? 0.16 : 0.12),
    "--agent-ink": toHex(agentInk),
    "--agent-ring": rgba(agent, i.dark ? 0.6 : 0.55),
    "--agent-line": rgba(agent, i.dark ? 0.08 : 0.1),
    "--agent-glow": flat ? "none" : `0 0 10px ${rgba(agent, i.dark ? 0.6 : 0.45)}`,
    "--needs": toHex(needs),
    "--needs-soft": rgba(needs, i.dark ? 0.06 : 0.08),
    "--needs-border": i.more ? toHex(needs) : rgba(needs, i.dark ? 0.35 : 0.45),
    "--material-leak": flat ? rgba(agent, 0.12)
      : `radial-gradient(circle at 100% 100%, ${rgba(needs, 0.6)} 0, ${rgba(agent, 0.4)} 30%, ${rgba(i.surface, 0)} 75%)`,
    "--backdrop-orbit": `repeating-radial-gradient(circle, transparent 0 6px, ${toHex(mix(i.bg, i.text, i.dark ? 0.1 : 0.08))} 6px 7px)`,
    "--you": toHex(you),
  };
}
