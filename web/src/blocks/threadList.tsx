// The thread list (catalog ThreadList) and the selection it shares: the selected thread lives in
// json-render state at /selection/thread, so a list in one panel drives a conversation, details
// or a document in another. Split out of threads.tsx (which re-exports it); stream B owns it.
//
// One block, four looks (INVENTORY.md L1), plus the original list:
//   rich   Messages: a 42px project tile with the status in its corner, title and time, the mono
//          project line, a two-line preview; sub-agents indented under their task.
//   flat   MessagesPhone: full-bleed rows with hairlines, "project · preview" on one line.
//          Phones get it automatically when the composer asked for rich.
//   dense  Team: a status shape, the title and the project in mono; one compact row each.
//   cards  Code: radius-10 cards, the agent ring on the selected one, title and what it's doing.
//   list   the original: a filter field and the generic list (no variant given).
// Rows follow the theme's selection style (--sel-*: an accent fill or a tint). Which threads and
// how a row reads are navModel.ts's threadRows.

import { useMemo, useState, type CSSProperties } from "react";
import { ListBox, ListBoxItem } from "react-aria-components";
import { useStateBinding } from "@json-render/react";
import { ago, useProjects, useThreads, type Thread } from "../app/api";
import { Badge, Heading, List, Stack, TextBlock, TextField } from "../ds/components";
import { AgentMark, StatusShape } from "../ds/signals";
import { GlyphTile } from "../ds/atoms";
import { STATUS_LOOK, threadLevel, threadStatus } from "../ds/signalsModel";
import { useViewportSizeClass } from "../ds/sizeClass";
import { clockTime, threadRows, variantFor, type ListThread, type ThreadFilter, type ThreadRow, type ThreadVariant } from "./navModel";
import "./nav.css";

/** The selected thread: `explicit` when given, else /selection/thread; and its setter. */
export function useSelectedThread(explicit?: string | null) {
  const [sel, setSel] = useStateBinding<string | null>("/selection/thread");
  return [explicit || sel || null, setSel] as const;
}

/** The shared sidebar query (a Sidebar's search field writes it; lists filter by it). */
export function useNavQuery() {
  const [q, setQ] = useStateBinding<string | null>("/nav/query");
  return [q ?? "", (v: string) => setQ(v)] as const;
}

/** Project id → display name, from the projects API. */
export function useProjectNames(): Record<string, string> {
  const ps = useProjects().data;
  return useMemo(() => Object.fromEntries((ps ?? []).map((p) => [p.id, p.name || p.id])), [ps]);
}

const ACTIVE = new Set(["running", "working", "idle", "waking", "starting", "provisioning", "asleep", "sleeping"]);

export type ThreadListProps = {
  filter?: ThreadFilter; project?: string | null; compact?: boolean; title?: string | null;
  variant?: ThreadVariant; nest?: boolean; preview?: boolean; search?: boolean; label?: string;
};

export function ThreadList(p: ThreadListProps) {
  const size = useViewportSizeClass();
  const variant = variantFor(p.variant, p.compact, size === "compact");
  if (variant === "list") return <LegacyThreadList {...p} />;
  return <ThreadRows {...p} variant={variant} />;
}

function ThreadRows({ filter, project, title, variant, nest = variant !== "flat", preview = true, search, label = "Threads" }: ThreadListProps & { variant: Exclude<ThreadVariant, "list"> }) {
  const { data, error, loading } = useThreads();
  const names = useProjectNames();
  const [selected, setSelected] = useSelectedThread();
  const [shared] = useNavQuery();
  const [own, setOwn] = useState("");
  const query = search ? own : shared;
  const rows = useMemo(() => threadRows((data ?? []) as ListThread[], { filter, project, query, nest, names }), [data, filter, project, query, nest, names]);
  const now = Date.now();
  return (
    <div className="tl" data-variant={variant}>
      {title && <h3 className="tl-heading">{title}</h3>}
      {search && <div className="tl-search"><TextField label="Filter threads" hideLabel placeholder="Filter threads…" value={own} onChange={setOwn} /></div>}
      {error && <TextBlock tone="danger" size="sm">Couldn't load threads: {error}</TextBlock>}
      {loading && !data ? <div className="skeleton" role="status" aria-label="Loading threads"><span /><span /><span /><span /></div> : (
        <ListBox aria-label={title || label} className="tl-list" selectionMode="single" disallowEmptySelection={false}
          selectedKeys={selected ? [selected] : []}
          onSelectionChange={(keys) => { const k = [...(keys as Set<string>)][0]; if (k) setSelected(String(k)); }}
          renderEmptyState={() => <div className="tl-empty">{query ? "No threads match" : "No threads yet. Start one from a New thread block."}</div>}>
          {rows.map((r) => (
            <ListBoxItem key={r.id} id={r.id} textValue={r.title} className="tl-row" data-depth={r.depth || undefined}
              style={r.depth ? ({ "--tl-indent": r.depth } as CSSProperties) : undefined}>
              <ThreadRowView r={r} variant={variant} preview={preview} now={now} />
            </ListBoxItem>
          ))}
        </ListBox>
      )}
    </div>
  );
}

/** One row's insides, per variant. */
export function ThreadRowView({ r, variant, preview = true, now = Date.now() }: { r: ThreadRow; variant: Exclude<ThreadVariant, "list">; preview?: boolean; now?: number }) {
  const status = STATUS_LOOK[r.status].label.toLowerCase();
  const time = clockTime(r.updated, now);
  const unread = r.unread > 0 && <span className="tl-unread" aria-label={`${r.unread} unread`} />;
  switch (variant) {
    case "dense":
      return (
        <>
          <span className="tl-shape"><StatusShape status={r.status} size={10} /></span>
          <span className="tl-main">
            <span className="tl-title">{r.title}</span>
            {r.project && <span className="tl-meta">{r.depth ? r.meta : r.project}</span>}
          </span>
          {unread}
          <span className="sr-only">, {status}</span>
        </>
      );
    case "cards":
      return (
        <>
          <span className="tl-shape"><StatusShape status={r.status} size={12} /></span>
          <span className="tl-main">
            <span className="tl-title">{r.title}</span>
            {preview && r.preview && <span className="tl-preview">{r.preview}</span>}
          </span>
          <span className="sr-only">, {status}</span>
        </>
      );
    case "flat":
      return (
        <>
          <GlyphTile glyph={r.glyph || "··"} size={44} variant="manager" status={r.status} />
          <span className="tl-main">
            <span className="tl-top"><span className="tl-title">{r.title}</span><span className="tl-time">{time}</span></span>
            <span className="tl-line">{r.project && <span className="tl-meta">{r.project}</span>}{preview && r.preview && <span className="tl-preview"> · {r.preview}</span>}</span>
          </span>
          {unread}
          <span className="sr-only">, {status}</span>
        </>
      );
  }
  return (
    <>
      <GlyphTile glyph={r.glyph || "··"} size={42} variant="manager" status={r.status} />
      <span className="tl-main">
        <span className="tl-top"><span className="tl-title">{r.title}</span><span className="tl-time">{time}</span></span>
        {r.meta && <span className="tl-meta">{r.meta}</span>}
        {preview && r.preview && <span className="tl-preview">{r.preview}</span>}
      </span>
      {unread}
      <span className="sr-only">, {status}</span>
    </>
  );
}

/** The original list: a filter field over the generic list, every thread at the top level. */
function LegacyThreadList({ filter = "active", project, compact, title }: ThreadListProps) {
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

export function sortByActivity(ts: Thread[]) { return [...ts].sort((a, b) => Date.parse(b.updated ?? "") - Date.parse(a.updated ?? "")); }
