// Signals as live and catalog blocks (the components are src/ds/signals.tsx, the rules
// src/ds/signalsModel.ts):
//
// - ThreadDecision: a thread's waiting decision (request_decision), answered through
//   POST /api/threads/{id}/decision. Chat shows it above the composer.
// - StatusBadgeBlock, AgentMarkBlock, DecisionBlock: the catalog's StatusBadge, AgentMark and
//   Decision (src/render/catalogSignals.ts). Each shows given values, or a live thread's.

import { useState } from "react";
import { useActions, useStateBinding } from "@json-render/react";
import { postJSON, refreshThreads, useProjects, useThreads, type Thread } from "../app/api";
import { AgentMark, Decision, StatusBadge } from "../ds/signals";
import {
  decisionBody, decisionSource, pickDecisionThread, threadLevel, threadStatus,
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

/** A thread's waiting decision as the Decision card, or nothing when none waits. */
export function ThreadDecision({ thread, globalKeys }: { thread: DecisionThread | undefined; globalKeys?: boolean }) {
  const projects = useProjects();
  const { answer, busy, error, answered } = useDecisionAnswer(thread?.id);
  const d = thread?.decision;
  if (!thread || !d) return null;
  const names = Object.fromEntries((projects.data ?? []).map((p) => [p.id, p.name]));
  return (
    <Decision decision={d} source={decisionSource(thread, names)} busy={busy} error={error} globalKeys={globalKeys}
      answered={answered?.decision === d.id ? answered.text : undefined} onAnswer={(a) => answer(d.id, a)} />
  );
}

// ---------- Catalog blocks ----------

type Binding = { action: string; params?: Record<string, unknown> };
type Ctx = { props: Record<string, unknown>; emit: (e: string) => void };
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

type OptionDef = { label: string; detail?: string | null; action?: Binding | null };

/** Decision: given a question and options it's a card whose options run their actions (and 0
 *  emits "decline"); otherwise it's a live thread's decision, answered through the API. */
export function DecisionBlock({ props, emit }: Ctx) {
  const { execute } = useActions();
  const question = u(props.question as string | undefined);
  const which = u(props.thread as string | undefined);
  const { data } = useThreads();
  const [selected] = useStateBinding<string | null>("/selection/thread");
  const [picked, setPicked] = useState<string>();
  if (question) {
    const options = ((props.options as OptionDef[] | undefined) ?? []).map((o, i) => ({ id: String(i + 1), label: o.label, detail: u(o.detail) }));
    const defs = (props.options as OptionDef[] | undefined) ?? [];
    return (
      <Decision decision={{ id: "static", question, options }} source={u(props.source as string | undefined)}
        age={u(props.age as string | undefined) ?? ""} declineLabel={u(props.declineLabel as string | undefined)}
        answered={picked}
        onAnswer={(a) => {
          if ("decline" in a) { setPicked(`Declined.`); emit("decline"); return; }
          setPicked(`Answered: ${defs[a.index]?.label}.`);
          const b = defs[a.index]?.action;
          if (b) void execute(b as Parameters<typeof execute>[0]);
          emit("answer");
        }} />
    );
  }
  const t = pickDecisionThread(data as DecisionThread[] | undefined, which, selected);
  if (!t) return <p className="sig-muted" role="status" style={{ margin: 0 }}>Nothing is waiting for you.</p>;
  return <ThreadDecision thread={t} />;
}
