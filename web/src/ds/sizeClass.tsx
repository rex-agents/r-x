// Size classes, after Apple's: compact (iPhone, narrow windows), regular (iPad), desktop (Mac)
// and tv (10-foot screens). They come from the app's one device detector (src/app/device.ts:
// phone, tablet, desktop, tv); a component also turns compact when its own container is
// phone-narrow, because a panel can be narrow on a big screen, and re-measures as it resizes.
// Modality and platform conventions (sheet or popover, switch or checkbox) follow the device.
// A SizeClassScope forces a class for everything inside it (the gallery's previews).

import { createContext, useContext, useEffect, useLayoutEffect, useRef, useState, type ReactNode, type RefObject } from "react";
import { useDevice } from "../app/device";
import { matchesShortcut, parseShortcut, sizeClassFor, sizeClassOfDevice, type SizeClass } from "./sizeModel";

export * from "./sizeModel";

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

/** The window's class, live (follows the device detector and its ⌘K preview). Used for
 *  modality (a sheet on compact, a popover on desktop) and platform conventions. */
export function useViewportSizeClass(): SizeClass {
  const forced = useContext(ForceCtx);
  const { device } = useDevice();
  return forced ?? sizeClassOfDevice(device);
}

/** A container's class, live: attach the ref to the component's root. */
export function useSizeClass<T extends HTMLElement>(): [RefObject<T | null>, SizeClass] {
  const forced = useContext(ForceCtx);
  const { device } = useDevice();
  const ref = useRef<T>(null);
  const [width, setWidth] = useState(0);
  useLayoutEffect(() => {
    const el = ref.current;
    if (!el || typeof ResizeObserver === "undefined") return;
    setWidth(el.getBoundingClientRect().width);
    const ro = new ResizeObserver(([e]) => setWidth(e.contentRect.width));
    ro.observe(el);
    return () => ro.disconnect();
  }, []);
  return [ref, forced ?? sizeClassFor(width, device)];
}

/** Keeps data-size-class on <html> in step with the device, for page-level tokens. */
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
