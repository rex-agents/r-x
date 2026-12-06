// Which kind of screen this is (phone, tablet, desktop or TV), so a workspace can show the design
// made for it. Detected from the viewport, the pointer and, for TVs, the browser; the person can
// preview any device from the command bar (kept in this browser only: it's about this screen).
import { useSyncExternalStore } from "react";
import type { Device } from "../shell/setup";

const KEY = "rux-next:device";
const TV_UA = /\b(smart-?tv|tizen|web0s|webos|netcast|appletv|googletv|android ?tv|aft[a-z]{1,5}|bravia|crkey|roku|hbbtv|viera|philipstv|vidaa)\b/i;

export type DeviceInfo = { device: Device; detected: Device; preview: Device | null };

/** The device a viewport and pointer suggest. Pure, so it's testable. */
export function classify(v: { width: number; coarse: boolean; hover: boolean; ua: string }): Device {
  if (TV_UA.test(v.ua) || (v.width >= 1600 && !v.hover && v.coarse)) return "tv";
  if (v.width <= 720) return "phone";
  // Touch without hover (an iPad, even in landscape at 1194 or 1366 px) is a tablet up to TV size;
  // a touch screen that also hovers (a touch laptop) is a tablet only at tablet widths.
  if (v.coarse && (!v.hover || v.width <= 1180)) return "tablet";
  return "desktop";
}

function detect(): Device {
  return classify({
    width: window.innerWidth,
    coarse: matchMedia("(pointer: coarse)").matches,
    hover: matchMedia("(hover: hover)").matches,
    ua: navigator.userAgent,
  });
}

const subs = new Set<() => void>();
let preview: Device | null = (() => { try { return (localStorage.getItem(KEY) as Device | null) || null; } catch { return null; } })();
let info: DeviceInfo = { device: preview ?? detect(), detected: detect(), preview };

function refresh() {
  const detected = detect();
  const next = { device: preview ?? detected, detected, preview };
  if (next.device !== info.device || next.detected !== info.detected || next.preview !== info.preview) {
    info = next;
    mark();
    subs.forEach((f) => f());
  }
}
function mark() {
  const el = document.documentElement;
  el.dataset.device = info.device;
  if (info.preview && info.preview !== info.detected) el.dataset.preview = info.preview; else delete el.dataset.preview;
}
mark();
window.addEventListener("resize", refresh);
for (const q of ["(pointer: coarse)", "(hover: hover)"]) matchMedia(q).addEventListener("change", refresh);

export const getDevice = () => info;
export const useDevice = () => useSyncExternalStore((f) => { subs.add(f); return () => subs.delete(f); }, () => info);

/** Preview another device on this screen, or null to go back to what this screen is. */
export function previewDevice(d: Device | null) {
  preview = d;
  try { if (d) localStorage.setItem(KEY, d); else localStorage.removeItem(KEY); } catch { /* private mode */ }
  info = { ...info, preview: null }; // force refresh to notice
  refresh();
}
