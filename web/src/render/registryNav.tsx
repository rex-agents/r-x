// Registry group: how the catalogNav.ts blocks render (blocks/nav.tsx, threadList.tsx,
// files.tsx). Spread into the components in registry.tsx; every key of NAV_BLOCKS needs a
// renderer here (defineRegistry checks that the whole catalog is covered, so a missing one fails
// typecheck). json-render resolves $state expressions and visibility before props arrive.
// Slots need no wiring here (the host puts them in context, render/slots.tsx); blocks with rows
// get `events` ({emit, on}) for the per-row events (render/itemEvents.ts).

import { Children, useState, type ReactNode } from "react";
import { useActions, useBoundProp, useStateBinding } from "@json-render/react";
import type { Components } from "@json-render/react";
import type { catalog } from "./catalog";
import { useThreads } from "../app/api";
import {
  AgentPathView, OptionList, PinnedStrip, Rail, Sidebar, SidebarSection, StatusBar, TabStrip, WorkspaceHeader,
  switchWorkspace, useAgentPath, useLeadThread, useLiveStatus, useProjectItems, useProjectOptions, useThreadOptions,
  useWorkspaceItems, useWorkspaceOptions, type NavItem, type PinnedItem, type StatusItem,
} from "../blocks/nav";
import { ThreadList, useNavQuery, useProjectNames, useSelectedThread } from "../blocks/threadList";
import { FileExplorer, TreeList } from "../blocks/files";
import { useProjectRollup } from "../app/rollup";
import { useApp } from "../app/store";
import { useBuildItems } from "../shell/building";
import { monogram, threadLevel, type SignalStatus } from "../ds/signalsModel";
import type { ListThread, TreeItem } from "../blocks/navModel";
import type { BlockEvents } from "./itemEvents";

type Binding = { action: string; params?: Record<string, unknown> };
type ItemDef = { id?: string | null; label: string; glyph?: string | null; icon?: string | null; status?: SignalStatus | null; badge?: number | null; detail?: string | null; active?: boolean | null; action?: Binding | null };
type RailDef = { source?: "workspaces" | "projects" | null; items?: ItemDef[] | null; variant?: "tiles" | "icons" | null; canAdd?: boolean | null; lead?: boolean | null; label?: string | null };

const n = <T,>(v: T | null | undefined): T | undefined => (v === null ? undefined : v);

/** Whether the threads (and so projects' rollups, the lead, presence) are still loading for the first time. */
function useThreadsLoading() {
  const t = useThreads();
  return t.loading && !t.data;
}

/** Whether the workspaces are still on their way: no copy in this browser and no answer from the server yet. */
function useWorkspacesLoading() {
  return useApp((s) => !s.workspaces.length && !s.sync.online);
}

function useRun() {
  const { execute } = useActions();
  return (b?: Binding | null) => { if (b) void execute(b as Parameters<typeof execute>[0]); };
}

/** The selected project (/selection/project), shared by the PinnedStrip, SidebarSection and Rail. */
function useSelectedProject() {
  const [p, setP] = useStateBinding<string | null>("/selection/project");
  return [p ?? null, (id: string) => setP(p === id ? null : id)] as const;
}

function itemsOf(defs: ItemDef[] | null | undefined, run: (b?: Binding | null) => void): NavItem[] {
  return (defs ?? []).map((d) => ({
    id: d.id ?? d.label, label: d.label, glyph: n(d.glyph), icon: n(d.icon), status: n(d.status), badge: n(d.badge),
    detail: n(d.detail), active: n(d.active), onPress: d.action ? () => run(d.action) : undefined,
  }));
}

function RailBlock({ def, emit, events }: { def: RailDef; emit?: (e: string) => void; events?: BlockEvents }) {
  const run = useRun();
  const ws = useWorkspaceItems();
  const builds = useBuildItems(); // workspaces an agent is making: tiles that open their skeleton
  const [sel, select] = useSelectedProject();
  const projects = useProjectItems(sel, select);
  const threadsLoading = useThreadsLoading(), wsLoading = useWorkspacesLoading();
  const items = def.items ? itemsOf(def.items, run) : def.source === "projects" ? projects : [...ws, ...builds];
  const loading = !def.items && (def.source === "projects" ? threadsLoading : wsLoading);
  const onAdd = def.canAdd ? () => { if (emit) emit("add"); else run({ action: "askAgent", params: { prompt: "Make me a new workspace." } }); } : undefined;
  return <Rail items={items} variant={n(def.variant)} onAdd={onAdd} lead={!!def.lead} label={n(def.label) ?? (def.source === "projects" ? "Projects" : "Workspaces")} events={events} loading={loading} />;
}

function SidebarBlock({ props, children }: { props: Record<string, unknown>; children?: ReactNode }) {
  const run = useRun();
  const [q, setQ] = useNavQuery();
  const acts = (props.actions as { icon: string; label: string; action?: Binding | null }[] | undefined)?.map((a) => ({ icon: a.icon, label: a.label, onPress: a.action ? () => run(a.action) : undefined }));
  const rail = props.rail as RailDef | undefined;
  return (
    <Sidebar title={n(props.title as string)} subtitle={n(props.subtitle as string)} variant={n(props.variant as "large")} actions={acts}
      search={props.search ? { placeholder: String(props.search), value: q, onChange: setQ } : undefined}
      rail={rail ? <RailBlock def={rail} /> : undefined}>
      {children}
    </Sidebar>
  );
}

function SidebarSectionBlock({ props, children, events }: { props: Record<string, unknown>; children?: ReactNode; events?: BlockEvents }) {
  const run = useRun();
  const [sel, select] = useSelectedProject();
  const [thread, setThread] = useSelectedThread();
  const [q] = useNavQuery();
  const projects = useProjectItems(sel, select);
  const lead = useLeadThread();
  const threadsLoading = useThreadsLoading();
  const loading = !props.items && !!props.source && threadsLoading;
  let items: NavItem[];
  let selected: string | null | undefined;
  if (props.items) items = itemsOf(props.items as ItemDef[], run);
  else if (props.source === "lead") {
    items = loading ? [] : [{ id: lead?.id ?? "lead", label: "Lead", icon: "lead", detail: "all context", onPress: () => lead && setThread(lead.id) }];
    selected = lead && thread === lead.id ? lead.id : null;
  } else if (props.source === "projects") { items = projects; selected = sel; }
  else items = [];
  if (q.trim()) items = items.filter((i) => i.label.toLowerCase().includes(q.trim().toLowerCase()));
  return (
    <SidebarSection title={n(props.title as string)} items={items} badge={n(props.badge as "dot")} selected={selected} events={events} loading={loading} loadingRows={props.source === "lead" ? 1 : 3}>
      {children}
    </SidebarSection>
  );
}

function PinnedStripBlock({ props, events }: { props: Record<string, unknown>; events?: BlockEvents }) {
  const run = useRun();
  const { rollups } = useProjectRollup();
  const lead = useLeadThread();
  const [thread, setThread] = useSelectedThread();
  const [sel, select] = useSelectedProject();
  const ts = useThreads().data as ListThread[] | undefined;
  const leadWaiting = (ts ?? []).filter((t) => threadLevel(t) === "lead" && (t.decision || t.needs_input)).length;
  type PinDef = { id?: string | null; kind: PinnedItem["kind"]; name: string; glyph?: string | null; badge?: number | null; status?: SignalStatus | null; action?: Binding | null };
  const items: PinnedItem[] = props.items
    ? (props.items as PinDef[]).map((d) => ({ id: d.id ?? d.name, kind: d.kind, name: d.name, glyph: n(d.glyph), badge: n(d.badge), status: n(d.status), onPress: d.action ? () => run(d.action) : undefined }))
    : [
      { id: "lead", kind: "lead", name: "Lead", badge: leadWaiting, active: !!lead && thread === lead.id, onPress: () => lead && setThread(lead.id) },
      ...rollups.map((r): PinnedItem => ({ id: r.id, kind: "project", name: r.name, glyph: monogram(r.name), badge: r.waiting, active: sel === r.id, onPress: () => select(r.id) })),
    ];
  const loading = useThreadsLoading() && !props.items;
  return <PinnedStrip items={items.slice(0, 8)} size={n(props.size as number)} events={events} loading={loading} />;
}

function TabStripBlock({ props, children, emit, bindings, events }: { props: Record<string, unknown>; children?: ReactNode; emit: (e: string) => void; bindings?: Record<string, string>; events?: BlockEvents }) {
  const tabs = (props.tabs as { id?: string | null; label: string; dirty?: boolean | null; agent?: boolean | null }[]).map((t) => ({ id: t.id ?? t.label, label: t.label, dirty: n(t.dirty), agent: n(t.agent) }));
  const [bound, setBound] = useBoundProp<string>(props.value as string | undefined, bindings?.value);
  const [local, setLocal] = useState<string>();
  const active = (bindings?.value ? bound : local ?? bound) ?? tabs[0]?.id;
  const kids = Children.toArray(children);
  const select = (id: string) => { setLocal(id); if (bindings?.value) setBound(id); emit("change"); };
  const strip = <TabStrip tabs={tabs} active={active} onSelect={select} variant={n(props.variant as "editor")} label={n(props.label as string)} events={events} />;
  if (!kids.length) return strip;
  const i = Math.max(0, tabs.findIndex((t) => t.id === active));
  return <div className="nav-tabset">{strip}<div className="nav-tabs-panel" role="tabpanel" aria-label={tabs[i]?.label}>{kids[i] ?? null}</div></div>;
}

function StatusBarBlock({ props }: { props: Record<string, unknown> }) {
  const live = useLiveStatus();
  const loading = useThreadsLoading();
  const left = props.left as StatusItem[] | undefined;
  return <StatusBar left={!left ? live : props.live ? [...live, ...left] : left} right={(props.right as StatusItem[] | undefined) ?? []} loading={loading && (!left || !!props.live)} />;
}

function AgentPathBlock({ props, events }: { props: Record<string, unknown>; events?: BlockEvents }) {
  const derived = useAgentPath(n(props.thread as string));
  const [, setThread] = useSelectedThread();
  const path = (props.path as { level: "lead"; label: string; status?: SignalStatus; glyph?: string }[] | undefined) ?? derived;
  const loading = useThreadsLoading() && !props.path;
  return <AgentPathView path={path} align={n(props.align as "start")} onPress={props.path ? undefined : (c) => c.id && setThread(c.id)} events={events} loading={loading} />;
}

function WorkspaceHeaderBlock({ props }: { props: Record<string, unknown> }) {
  const run = useRun();
  const [sel, select] = useSelectedProject();
  const [thread] = useSelectedThread();
  const ts = useThreads().data as ListThread[] | undefined;
  const { rollups } = useProjectRollup();
  const names = useProjectNames();
  const t = (ts ?? []).find((x) => x.id === thread);
  const projectId = sel ?? t?.project;
  const switcher = props.switcher === "projects"
    ? { items: rollups.map((r) => ({ id: r.id, label: r.name, glyph: monogram(r.name) })), onSelect: (id: string) => { if (id !== sel) select(id); } }
    : undefined;
  const title = switcher && projectId ? names[projectId] ?? projectId : n(props.title as string);
  const helpers = (ts ?? []).filter((x) => (x.status === "running" || x.status === "working") && (!projectId || x.project === projectId) && threadLevel(x) !== "lead").slice(0, 3).map((x) => x.title || x.id);
  const actions = (props.actions as { label: string; icon?: string; variant?: "default"; action?: Binding }[] | undefined)?.map((a) => ({ label: a.label, icon: a.icon, variant: a.variant, onPress: a.action ? () => run(a.action) : undefined }));
  const search = props.search as { placeholder: string; shortcut?: string } | undefined;
  const loadingThreads = useThreadsLoading();
  const loading = loadingThreads ? { title: !!switcher, subtitle: props.branch === "selected" && !!thread, presence: !!props.presence } : undefined;
  return (
    <WorkspaceHeader loading={loading} variant={n(props.variant as "bar")} title={title} glyph={n(props.glyph as string) ?? (switcher && title ? monogram(title) : undefined)}
      subtitle={props.branch === "selected" ? t?.branch : n(props.subtitle as string)} switcher={switcher}
      search={search ? { ...search, onSubmit: (text) => run({ action: "askAgent", params: { prompt: text } }) } : undefined}
      presence={props.presence ? { helpers, you: n(props.you as string) ?? "Y" } : undefined} actions={actions} />
  );
}

function OptionListBlock({ props, emit, bindings, events }: { props: Record<string, unknown>; emit: (e: string) => void; bindings?: Record<string, string>; events?: BlockEvents }) {
  const ws = useWorkspaceOptions(), projects = useProjectOptions(), threads = useThreadOptions();
  const threadsLoading = useThreadsLoading(), wsLoading = useWorkspacesLoading();
  const loading = !props.items && (props.source === "workspaces" ? wsLoading : props.source === "threads" || props.source === "projects" ? threadsLoading : false);
  const [, setThread] = useSelectedThread();
  const [bound, setBound] = useBoundProp<string | string[]>(props.value as string | string[] | undefined, bindings?.value);
  const [local, setLocal] = useState<string | string[]>();
  const value = (bindings?.value ? bound : local ?? bound) ?? (props.multi ? [] : "");
  const items = (props.items as { id: string; label: string; detail?: string; glyph?: string; status?: SignalStatus }[] | undefined)
    ?? (props.source === "workspaces" ? ws : props.source === "projects" ? projects : props.source === "threads" ? threads : []);
  const pick = (id: string) => {
    let next: string | string[] = id;
    if (props.multi) { const cur = Array.isArray(value) ? value : value ? [value] : []; next = cur.includes(id) ? cur.filter((x) => x !== id) : [...cur, id]; }
    setLocal(next); if (bindings?.value) setBound(next);
    if (!props.items && props.source === "workspaces") switchWorkspace(id);
    if (!props.items && props.source === "threads") setThread(id);
    // select (with /event/item the option) fires from the list itself, after this.
  };
  return (
    <OptionList items={items} title={n(props.title as string)} query={n(props.query as string) ?? ""} selected={Array.isArray(value) ? value : value ? [value] : []}
      multi={!!props.multi} create={n(props.create as string)} onCreate={() => emit("create")} onSelect={pick} loading={loading}
      hints={props.hints ? [{ keys: ["↑", "↓"], label: "move" }, { keys: ["↵"], label: "pick" }, { keys: ["esc"], label: "close" }] : undefined} events={events} />
  );
}

function TreeListBlock({ props, bindings, events }: { props: Record<string, unknown>; bindings?: Record<string, string>; events?: BlockEvents }) {
  const [bound, setBound] = useBoundProp<string>(props.value as string | undefined, bindings?.value);
  const [local, setLocal] = useState<string>();
  const items = props.items as TreeItem[] | undefined;
  const selected = items ? (bindings?.value ? bound : local ?? bound) ?? null : undefined;
  return (
    <TreeList source={n(props.source as "files")} items={items} thread={n(props.thread as string)} variant={n(props.variant as "mono")}
      group={n(props.group as "project")} markers={n(props.markers as boolean)} title={n(props.title as string)} root={n(props.root as string)}
      selected={selected} onSelect={(id) => { setLocal(id); if (bindings?.value) setBound(id); }} events={events} />
  );
}

export const NAV_COMPONENTS = {
  WorkspaceHeader: ({ props }) => <WorkspaceHeaderBlock props={props as Record<string, unknown>} />,
  Rail: ({ props, emit, on }) => <RailBlock def={props as RailDef} emit={on("add").bound ? emit : undefined} events={{ emit, on }} />,
  Sidebar: ({ props, children }) => <SidebarBlock props={props as Record<string, unknown>}>{children}</SidebarBlock>,
  SidebarSection: ({ props, children, emit, on }) => <SidebarSectionBlock props={props as Record<string, unknown>} events={{ emit, on }}>{children}</SidebarSectionBlock>,
  PinnedStrip: ({ props, emit, on }) => <PinnedStripBlock props={props as Record<string, unknown>} events={{ emit, on }} />,
  TabStrip: ({ props, children, emit, on, bindings }) => <TabStripBlock props={props as Record<string, unknown>} emit={emit} bindings={bindings} events={{ emit, on }}>{children}</TabStripBlock>,
  StatusBar: ({ props }) => <StatusBarBlock props={props as Record<string, unknown>} />,
  AgentPath: ({ props, emit, on }) => <AgentPathBlock props={props as Record<string, unknown>} events={{ emit, on }} />,
  ThreadList: ({ props, emit, on }) => <ThreadList filter={n(props.filter)} project={n(props.project)} compact={n(props.compact)} title={n(props.title)}
    variant={n(props.variant)} nest={n(props.nest)} preview={n(props.preview)} search={n(props.search)} events={{ emit, on }} />,
  TreeList: ({ props, emit, on, bindings }) => <TreeListBlock props={props as Record<string, unknown>} bindings={bindings} events={{ emit, on }} />,
  FileExplorer: ({ props, emit, on }) => <FileExplorer thread={n(props.thread)} variant={n(props.variant)} group={n(props.group)} markers={n(props.markers)} filter={n(props.filter)} title={n(props.title)} events={{ emit, on }} />,
  OptionList: ({ props, emit, on, bindings }) => <OptionListBlock props={props as Record<string, unknown>} emit={emit} bindings={bindings} events={{ emit, on }} />,
} satisfies Partial<Components<typeof catalog>>;
