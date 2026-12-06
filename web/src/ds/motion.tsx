// Motion: number tickers and view transitions. Everything checks the person's reduced-motion
// setting and the theme's motion dial (--dur 0ms means none), and degrades to an instant change.

import { useEffect, useRef, useState } from "react";
import { flushSync } from "react-dom";

export function motionOK(): boolean {
  if (matchMedia("(prefers-reduced-motion: reduce)").matches) return false;
  return getComputedStyle(document.documentElement).getPropertyValue("--dur").trim() !== "0ms";
}

/** A number that rolls to its new value. Screen readers get the final value only. */
export function Ticker({ value, format }: { value: number; format?: (n: number) => string }) {
  const [shown, setShown] = useState(value);
  const from = useRef(value);
  useEffect(() => {
    if (!motionOK() || from.current === value) { from.current = value; setShown(value); return; }
    const start = performance.now(), a = from.current, dur = 600;
    let raf = 0;
    const step = (t: number) => {
      const k = Math.min(1, Math.max(0, (t - start) / dur)), e = 1 - (1 - k) ** 3; // a frame can start before `start`
      setShown(a + (value - a) * e);
      if (k < 1) raf = requestAnimationFrame(step); else from.current = value;
    };
    raf = requestAnimationFrame(step);
    return () => { cancelAnimationFrame(raf); from.current = value; };
  }, [value]);
  const f = format ?? ((n: number) => (Number.isInteger(value) ? String(Math.round(n)) : n.toFixed(1)));
  return <span aria-hidden="false"><span aria-hidden="true">{f(shown)}</span><span className="sr-only">{f(value)}</span></span>;
}

/**
 * Run a state change as a view transition: the old interface morphs into the new one. Used when
 * the agent reshapes the UI or a theme changes. Falls back to an instant update.
 */
export function withTransition(update: () => void, kind: "setup" | "theme" = "setup") {
  const doc = document as Document & { startViewTransition?: (cb: () => void) => { finished: Promise<void> } };
  if (!doc.startViewTransition || !motionOK()) { update(); return; }
  document.documentElement.dataset.vt = kind;
  const t = doc.startViewTransition(() => flushSync(update));
  t.finished.finally(() => { delete document.documentElement.dataset.vt; });
}
