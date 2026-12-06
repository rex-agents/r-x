// The pure parts of "drive" (agents using this screen, app/drive.ts): the wire types the authority's
// broker speaks (internal/rux/drive.go, docs/rux/drive.md), cursor colours, key parsing, how an
// element is named and given a role in a Screen, reading order, the cursor's curved path and the
// line announced to screen readers. No DOM here, so all of it is unit-tested.

/** Who is acting: the calling thread (THREAD or THREAD/SUB), its display name and kind. */
export type DriveAgent = { id: string; name: string; kind: "lead" | "helper" };
export type DriveAction = "look" | "click" | "double_click" | "right_click" | "hover" | "type" | "press" | "scroll" | "select" | "navigate" | "release";
export type DriveArgs = {
  ref?: string; text?: string; submit?: boolean; clear?: boolean; key?: string; dy?: number; value?: string; workspace?: string; route?: string;
};
export type DriveCommand = { id: string; agent: DriveAgent; action: DriveAction; args?: DriveArgs; timeoutMs?: number };
export type ScreenElement = {
  ref: string; role: string; name: string; value?: string; checked?: boolean; selected?: boolean; expanded?: boolean; disabled?: boolean; panel?: string; text?: string;
};
export type Screen = {
  client: string; device: string; workspace: string; route: string; title: string; size: { w: number; h: number };
  focused?: string; elements: ScreenElement[]; text?: string; truncated?: boolean;
};
export type DriveResult = { id: string; ok: boolean; error?: string; screen?: Screen };

export const MAX_ELEMENTS = 300;
export const TEXT_BUDGET = 3000;
export const NAME_MAX = 80;
export const VALUE_MAX = 200;
/** A cursor fades this long after its agent's last action. */
export const CURSOR_IDLE_MS = 8000;
export const STOPPED_ERROR = "the person took the screen back";
export const staleRef = (ref: string) => `stale ref ${ref}: look again`;

// ---------- Cursor colours ----------

/** Helpers' colours, the same list and order as the terminal client (internal/rux/tuinext), so an
 *  agent's cursor looks the same on every screen. The lead is the theme's agent colour (mint). */
export const CURSOR_FILLS = ["#5b8def", "#e8a23b", "#a77bf3", "#e5607a", "#22b2c9", "#ec7f42", "#5fae5a", "#d36fc6"] as const;

/** The ink a fill's tag text reads in: near-black on light fills, white on dark ones (WCAG luminance). */
export function inkFor(hex: string): string {
  const [r, g, b] = [1, 3, 5].map((i) => parseInt(hex.slice(i, i + 2), 16) / 255).map((c) => (c <= 0.03928 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4));
  const L = 0.2126 * r + 0.7152 * g + 0.0722 * b;
  // Contrast against black (L+.05)/.05 vs white 1.05/(L+.05): pick the higher.
  return (L + 0.05) / 0.05 >= 1.05 / (L + 0.05) ? "#14110F" : "#FFFFFF";
}
export const CURSOR_PALETTE: readonly { fill: string; ink: string }[] = CURSOR_FILLS.map((fill) => ({ fill, ink: inkFor(fill) }));

/** FNV-1a (32-bit: offset 2166136261, prime 16777619, unsigned) over the id's UTF-8 bytes, as the terminal hashes it. */
export function fnv1a(s: string): number {
  let h = 0x811c9dc5;
  for (const b of new TextEncoder().encode(s)) { h ^= b; h = Math.imul(h, 0x01000193) >>> 0; }
  return h >>> 0;
}

/** An agent's cursor colour: the lead's mint (null: the theme's --lead), else a palette colour from its id. */
export function cursorColor(a: Pick<DriveAgent, "id" | "kind">): { fill: string; ink: string } | null {
  if (a.kind === "lead") return null;
  return CURSOR_PALETTE[fnv1a(a.id) % CURSOR_PALETTE.length];
}

// ---------- Keys ----------

export type KeyChord = { key: string; code: string; meta: boolean; ctrl: boolean; shift: boolean; alt: boolean };
const KEY_ALIASES: Record<string, string> = {
  enter: "Enter", return: "Enter", esc: "Escape", escape: "Escape", tab: "Tab", space: " ", spacebar: " ", backspace: "Backspace", delete: "Delete", del: "Delete",
  up: "ArrowUp", down: "ArrowDown", left: "ArrowLeft", right: "ArrowRight", arrowup: "ArrowUp", arrowdown: "ArrowDown", arrowleft: "ArrowLeft", arrowright: "ArrowRight",
  pageup: "PageUp", pagedown: "PageDown", pgup: "PageUp", pgdn: "PageDown", home: "Home", end: "End",
};

/** "mod+k", "shift+Tab", "ArrowDown", "a", "ctrl+shift+p" → a chord. mod is ⌘ on a Mac, Ctrl elsewhere. */
export function parseKey(spec: string, mac: boolean): KeyChord {
  const s = spec.trim();
  // "+" alone (or a trailing "++") is the plus key, not a separator.
  const parts = s === "+" ? ["+"] : s.endsWith("++") ? [...s.slice(0, -2).split("+"), "+"] : s.split("+");
  const raw = parts.pop() ?? "";
  const mods = new Set(parts.map((p) => p.trim().toLowerCase()));
  const named = KEY_ALIASES[raw.toLowerCase()];
  let key = named ?? (/^f\d{1,2}$/i.test(raw) ? raw.toUpperCase() : raw);
  const shift = mods.has("shift");
  if (key.length === 1 && /[a-z]/i.test(key)) key = shift ? key.toUpperCase() : key.toLowerCase();
  const mod = mods.has("mod") || mods.has("cmdorctrl");
  return {
    key, code: codeOf(key), shift, alt: mods.has("alt") || mods.has("option") || mods.has("opt"),
    meta: mods.has("meta") || mods.has("cmd") || mods.has("command") || (mod && mac),
    ctrl: mods.has("ctrl") || mods.has("control") || (mod && !mac),
  };
}

function codeOf(key: string): string {
  if (key.length === 1) {
    if (/[a-z]/i.test(key)) return "Key" + key.toUpperCase();
    if (/[0-9]/.test(key)) return "Digit" + key;
    if (key === " ") return "Space";
    return "";
  }
  return key;
}

/** Whether a chord types a character (no Ctrl/⌘/Alt, one character). */
export const isPrintable = (c: KeyChord) => c.key.length === 1 && !c.ctrl && !c.meta && !c.alt;

// ---------- Elements: role, name, order ----------

const INPUT_ROLES: Record<string, string> = {
  checkbox: "checkbox", radio: "radio", range: "slider", search: "searchbox", button: "button", submit: "button", reset: "button", image: "button",
  number: "spinbutton", email: "textbox", tel: "textbox", url: "textbox", text: "textbox", password: "textbox", date: "textbox", time: "textbox", "datetime-local": "textbox", color: "button", file: "button",
};

/** The role a Screen shows for an element: its role attribute, else what its tag means. */
export function roleOf(e: { tag: string; role?: string | null; type?: string | null; href?: boolean; editable?: boolean; multiple?: boolean }): string {
  const r = e.role?.trim().split(/\s+/)[0];
  if (r && r !== "presentation" && r !== "none") return r;
  switch (e.tag.toLowerCase()) {
    case "button": case "summary": return "button";
    case "a": return e.href ? "link" : "generic";
    case "textarea": return "textbox";
    case "select": return e.multiple ? "listbox" : "combobox";
    case "input": return INPUT_ROLES[(e.type ?? "text").toLowerCase()] ?? "textbox";
  }
  return e.editable ? "textbox" : "generic";
}

/** Whitespace collapsed, trimmed, cut to n characters with an ellipsis. */
export function clip(s: string | null | undefined, n = NAME_MAX): string {
  const t = (s ?? "").replace(/\s+/g, " ").trim();
  return t.length > n ? t.slice(0, n - 1).trimEnd() + "…" : t;
}

/** An element's name, from the first source that has one (the accessible-name order, simplified). */
export function nameOf(src: { ariaLabel?: string | null; labelledBy?: string | null; label?: string | null; text?: string | null; title?: string | null; placeholder?: string | null; alt?: string | null }): string {
  for (const s of [src.ariaLabel, src.labelledBy, src.label, src.text, src.title, src.placeholder, src.alt]) {
    const c = clip(s);
    if (c) return c;
  }
  return "";
}

/** Reading order: top to bottom in rows (a few px of slack, so a row's items line up), then left to right. */
export function readingOrder<T extends { top: number; left: number }>(items: T[], slack = 6): T[] {
  return [...items].sort((a, b) => (Math.abs(a.top - b.top) <= slack ? a.left - b.left : a.top - b.top));
}

/** Join visible text blocks up to the budget; truncated when some didn't fit. */
export function budgetText(blocks: string[], budget = TEXT_BUDGET): { text: string; truncated: boolean } {
  let out = "", truncated = false;
  const seen = new Set<string>();
  for (const b of blocks) {
    const t = b.replace(/[ \t]+/g, " ").replace(/\s*\n\s*/g, "\n").trim();
    if (!t || seen.has(t)) continue;
    seen.add(t);
    const add = (out ? "\n" : "") + t;
    if (out.length + add.length > budget) {
      const room = budget - out.length - 1;
      if (room > 20) out += add.slice(0, room) + "…";
      truncated = true;
      break;
    }
    out += add;
  }
  return { text: out, truncated };
}

// ---------- Motion ----------

export type Point = { x: number; y: number };
const easeInOut = (t: number) => (t < 0.5 ? 4 * t * t * t : 1 - Math.pow(-2 * t + 2, 3) / 2);

/** How long a move takes: ~350 ms for a hop, up to ~700 ms across the screen. */
export const moveDuration = (a: Point, b: Point) => Math.round(350 + Math.min(350, Math.hypot(b.x - a.x, b.y - a.y) * 0.45));

/**
 * The cursor's path from a to b: a quadratic curve bowed to one side (as a hand moves a mouse),
 * eased in and out. `bend` (-1..1) picks the side and how far; each agent keeps its own.
 */
export function curvePoint(a: Point, b: Point, t: number, bend = 0.5): Point {
  const e = easeInOut(Math.max(0, Math.min(1, t)));
  const dx = b.x - a.x, dy = b.y - a.y, d = Math.hypot(dx, dy) || 1;
  const off = Math.min(160, d * 0.22) * bend;
  const c = { x: (a.x + b.x) / 2 - (dy / d) * off, y: (a.y + b.y) / 2 + (dx / d) * off };
  const u = 1 - e;
  return { x: u * u * a.x + 2 * u * e * c.x + e * e * b.x, y: u * u * a.y + 2 * u * e * c.y + e * e * b.y };
}

/** The side and depth of an agent's curve, from its id (in -0.7..-0.3 or 0.3..0.7). */
export const bendOf = (id: string) => { const h = fnv1a(id + "/bend"); return ((h & 1) ? 1 : -1) * (0.3 + ((h >>> 1) % 41) / 100); };

// ---------- Announcements ----------

/** "impl-claude clicked Archive", for the aria-live line; null when there's nothing to say. */
export function announce(agent: string, action: DriveAction, target: string, args: DriveArgs = {}): string | null {
  const on = target ? ` ${target}` : "";
  switch (action) {
    case "click": return `${agent} clicked${on}`;
    case "double_click": return `${agent} double-clicked${on}`;
    case "right_click": return `${agent} opened the menu of${on || " the page"}`;
    case "hover": return null;
    case "type": return `${agent} typed${args.text ? ` “${clip(args.text, 40)}”` : ""}${target ? ` in ${target}` : ""}${args.submit ? " and sent it" : ""}`;
    case "press": return `${agent} pressed ${args.key ?? "a key"}`;
    case "scroll": return `${agent} scrolled${target ? ` ${target}` : ""} ${(args.dy ?? 0) < 0 ? "up" : "down"}`;
    case "select": return `${agent} chose ${args.value ?? ""}${target ? ` in ${target}` : ""}`;
    case "navigate": return `${agent} opened ${[args.workspace, args.route].filter(Boolean).join(" ") || "a screen"}`;
    case "release": return `${agent} is done using your screen`;
    default: return null;
  }
}

/** The stop pill's words: "2 agents are using your screen". */
export const drivingLabel = (n: number) => (n === 1 ? "1 agent is using your screen" : `${n} agents are using your screen`);

/** Reconnect delay after the n-th failure in a row: 1 s doubling to 30 s, with a little jitter. */
export const backoff = (n: number, rnd = Math.random()) => Math.round(Math.min(30_000, 1000 * 2 ** Math.max(0, n - 1)) * (0.85 + 0.3 * rnd));
