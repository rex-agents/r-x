// The thread list (catalog ThreadList) and the selection it shares: the selected thread lives in
// json-render state at /selection/thread, so a list in one panel drives a conversation, details
// or a document in another. Split out of threads.tsx (which re-exports it); stream B owns it.

import { useMemo, useState } from "react";
import { useStateBinding } from "@json-render/react";
import { ago, useThreads, type Thread } from "../app/api";
import { Badge, Heading, List, Stack, TextBlock, TextField } from "../ds/components";
import { AgentMark } from "../ds/signals";
import { STATUS_LOOK, threadLevel, threadStatus } from "../ds/signalsModel";

/** The selected thread: `explicit` when given, else /selection/thread; and its setter. */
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

export function sortByActivity(ts: Thread[]) { return [...ts].sort((a, b) => Date.parse(b.updated ?? "") - Date.parse(a.updated ?? "")); }
