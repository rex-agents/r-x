// The lead agent's presence kit (docs/design/agentic-os-homescreen/AgentKit.dc.html): one
// signature wherever the lead shows up. The mint dot is the lead (filled), helpers are hollow mint,
// you are periwinkle, and amber, the only other color, means it needs you. Sans for what agents
// say, mono for labels, paths and sources. Every animation stops under reduce motion.
//
// Colors come from --agent and --needs when the theme has them (the signals branch adds them),
// else the kit's own mint and amber (presence.css).

import type { ReactNode } from "react";
import "./motion.css";
import "./presence.css";

/** Ready (glows), listening (pings), thinking (an arc spins), working (a dashed ring turns),
 *  needs you (amber ping) and asleep (a hollow ring). */
export type PresenceState = "ready" | "listening" | "thinking" | "working" | "needs" | "asleep";

export const PRESENCE_LABEL: Record<PresenceState, string> = {
  ready: "Ready", listening: "Listening", thinking: "Thinking", working: "Working", needs: "Needs you", asleep: "Asleep",
};

/** The lead's dot in a state. Decorative unless given a label (then it's an image with that name). */
export function LeadDot({ state = "ready", size = 12, label }: { state?: PresenceState; size?: number; label?: string }) {
  const a11y = label ? { role: "img" as const, "aria-label": label } : { "aria-hidden": true as const };
  const ringed = state === "thinking" || state === "working";
  return (
    <span className="lead-dot" data-state={state} style={{ ["--d" as string]: `${size}px` }} {...a11y}>
      {ringed && <span className="lead-dot-ring" />}
      <span className="lead-dot-core" />
    </span>
  );
}

/** A helper (a manager or sub-agent working for the lead): hollow mint. */
export function HelperDot({ size = 8, label }: { size?: number; label?: string }) {
  const a11y = label ? { role: "img" as const, "aria-label": label } : { "aria-hidden": true as const };
  return <span className="helper-dot" style={{ ["--d" as string]: `${size}px` }} {...a11y} />;
}

/** "Your agent · Just now": who speaks, in the sans, with the dot. */
export function AgentByline({ name = "Your agent", when, state = "ready" }: { name?: string; when?: string; state?: PresenceState }) {
  return <span className="agent-byline"><LeadDot state={state} size={8} /><b>{name}</b>{when && <span>· {when}</span>}</span>;
}

/** A cursor that shows where an agent (or you) is working in a document. `color` (a fill and the
 *  ink its tag's text reads in) paints it in an agent's own colour, as when several drive at once. */
export function AgentCursor({ kind = "lead", label, color }: { kind?: "lead" | "helper" | "you"; label: string; color?: { fill: string; ink: string } }) {
  const style = color ? { ["--lead" as string]: color.fill, ["--lead-ink" as string]: color.ink, ["--lead-glow" as string]: `0 0 12px color-mix(in srgb, ${color.fill} 55%, transparent)` } : undefined;
  return (
    <span className="agent-cursor" data-kind={kind} aria-hidden="true" style={style}>
      <svg width="20" height="22" viewBox="0 0 20 22"><path d="M2.5 1.5 L2.5 17.5 L7 13.3 L10.2 20 L12.9 18.8 L9.8 12.2 L16 12.2 Z" strokeLinejoin="round" /></svg>
      <span>{label}</span>
    </span>
  );
}

/** Who's here: the lead, its helpers (hollow) and you. Labelled for screen readers as one list. */
export function PresenceStack({ state = "ready", helpers = [], you }: { state?: PresenceState; helpers?: string[]; you?: string }) {
  const label = ["Your agent", ...helpers.map((h) => `helper ${h}`), you ? "you" : ""].filter(Boolean).join(", ");
  return (
    <span className="presence-stack" role="img" aria-label={label}>
      <span className="presence-avatar lead"><LeadDot state={state} size={12} /></span>
      {helpers.map((h) => <span key={h} className="presence-avatar helper" title={h}><HelperDot /></span>)}
      {you && <span className="presence-avatar you">{you.slice(0, 1).toUpperCase()}</span>}
    </span>
  );
}

/** "Your agent + 2 helpers". */
export function AgentPill({ helpers = 0, state = "ready" }: { helpers?: number; state?: PresenceState }) {
  return <span className="agent-pill"><LeadDot state={state} size={8} />Your agent{helpers > 0 && <span> + {helpers} helper{helpers === 1 ? "" : "s"}</span>}</span>;
}

/** "@your agent", as a mention in text. */
export function AgentMention({ children = "@your agent" }: { children?: ReactNode }) {
  return <span className="agent-mention">{children}</span>;
}

const SOURCE_ICON: Record<string, string> = {
  folder: "M3 6a2 2 0 0 1 2-2h4l2 2h8a2 2 0 0 1 2 2v10a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2Z",
  file: "M14 3H6a2 2 0 0 0-2 2v14a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V9ZM14 3v6h6",
  service: "M9 7V3M15 7V3M7 7h10v4a5 5 0 0 1-10 0ZM12 16v5",
};

/** Where something came from: a folder, a file or a connected service, with its health (mint
 *  watched or connected, amber needs you to sign in, grey unreachable). */
export function SourceChip({ kind, children, health }: { kind: "folder" | "file" | "service"; children: ReactNode; health?: "ok" | "needs" | "off" }) {
  return (
    <span className="source-chip" data-health={health}>
      <svg width="12" height="12" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true"><path d={SOURCE_ICON[kind]} /></svg>
      {children}
      {health && <span className="source-health" role="img" aria-label={health === "ok" ? "connected" : health === "needs" ? "needs you to sign in" : "unreachable"} />}
    </span>
  );
}

/** The lead's status, floating: "Your agent · Drafting release notes". A live region. */
export function StatusPill({ state = "thinking", title = "Your agent", caption, slots = {} }: {
  state?: PresenceState; title?: string; caption: string;
  /** A workspace's slots (the StatusPill block's): each replaces the dot, the name or the caption. */
  slots?: { leading?: ReactNode; title?: ReactNode; caption?: ReactNode };
}) {
  return (
    <div className="status-pill" role="status">
      {slots.leading !== undefined ? slots.leading : <LeadDot state={state} size={state === "thinking" || state === "working" ? 8 : 12} />}
      <span><b>{slots.title !== undefined ? slots.title : title}</b><span>{slots.caption !== undefined ? slots.caption : caption}</span></span>
    </div>
  );
}

/** A notification from the lead: "Changelog draft is ready for review." */
export function AgentNote({ when = "Just now", children, onPress }: { when?: string; children: ReactNode; onPress?: () => void }) {
  const body = <><AgentByline when={when} /><span className="agent-note-text">{children}</span></>;
  return onPress
    ? <button type="button" className="agent-note" onClick={onPress}>{body}</button>
    : <div className="agent-note">{body}</div>;
}

/** A chat bubble: the lead's (with its byline) or yours. */
export function Bubble({ from, when, children }: { from: "agent" | "you"; when?: string; children: ReactNode }) {
  // A message's leading and trailing blank lines aren't part of it (pre-line keeps the ones inside).
  const body = typeof children === "string" ? children.trim() : children;
  if (from === "you") return <div className="bubble you">{body}</div>;
  return <div className="bubble-agent"><AgentByline when={when} /><div className="bubble agent">{body}</div></div>;
}
