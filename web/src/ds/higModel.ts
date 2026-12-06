// Pure logic of the HIG components (no DOM): presentation by size class, sheet detents, alert
// button order, ISO dates. Shared by hig.tsx and its tests.
import { parseDate, parseDateTime, type CalendarDate, type CalendarDateTime } from "@internationalized/date";
import type { SizeClass } from "./sizeModel";

export type Detent = "medium" | "large";
export type Presentation = "automatic" | "sheet" | "formSheet" | "popover" | "fullScreen";

/** What `automatic` becomes: a sheet with detents on compact, a form sheet on regular, a popover on desktop. */
export function resolvePresentation(p: Presentation, sc: SizeClass): Exclude<Presentation, "automatic"> {
  if (p !== "automatic") return p === "popover" && sc === "compact" ? "sheet" : p === "popover" && sc === "tv" ? "formSheet" : p;
  return sc === "compact" ? "sheet" : sc === "desktop" ? "popover" : "formSheet"; // regular and tv: a centered form sheet
}

/** Snap a dragged sheet height (fraction of the viewport) to a detent, or dismiss. */
export function snapDetent(fraction: number, detents: Detent[]): Detent | "dismiss" {
  const h = { medium: 0.5, large: 0.92 } as const;
  const options = detents.length ? detents : ["large" as Detent];
  const lowest = Math.min(...options.map((d) => h[d]));
  if (fraction < lowest * 0.6) return "dismiss";
  return options.reduce((best, d) => (Math.abs(h[d] - fraction) < Math.abs(h[best] - fraction) ? d : best), options[0]);
}

export type AlertAction = { label: string; role?: "default" | "cancel" | "destructive"; onPress?: () => void };

/** Orders alert buttons: cancel leads on iPhone/iPad, the default (last non-cancel) trails on desktop. */
export function orderAlertActions(actions: AlertAction[], sc: SizeClass): AlertAction[] {
  const cancel = actions.filter((a) => a.role === "cancel");
  const rest = actions.filter((a) => a.role !== "cancel");
  return sc === "desktop" ? [...cancel, ...rest] : actions.length === 2 ? [...cancel, ...rest] : [...rest, ...cancel];
}

/** Parses an ISO date ("2026-12-05") or date-time ("2026-12-05T09:30"); null if empty or bad. */
export function parseISO(v: string | undefined, withTime: boolean): CalendarDate | CalendarDateTime | null {
  if (!v) return null;
  try { return withTime ? parseDateTime(v.length === 10 ? `${v}T00:00` : v.slice(0, 16)) : parseDate(v.slice(0, 10)); } catch { return null; }
}

