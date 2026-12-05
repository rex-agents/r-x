// Size classes, after Apple's: compact (iPhone, narrow windows), regular (iPad, Stage Manager
// windows) and desktop (Mac, wide windows with a fine pointer). Components take their class
// from their own container, not the viewport, because a panel can be narrow on a big screen, and
// re-measure as the window or panel resizes. Modality (sheet or popover) follows the viewport.
// A SizeClassScope forces a class for everything inside it (the gallery's previews).

import { createContext, useContext, useEffect, useLayoutEffect, useRef, useState, type ReactNode, type RefObject } from "react";

export type SizeClass = "compact" | "regular" | "desktop";
export const SIZE_CLASSES: SizeClass[] = ["compact", "regular", "desktop"];

/** Widths where the classes change (px). */
export const COMPACT_BELOW = 700;
export const DESKTOP_FROM = 1280;

/** The class for a width. A coarse (touch-only) pointer never gets desktop: a big iPad is regular. */
export function sizeClassFor(width: number, coarse = false): SizeClass {
  if (width < COMPACT_BELOW) return "compact";
  return width >= DESKTOP_FROM && !coarse ? "desktop" : "regular";
}

const isCoarse = () => typeof matchMedia === "function" && matchMedia("(pointer: coarse)").matches && !matchMedia("(any-pointer: fine)").matches;
const viewportClass = () => (typeof window === "undefined" ? "desktop" : sizeClassFor(window.innerWidth, isCoarse()));

const ForceCtx = createContext<SizeClass | null>(null);

/** Forces a size class inside (and sets data-size-class so the class's tokens apply). */
export function SizeClassScope({ force, children, className }: { force: SizeClass | null; children?: ReactNode; className?: string }) {
  return (
    <ForceCtx.Provider value={force}>
      <div className={className} data-size-class={force ?? undefined} style={{ display: "contents" }}>{children}</div>
    </ForceCtx.Provider>
  );
}

export function useForcedSizeClass(): SizeClass | null { return useContext(ForceCtx); }

/** The viewport's class, live. Used for modality: a sheet on compact, a popover on desktop. */
export function useViewportSizeClass(): SizeClass {
  const forced = useContext(ForceCtx);
  const [c, setC] = useState<SizeClass>(viewportClass);
  useEffect(() => {
    const f = () => setC(viewportClass());
    window.addEventListener("resize", f);
    return () => window.removeEventListener("resize", f);
  }, []);
  return forced ?? c;
}

/** A container's class, live: attach the ref to the component's root. */
export function useSizeClass<T extends HTMLElement>(): [RefObject<T | null>, SizeClass] {
  const forced = useContext(ForceCtx);
  const ref = useRef<T>(null);
  const [c, setC] = useState<SizeClass>(viewportClass);
  useLayoutEffect(() => {
    const el = ref.current;
    if (!el || typeof ResizeObserver === "undefined") return;
    const measure = (w: number) => { if (w > 0) setC(sizeClassFor(w, isCoarse())); };
    measure(el.getBoundingClientRect().width);
    const ro = new ResizeObserver(([e]) => measure(e.contentRect.width));
    ro.observe(el);
    return () => ro.disconnect();
  }, []);
  return [ref, forced ?? c];
}

/** Keeps data-size-class on <html> in step with the viewport, for page-level tokens. */
export function useRootSizeClass() {
  const c = useViewportSizeClass();
  useEffect(() => { document.documentElement.dataset.sizeClass = c; }, [c]);
}

/** prefers-reduced-motion, or the theme's motion dial set to none. */
export function useReducedMotion(): boolean {
  const q = "(prefers-reduced-motion: reduce)";
  const read = () => (typeof matchMedia === "function" && matchMedia(q).matches) || (typeof document !== "undefined" && document.documentElement.dataset.motion === "none");
  const [r, setR] = useState(read);
  useEffect(() => {
    const m = matchMedia(q);
    const f = () => setR(read());
    m.addEventListener("change", f);
    const mo = new MutationObserver(f);
    mo.observe(document.documentElement, { attributes: true, attributeFilter: ["data-motion"] });
    return () => { m.removeEventListener("change", f); mo.disconnect(); };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);
  return r;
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

/** Runs `run` when the shortcut is pressed anywhere in the page (not while typing, unless it has a modifier). */
export function useShortcut(shortcut: string | undefined, run: (() => void) | undefined) {
  const cb = useRef(run);
  cb.current = run;
  useEffect(() => {
    const p = shortcut ? parseShortcut(shortcut) : null;
    if (!p) return;
    const f = (e: KeyboardEvent) => {
      const t = e.target as HTMLElement | null;
      const typing = !!t && (t.isContentEditable || /^(INPUT|TEXTAREA|SELECT)$/.test(t.tagName));
      if (typing && !p.mod) return;
      if (matchesShortcut(p, e)) { e.preventDefault(); cb.current?.(); }
    };
    window.addEventListener("keydown", f);
    return () => window.removeEventListener("keydown", f);
  }, [shortcut]);
}
