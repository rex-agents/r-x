// Pure size-class and keyboard-shortcut logic (no DOM), shared by sizeClass.tsx and tests.
import type { Device } from "../shell/setup";

export type SizeClass = "compact" | "regular" | "desktop" | "tv";
export const SIZE_CLASSES: SizeClass[] = ["compact", "regular", "desktop", "tv"];

/** Containers narrower than this are compact whatever the device (the device detector's phone width). */
export const COMPACT_MAX = 720;

/** The device class (src/app/device.ts, the one detector) as a HIG size class. */
export function sizeClassOfDevice(d: Device): SizeClass {
  return d === "phone" ? "compact" : d === "tablet" ? "regular" : d === "terminal" ? "desktop" : d; // the web never runs as a terminal
}

/** A container's class: compact when it's phone-narrow, else the device's class. */
export function sizeClassFor(width: number, device: Device): SizeClass {
  const dc = sizeClassOfDevice(device);
  return width > 0 && width <= COMPACT_MAX ? "compact" : dc;
}

// ----- Keyboard shortcuts -----

export const isMac = () => typeof navigator !== "undefined" && /Mac|iPhone|iPad/.test(navigator.platform || navigator.userAgent);

export type Shortcut = { mod: boolean; shift: boolean; alt: boolean; key: string };

/** Parses "mod+shift+n" (mod is ⌘ on Apple platforms, Ctrl elsewhere). Returns null if malformed. */
export function parseShortcut(s: string): Shortcut | null {
  const parts = s.toLowerCase().split("+").map((p) => p.trim()).filter(Boolean);
  const key = parts.pop();
  if (!key) return null;
  const mods = new Set(parts);
  for (const m of mods) if (!["mod", "shift", "alt"].includes(m)) return null;
  return { mod: mods.has("mod"), shift: mods.has("shift"), alt: mods.has("alt"), key };
}

/** How a shortcut reads: "⌘⇧N" on Apple platforms, "Ctrl+Shift+N" elsewhere. */
export function formatShortcut(s: string, mac = isMac()): string {
  const p = parseShortcut(s);
  if (!p) return s;
  const key = p.key.length === 1 ? p.key.toUpperCase() : p.key[0].toUpperCase() + p.key.slice(1);
  if (mac) return `${p.alt ? "⌥" : ""}${p.shift ? "⇧" : ""}${p.mod ? "⌘" : ""}${key}`;
  return [p.mod && "Ctrl", p.alt && "Alt", p.shift && "Shift", key].filter(Boolean).join("+");
}

export function matchesShortcut(p: Shortcut, e: { key: string; metaKey: boolean; ctrlKey: boolean; shiftKey: boolean; altKey: boolean }, mac = isMac()): boolean {
  const mod = mac ? e.metaKey : e.ctrlKey;
  return mod === p.mod && e.shiftKey === p.shift && e.altKey === p.alt && e.key.toLowerCase() === p.key;
}

