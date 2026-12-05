// Thread blocks: the list, the conversation, details, and starting a new thread. They share the
// selected thread through json-render state at /selection/thread, so a list in one panel drives
// a conversation in another.

import { useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";
import { useStateBinding } from "@json-render/react";
import {
  ago, createThread, interruptThread, money, sendMessage,
  useConversation, useProjects, useThread, useThreads, type ChatItem, type FileRef, type Thread,
} from "../app/api";
import { Badge, Button, Card, Empty, Heading, List, Row, Select, Spinner, Stack, TextBlock, TextField } from "../ds/components";
import { Icon } from "../ds/icons";
import { Markdown, ZoomImage } from "./md";
import { ThreadUICard } from "./threadui";
import { AgentMark, StatusBadge, StatusShape } from "../ds/signals";
import { STATUS_LOOK, threadLevel, threadStatus } from "../ds/signalsModel";
import { ThreadDecision, type DecisionThread } from "./signals";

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

export function useSelectedThread(explicit?: string | null) {
  const [sel, setSel] = useStateBinding<string | null>("/selection/thread");
  return [explicit || sel || null, setSel] as const;
}

const ACTIVE = new Set(["running", "working", "idle", "waking", "starting", "provisioning", "asleep", "sleeping"]);

export function ThreadList({ filter = "active", project, compact, title }: { filter?: "active" | "all" | "working" | "waiting"; project?: string | null; compact?: boolean; title?: string | null }) {
  const { data, error, loading } = useThreads();
  const [selected, setSelected] = useSelectedThread();
  const [query, setQuery] = useState("");
  const threads = useMemo(() => {
    let ts = (data ?? []).filter((t) => !t.archived && t.status !== "destroyed");
    if (filter === "active") ts = ts.filter((t) => ACTIVE.has(t.status));
    if (filter === "working") ts = ts.filter((t) => t.status === "running" || t.status === "working");
    if (filter === "waiting") ts = ts.filter((t) => t.status === "idle" && t.connected);
    if (project) ts = ts.filter((t) => t.project === project);
    if (query.trim()) { const q = query.toLowerCase(); ts = ts.filter((t) => t.title?.toLowerCase().includes(q) || t.project?.toLowerCase().includes(q)); }
    return ts.sort((a, b) => Date.parse(b.updated ?? "") - Date.parse(a.updated ?? ""));
  }, [data, filter, project, query]);

  return (
    <Stack gap={2} padding={compact ? 1.5 : 2.5} grow>
      {title && <Heading level={3}>{title}</Heading>}
      <TextField label="Filter threads" hideLabel placeholder="Filter threads…" value={query} onChange={setQuery} />
      {error && <TextBlock tone="danger" size="sm">Couldn't load threads: {error}</TextBlock>}
      <div className="ds-scroll ds-fill">
        {loading && !data ? <div className="skeleton" role="status" aria-label="Loading threads"><span /><span /><span /><span /><span /></div> : (
          <List label="Threads" selected={selected} onSelect={setSelected}
            empty={query ? "No threads match" : "No threads yet. Start one from a New thread block."}
            items={threads.map((t) => ({
              id: t.id, textValue: t.title || t.id,
              leading: <span aria-hidden="true" style={{ display: "flex" }}><AgentMark level={threadLevel(t)} status={threadStatus(t)} label={threadLevel(t) === "manager" ? t.project : undefined} size={20} /></span>,
              primary: t.title || t.id,
              secondary: compact ? undefined : <>{STATUS_LOOK[threadStatus(t)].label.toLowerCase()}{t.project ? ` · ${t.project.replace(/^[^-]+-/, "")}` : ""} · {ago(t.updated)}</>,
              trailing: compact ? undefined : t.parent ? <Badge>sub</Badge> : undefined,
            }))} />
        )}
      </div>
    </Stack>
  );
}

type Shown = ChatItem | { kind: "tools"; key: string; items: Extract<ChatItem, { kind: "tool" }>[] };

/** Fold runs of tool calls into one collapsible "steps" row, so prose stays readable. */
function groupTools(items: ChatItem[]): Shown[] {
  const out: Shown[] = [];
  for (const it of items) {
    const last = out[out.length - 1];
    if (it.kind === "tool") {
      if (last?.kind === "tools") last.items.push(it);
      else out.push({ kind: "tools", key: "g" + it.key, items: [it] });
    } else out.push(it);
  }
  return out;
}

function ToolGroup({ items, live }: { items: Extract<ChatItem, { kind: "tool" }>[]; live: boolean }) {
  const [open, setOpen] = useState(false);
  const names = Object.entries(items.reduce<Record<string, number>>((a, t) => { const n = t.name.replace(/^mcp__\w+__/, ""); a[n] = (a[n] ?? 0) + 1; return a; }, {}))
    .map(([n, c]) => (c > 1 ? `${n} ×${c}` : n)).join(", ");
  const last = items[items.length - 1];
  return (
    <div className="chat-steps" data-live={live || undefined}>
      <button type="button" className="chat-steps-head" aria-expanded={open} onClick={() => setOpen((o) => !o)}>
        <Icon name="terminal" /><span className="n">{items.length === 1 ? "1 step" : `${items.length} steps`}</span>
        <span className="names">{live ? `${last.name.replace(/^mcp__\w+__/, "")}: ${last.summary}` : names}</span>
        <Icon name="chevronDown" className="chev" />
      </button>
      {open && <ol className="chat-steps-list">{items.map((t) => <li key={t.key}><span className="name">{t.name.replace(/^mcp__\w+__/, "")}</span><span className="sum">{t.summary}</span></li>)}</ol>}
    </div>
  );
}

function Bubble({ item, live, threadId }: { item: Shown; live?: boolean; threadId: string }) {
  const time = "ts" in item ? new Date(item.ts).toLocaleTimeString([], { hour: "numeric", minute: "2-digit" }) : "";
  switch (item.kind) {
    case "tools":
      return <ToolGroup items={item.items} live={!!live} />;
    case "user":
      return (
        <div className="chat-user" data-pending={item.pending || undefined}>
          <div className="chat-meta"><span>You</span><time dateTime={new Date(item.ts).toISOString()}>{time}</time>{item.pending && <span>· queued</span>}</div>
          <div className="chat-user-body">{item.text && <Markdown text={item.text} />}<Attachments images={item.images} files={item.files} /></div>
        </div>
      );
    case "assistant":
      return (
        <div className="chat-agent">
          <span className="chat-avatar" aria-hidden="true"><Icon name="sparkle" /></span>
          <div className="chat-agent-body">
            <div className="chat-meta"><span>Agent</span><time dateTime={new Date(item.ts).toISOString()}>{time}</time></div>
            <Markdown text={item.text} />
          </div>
        </div>
      );
    case "tool":
      return null;
    case "ui":
      return <div className="chat-agent-wide"><ThreadUICard threadId={threadId} item={item} /></div>;
    case "asset":
      return <div className="chat-agent-wide"><Asset item={item} /></div>;
    case "turn":
      return <div className="chat-turn" aria-hidden="true"><span>{item.ms ? `${Math.round(item.ms / 1000)}s` : "done"}{item.cost ? ` · ${money(item.cost)}` : ""}</span></div>;
    case "note":
      return <div className="chat-note" data-tone={item.tone}>{item.text}</div>;
  }
}

export function Chat({ threadId, showTools = true, beforeSend }: {
  threadId?: string | null; showTools?: boolean;
  /** Rewrites a message before it's sent (AgentSession adds its widgets brief to the first one). */
  beforeSend?: (text: string) => string;
}) {
  const [id] = useSelectedThread(threadId);
  const thread = useThread(id);
  const { items, state, error } = useConversation(id);
  const [draft, setDraft] = useState("");
  const [sending, setSending] = useState(false);
  const [sendError, setSendError] = useState<string>();
  const scroller = useRef<HTMLDivElement>(null);
  const pinned = useRef(true);
  const shown = useMemo(() => groupTools((showTools ? items : items.filter((i) => i.kind !== "tool")).slice(-300)), [items, showTools]);
  const [away, setAway] = useState(false);

  useLayoutEffect(() => {
    const el = scroller.current;
    if (el && pinned.current) el.scrollTop = el.scrollHeight;
  }, [shown]);
  useEffect(() => { pinned.current = true; setDraft(""); setSendError(undefined); }, [id]);

  if (!id) return <ChatEmpty />;
  const working = thread?.status === "running" || thread?.status === "working";
  const send = async () => {
    const text = draft.trim();
    if (!text || sending) return;
    setSending(true); setSendError(undefined);
    try { await sendMessage(id, beforeSend ? beforeSend(text) : text); setDraft(""); pinned.current = true; }
    catch (e) { setSendError((e as Error).message); }
    finally { setSending(false); }
  };

  return (
    <div className="chat">
      <header className="chat-head">
        <div style={{ minWidth: 0 }}>
          <div className="chat-title">{thread?.title ?? id}</div>
          {thread && <Row gap={1.5}><StatusBadge status={threadStatus(thread)} />{thread.cost ? <Badge>{money(thread.cost)}</Badge> : null}</Row>}
        </div>
        {working && <Button size="sm" variant="ghost" icon="stop" onPress={() => interruptThread(id)}>Stop</Button>}
      </header>
      <div className="chat-log ds-scroll" ref={scroller} role="log" aria-label={`Conversation with ${thread?.title ?? "agent"}`}
        onScroll={(e) => { const el = e.currentTarget; pinned.current = el.scrollHeight - el.scrollTop - el.clientHeight < 80; setAway(!pinned.current); }}>
        {state === "loading" && !items.length && <Row justify="center" style={{ padding: 24 }}><Spinner label="Loading conversation" /></Row>}
        {error && <TextBlock tone="danger">{error}</TextBlock>}
        {shown.map((it, i) => <Bubble key={it.key} item={it} threadId={id} live={working && i === shown.length - 1} />)}
        {working && <div className="chat-working" role="status"><Spinner label="Agent is working" /><span>Working…</span></div>}
      </div>
      {thread && (thread as DecisionThread).decision && <div className="chat-decision"><ThreadDecision thread={thread as DecisionThread} /></div>}
      {away && <button type="button" className="chat-jump" onClick={() => { const el = scroller.current; if (el) { el.scrollTo({ top: el.scrollHeight, behavior: "smooth" }); pinned.current = true; setAway(false); } }}><Icon name="chevronDown" />Latest</button>}
      <form className="chat-composer" onSubmit={(e) => { e.preventDefault(); send(); }}>
        <TextField label="Message" hideLabel multiline placeholder={thread?.status === "asleep" ? "Message wakes it up…" : "Message the agent…"} value={draft} onChange={setDraft} onSubmit={send}
          errorMessage={sendError} />
        <Button type="submit" variant="primary" icon="send" label="Send message" isDisabled={!draft.trim() || sending} />
      </form>
    </div>
  );
}

export function ThreadInfo({ threadId }: { threadId?: string | null }) {
  const [id] = useSelectedThread(threadId);
  const t = useThread(id);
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

export function NewThread({ project: fixedProject }: { project?: string | null }) {
  const projects = useProjects();
  const [, setSel] = useSelectedThread();
  const [project, setProject] = useState<string>(fixedProject ?? "");
  const [prompt, setPrompt] = useState("");
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<string>();
  const [done, setDone] = useState<string>();
  const options = (projects.data ?? []).map((p) => ({ id: p.id, label: p.name }));
  const go = async () => {
    if (!prompt.trim() || busy) return;
    setBusy(true); setErr(undefined); setDone(undefined);
    try {
      const r = await createThread({ prompt: prompt.trim(), project: project || undefined });
      setPrompt(""); setDone("Started. It shows up in your thread list in a moment.");
      if (r.id) setSel(r.id);
    } catch (e) { setErr((e as Error).message); }
    finally { setBusy(false); }
  };
  return (
    <Stack gap={3} padding={3}>
      <Heading level={3}>New thread</Heading>
      {!fixedProject && options.length > 0 && (
        <Select label="Project" value={project || options[0].id} onChange={setProject} options={options} />
      )}
      <TextField label="What should the agent do?" multiline value={prompt} onChange={setPrompt} onSubmit={go} placeholder="Describe the task…" errorMessage={err} />
      <Row justify="between">
        <TextBlock size="sm" tone="success">{done}</TextBlock>
        <Button variant="primary" icon="bolt" onPress={go} isDisabled={!prompt.trim() || busy}>{busy ? "Starting…" : "Start thread"}</Button>
      </Row>
    </Stack>
  );
}

export function sortByActivity(ts: Thread[]) { return [...ts].sort((a, b) => Date.parse(b.updated ?? "") - Date.parse(a.updated ?? "")); }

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
