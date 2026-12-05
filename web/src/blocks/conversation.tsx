// The conversation (catalog Conversation and Chat; LeadChat and AgentSession draw it too) and a
// thread's details (ThreadInfo). Split out of threads.tsx (which re-exports them); stream A owns
// this file.
//
// One block, three densities (INVENTORY M1, conversationModel.ts): bubbles (Messages), channel
// (Team) and byline (the lead panel). Inline parts: ToolLines, AttachmentCards for PRs and links
// an agent sent, the thread's waiting Decision in the stream, the WorkingLine with the thread's
// step, and the sources a turn used. The header and composer come in the artboards' variants
// (conversationParts.tsx).

import { useEffect, useLayoutEffect, useMemo, useRef, useState, type ReactNode } from "react";
import {
  ago, interruptThread, money, sendMessage, useConversation, useProjects, useThreads,
  type ChatItem, type FileRef, type Project, type Thread,
} from "../app/api";
import { Button, Card, Empty, Heading, Row, Spinner, Stack, TextBlock } from "../ds/components";
import { Icon } from "../ds/icons";
import { PresenceStack } from "../ds/presence";
import { helperOf } from "../ds/presenceModel";
import { openLead } from "../shell/LeadCorner";
import { Decision, StatusBadge, StatusShape } from "../ds/signals";
import { decisionSource, monogram, STATUS_LOOK, threadStatus, type DecisionData } from "../ds/signalsModel";
import { Markdown, ZoomImage } from "./md";
import { useDecisionAnswer } from "./signals";
import { ThreadUI, ThreadUICard } from "./threadui";
import { sortByActivity, useSelectedThread } from "./threadList";
import {
  agentName, agentRole, buildRows, clock, DENSITY_DEFAULTS, headerChips, toolSummary, workingText,
  type AgentPart, type ComposerVariant, type Density, type HeaderVariant, type Row as StreamRow,
} from "./conversationModel";
import {
  Avatar, Composer, ConversationHeaderView, SourceChips, ToolLines, WorkingLine,
  type AvatarKind, type HeaderChip, type PathCrumb,
} from "./conversationParts";

/** A thread with the fields GET /api/threads carries beyond Thread. */
export type LiveThread = Thread & {
  model?: string; name?: string; decision?: DecisionData | null; needs_input?: boolean;
  task_pr?: { pr?: number; url?: string; repo?: string; branch?: string } | null;
  agents?: { id?: string; name?: string; title?: string; status?: string; step?: string }[];
  subagents?: { id?: string; name?: string; status?: string }[];
  last?: string;
};
export type LiveProject = Project & { dir?: string };

function fmtSize(n?: number) {
  if (!n) return "";
  return n < 1024 ? `${n} B` : n < 1048576 ? `${(n / 1024).toFixed(n < 10240 ? 1 : 0)} KB` : `${(n / 1048576).toFixed(1)} MB`;
}
const withDownload = (url: string) => url + (url.includes("?") ? "&" : "?") + "download";

/** A file as a chip: its type, name and size; it opens (or, for a shared file, downloads) it. */
function FileChip({ f }: { f: FileRef }) {
  const ext = (/\.([A-Za-z0-9]{1,5})$/.exec(f.name)?.[1] || f.mime?.split("/")[1]?.replace(/^x-/, "").slice(0, 4) || "file").toLowerCase();
  const body = (<><span className="fx" aria-hidden="true">{ext}</span><span className="fn"><b>{f.name}</b>{f.size ? <span>{fmtSize(f.size)}</span> : null}</span>{f.url && <Icon name="chevronDown" className="dl" />}</>);
  return f.url
    ? <a className="file-chip" href={f.url.startsWith("/") ? withDownload(f.url) : f.url} target={f.url.startsWith("/") ? undefined : "_blank"} rel="noopener noreferrer" title={`Download ${f.name}`}>{body}</a>
    : <span className="file-chip" title={f.name}>{body}</span>;
}

function Attachments({ images, files }: { images?: string[]; files?: FileRef[] }) {
  if (!images?.length && !files?.length) return null;
  return (
    <div className="chat-atts">
      {images?.length ? <div className="chat-imgs">{images.map((u, i) => <ZoomImage key={i} src={u} alt={`Attached image ${i + 1}`} />)}</div> : null}
      {files?.length ? <div className="chat-files">{files.map((f, i) => <FileChip key={i} f={f} />)}</div> : null}
    </div>
  );
}

/** A file an agent shared (rux share): an image or video inline, anything else as a chip. */
function Asset({ item }: { item: Extract<ChatItem, { kind: "asset" }> }) {
  const isImg = item.inline && !!item.mime?.startsWith("image/") && !!item.url;
  const isVideo = item.inline && !!item.mime?.startsWith("video/") && !!item.url && !/^data:/i.test(item.url);
  const label = item.caption || item.name;
  return (
    <figure className="chat-asset" data-kind={isImg ? "image" : isVideo ? "video" : "file"}>
      {isImg ? <ZoomImage src={item.url!} alt={label} name={item.name} />
        : isVideo ? <video src={item.url!} controls playsInline preload="metadata" aria-label={label} />
        : <FileChip f={{ name: item.name, url: item.url, mime: item.mime, size: item.size }} />}
      {(isImg || isVideo) && (
        <figcaption>
          <span>{label}</span>
          {item.url && item.url.startsWith("/") && <a href={withDownload(item.url)} aria-label={`Download ${item.name}`}>{fmtSize(item.size) || "Download"} ↓</a>}
        </figcaption>
      )}
      {!isImg && !isVideo && item.caption && <figcaption><span>{item.caption}</span></figcaption>}
    </figure>
  );
}

/** A `rux ui` item that is only a PR or an agent link: drawn bare, as an AttachmentCard. */
const ATTACHMENT_SPECS = new Set(["PullRequest", "AgentLink"]);
function isAttachment(item: Extract<ChatItem, { kind: "ui" }>): boolean {
  const els = item.spec?.elements as Record<string, { type?: string }> | undefined;
  const root = els?.[item.spec?.root as string];
  return !item.ask && !!root && ATTACHMENT_SPECS.has(root.type ?? "");
}

function Part({ part, threadId, density }: { part: AgentPart; threadId: string; density: Density }) {
  switch (part.kind) {
    case "text":
      return density === "channel" ? <div className="conv-text"><Markdown text={part.text} /></div> : <div className="conv-bubble" data-from="agent"><Markdown text={part.text} /></div>;
    case "tools":
      return <ToolLines lines={part.lines} summary={toolSummary(part.lines)} />;
    case "ui":
      return isAttachment(part.item)
        ? <div className="conv-attach"><ThreadUI threadId={threadId} ui={part.item.ui} spec={part.item.spec} ask={false} answered={part.item.answered} /></div>
        : <div className="conv-wide"><ThreadUICard threadId={threadId} item={part.item} /></div>;
    case "asset":
      return <div className="conv-wide"><Asset item={part.item} /></div>;
  }
}

/** The speaker's avatar kind and glyph for a thread. */
function avatarOf(t: LiveThread | undefined, projectName?: string): { kind: AvatarKind; glyph?: string } {
  if (t?.kind === "lead") return { kind: "lead" };
  if (t?.kind === "manager") return { kind: "manager", glyph: monogram(projectName ?? t.project) };
  return { kind: "thread" };
}

/** The thread's waiting decision, in the stream (Decision variant inline). */
function InlineDecision({ thread, source }: { thread: LiveThread; source: string }) {
  const { answer, busy, error, answered } = useDecisionAnswer(thread.id);
  const d = thread.decision;
  if (!d) return null;
  return <Decision decision={d} variant="inline" source={source} busy={busy} error={error}
    answered={answered?.decision === d.id ? answered.text : undefined} onAnswer={(a) => answer(d.id, a)} />;
}

export type ConversationProps = {
  threadId?: string | null;
  density?: Density;
  showTools?: boolean;
  /** A header variant, "auto" (the density's usual one) or "none". */
  header?: HeaderVariant | "auto" | "none";
  /** A composer variant, "auto" (the density's usual one) or "none" (read-only). */
  composer?: ComposerVariant | "auto" | "none";
  placeholder?: string;
  /** The waiting decision: in the stream (inline, default), above the composer (pinned), or not shown. */
  decision?: "inline" | "pinned" | "none";
  /** Only the last N rows (a "last message" peek, Code's side column). */
  limit?: number;
  /** Day separators ("Today 10:43 PM"); default on in bubbles. */
  separators?: boolean;
  /** Rewrites a message before it's sent (AgentSession adds its widgets brief to the first one). */
  beforeSend?: (text: string) => string;
  onInfo?: () => void;
  onClose?: () => void;
  /** What shows above the stream (LeadChat's hint). */
  intro?: ReactNode;
};

/** Everything the header needs, from a thread. */
function headerProps(t: LiveThread | undefined, id: string, variant: HeaderVariant, projects: LiveProject[] | undefined, threads: LiveThread[] | undefined) {
  const project = projects?.find((p) => p.id === t?.project || p.name === t?.project);
  const pname = project?.name ?? t?.project;
  const status = t ? threadStatus(t) : "idle";
  const chips: HeaderChip[] = headerChips(t, project?.dir, money);
  if (variant === "centered") {
    const path: PathCrumb[] = [{ label: "Lead", level: "lead" }];
    if (t?.kind !== "lead") {
      if (pname) path.push({ label: pname, level: "manager", glyph: monogram(pname) });
      if (t?.kind !== "manager") path.push({ label: t?.title ?? id, level: "thread", status });
    }
    return { title: t?.title ?? id, status, path, chips };
  }
  if (variant === "channel" || variant === "project") {
    const helpers = (threads ?? []).filter((x) => x.project === t?.project && x.kind !== "manager" && x.kind !== "lead" && (x.status === "running" || x.status === "working")).slice(0, 3)
      .map((x) => helperOf({ ...x, title: agentName(x) }, projects?.find((p) => p.id === x.project || p.name === x.project)?.name ?? x.project));
    return { title: pname ?? t?.title ?? id, glyph: monogram(pname ?? t?.title), chips: chips.filter((c) => c.kind !== "plain"), presence: <PresenceStack state={t?.status === "running" ? "working" : "ready"} helpers={helpers} you="Y" youFallback onLead={() => openLead("pointer")} /> };
  }
  if (variant === "lead") return { title: "Lead", meta: STATUS_LOOK[status].word };
  const role = agentRole({ ...t, projectName: pname });
  return { title: t?.title ?? id, status, meta: [role, STATUS_LOOK[status].word].filter(Boolean).join(" · ") };
}

/** A live conversation with one agent, in a density, with its header and composer. */
export function Conversation({
  threadId, density = "bubbles", showTools = false, header = "auto", composer = "auto", placeholder, decision = "inline",
  limit, separators, beforeSend, onInfo, onClose, intro,
}: ConversationProps) {
  const [id] = useSelectedThread(threadId);
  const threads = useThreads();
  const projects = useProjects();
  const thread = useMemo(() => (threads.data as LiveThread[] | undefined)?.find((t) => t.id === id), [threads.data, id]);
  const { items, state, error } = useConversation(id);
  const scroller = useRef<HTMLDivElement>(null);
  const pinned = useRef(true);
  const [away, setAway] = useState(false);
  const working = thread?.status === "running" || thread?.status === "working";
  const now = Date.now();
  const rows = useMemo(() => {
    const r = buildRows(items.slice(-300), { now, live: working, showTools, separators: separators ?? density === "bubbles" });
    return limit ? r.filter((x) => x.kind !== "day").slice(-limit) : r;
  }, [items, working, showTools, separators, density, limit]); // eslint-disable-line react-hooks/exhaustive-deps

  useLayoutEffect(() => {
    const el = scroller.current;
    if (el && pinned.current) el.scrollTop = el.scrollHeight;
  }, [rows, thread?.decision, thread?.step]);
  useEffect(() => { pinned.current = true; }, [id]);

  if (!id) return <ChatEmpty />;
  const pList = projects.data as LiveProject[] | undefined;
  const pname = pList?.find((p) => p.id === thread?.project)?.name ?? thread?.project;
  const speaker = { ...thread, projectName: pname };
  const name = agentName(speaker);
  const av = avatarOf(thread, pname);
  const status = thread ? threadStatus(thread) : "idle";
  const hv: HeaderVariant | "none" = header === "auto" ? DENSITY_DEFAULTS[density].header : header;
  const cv: ComposerVariant | "none" = composer === "auto" ? DENSITY_DEFAULTS[density].composer : composer;
  const send = async (text: string) => { await sendMessage(id, beforeSend ? beforeSend(text) : text); pinned.current = true; };
  const stop = working ? () => { interruptThread(id); } : undefined;
  const step = workingText(thread?.step);
  const showDecision = decision !== "none" && !!thread?.decision;
  const decisionEl = showDecision && thread && <InlineDecision thread={thread} source={decisionSource(thread, Object.fromEntries((pList ?? []).map((p) => [p.id, p.name])))} />;
  const avatar = (size: number) => <Avatar kind={av.kind} glyph={av.glyph} status={status} size={size} ring={density === "bubbles"} />;
  const ph = placeholder ?? (thread?.status === "asleep" ? "Message wakes it up…"
    : cv === "inline" ? `Reply to ${name}`
    : density === "channel" && (thread?.kind === "manager") ? `Message #${pname ?? name}, or @ a thread`
    : thread?.kind === "lead" ? "Message your agent…"
    : `Message ${thread?.title ?? name}`);

  // ---- the stream, by density ----
  const out: ReactNode[] = [];
  let afterDay = true;
  rows.forEach((r: StreamRow, i) => {
    const isLast = i === rows.length - 1;
    switch (r.kind) {
      case "day":
        out.push(<p key={r.key} className="conv-day"><b>{r.day}</b> {r.time}</p>);
        afterDay = true;
        return;
      case "note":
        out.push(<div key={r.key} className="chat-note" data-tone={r.item.tone}>{r.item.text}</div>);
        return;
      case "turn":
        out.push(<div key={r.key} className="chat-turn" aria-hidden="true"><span>{r.item.ms ? `${Math.round(r.item.ms / 1000)}s` : "done"}{r.item.cost ? ` · ${money(r.item.cost)}` : ""}</span></div>);
        return;
      case "you": {
        const it = r.item;
        const body = (<>{it.text && <Markdown text={it.text} />}<Attachments images={it.images} files={it.files} /></>);
        if (density === "channel") {
          out.push(
            <article key={r.key} className="conv-msg" data-from="you" data-pending={it.pending || undefined}>
              <Avatar kind="you" size={36} />
              <div className="conv-msg-body">
                <div className="conv-msg-head"><b>You</b><time dateTime={new Date(it.ts).toISOString()}>{clock(it.ts)}</time>{it.pending && <span>· queued</span>}</div>
                <div className="conv-text">{body}</div>
              </div>
            </article>,
          );
        } else {
          out.push(
            <div key={r.key} className="conv-you" data-pending={it.pending || undefined}>
              <div className="conv-bubble" data-from="you">{body}</div>
              {it.pending && <span className="conv-meta">queued</span>}
            </div>,
          );
        }
        // afterDay stays set: the agent's name goes on its first message after each separator.
        return;
      }
      case "agent": {
        const parts = r.parts.map((p) => <Part key={p.key} part={p} threadId={id} density={density} />);
        const sources = <SourceChips sources={r.sources} />;
        if (density === "channel") {
          const live = r.live && working && isLast;
          out.push(
            <article key={r.key} className="conv-msg" data-from="agent" data-live={live || undefined}>
              {avatar(36)}
              <div className="conv-msg-body">
                <div className="conv-msg-head"><b>{name}</b><span className="conv-role">{agentRole(speaker)}</span><time dateTime={new Date(r.ts).toISOString()}>{clock(r.ts)}</time></div>
                {parts}{sources}
                {live && <WorkingLine variant="pill" text={step.replace(/…$/, "")} />}
              </div>
            </article>,
          );
        } else if (density === "byline") {
          out.push(
            <div key={r.key} className="conv-agent" data-density="byline">
              <div className="conv-byline"><span className="conv-byline-dot m-glow" aria-hidden="true" /><b>{name}</b><span>· {now - r.ts < 120_000 ? "Just now" : clock(r.ts)}</span></div>
              {parts}{sources}
            </div>,
          );
        } else {
          out.push(
            <div key={r.key} className="conv-agent">
              {avatar(28)}
              <div className="conv-agent-col">
                {afterDay && <span className="conv-author">{name}</span>}
                {parts}{sources}
              </div>
            </div>,
          );
        }
        afterDay = false;
        return;
      }
    }
  });
  if (decisionEl && decision === "inline") {
    out.push(density === "bubbles"
      ? <div key="decision" className="conv-agent" data-decision>{avatar(28)}<div className="conv-agent-col conv-decision">{decisionEl}</div></div>
      : <div key="decision" className="conv-decision" data-density={density}>{decisionEl}</div>);
  }
  const lastRow = rows[rows.length - 1];
  if (working && !(density === "channel" && lastRow?.kind === "agent")) {
    out.push(density === "bubbles"
      ? <div key="working" className="conv-agent">{avatar(28)}<div className="conv-agent-col"><WorkingLine variant="bubble" text={step} /></div></div>
      : density === "channel"
        ? <article key="working" className="conv-msg" data-live>{avatar(36)}<div className="conv-msg-body"><div className="conv-msg-head"><b>{name}</b><span className="conv-role">{agentRole(speaker)}</span></div><WorkingLine variant="pill" text={step.replace(/…$/, "")} /></div></article>
        : <WorkingLine key="working" variant="line" text={step} />);
  }

  const hp = hv === "none" ? null : headerProps(thread, id, hv, pList, threads.data as LiveThread[] | undefined);
  return (
    <div className="conv" data-density={density}>
      {hp && hv !== "none" && <ConversationHeaderView variant={hv} {...hp} onInfo={onInfo} onClose={onClose} onStop={stop} />}
      <div className="conv-log ds-scroll" ref={scroller} role="log" aria-label={`Conversation with ${thread?.title ?? "agent"}`}
        onScroll={(e) => { const el = e.currentTarget; pinned.current = el.scrollHeight - el.scrollTop - el.clientHeight < 80; setAway(!pinned.current); }}>
        <div className="conv-col">
          {intro}
          {state === "loading" && !items.length && <Row justify="center" style={{ padding: 24 }}><Spinner label="Loading conversation" /></Row>}
          {error && <TextBlock tone="danger">{error}</TextBlock>}
          {out}
        </div>
      </div>
      {decisionEl && decision === "pinned" && <div className="conv-pinned">{decisionEl}</div>}
      {away && <button type="button" className="chat-jump" onClick={() => { const el = scroller.current; if (el) { el.scrollTo({ top: el.scrollHeight, behavior: "smooth" }); pinned.current = true; setAway(false); } }}><Icon name="chevronDown" />Latest</button>}
      {cv !== "none" && (
        <div className="conv-foot" data-variant={cv}>
          <Composer key={id} variant={cv} placeholder={ph} label={`Message ${thread?.title ?? name}`} onSend={send}
            attach={cv === "pill" || cv === "boxed"} mention={cv === "boxed"} />
        </div>
      )}
    </div>
  );
}

/** The catalog Chat: a Conversation with the old props (threadId, showTools) working as before,
 *  in bubbles unless a density is given. */
export function Chat({ threadId, showTools = true, beforeSend, ...rest }: Omit<ConversationProps, "showTools"> & { showTools?: boolean }) {
  return <Conversation threadId={threadId} showTools={showTools} beforeSend={beforeSend} {...rest} />;
}

export function ThreadInfo({ threadId }: { threadId?: string | null }) {
  const [id] = useSelectedThread(threadId);
  const { data } = useThreads();
  const t = data?.find((x) => x.id === id);
  if (!id) return <Empty>Pick a thread to see its details.</Empty>;
  if (!t) return <Row justify="center" style={{ padding: 24 }}><Spinner /></Row>;
  const rows: [string, React.ReactNode][] = [
    ["Status", <StatusBadge status={threadStatus(t)} />],
    ["Project", t.project ?? "—"], ["Repo", t.repo ? t.repo.replace(/^https:\/\/github.com\//, "").replace(/\.git$/, "") : "—"],
    ["Branch", t.branch ?? "—"], ["Guest", t.guest ?? "—"], ["Spend", money(t.cost)],
    ["Started", t.created ? new Date(t.created).toLocaleString() : "—"], ["Last activity", ago(t.updated) || "—"],
  ];
  return (
    <Stack gap={3} padding={3} scroll grow>
      <Heading level={3}>{t.title}</Heading>
      <dl className="kv">{rows.map(([k, v]) => <div key={k}><dt>{k}</dt><dd>{v}</dd></div>)}</dl>
      {t.prompt && <Card variant="outline"><TextBlock size="sm" tone="muted">{t.prompt.slice(0, 600)}{t.prompt.length > 600 ? "…" : ""}</TextBlock></Card>}
    </Stack>
  );
}

function ChatEmpty() {
  const { data } = useThreads();
  const [, setSel] = useSelectedThread();
  const recent = sortByActivity((data ?? []).filter((t) => !t.archived && t.status !== "destroyed")).slice(0, 4);
  return (
    <div className="chat-empty">
      <div className="chat-empty-mark" aria-hidden="true"><Icon name="chat" /></div>
      <Heading level={3}>Pick a conversation</Heading>
      <TextBlock tone="muted" size="sm">Choose a thread in the list or tree, or jump back into a recent one.</TextBlock>
      <div className="chat-empty-recent">
        {recent.map((t) => (
          <Button key={t.id} variant="ghost" onPress={() => setSel(t.id)}>
            <StatusShape status={threadStatus(t)} size={12} />
            <span style={{ overflow: "hidden", textOverflow: "ellipsis" }}>{t.title}</span>
          </Button>
        ))}
      </div>
    </div>
  );
}
