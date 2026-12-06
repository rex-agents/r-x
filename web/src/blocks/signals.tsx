// Signals as live and catalog blocks (the components are src/ds/signals.tsx, the rules
// src/ds/signalsModel.ts):
//
// - ThreadDecision: a thread's waiting decision (request_decision), answered through
//   POST /api/threads/{id}/decision, in any DecisionVariant (a conversation shows it "inline").
// - StatusBadgeBlock, AgentMarkBlock, DecisionBlock: the catalog's StatusBadge, AgentMark and
//   Decision (src/render/catalogSignals.ts). Each shows given values, or a live thread's.

import { useState } from "react";
import { useActions, useStateBinding } from "@json-render/react";
import { postJSON, refreshThreads, useProjects, useThreads, type Thread } from "../app/api";
import { AgentMark, Decision, decisionOptionRows, StatusBadge, type DecisionOptionRow, type DecisionParts, type DecisionVariant } from "../ds/signals";
import { useSlot, useTemplate } from "../render/slots";
import { anyItemEvent, itemProps, useItemEvents, type BlockEvents } from "../render/itemEvents";
import {
  decisionBody, decisionSource, decisionView, pickDecisionThread, staticDecision, threadLevel, threadStatus,
  type AgentLevel, type DecisionAnswer, type DecisionData, type SignalStatus,
} from "../ds/signalsModel";

/** A thread with what signals read from the API (GET /api/threads carries these). */
export type DecisionThread = Thread & { decision?: DecisionData | null; needs_input?: boolean; name?: string };

/** authapi.DecisionOutcome: how the answer went. */
type Outcome = { label?: string; declined?: boolean; result?: string; error?: string };

/** Answering a thread's decision: the POST, its progress and what it did. */
export function useDecisionAnswer(threadId: string | undefined) {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string>();
  const [answered, setAnswered] = useState<{ decision: string; text: string }>();
  const answer = async (decisionId: string, a: DecisionAnswer) => {
    if (!threadId || busy) return;
    setBusy(true); setError(undefined);
    try {
      const out = await postJSON<Outcome>(`/api/threads/${encodeURIComponent(threadId)}/decision`, decisionBody(decisionId, a));
      const text = out.error ? `Answered, but: ${out.error}` : out.result || (out.declined ? "Declined." : `Answered: ${out.label ?? "done"}.`);
      setAnswered({ decision: decisionId, text });
      refreshThreads();
    } catch (e) { setError((e as Error).message); }
    finally { setBusy(false); }
  };
  return { answer, busy, error, answered };
}

/** A thread's waiting decision in a variant (card by default), or nothing when none waits. */
export function ThreadDecision({ thread, globalKeys, variant, parts, onAnswered }: {
  thread: DecisionThread | undefined; globalKeys?: boolean; variant?: DecisionVariant; parts?: DecisionParts;
  /** Told of each answer before it's sent (the catalog Decision fires its item events). */
  onAnswered?: (d: DecisionData, a: DecisionAnswer) => void;
}) {
  const projects = useProjects();
  const { answer, busy, error, answered } = useDecisionAnswer(thread?.id);
  const d = thread?.decision;
  if (!thread || !d) return null;
  const names = Object.fromEntries((projects.data ?? []).map((p) => [p.id, p.name]));
  return (
    <Decision decision={d} variant={variant} source={decisionSource(thread, names)} busy={busy} error={error} globalKeys={globalKeys}
      answered={answered?.decision === d.id ? answered.text : undefined} parts={parts} onAnswer={(a) => { onAnswered?.(d, a); void answer(d.id, a); }} />
  );
}

// ---------- Catalog blocks ----------

type Binding = { action: string; params?: Record<string, unknown> };
type Ctx = { props: Record<string, unknown>; emit: (e: string) => void; events?: BlockEvents };
const u = <T,>(v: T | null | undefined): T | undefined => (v === null ? undefined : v);

function useLiveThread(which: string | undefined): DecisionThread | undefined {
  const { data } = useThreads();
  const [selected] = useStateBinding<string | null>("/selection/thread");
  const id = !which || which === "selected" ? selected : which;
  return id ? (data as DecisionThread[] | undefined)?.find((t) => t.id === id) : undefined;
}

export function StatusBadgeBlock({ props }: Ctx) {
  const live = useLiveThread(u(props.thread as string | undefined));
  const status = (u(props.status as SignalStatus | undefined)) ?? (live ? threadStatus(live) : "idle");
  return <StatusBadge status={status} label={u(props.label as string | undefined)} compact={u(props.compact as boolean | undefined)} />;
}

export function AgentMarkBlock({ props }: Ctx) {
  const live = useLiveThread(u(props.thread as string | undefined));
  const level = (u(props.level as AgentLevel | undefined)) ?? (live ? threadLevel(live) : "thread");
  const status = (u(props.status as SignalStatus | undefined)) ?? (live ? threadStatus(live) : undefined);
  const label = u(props.label as string | undefined) ?? (live ? (level === "manager" ? live.project : live.title) : undefined);
  return <AgentMark level={level} status={status} label={label} detail={u(props.detail as string | undefined)} showLabel={!!label} />;
}

/** Decision: static (a question and options whose actions run, 0 emits "decline"; or a
 *  permission with a tool) or a live thread's decision, answered through the API. */
export function DecisionBlock({ props, emit, events }: Ctx) {
  const { execute } = useActions();
  const parts = useDecisionParts(events);
  const fire = useItemEvents(events);
  // An answer (a press or a number key) is the option's select and itemPress, /event/item its row.
  const answered = (d: DecisionData, a: DecisionAnswer, source?: string, declineLabel?: string) => {
    const rows = decisionOptionRows(decisionView(d, { source, declineLabel }));
    const row = "decline" in a ? rows[rows.length - 1] : rows[a.index];
    if (!row) return;
    fire("select", row);
    fire("itemPress", row);
  };
  const which = u(props.thread as string | undefined);
  const variant = u(props.variant as DecisionVariant | undefined);
  const { data } = useThreads();
  const [selected] = useStateBinding<string | null>("/selection/thread");
  const [picked, setPicked] = useState<string>();
  const empty = useSlot("empty");
  const st = staticDecision(props);
  if (st) {
    return (
      <Decision decision={st.decision} variant={variant} permission={st.permission} source={u(props.source as string | undefined)}
        age={u(props.age as string | undefined) ?? ""} declineLabel={st.declineLabel}
        answered={picked}
        parts={parts}
        onAnswer={(a) => {
          answered(st.decision, a, undefined, st.declineLabel);
          if ("decline" in a) { setPicked(`Declined.`); emit("decline"); return; }
          setPicked(`Answered: ${st.labels[a.index]}.`);
          const b = (props.options as { action?: Binding | null }[] | undefined)?.[a.index]?.action;
          if (b) void execute(b as Parameters<typeof execute>[0]);
          emit("answer");
        }} />
    );
  }
  const t = pickDecisionThread(data as DecisionThread[] | undefined, which, selected);
  if (!t) return <>{empty !== undefined ? empty : <p className="sig-muted" role="status" style={{ margin: 0 }}>Nothing is waiting for you.</p>}</>;
  return <ThreadDecision thread={t} variant={variant} parts={parts} onAnswered={(d, a) => answered(d, a)} />;
}

/** The Decision's slots (catalog: header, question, body, option, answered, footer, empty) as the
 *  card's parts, and the option rows' item events when any is bound. */
function useDecisionParts(events: BlockEvents | undefined): DecisionParts | undefined {
  const header = useSlot("header"), question = useSlot("question"), body = useSlot("body"), footer = useSlot("footer");
  const option = useTemplate("option"), answered = useTemplate("answered");
  const fire = useItemEvents(events);
  const rowProps = anyItemEvent(events) ? (row: DecisionOptionRow) => itemProps(fire, row) as Record<string, unknown> : undefined;
  if (header === undefined && question === undefined && body === undefined && footer === undefined && !option && !answered && !rowProps) return undefined;
  return { header, question, body, footer, option: option as DecisionParts["option"], answered: answered as DecisionParts["answered"], rowProps };
}
