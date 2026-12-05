// Signals: how an agent, a status and a decision look, the same in every surface
// (docs/design/agentic-os-homescreen/Signals.dc.html). Presentational only; the rules (statuses
// from API data, the decision's header and keys) are in signalsModel.ts, and the live, catalog
// forms (a thread's status, a thread's decision answered through the API) in blocks/signals.tsx.
//
//   <AgentMark level="lead" />                         the filled, glowing agent dot
//   <AgentMark level="manager" label="rox-macos" />    an outlined tile with the project's monogram
//   <AgentMark level="thread" status="working" />      the thread's status shape
//   <AgentMark level="subagent" status="waiting" />    hollow
//   <StatusBadge status="waiting" />                   shape + word ("Waiting for you")
//   <StatusBadge status="failed" compact />            shape only; the word stays for screen readers
//   <Decision decision={d} source="rox-macos manager" now={Date.now()} onAnswer={(a) => …} />
//
// Colors come from the theme's signal tokens (--agent, --needs, --needs-border; ds/signalTokens.ts).
// Status is never color alone: every status has its own shape, and the word is always there.

import { useEffect, useId, useRef, type CSSProperties, type KeyboardEvent, type ReactNode } from "react";
import { Button as AriaButton } from "react-aria-components";
import {
  DECISION_FOOTNOTE, decisionKey, decisionView, LEVEL_LOOK, monogram, STATUS_LOOK,
  type AgentLevel, type DecisionAnswer, type DecisionData, type DecisionView, type PermissionAsk, type SignalStatus,
} from "./signalsModel";
import "./motion.css";
import "./signals.css";

export type { AgentLevel, DecisionAnswer, DecisionData, PermissionAsk, SignalStatus } from "./signalsModel";
export { PERMISSION_OPTIONS } from "./signalsModel";

/** A status's shape: dashed ring (provisioning), a dot in a turning arc (working), a ring (idle),
 *  an amber pinging dot (waiting), ✕ (failed), ✓ (done). Decorative: the word goes beside it. */
export function StatusShape({ status, size = 16 }: { status: SignalStatus; size?: number }) {
  return (
    <span className="sig-shape" data-status={status} style={{ "--sig-size": `${size}px` } as CSSProperties} aria-hidden="true">
      {status === "working" && <span className="sig-arc" />}
      {status === "failed" ? "✕" : status === "done" ? "✓" : null}
    </span>
  );
}

export function StatusBadge({ status, label, compact }: {
  status: SignalStatus;
  /** Replaces the word ("Waiting for you"); keep it a status word. */
  label?: string;
  /** Shape only; the word stays for screen readers and as a tooltip. */
  compact?: boolean;
}) {
  const word = label || STATUS_LOOK[status].label;
  return (
    <span className="sig-badge" data-status={status} data-compact={compact || undefined} title={compact ? word : undefined}>
      <StatusShape status={status} size={compact ? 12 : 14} />
      <span className={compact ? "sr-only" : "sig-word"}>{word}</span>
    </span>
  );
}

/** An agent's mark by level. With `label` it reads as "Manager rox-macos" to screen readers;
 *  `showLabel` also prints the name beside it, with `detail` muted after it. */
export function AgentMark({ level, status, label, detail, showLabel, size = 28 }: {
  level: AgentLevel; status?: SignalStatus; label?: string; detail?: ReactNode; showLabel?: boolean; size?: number;
}) {
  const look = LEVEL_LOOK[level];
  const st = level === "thread" || level === "subagent" ? status : undefined;
  const name = [look.label, label, st ? STATUS_LOOK[st].label.toLowerCase() : undefined].filter(Boolean).join(", ");
  const mark = (
    <span className="sig-mark" data-level={level} data-status={st} role="img" aria-label={name} title={showLabel ? undefined : name}
      style={{ "--sig-mark": `${size}px` } as CSSProperties}>
      {level === "lead" && <span className="sig-lead-dot" />}
      {level === "manager" && <span className="sig-mono">{monogram(label)}</span>}
      {level === "thread" && <StatusShape status={st ?? "idle"} size={Math.round(size * 0.5)} />}
      {level === "subagent" && <span className="sig-hollow" />}
    </span>
  );
  if (!showLabel) return mark;
  return (
    <span className="sig-agent" data-level={level}>
      {mark}
      {label && <span className="sig-agent-name">{label}</span>}
      {detail && <span className="sig-agent-detail">{detail}</span>}
    </span>
  );
}

/** How a decision is presented (INVENTORY.md S4). One decision, one layout rule (header,
 *  question, numbered options, 0 declines, nothing merges); the variant sets the frame:
 *   - card (default): the standalone card (Signals artboard, the lead popup)
 *   - inline: one message in a conversation's stream: a tailed bubble with the needs border,
 *     the first (or suggested) option filled in the accent (Messages artboard)
 *   - row: a one-line notice (amber tint, pulsing dot, the question, the suggested option as a
 *     button); the other options keep their number keys and show as compact key buttons
 *   - permission: a tool asking to run: who asks, the tool, its arguments and the risk (from
 *     `permission`, then `body`); 1 allow once, 2 always, 0 deny
 *   - tv: the 10-foot "Decide now" card: big type, big focusable options */
export type DecisionVariant = "card" | "inline" | "row" | "permission" | "tv";
export const DECISION_VARIANTS = ["card", "inline", "row", "permission", "tv"] as const satisfies readonly DecisionVariant[];

export type DecisionProps = {
  decision: DecisionData;
  /** The frame (DecisionVariant); card when omitted. */
  variant?: DecisionVariant;
  /** Content between the question and the options: a SuggestedEdit's diff, a permission's tool
   *  and arguments. Rendered by every variant but row (a row has no room: show it as a card). */
  body?: ReactNode;
  /** permission: the tool, arguments and risk, drawn before `body`. */
  permission?: PermissionAsk;
  /** Who asks: "rox-macos manager", "lead", a thread's title. */
  source?: string;
  /** How long it has waited ("3d"); computed from decision.created with `now` when omitted. */
  age?: string;
  now?: number;
  declineLabel?: string;
  onAnswer: (a: DecisionAnswer) => void;
  /** An answer is on its way: options are disabled. */
  busy?: boolean;
  error?: string;
  /** What the answer did, once given ("Opened PR #97"). Replaces the options. */
  answered?: string;
  /** Number keys answer it from anywhere on the page, not only when focus is inside it. Give
   *  this to one decision at a time (the one the screen is about). */
  globalKeys?: boolean;
  /** A workspace's slots for the catalog Decision (blocks/signals.tsx): parts it replaces. */
  parts?: DecisionParts;
};

/** One option as a template slot and the item events see it ($item): 0 is the decline. */
export type DecisionOptionRow = { key: string; label: string; detail: string; suggested: boolean; decline: boolean };

/** The parts of a Decision a workspace may replace (the catalog Decision's slots). Each is drawn
 *  where its default is; option is drawn once per option inside its button (which keeps the
 *  number key and the press), answered with $item {text}. rowProps adds the item events to an
 *  option. A plain object, so the card stays hook-free and works outside a block. */
export type DecisionParts = {
  header?: ReactNode; question?: ReactNode; body?: ReactNode; footer?: ReactNode;
  option?: (row: DecisionOptionRow, index: number, key?: string | number) => ReactNode;
  answered?: (row: { text: string }, index: number, key?: string | number) => ReactNode;
  rowProps?: (row: DecisionOptionRow) => Record<string, unknown>;
};

/** The option rows of a decision view, the 0 decline last. */
export function decisionOptionRows(v: Pick<DecisionView, "options" | "decline">): DecisionOptionRow[] {
  return [
    ...v.options.map((o) => ({ key: o.key, label: o.label, detail: o.detail ?? (o.opensPR ? "Opens a pull request" : ""), suggested: o.suggested, decline: false })),
    { key: "0", label: v.decline.label, detail: "", suggested: false, decline: true },
  ];
}

const typingIn = (el: EventTarget | null) =>
  typeof HTMLElement !== "undefined" && el instanceof HTMLElement &&
  (el.isContentEditable || el.tagName === "INPUT" || el.tagName === "TEXTAREA" || el.tagName === "SELECT");

type KeyLike = Pick<globalThis.KeyboardEvent, "key" | "metaKey" | "ctrlKey" | "altKey" | "target" | "preventDefault">;

/** Answers with a number key: 1-9 an option, 0 declines. True when the key answered. */
export function answerByKey(e: KeyLike, v: Pick<DecisionView, "options">, onAnswer: (a: DecisionAnswer) => void): boolean {
  if (e.metaKey || e.ctrlKey || e.altKey || typingIn(e.target)) return false;
  const a = decisionKey(e.key, v);
  if (!a) return false;
  e.preventDefault();
  onAnswer(a);
  return true;
}

/** The one decision treatment: header, question, numbered options (1-9), 0 declines. Number keys
 *  answer it while focus is inside it (anywhere on the page with globalKeys). */
export function Decision(p: DecisionProps) {
  const { decision, source, age, now, declineLabel, busy, answered, globalKeys } = p;
  const v = decisionView(decision, { source, age, now: now ?? Date.now(), declineLabel });
  const qid = useId();
  const live = !busy && !answered;
  const onKey = useRef<(e: KeyLike) => void>(() => undefined);
  onKey.current = (e) => { if (live) answerByKey(e, v, p.onAnswer); };
  useEffect(() => {
    if (!globalKeys) return;
    const h = (e: globalThis.KeyboardEvent) => { if (!e.defaultPrevented) onKey.current(e); };
    window.addEventListener("keydown", h);
    return () => window.removeEventListener("keydown", h);
  }, [globalKeys]);
  return <DecisionCard {...p} view={v} qid={qid} onKeyDown={globalKeys ? undefined : (e) => onKey.current(e)} />;
}

const primaryIndex = (v: Pick<DecisionView, "options">) => Math.max(0, v.options.findIndex((o) => o.suggested));

/** The numbered options and 0, as pill buttons (card, inline, permission, tv). */
function optionButtons(v: DecisionView, onAnswer: DecisionProps["onAnswer"], busy: boolean | undefined, parts?: DecisionParts) {
  const primary = primaryIndex(v);
  const rows = decisionOptionRows(v);
  // A workspace's option template goes inside the button (it keeps the key and the press); with
  // item events bound, a box-less wrapper takes the row's hover, double click and context menu.
  const own = (i: number, fallback: ReactNode) => (parts?.option ? <span className="sig-option-slot">{parts.option(rows[i], i, rows[i].key)}</span> : fallback);
  const wrap = (i: number, btn: ReactNode) => (parts?.rowProps ? <span key={rows[i].key} style={{ display: "contents" }} {...parts.rowProps(rows[i])}>{btn}</span> : btn);
  const d = v.options.length;
  return (
    <div className="sig-decision-options">
      {v.options.map((o, i) => wrap(i,
        <AriaButton key={o.id} className="sig-option" data-primary={i === primary || undefined}
          aria-keyshortcuts={o.key} aria-label={parts?.option ? `${o.key}: ${o.label}` : undefined} isDisabled={busy} onPress={() => onAnswer({ option: o.id, index: i })}>
          {own(i, <>
            <span className="sig-key" aria-hidden="true">{o.key}</span>
            <span className="sig-option-text">
              <span className="sr-only">{o.key}: </span>{o.label}
              {o.suggested && <span className="sig-option-note"> (suggested)</span>}
              {(o.detail || o.opensPR) && <span className="sig-option-detail">{o.detail ?? "Opens a pull request"}</span>}
            </span>
          </>)}
        </AriaButton>,
      ))}
      {wrap(d,
        <AriaButton key="0" className="sig-option" data-decline aria-keyshortcuts="0" aria-label={parts?.option ? `0: ${v.decline.label}` : undefined} isDisabled={busy} onPress={() => onAnswer({ decline: true })}>
          {own(d, <>
            <span className="sig-key" aria-hidden="true">0</span>
            <span className="sig-option-text"><span className="sr-only">0: </span>{v.decline.label}</span>
          </>)}
        </AriaButton>,
      )}
    </div>
  );
}

/** The permission variant's ask: the tool, its arguments, the risk. */
function permissionAsk(p: PermissionAsk) {
  return (
    <div className="sig-permission">
      <code className="sig-permission-tool">{p.tool}</code>
      {!!p.args?.length && (
        <dl className="sig-permission-args">
          {p.args.map((a, i) => <div key={i}><dt>{a.name}:</dt><dd>{a.value}</dd></div>)}
        </dl>
      )}
      {p.risk && <p className="sig-permission-risk">{p.risk}</p>}
    </div>
  );
}

/** The card itself, with no hooks of its own (so tests can render and press it). Every variant
 *  is one group with the same header words, question, number keys and no-merge rule; only the
 *  frame differs. */
export function DecisionCard({ decision, view: v, qid, onAnswer, busy, error, answered, onKeyDown, variant = "card", body: given, permission, parts }: DecisionProps & {
  view: DecisionView; qid: string; onKeyDown?: (e: KeyboardEvent) => void;
}) {
  const body = parts?.body !== undefined ? parts.body : given;
  const hasBody = body != null && body !== false;
  const keysNote = answered ? "" : ` Press ${v.options.length > 1 ? `1–${v.options.length}` : "1"} to answer, 0 to decline.`;
  const status = (
    <>
      {error && <span className="sig-decision-error" role="alert">{error}</span>}
      {busy && <span className="sr-only" role="status">Sending your answer…</span>}
    </>
  );

  if (variant === "row") {
    const primary = primaryIndex(v);
    const o = v.options[primary];
    return (
      <section className="sig-decision" data-variant="row" role="group" aria-labelledby={qid} aria-busy={busy || undefined} onKeyDown={onKeyDown}>
        <span className="sig-needs-dot" aria-hidden="true" />
        <span className="sig-row-text">
          <span className="sig-decision-q" id={qid}>{parts?.question !== undefined ? parts.question : v.question}</span>
          {answered ? <span className="sig-row-sub" role="status">{answered}</span>
            : <span className="sig-row-sub">{v.header}<span className="sr-only">. {DECISION_FOOTNOTE}{keysNote}</span></span>}
        </span>
        {!answered && (
          <span className="sig-row-actions">
            {v.options.map((x, i) => i === primary ? null : (
              <AriaButton key={x.id} className="sig-row-key" aria-keyshortcuts={x.key} aria-label={`${x.key}: ${x.label}`} isDisabled={busy}
                onPress={() => onAnswer({ option: x.id, index: i })}>{x.key}</AriaButton>
            ))}
            <AriaButton className="sig-row-key" data-decline aria-keyshortcuts="0" aria-label={`0: ${v.decline.label}`} isDisabled={busy}
              onPress={() => onAnswer({ decline: true })}>0</AriaButton>
            {o && (
              <AriaButton className="sig-row-primary" aria-keyshortcuts={o.key} isDisabled={busy} onPress={() => onAnswer({ option: o.id, index: primary })}>
                <span className="sr-only">{o.key}: </span>{o.label}
              </AriaButton>
            )}
          </span>
        )}
        {status}
      </section>
    );
  }

  const perm = variant === "permission";
  return (
    <section className="sig-decision" data-variant={variant} role="group" aria-labelledby={qid} aria-busy={busy || undefined} onKeyDown={onKeyDown}>
      {parts?.header !== undefined ? <div className="sig-decision-head">{parts.header}</div> : (
        <header className="sig-decision-head">
          <span className="sig-needs-dot" aria-hidden="true" />
          <strong>{perm ? "Permission" : variant === "tv" ? "Decide now" : "Decision"}</strong>
          {v.source && <span className="sig-muted">· {v.source}</span>}
          {v.age && <span className="sig-muted">· <time dateTime={decision.created}>{v.age}</time></span>}
        </header>
      )}
      {parts?.question !== undefined
        ? <div className="sig-decision-q" id={qid}>{parts.question}</div>
        : <p className="sig-decision-q" id={qid}>{v.question}</p>}
      {perm && permission && permissionAsk(permission)}
      {hasBody && <div className="sig-decision-body">{body}</div>}
      {answered
        ? (parts?.answered ? <div className="sig-decision-done" role="status">{parts.answered({ text: answered }, 0, "answered")}</div> : <p className="sig-decision-done" role="status">{answered}</p>)
        : optionButtons(v, onAnswer, busy, parts)}
      {v.hidden > 0 && <span className="sig-muted">{v.hidden} more option{v.hidden === 1 ? "" : "s"} can't be numbered; answer in the conversation.</span>}
      {parts?.footer !== undefined
        ? <div className="sig-decision-foot">{parts.footer}<span className="sr-only">{keysNote}</span></div>
        : <span className="sig-decision-foot">{perm ? "Allowing runs this tool only. Nothing ever merges from a decision." : DECISION_FOOTNOTE}{keysNote}</span>}
      {status}
    </section>
  );
}
