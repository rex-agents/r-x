// What each circle of a PresenceStack says when hovered, long-pressed or focused: pure, so the
// wording is tested apart from the popover (presence.tsx) that shows it.

import { STATUS_LOOK, threadStatus, type SignalThread } from "./signalsModel";

/** A helper working for the lead, as its circle explains it. */
export type PresenceHelper = { title: string; project?: string; status?: string };

/** One circle of the stack. */
export type PresenceCircle =
  | { kind: "lead"; name: string; status: string; pressable?: boolean }
  | ({ kind: "helper" } & PresenceHelper)
  | { kind: "you"; initial: string; fallback?: boolean };

/** The initial a "you" circle shows, and whether it's the stand-in because none was given. */
export function youInitial(you: string | undefined): { initial: string; fallback: boolean } {
  const t = (you ?? "").trim();
  return t ? { initial: t.slice(0, 1).toUpperCase(), fallback: false } : { initial: "Y", fallback: true };
}

/** The popover's lines for a circle: the first is its name, the rest explain it. */
export function presenceTip(c: PresenceCircle): string[] {
  switch (c.kind) {
    case "lead":
      return [c.name, c.status.toLowerCase(), c.pressable ? "Your lead agent: tap to talk" : "Your lead agent"].filter(Boolean);
    case "helper":
      return [c.title, c.project, c.status?.toLowerCase()].filter((x): x is string => !!x);
    case "you":
      return ["You", `Initial ${c.initial}`, ...(c.fallback ? [`A stand-in: set the "you" prop to your initial`] : [])];
  }
}

/** A thread as a helper circle: its title, its project's name and its status word. */
export function helperOf(t: SignalThread & { id: string; title?: string }, project?: string): PresenceHelper {
  return { title: t.title || t.id, project, status: STATUS_LOOK[threadStatus(t)].word };
}
