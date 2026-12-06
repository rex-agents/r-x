// The system layer: the only thing global over every workspace is your lead agent
// (docs/design/agentic-os-homescreen/Lead.dc.html, LeadOpen.dc.html). Nothing lives in the
// corner: a soft light leak brightens as your pointer gets close, and pushing into the very
// corner opens your agent: a small popup with the decision waiting, the lead conversation, where
// you are, the version and undo. ⌘K opens the full palette.
//
// Other ways in: ⌘. (Ctrl+. elsewhere) from anywhere; a hidden button that shows when tabbed to;
// "Open your agent" in ⌘K; and on touch screens a 44 px corner target (tap, or swipe up from it).
// Under reduce motion the leak and popup change without animating. The geometry, dwell and what
// the presence shows are pure functions in leadModel.ts.

import { noteAskedLead } from "./building";
import { useEffect, useRef, useState, useSyncExternalStore, type KeyboardEvent as ReactKeyboardEvent } from "react";
import { sendMessage, useConversation, useOverview, useThreads, ago } from "../app/api";
import { useDevice } from "../app/device";
import { undo, useApp } from "../app/store";
import { useAgentRun } from "../app/agentRun";
import { sendToLead } from "../blocks/history";
import { ThreadDecision, type DecisionThread } from "../blocks/signals";
import { ThreadUICard } from "../blocks/threadui";
import { Markdown, plainText } from "../blocks/md";
import { useShowing } from "../app/pwa";
import { Conversation } from "../blocks/conversation";
import { AgentPathView } from "../blocks/nav";
import { DrillProvider } from "../blocks/agents";
import { drillBack, drillEntry, drillInto, type DrillEntry } from "../blocks/agentsModel";
import type { Crumb, ListThread } from "../blocks/navModel";
import { AgentNote, Bubble, LeadDot, PRESENCE_LABEL, type PresenceState } from "../ds/presence";
import { Icon } from "../ds/icons";
import { LeadTVBar } from "../ds/tv";
import { useReducedMotion, useShortcut } from "../ds/sizeClass";
import { formatShortcut } from "../ds/sizeModel";
import { shortcutAria } from "../ds/components";
import {
  CORNER_IDLE, disarm, firstDecision, freshMessage, isSwipeUp, leadPresence, leadThread, leakGeometry, leaveWindow,
  needsOf, shouldOpen, trackCorner, versionLine, type CornerTracker, type LeadThread,
} from "./leadModel";
import { useSystemTheme } from "./systemTheme";
import { useHome } from "./homeState";
import "./lead.css";

/** ⌘. on Apple platforms, Ctrl+. elsewhere: open or close your agent from anywhere. */
export const LEAD_SHORTCUT = "mod+.";

// ---------- Open state, shared so ⌘K and the shortcut can open it ----------

type Via = "pointer" | "key" | "touch";
let ui: { open: boolean; via: Via } = { open: false, via: "key" };
let returnTo: HTMLElement | null = null; // where focus goes back to when it closes
const subs = new Set<() => void>();
const emit = () => subs.forEach((f) => f());
/** Open your agent. `via` says how: a pointer opening doesn't take focus; keys and touch do. */
export function openLead(via: Via = "key") {
  if (!ui.open) returnTo = document.activeElement instanceof HTMLElement ? document.activeElement : null;
  ui = { open: true, via }; emit();
}
export function closeLead() {
  if (!ui.open) return;
  ui = { ...ui, open: false }; emit();
  const back = returnTo;
  returnTo = null;
  if (back && ui.via !== "pointer" && document.contains(back)) back.focus();
}
export const useLeadOpen = () => useSyncExternalStore((f) => { subs.add(f); return () => subs.delete(f); }, () => ui);

function useMedia(q: string) {
  const [m, setM] = useState(() => matchMedia(q).matches);
  useEffect(() => { const mm = matchMedia(q); const f = () => setM(mm.matches); mm.addEventListener("change", f); return () => mm.removeEventListener("change", f); }, [q]);
  return m;
}

export function LeadCorner({ onPalette, onHome }: {
  /** Open the full palette (⌘K). */
  onPalette: () => void;
  /** Back to the void (the home screen), when the app has one. */
  onHome?: () => void;
}) {
  const device = useDevice().device;
  const home = useHome();
  const fine = useMedia("(hover: hover) and (pointer: fine)");
  const touch = !fine || device === "phone" || device === "tablet";
  const system = useSystemTheme();
  const reduced = useReducedMotion();
  const { open, via } = useLeadOpen();
  const threads = useThreads().data as LeadThread[] | undefined;
  const lead = leadThread(threads);
  const needs = needsOf(threads, Date.now());
  const presence = leadPresence(lead, threads, Date.now());
  const leak = useRef<HTMLDivElement>(null);
  const tracker = useRef<CornerTracker>(CORNER_IDLE);
  const prox = useRef(0);

  useShortcut(device === "tv" ? undefined : LEAD_SHORTCUT, () => (ui.open ? closeLead() : openLead("key")));

  // The leak follows the pointer: CSS variables on one element, so moving the mouse never re-renders React.
  const paint = (p: number) => {
    const el = leak.current;
    if (!el) return;
    const g = leakGeometry(p);
    el.style.setProperty("--leak-size", `${g.size}px`);
    el.style.setProperty("--leak-opacity", String(g.opacity));
  };
  useEffect(() => { paint(open ? 1 : prox.current); });

  useEffect(() => {
    if (!fine || device === "tv") return;
    let raf = 0, dwell = 0, last: MouseEvent | null = null;
    const check = () => {
      if (shouldOpen(tracker.current, performance.now())) {
        tracker.current = disarm(tracker.current);
        openLead("pointer");
      }
    };
    const frame = () => {
      raf = 0;
      if (!last) return;
      const e = last;
      tracker.current = trackCorner(tracker.current, { x: e.clientX, y: e.clientY, w: window.innerWidth, h: window.innerHeight, t: performance.now() });
      if (tracker.current.prox !== prox.current) { prox.current = tracker.current.prox; if (!ui.open) paint(prox.current); }
      clearTimeout(dwell);
      if (tracker.current.dwellAt !== null && !ui.open) dwell = window.setTimeout(check, Math.max(0, tracker.current.dwellAt - performance.now()));
    };
    const move = (e: MouseEvent) => { last = e; if (!raf) raf = requestAnimationFrame(frame); };
    const out = (e: MouseEvent) => {
      if (e.relatedTarget) return;
      // Leaving the window through the corner still counts as pushing into it.
      const w = window.innerWidth, h = window.innerHeight;
      if (e.clientX >= w - 3 && e.clientY >= h - 3) return;
      tracker.current = leaveWindow(); prox.current = 0; clearTimeout(dwell);
      if (!ui.open) paint(0);
    };
    window.addEventListener("mousemove", move, { passive: true });
    document.addEventListener("mouseout", out);
    return () => { window.removeEventListener("mousemove", move); document.removeEventListener("mouseout", out); cancelAnimationFrame(raf); clearTimeout(dwell); };
  }, [fine, device]);

  // Closing with the pointer still in the corner mustn't reopen it.
  useEffect(() => { if (!open) tracker.current = disarm(tracker.current); }, [open]);

  // A swipe up from the touch target opens your agent; a tap does too (the button's click).
  const swipe = useRef<{ x: number; y: number } | null>(null);
  const swiped = useRef(false);

  if (device === "tv") return <LeadTVBar needs={needs.label} state={presence.state} onOpen={onPalette} onHome={onHome} />; // TV: the lead bar (stream E, ds/tv.tsx)
  return (
    <div className="lead-layer" {...system} data-touch={touch || undefined} data-reduced={reduced || undefined}>
      <div ref={leak} className="lead-leak" aria-hidden="true" data-needs={needs.total > 0 || undefined} data-open={open || undefined} />
      <button type="button" className="lead-corner-key" onClick={() => openLead("key")} aria-keyshortcuts={shortcutAria(LEAD_SHORTCUT)}>
        <LeadDot state={presence.state} size={8} />Your agent <kbd className="ds-kbd">{formatShortcut(LEAD_SHORTCUT)}</kbd>
      </button>
      {/* The corner itself: tap or swipe up on touch screens; on desktop, click the glow (pushing
          the pointer into the very corner opens it too, but a windowed browser's corner is easy to overshoot). */}
      {(
        <button type="button" className="lead-touch" data-fine={!touch || undefined} tabIndex={touch ? undefined : -1}
          aria-label={touch ? `Your agent: ${PRESENCE_LABEL[presence.state]}. Tap, or swipe up from this corner.` : `Your agent: ${PRESENCE_LABEL[presence.state]}`}
          title={touch ? undefined : `Your agent (${formatShortcut(LEAD_SHORTCUT)})`}
          onClick={() => { if (swiped.current) { swiped.current = false; return; } if (ui.open) closeLead(); else openLead(touch ? "touch" : "key"); }}
          onPointerDown={(e) => { swipe.current = { x: e.clientX, y: e.clientY }; swiped.current = false; e.currentTarget.setPointerCapture?.(e.pointerId); }}
          onPointerUp={(e) => { const s = swipe.current; swipe.current = null; if (s && isSwipeUp(s, { x: e.clientX, y: e.clientY })) { swiped.current = true; openLead("touch"); } }}>
          <LeadDot state={presence.state} size={8} />
        </button>
      )}
      <LeadToast lead={lead} hidden={open} />
      {open && <LeadPopup via={via} lead={lead} threads={threads} presence={presence} needsLabel={needs.label}
        onPalette={() => { closeLead(); onPalette(); }}
        onHome={onHome && !home ? () => { closeLead(); onHome(); } : undefined} />}
    </div>
  );
}

/** "Your agent · Just now": the lead's newest message, while the popup is closed. */
function LeadToast({ lead, hidden }: { lead: LeadThread | undefined; hidden: boolean }) {
  const seen = useRef<{ id: string; last: string } | null>(null);
  const [text, setText] = useState<string | null>(null);
  const run = useAgentRun().status;
  const notice = useApp((s) => !!s.notice);
  useEffect(() => {
    const fresh = freshMessage(seen.current, lead);
    if (lead?.last) seen.current = { id: lead.id, last: lead.last.trim() };
    if (!fresh) return;
    setText(fresh.last);
  }, [lead?.id, lead?.last]); // eslint-disable-line react-hooks/exhaustive-deps
  useEffect(() => { if (!text) return; const t = setTimeout(() => setText(null), 7000); return () => clearTimeout(t); }, [text]);
  useEffect(() => { if (hidden) setText(null); }, [hidden]);
  // The app's own toasts (a design run, "your lead changed your workspace") sit in this corner too.
  const show = !!text && !hidden && run === "idle" && !notice;
  return (
    <div className="lead-toast" data-show={show || undefined} aria-live="polite">
      {show && <AgentNote onPress={() => { setText(null); openLead("key"); }}>{clip(plainText(text!), 160)}</AgentNote>}
    </div>
  );
}

function LeadPopup({ via, lead, threads, presence, needsLabel, onPalette, onHome }: {
  via: Via; lead: LeadThread | undefined; threads: LeadThread[] | undefined;
  presence: { state: PresenceState; caption: string }; needsLabel: string;
  onPalette: () => void; onHome?: () => void;
}) {
  const here = useApp((s) => (s.workspaces.find((w) => w.id === s.active) ?? s.workspaces[0])?.name);
  const inVoid = useHome();
  const sync = useApp((s) => s.sync);
  const host = useOverview().data?.host.name;
  const { items } = useConversation(lead?.id);
  const [draft, setDraft] = useState("");
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<string>();
  const box = useRef<HTMLDivElement>(null);
  const input = useRef<HTMLInputElement>(null);
  const scroller = useRef<HTMLDivElement>(null);
  const decision = firstDecision(threads);
  // Expanded, the widget fills the screen with the whole conversation; collapsed, the last few lines.
  const [full, setFull] = useState(false);
  const talk = items.filter((i) => i.kind === "user" || i.kind === "assistant" || i.kind === "ui").slice(full ? 0 : -4);
  useShowing(lead?.id, true); // your agent's chat is on screen: its notifications wait (app/pwa.ts)
  // Drilling in: an Agents roster or an AgentLink the lead sent opens that agent's conversation
  // here, on a stack (agentsModel.ts), with a breadcrumb back. No workspace needed.
  const [stack, setStack] = useState<DrillEntry[]>([]);
  const top = stack[stack.length - 1];
  const drill = (id: string, title?: string) => setStack((s) => drillInto(s, drillEntry(id, threads as ListThread[] | undefined, title), lead?.id));

  // Keys and touch put you in the input; a pointer opening leaves focus where it was.
  // (A frame later: opened from ⌘K, the closing modal hands focus back first.)
  useEffect(() => {
    if (via === "pointer") return;
    const raf = requestAnimationFrame(() => input.current?.focus());
    return () => cancelAnimationFrame(raf);
  }, [via]);
  useEffect(() => { scroller.current?.scrollTo({ top: scroller.current.scrollHeight }); }, [talk.length, full]);
  // A press outside closes it (the corner's own controls toggle it themselves).
  useEffect(() => {
    const down = (e: PointerEvent) => {
      const t = e.target as Element | null;
      if (box.current?.contains(t) || t?.closest?.(".lead-touch, .lead-corner-key, .lead-toast")) return;
      closeLead();
    };
    document.addEventListener("pointerdown", down);
    return () => document.removeEventListener("pointerdown", down);
  }, []);

  const send = async () => {
    const t = draft.trim();
    if (!t || busy) return;
    setBusy(true); setErr(undefined);
    try { if (lead) { noteAskedLead(); await sendMessage(lead.id, t); } else await sendToLead(t); setDraft(""); }
    catch (e) { setErr((e as Error).message); }
    finally { setBusy(false); }
  };
  // Escape collapses a full-screen chat first, then closes it.
  // Escape steps back out of a drilled-in agent first, then collapses a full-screen chat, then closes it.
  const onKey = (e: ReactKeyboardEvent) => {
    if (e.key !== "Escape") return;
    e.stopPropagation();
    if (top) setStack(drillBack);
    else if (full) setFull(false);
    else closeLead();
  };
  // Opened by the corner: moving away closes it, unless you've started typing or focused inside.
  const onLeave = () => { if (via === "pointer" && !full && !top && !draft && !box.current?.contains(document.activeElement)) closeLead(); };

  return (
    <div className="lead-pop-wrap" data-full={full || undefined} onMouseLeave={onLeave}>
      <DrillProvider drill={drill}>
      <div ref={box} className="lead-pop" data-full={full || undefined} data-drilled={top ? true : undefined} role="dialog" aria-label="Your agent" aria-modal={full || undefined} onKeyDown={onKey}>
        <div className="lead-pop-head">
          {top && <button type="button" className="lead-kbd lead-back" onClick={() => setStack(drillBack)} aria-label={`Back to ${stack.length > 1 ? stack[stack.length - 2].title : "your agent"}`} title="Back (esc)">
            <Icon name="chevronLeft" width={12} height={12} />
          </button>}
          <LeadDot state={draft ? "listening" : presence.state} size={10} label={`Your agent: ${draft ? "listening" : presence.caption}`} />
          <b>Your agent</b>
          {here && !inVoid && <span className="lead-pop-here">· in {here}</span>}
          {/* Home: back to the void (not shown in the void itself). Black on light themes, white on dark. */}
          {onHome && <button type="button" className="lead-home-btn" onClick={onHome} aria-label="Home: back to the void" title="Home"><Icon name="house" width={13} height={13} /></button>}
          <button type="button" className="lead-kbd lead-convo" onClick={() => setFull((f) => !f)} aria-pressed={full}
            aria-label={full ? "Collapse the chat" : "Expand the chat to full screen"} title={full ? "Collapse" : "Full screen"}>
            <Icon name={full ? "collapse" : "expand"} width={12} height={12} />
          </button>
          <button type="button" className="lead-kbd" onClick={onPalette} aria-label={`Open the full palette (${formatShortcut("mod+k")})`} aria-keyshortcuts={shortcutAria("mod+k")}>
            {via === "touch" ? <Icon name="search" width={12} height={12} /> : formatShortcut("mod+k")}
          </button>
        </div>
        {top && <DrilledAgent stack={stack} onCrumb={(i) => setStack((s) => s.slice(0, i))} />}
        {!top && decision && <div className="lead-decision"><ThreadDecision thread={decision as DecisionThread} /></div>}
        {/* With a decision waiting, it is the popup's subject; the conversation is a press away. */}
        {!top && (!decision || full) && <div ref={scroller} className="lead-pop-talk" aria-label="Conversation with your agent" role="log">
          {talk.length ? talk.map((i) => i.kind === "user"
            ? <Bubble key={i.key} from="you"><Markdown text={i.text.trim()} /></Bubble>
            : i.kind === "ui" && lead
              ? <div key={i.key} className="lead-pop-ui"><ThreadUICard threadId={lead.id} item={i} /></div>
              : <Bubble key={i.key} from="agent" when={ago(i.ts)}>{i.kind === "assistant" ? <Markdown text={i.text.trim()} /> : ""}</Bubble>)
            : <p className="lead-pop-empty">{lead ? presence.caption : "Your agent works across every project. Today's starts with your first message."}</p>}
          {lead && presence.state === "thinking" && <span className="lead-pop-step"><LeadDot state="thinking" size={6} />{presence.caption}…</span>}
        </div>}
        {!top && <form className="lead-pop-ask" onSubmit={(e) => { e.preventDefault(); send(); }}>
          <label htmlFor="lead-peek" className="sr-only">Ask your agent</label>
          <input id="lead-peek" ref={input} value={draft} onChange={(e) => setDraft(e.target.value)} autoComplete="off" placeholder="Ask your agent…" aria-invalid={!!err || undefined} aria-describedby={err ? "lead-peek-err" : undefined} />
          <button type="submit" aria-label="Send" disabled={!draft.trim() || busy}><Icon name="send" width={14} height={14} /></button>
        </form>}
        {!top && err && <p id="lead-peek-err" className="lead-pop-err" role="alert">{err}</p>}
        {needsLabel && <div className="lead-pop-actions">
          <button type="button" className="lead-needs" onClick={onPalette}><span aria-hidden="true" />{needsLabel}</button>
        </div>}
        <div className="lead-pop-foot">
          <span className="lead-host" aria-hidden="true" />{host ?? "this host"}
          <span className="lead-pop-ver">
            {versionLine(sync.entry)}
            <button type="button" onClick={() => undo()} disabled={!sync.canUndo} aria-label={`Undo the last workspace change${sync.entry ? `: ${sync.entry.label}` : ""}`}>↶ undo</button>
          </span>
        </div>
      </div>
      </DrillProvider>
    </div>
  );
}

/** An agent drilled into from the lead chat: the breadcrumb of how you got there (a crumb goes back
 *  to it), then its conversation, live, with its own composer. Its own AgentLinks and rosters drill
 *  further (the DrillProvider above). */
function DrilledAgent({ stack, onCrumb }: { stack: DrillEntry[]; onCrumb: (depth: number) => void }) {
  const top = stack[stack.length - 1];
  const path: Crumb[] = [{ level: "lead", label: "Your agent", id: "lead" }, ...stack.map((e): Crumb => ({ level: e.level === "lead" ? "thread" : e.level, label: e.title, status: e.status, id: e.id }))];
  return (
    <div className="lead-drill">
      <div className="lead-drill-path">
        <AgentPathView path={path} onPress={(c) => onCrumb(Math.max(0, path.findIndex((x) => x.id === c.id)))} />
      </div>
      <div className="lead-drill-conv">
        <Conversation key={top.id} threadId={top.id} density="bubbles" header="none" composer="pill" />
      </div>
    </div>
  );
}

/** text cut to n characters with an ellipsis. */
function clip(text: string, n: number): string {
  return text.length > n ? text.slice(0, n - 1) + "…" : text;
}
