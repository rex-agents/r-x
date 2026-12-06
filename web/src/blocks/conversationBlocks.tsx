// The conversation group's catalog blocks as live components (render/catalogConversation.ts):
// Composer, ConversationHeader, AttachmentCard, ThreadInspector, Checklist and StatusPill. Each
// shows given values, or a live thread's ("selected", an id, "lead"). The parts they draw are in
// conversationParts.tsx; the rules in conversationModel.ts.

import type { OutgoingFile } from "./composerFiles";
import { useMemo, useState } from "react";
import { useStateBinding } from "@json-render/react";
import { money, sendMessage, useConversation, useProjects, useThreads } from "../app/api";
import { uiState } from "../app/store";
import { Empty } from "../ds/components";
import { PresenceStack, StatusPill, type PresenceState } from "../ds/presence";
import { monogram, STATUS_LOOK, threadStatus } from "../ds/signalsModel";
import { LeadChat, leadOf, sendToLead } from "./history";
import { Markdown } from "./md";
import { templateOf, useSlot, useTemplate } from "../render/slots";
import type { BlockEvents } from "../render/itemEvents";
import { Conversation, type LiveProject, type LiveThread } from "./conversation";
import {
  agentName, agentRole, clock, headerChips, parseChecklist, planOf, workingText, type Density,
  type CheckItem, type ComposerVariant, type HeaderVariant, type InspectorSection,
} from "./conversationModel";
import {
  AttachmentCard, ChecklistView, Composer, ConversationHeaderView,
  type AttachmentKind, type HeaderChip, type PathCrumb,
} from "./conversationParts";

type Handle = { emit: () => void; bound: boolean };
export type BlockCtx = { props: Record<string, unknown>; emit: (e: string) => void; on?: (e: string) => Handle; events?: BlockEvents };
const u = <T,>(v: T | null | undefined): T | undefined => (v === null ? undefined : v);
const s = (v: unknown): string | undefined => (typeof v === "string" && v ? v : undefined);
/** The handler for an event, when the element binds one. */
const bound = (c: BlockCtx, e: string) => (c.on?.(e).bound ? () => c.emit(e) : undefined);

/** A thread named by a block: "selected" (default), "lead", "project/NAME" (its manager), or an id. */
export function useSubject(which: string | undefined): { thread: LiveThread | undefined; projects: LiveProject[] | undefined; threads: LiveThread[] | undefined; loading: boolean } {
  const { data } = useThreads();
  const projects = useProjects();
  const [selected] = useStateBinding<string | null>("/selection/thread");
  const threads = data as LiveThread[] | undefined;
  const pl = projects.data as LiveProject[] | undefined;
  const thread = useMemo(() => {
    const w = which || "selected";
    if (w === "selected") return threads?.find((t) => t.id === selected);
    if (w === "lead") return leadOf(threads) as LiveThread | undefined;
    if (w.startsWith("project/")) {
      const name = w.slice(8);
      const ids = new Set([name, ...(pl ?? []).filter((p) => p.name === name).map((p) => p.id)]);
      return threads?.filter((t) => t.kind === "manager" && t.project && ids.has(t.project)).sort((a, b) => Date.parse(b.updated ?? "0") - Date.parse(a.updated ?? "0"))[0];
    }
    return threads?.find((t) => t.id === w.replace(/^thread\//, ""));
  }, [threads, pl, which, selected]);
  return { thread, projects: pl, threads, loading: !data };
}

const projectOf = (t: LiveThread | undefined, pl: LiveProject[] | undefined) => pl?.find((p) => p.id === t?.project || p.name === t?.project);

// ---------- Conversation ----------

/** The catalog Conversation: its thread by name ("selected", "lead", "project/NAME", an id). */
export function ConversationBlock(c: BlockCtx) {
  const p = c.props;
  const which = s(p.thread) ?? "selected";
  const { thread, loading } = useSubject(which);
  const named = which !== "selected";
  if (named && !thread) {
    if (loading) return null;
    if (which === "lead") return <LeadChat density={u(p.density as Density)} header={u(p.header as HeaderVariant)} composer={u(p.composer as ComposerVariant)} showTools={u(p.showTools as boolean)} events={c.events} />;
    return <Empty>{which.startsWith("project/") ? `The project “${which.slice(8)}” has no manager running yet.` : `No thread “${which}”.`}</Empty>;
  }
  return (
    <Conversation threadId={named ? thread!.id : undefined} density={u(p.density as Density)} header={u(p.header as HeaderVariant)} composer={u(p.composer as ComposerVariant)}
      showTools={u(p.showTools as boolean)} decision={u(p.decision as "inline")} limit={u(p.limit as number)} placeholder={s(p.placeholder)}
      onInfo={bound(c, "info")} onClose={bound(c, "close")} events={c.events} />
  );
}

// ---------- Composer ----------

/** Sends to its target: the lead (starting today's if needed), the selected thread, a thread, or a
 *  project's manager; emits "send" after. With target "none" it only emits (bind it). */
export function ComposerBlock(c: BlockCtx) {
  const p = c.props;
  const target = s(p.target) ?? "selected";
  const { thread } = useSubject(target === "none" ? "lead" : target);
  const [, setLast] = useStateBinding<string | null>("/composer/last");
  const variant = (s(p.variant) ?? "pill") as ComposerVariant;
  const name = target === "lead" ? "your agent" : thread ? agentName(thread) : "the agent";
  const send = async (text: string, files: OutgoingFile[] = []) => {
    if (target === "lead" && !thread) {
      if (files.length) throw new Error("Attachments go once your agent has started: send a message first.");
      await sendToLead(text);
    } else if (target !== "none") {
      if (!thread) throw new Error(target === "selected" ? "Pick a thread first." : "That agent isn't running.");
      await sendMessage(thread.id, text, files);
    }
    setLast(text);
    c.emit("send");
  };
  const slots = { leading: useSlot("leading"), chip: useSlot("chip"), actions: useSlot("actions"), send: useSlot("send"), footer: useSlot("footer") };
  return (
    <div className="conv-foot" data-variant={variant} style={{ padding: 0 }}>
      <Composer variant={variant} placeholder={s(p.placeholder) ?? `Message ${name}…`} onSend={send}
        attach={u(p.attach as boolean | undefined)} files={target !== "none"} mention={u(p.mention as boolean | undefined)} chip={s(p.chip)} slots={slots} />
    </div>
  );
}

// ---------- ConversationHeader ----------

export function ConversationHeaderBlock(c: BlockCtx) {
  const p = c.props;
  const variant = (s(p.variant) ?? "centered") as HeaderVariant;
  const { thread: t, projects, threads } = useSubject(s(p.subject));
  const slots = {
    leading: useSlot("leading"), title: useSlot("title"), subtitle: useSlot("subtitle"), path: useSlot("path"), chip: useTemplate("chip"),
    actions: useSlot("actions"), presence: useSlot("presence"),
  };
  const project = projectOf(t, projects);
  const pname = project?.name ?? t?.project;
  const status = t ? threadStatus(t) : "idle";
  const given = Array.isArray(p.chips) ? (p.chips as HeaderChip[]) : undefined;
  const chips = given ?? (p.sources === false ? [] : headerChips(t, project?.dir, money));
  const title = s(p.title) ?? (variant === "lead" ? "Lead" : variant === "channel" || variant === "project" ? pname ?? t?.title ?? "—" : t?.title ?? "No thread selected");
  const path: PathCrumb[] = [{ label: "Lead", level: "lead" }];
  if (t && t.kind !== "lead") {
    if (pname) path.push({ label: pname, level: "manager", glyph: monogram(pname) });
    if (t.kind !== "manager") path.push({ label: t.title, level: "thread", status });
  }
  const helpers = (threads ?? []).filter((x) => x.project === t?.project && x.kind !== "manager" && (x.status === "running" || x.status === "working")).slice(0, 3).map((x) => agentName(x));
  const meta = s(p.meta) ?? (variant === "lead" ? STATUS_LOOK[status].word : [agentRole({ ...t, projectName: pname }), STATUS_LOOK[status].word].filter(Boolean).join(" · "));
  return (
    <ConversationHeaderView variant={variant} title={title} glyph={variant === "channel" || variant === "project" ? s(p.glyph) ?? monogram(pname ?? title) : undefined}
      status={status} path={path} chips={variant === "channel" || variant === "project" ? chips.filter((x) => x.kind !== "plain") : chips} meta={meta}
      presence={p.presence === false ? undefined : (variant === "channel" || variant === "project") ? <PresenceStack state={t?.status === "running" ? "working" : "ready"} helpers={helpers} you="Y" /> : undefined}
      onInfo={bound(c, "info")} onClose={bound(c, "close")} slots={slots} />
  );
}

// ---------- AttachmentCard ----------

/** Static (kind, title, subtitle, footer, href), or a live thread's PR (kind pr with thread) or
 *  the thread itself (kind thread): pressing a thread card selects it. */
export function AttachmentCardBlock(c: BlockCtx) {
  const p = c.props;
  const kind = (s(p.kind) ?? "link") as AttachmentKind;
  const live = s(p.thread);
  const { thread: t, projects } = useSubject(live ?? "none");
  const press = bound(c, "press");
  const slots = { leading: useSlot("leading"), title: useSlot("title"), subtitle: useSlot("subtitle"), body: useSlot("body"), footer: useSlot("footer"), actions: useSlot("actions") };
  if (live && kind === "pr") {
    const pr = t?.task_pr;
    if (!t || !pr?.pr) return <AttachmentCard kind="pr" title={s(p.title) ?? "No pull request yet"} subtitle={t ? t.title : undefined} slots={slots} />;
    const repo = pr.repo ?? t.repo?.replace(/^https:\/\/github.com\//, "").replace(/\.git$/, "");
    return <AttachmentCard kind="pr" title={s(p.title) ?? `Pull request #${pr.pr}`} subtitle={s(p.subtitle) ?? [t.title, "github", repo].filter(Boolean).join(" · ")}
      footer={s(p.footer) ?? (pr.branch || t.branch)} href={pr.url} onPress={press} slots={slots} />;
  }
  if (live && kind === "thread") {
    if (!t) return <AttachmentCard kind="thread" title={s(p.title) ?? "No such thread"} slots={slots} />;
    const pname = projectOf(t, projects)?.name ?? t.project;
    return <AttachmentCard kind="thread" status={threadStatus(t)} title={s(p.title) ?? t.title} subtitle={s(p.subtitle) ?? [pname, STATUS_LOOK[threadStatus(t)].word].filter(Boolean).join(" · ")}
      footer={s(p.footer) ?? (t.step ? workingText(t.step) : t.last)} action="Open" onPress={press ?? (() => uiState.set("/selection/thread", t.id))} slots={slots} />;
  }
  return <AttachmentCard kind={kind} title={s(p.title) ?? "Untitled"} subtitle={s(p.subtitle)} footer={s(p.footer)} href={s(p.href)} action={s(p.action)} onPress={press} slots={slots} />;
}

// ---------- Checklist ----------

export function ChecklistBlock(c: BlockCtx) {
  const p = c.props;
  const source = s(p.source) ?? (Array.isArray(p.items) ? "items" : s(p.markdown) ? "markdown" : "plan");
  const { thread } = useSubject(source === "plan" ? s(p.thread) : "none");
  const [done, setDone] = useState<Record<number, boolean>>({});
  const slots = { header: useSlot("header"), item: useTemplate("item"), empty: useSlot("empty"), footer: useSlot("footer") };
  let items: CheckItem[] = source === "items" ? (p.items as CheckItem[]) ?? []
    : source === "markdown" ? parseChecklist(s(p.markdown) ?? "")
    : planOf(thread);
  items = items.map((it, i) => (i in done ? { ...it, state: done[i] ? "done" : "pending" } : it));
  const variant = (s(p.variant) ?? "card") as "card" | "plain" | "checkbox";
  return <ChecklistView title={s(p.title) ?? (source === "plan" ? "Plan" : undefined)} items={items} variant={variant}
    empty={source === "plan" ? (thread ? "No plan yet: the agent hasn't reported steps." : "Pick a thread to see its plan.") : "Nothing to do."}
    onToggle={variant === "checkbox" ? (i, d) => { setDone((x) => ({ ...x, [i]: d })); c.emit("toggle"); } : undefined} slots={slots} events={c.events} />;
}

// ---------- StatusPill ----------

/** A thread's raw status as the lead's presence states. */
export function presenceOf(status: string | undefined, waiting?: boolean): PresenceState {
  if (waiting) return "needs";
  switch ((status ?? "").toLowerCase()) {
    case "running": case "working": return "working";
    case "starting": case "provisioning": case "waking": return "thinking";
    case "asleep": case "sleeping": case "archived": case "destroyed": return "asleep";
  }
  return "ready";
}

export function StatusPillBlock(c: BlockCtx) {
  const p = c.props;
  const agent = s(p.agent) ?? "lead";
  const { thread: t } = useSubject(agent);
  const waiting = !!t?.decision || !!t?.needs_input;
  const state = s(p.state) as PresenceState | undefined ?? presenceOf(t?.status, waiting);
  const title = s(p.title) ?? (agent === "lead" ? "Your agent" : t ? agentName(t) : "Your agent");
  const caption = s(p.caption) ?? (waiting ? "Needs you: one decision" : t?.step ? workingText(t.step).replace(/…$/, "") : t ? (STATUS_LOOK[threadStatus(t)].label) : "Asleep");
  const press = bound(c, "press");
  const pill = <StatusPill state={state} title={title} caption={caption} slots={{ leading: useSlot("leading"), title: useSlot("title"), caption: useSlot("caption") }} />;
  return (
    <div className="conv-pill-wrap" data-align={s(p.align)}>
      {press ? <button type="button" className="conv-pill-btn" onClick={press} aria-label={`${title}: ${caption}`}>{pill}</button> : pill}
    </div>
  );
}

// ---------- ThreadInspector ----------

/** A thread beside the conversation it came from (Team's right column): the header, who started
 *  it and why, its plan, the latest message, details, and a reply box. */
export function ThreadInspectorBlock(c: BlockCtx) {
  const p = c.props;
  const { thread: t, projects, threads } = useSubject(s(p.thread));
  // The workspace's slots. started and latest see their part as $item ({by, prompt}; {name, text,
  // ts, time}); detail is drawn per detail row ({label, value}). A section shows when it's in
  // sections or its slot is given.
  const S = {
    header: useSlot("header"), empty: useSlot("empty"), started: useSlot("started"), plan: useSlot("plan"), latest: useSlot("latest"),
    detail: useTemplate("detail"), composer: useSlot("composer"), footer: useSlot("footer"),
  };
  const sections = new Set<InspectorSection>(Array.isArray(p.sections) && p.sections.length ? (p.sections as InspectorSection[]) : ["started", "plan", "latest", "reply"]);
  const on = (x: InspectorSection, slot: unknown) => sections.has(x) || slot !== undefined;
  const { items } = useConversation(on("latest", S.latest) ? t?.id : undefined);
  if (!t) return S.empty !== undefined ? <div className="conv-insp" data-density="channel">{S.empty}</div> : <Empty>Pick a thread to see it here.</Empty>;
  const project = projectOf(t, projects);
  const pname = project?.name ?? t.project;
  const status = threadStatus(t);
  const name = agentName({ ...t, projectName: pname });
  const parent = threads?.find((x) => x.id === t.parent);
  const starter = parent ? agentName({ ...parent, projectName: projectOf(parent, projects)?.name }) : "you";
  const latest = [...items].reverse().find((i) => i.kind === "assistant") as { text: string; ts: number } | undefined;
  const plan = planOf(t);
  const details = ([["Project", pname], ["Branch", t.branch], ["Guest", t.guest], ["Model", t.model], ["Spend", t.cost ? money(t.cost) : undefined]] as [string, string | undefined][])
    .filter(([, v]) => v);
  return (
    <div className="conv-insp" data-density="channel">
      {S.header !== undefined ? S.header : <ConversationHeaderView variant="inspector" title={t.title} status={status} meta={[agentRole({ ...t, projectName: pname }), STATUS_LOOK[status].word].join(" · ")} onClose={bound(c, "close")} />}
      <div className="conv-insp-body ds-scroll">
        {S.started !== undefined ? on("started", S.started) && templateOf(S.started)({ by: starter, prompt: t.prompt ?? "" }, 0, "started")
          : sections.has("started") && t.prompt && (
          <p className="conv-insp-started">Started by <code>{starter}</code>: {t.prompt.length > 280 ? t.prompt.slice(0, 280) + "…" : t.prompt}</p>
        )}
        {S.plan !== undefined ? S.plan : sections.has("plan") && <ChecklistView title="Plan" items={plan} empty="No plan yet: the agent hasn't reported steps." />}
        {S.latest !== undefined ? latest && templateOf(S.latest)({ name, text: latest.text, ts: latest.ts, time: clock(latest.ts) }, 0, "latest")
          : sections.has("latest") && latest && (
          <div className="conv-insp-latest">
            <div className="conv-msg-head"><b>{name}</b><time dateTime={new Date(latest.ts).toISOString()}>{clock(latest.ts)}</time></div>
            <div className="conv-text"><Markdown text={latest.text.length > 600 ? latest.text.slice(0, 600) + "…" : latest.text} /></div>
          </div>
        )}
        {on("details", S.detail) && (S.detail
          ? <div className="conv-insp-details-slot">{details.map(([k, v], i) => S.detail!({ label: k, value: v }, i, k))}</div>
          : (
          <dl className="conv-insp-details">
            {details.map(([k, v]) => <div key={k} style={{ display: "contents" }}><dt>{k}</dt><dd>{v}</dd></div>)}
          </dl>
        ))}
      </div>
      {S.composer !== undefined ? S.composer : sections.has("reply") && (
        <div className="conv-foot" data-variant="inline">
          <Composer key={t.id} variant="inline" placeholder={`Reply to ${name}`} label={`Reply to ${t.title}`} onSend={(text, files) => sendMessage(t.id, text, files)} files />
        </div>
      )}
      {S.footer}
    </div>
  );
}
