// The conversation (catalog Chat) and a thread's details (ThreadInfo). Split out of threads.tsx
// (which re-exports them); stream A owns this file.

import { useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";
import {
  ago, interruptThread, money, sendMessage,
  useConversation, useThread, useThreads, type ChatItem, type FileRef,
} from "../app/api";
import { Badge, Button, Card, Empty, Heading, Row, Spinner, Stack, TextBlock, TextField } from "../ds/components";
import { Icon } from "../ds/icons";
import { Markdown, ZoomImage } from "./md";
import { ThreadUICard } from "./threadui";
import { StatusBadge, StatusShape } from "../ds/signals";
import { threadStatus } from "../ds/signalsModel";
import { ThreadDecision, type DecisionThread } from "./signals";
import { sortByActivity, useSelectedThread } from "./threadList";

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
