// The workspace's timeline (every version: who changed what, when, with undo, redo, a scrubber
// and restore) and the conversation with your lead agent, which can change the workspace too.

import { noteAskedLead } from "../shell/building";
import { useEffect, useMemo, useRef, useState } from "react";
import { authorName, moveTo, redo, undo, useApp, type Author, type VersionEntry } from "../app/store";
import { postJSON, refreshThreads, useThreads, type Thread } from "../app/api";
import { Badge, Button, Empty, Row, Slider, Spinner, Stack } from "../ds/components";
import { Icon } from "../ds/icons";
import { Slot, useTemplate } from "../render/slots";
import { anyItemEvent, itemProps, useItemEvents, type BlockEvents } from "../render/itemEvents";
import { Conversation, useConvSlots } from "./conversation";
import { Composer, ConversationHeaderView } from "./conversationParts";
import type { ComposerVariant, Density, HeaderVariant } from "./conversationModel";
import "./history.css";

type History = { rev: number; cursor: number; lineage: number[]; entries: VersionEntry[] };

const AUTHOR_ICON: Record<Author, string> = { you: "user", lead: "crown", composer: "sparkle", starter: "grid" };

function ago(iso: string) {
  const s = Math.max(0, (Date.now() - Date.parse(iso)) / 1000);
  if (s < 45) return "just now";
  if (s < 3600) return `${Math.round(s / 60)} min ago`;
  if (s < 86400) return `${Math.round(s / 3600)} h ago`;
  return new Date(iso).toLocaleDateString(undefined, { month: "short", day: "numeric" });
}

function dayOf(iso: string) {
  const d = new Date(iso), today = new Date();
  const y = new Date(); y.setDate(today.getDate() - 1);
  if (d.toDateString() === today.toDateString()) return "Today";
  if (d.toDateString() === y.toDateString()) return "Yesterday";
  return d.toLocaleDateString(undefined, { weekday: "long", month: "short", day: "numeric" });
}

/** What a version changed against its parent, in a few words. */
function changes(e: VersionEntry, parent?: VersionEntry): string[] {
  if (!parent) return [`${e.stats.workspaces} workspace${e.stats.workspaces === 1 ? "" : "s"}, ${e.stats.panels} panels`];
  const out: string[] = [];
  const dp = e.stats.panels - parent.stats.panels;
  if (dp) out.push(`${dp > 0 ? "+" : "−"}${Math.abs(dp)} panel${Math.abs(dp) === 1 ? "" : "s"}`);
  const was = new Set(parent.stats.names ?? []), now = new Set(e.stats.names ?? []);
  for (const n of now) if (!was.has(n)) out.push(`+ ${n}`);
  for (const n of was) if (!now.has(n)) out.push(`− ${n}`);
  if (e.stats.theme !== parent.stats.theme && e.stats.theme) out.push(`theme → ${e.stats.theme}`);
  return out;
}

function useHistory() {
  const rev = useApp((s) => s.sync.rev);
  const [h, setH] = useState<History | null>(null);
  const [err, setErr] = useState<string>();
  useEffect(() => {
    let off = false;
    fetch("/api/next/workspace/history").then((r) => (r.ok ? r.json() : Promise.reject(new Error(r.statusText))))
      .then((x: History) => { if (!off) { setH(x); setErr(undefined); } })
      .catch((e) => !off && setErr((e as Error).message));
    return () => { off = true; };
  }, [rev]);
  return { h, err };
}

/** A version as an item template's $item and the item events' /event/item (the terminal's is the
 *  same, termui/blocks_insights.go). */
export const versionItem = (e: VersionEntry, cursor: number) => ({ v: e.v, label: e.label, by: e.by, who: e.who ?? "", at: e.at, current: e.v === cursor });

export function WorkspaceHistory({ events }: { events?: BlockEvents } = {}) {
  const { h, err } = useHistory();
  const itemTpl = useTemplate("item");
  const fire = useItemEvents(events);
  const pressable = anyItemEvent(events);
  const sync = useApp((s) => s.sync);
  const [busy, setBusy] = useState<number | null>(null);
  const scrubTimer = useRef<number | undefined>(undefined);
  const byV = useMemo(() => new Map((h?.entries ?? []).map((e) => [e.v, e])), [h]);
  const onLine = useMemo(() => new Set(h?.lineage ?? []), [h]);
  const ordered = useMemo(() => [...(h?.entries ?? [])].sort((a, b) => b.v - a.v), [h]);
  const chrono = useMemo(() => [...(h?.entries ?? [])].sort((a, b) => a.v - b.v), [h]);
  const [scrub, setScrub] = useState<number | null>(null);

  if (err) return <Empty>Couldn't load the history: {err}</Empty>;
  if (!h) return <Row justify="center" style={{ padding: 24 }}><Spinner label="Loading history" /></Row>;
  if (!h.entries.length) return <Slot name="empty"><Empty>No versions yet. Every change you, the composer or your lead make to this workspace shows up here, and any of them can be restored.</Empty></Slot>;

  const restore = async (v: number) => { setBusy(v); await moveTo("restore", v); setBusy(null); };
  const idx = chrono.findIndex((e) => e.v === h.cursor);
  const shownIdx = scrub ?? Math.max(0, idx);
  const shown = chrono[shownIdx];
  const tip = h.lineage.at(-1) ?? 0;

  let lastDay = "";
  return (
    <Stack padding={3} gap={3} grow scroll>
      <Slot name="toolbar">
        <Row justify="between">
          <Row gap={1}>
            <Button size="sm" icon="undo" isDisabled={!sync.canUndo} onPress={() => undo()}>Undo</Button>
            <Button size="sm" icon="redo" isDisabled={!sync.canRedo} onPress={() => redo()}>Redo</Button>
          </Row>
          <span className="ds-help">{h.entries.length} version{h.entries.length === 1 ? "" : "s"} · nothing is ever lost</span>
        </Row>
      </Slot>

      {chrono.length > 1 && (
        <div className="hist-scrub">
          <Slider label="Scrub through time" min={0} max={chrono.length - 1} value={shownIdx}
            format={(i) => `v${chrono[i]?.v ?? ""}`}
            onChange={(i) => {
              setScrub(i);
              clearTimeout(scrubTimer.current);
              const v = chrono[i]?.v;
              scrubTimer.current = window.setTimeout(async () => { if (v) await moveTo("restore", v); setScrub(null); }, 260);
            }} />
          {shown && <div className="hist-scrub-label" aria-live="polite"><Icon name={AUTHOR_ICON[shown.by] ?? "dots"} width={14} height={14} /> {shown.label} <span className="ds-help">· {authorName(shown)}, {ago(shown.at)}</span></div>}
        </div>
      )}

      <ol className="hist-list" aria-label="Versions, newest first">
        {ordered.map((e, i) => {
          const day = dayOf(e.at);
          const head = day !== lastDay ? (lastDay = day) : null;
          const current = e.v === h.cursor;
          const branch = onLine.has(e.v) ? null : e.v > tip ? "undone" : "other branch";
          const ch = changes(e, byV.get(e.parent));
          const row = versionItem(e, h.cursor);
          // A version is pressable only when the workspace binds its events (a Restore click stays Restore's).
          const press = pressable ? {
            ...itemProps(fire, row), tabIndex: 0,
            onClick: (ev: React.MouseEvent) => { if (ev.detail < 2 && !(ev.target as HTMLElement).closest("button")) fire("itemPress", row, ev); },
            onKeyDown: (ev: React.KeyboardEvent) => {
              if (ev.target !== ev.currentTarget) return;
              if (ev.key === "Enter") { fire("itemPress", row); fire("itemDoubleClick", row); ev.preventDefault(); }
              else itemProps(fire, row).onKeyDown(ev);
            },
          } : {};
          return (
            <li key={e.v} className="hist-item" data-current={current || undefined} data-branch={branch ? true : undefined} data-by={e.by}>
              {head && <div className="hist-day">{head}</div>}
              <div className="hist-row" {...press}>
                <span className="hist-node" aria-hidden="true"><Icon name={AUTHOR_ICON[e.by] ?? "dots"} width={14} height={14} /></span>
                {itemTpl ? <div className="hist-main">{itemTpl(row, i, e.v)}</div> : <div className="hist-main">
                  <div className="hist-label">{e.label}{current && <Badge tone="accent">now</Badge>}{branch && <Badge>{branch}</Badge>}</div>
                  <div className="hist-meta">{authorName(e)} · <time dateTime={e.at} title={new Date(e.at).toLocaleString()}>{ago(e.at)}</time> · v{e.v}</div>
                  {ch.length > 0 && <div className="hist-changes">{ch.map((c) => <span key={c}>{c}</span>)}</div>}
                </div>}
                {!current && <Button size="sm" variant="ghost" icon="history" isDisabled={busy !== null} onPress={() => restore(e.v)} aria-label={`Restore version ${e.v}: ${e.label}`}>{busy === e.v ? "…" : "Restore"}</Button>}
              </div>
            </li>
          );
        })}
      </ol>
    </Stack>
  );
}

/** Today's lead: the authority's top agent. (Earlier days' leads are "lead.past", read-only.) */
export function leadOf(threads?: Thread[] | null): Thread | undefined {
  return (threads ?? []).filter((t) => t.kind === "lead" && t.status !== "destroyed")
    .sort((a, b) => Date.parse(b.created ?? b.updated ?? "0") - Date.parse(a.created ?? a.updated ?? "0"))[0];
}

/** Message the lead, starting today's lead with it if there isn't one yet. */
export async function sendToLead(text: string) {
  noteAskedLead(); // this screen follows a workspace the lead builds for it (shell/building.ts)
  await postJSON("/api/lead", { text });
  refreshThreads();
}

const LEAD_STARTERS = [
  "How are things going across my projects?",
  "Put a terminal under the editor in my IDE workspace",
  "Make my workspace calmer: a light theme with bigger text",
  "Add a review workspace with the agent map and a conversation",
];

export type LeadChatProps = {
  /** byline (default: "Your agent · Just now" over bordered bubbles), bubbles or channel. */
  density?: Density;
  /** lead (default), another header variant, or none. */
  header?: HeaderVariant | "auto" | "none";
  /** panel (default), another composer variant, or none. */
  composer?: ComposerVariant | "auto" | "none";
  showTools?: boolean;
  /** The element's events, for the per-row ones the conversation's messages fire. */
  events?: BlockEvents;
};

/** The conversation with your lead (Workspace's side panel): a Conversation in byline density
 *  under the lead's header, with the panel composer. Before today's lead exists, the first
 *  message starts it; the workspace's empty slot replaces what it says then (the starters). */
export function LeadChat({ density = "byline", header = "lead", composer = "panel", showTools = false, events }: LeadChatProps = {}) {
  const { data, error } = useThreads();
  const S = useConvSlots();
  const lead = leadOf(data);
  const [busy, setBusy] = useState(false);
  const [draft, setDraft] = useState<string>();
  if (error && !data) return <Empty>Couldn't load threads: {error}</Empty>;
  if (!data) return <Row justify="center" style={{ padding: 24 }}><Spinner label="Finding your lead" /></Row>;
  if (lead) return <Conversation threadId={lead.id} density={density} header={header} composer={composer} showTools={showTools} events={events} />;
  const go = async (t: string) => {
    if (!t.trim() || busy) return;
    setBusy(true);
    try { await sendToLead(t.trim()); } finally { setBusy(false); }
  };
  const cv = composer === "auto" ? "panel" : composer;
  return (
    <div className="conv" data-density={density}>
      {S.header !== undefined ? S.header : header !== "none" && <ConversationHeaderView variant={header === "auto" ? "lead" : header} title="Lead" meta="asleep" />}
      <div className="conv-log ds-scroll">
        <div className="conv-col">
          {S.empty !== undefined ? S.empty : <>
          <p className="conv-lead-text">Your lead works across every project: it starts and steers threads, tells you how things are going, and reshapes this workspace when you ask. Today's lead starts with your first message, and every change it makes can be undone.</p>
          <div className="conv-lead-starters" role="list" aria-label="Things to ask">
            {LEAD_STARTERS.map((s) => <button key={s} role="listitem" type="button" className="conv-lead-starter" disabled={busy} onClick={() => setDraft(s)}>{s}</button>)}
          </div>
          </>}
        </div>
      </div>
      {(S.composer !== undefined || cv !== "none") && <div className="conv-foot" data-variant={cv}>{S.composer !== undefined ? S.composer : <Composer variant={cv === "none" ? "panel" : cv} value={draft} placeholder="Message your agent…" label="Message your lead" onSend={go} />}{S.footer}</div>}
    </div>
  );
}
