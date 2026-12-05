// Catalog wrappers for the TV components (src/ds/tv.tsx): props from the agent's spec, action
// bindings run through json-render, `open` two-way bound to state, events emitted (press, change)
// so specs can wire on.<event>, and the live sources (threads, live samples, metrics). A
// workspace's slots (render/slots.tsx) redraw a block's regions; they're drawn inside the TV
// shells (cards, rows, tabs, buttons) that register with the focus engine, so the remote still
// reaches them, lifts them and features them in a focus hero. Shelves, lists and tab bars fire the
// per-row events (render/itemEvents.ts); on a TV the pointer is focus, so focus is hover.

import { Children, createContext, useContext, useMemo, type FocusEvent, type ReactNode } from "react";
import { useActions, useBoundProp } from "@json-render/react";
import { statusLabel, threadTone, useLive, useMetrics, useProjects, useThreads, money, type Thread } from "../app/api";
import { useDevice } from "../app/device";
import { useProjectRollup, type ProjectRollup } from "../app/rollup";
import { monogram, threadLevel, threadStatus, type SignalThread } from "../ds/signalsModel";
import {
  TVAlert, TVButton, TVButtonRow, TVCard, TVChart, TVHero, TVList, TVScreen, TVSection, TVShelf, TVStatTile, TVTabBar, TVVoiceHint,
  type TvCardStyle, type TvFeature, type TvItemProps, type TvTone,
} from "../ds/tv";
import { briefSummary, captionFor, projectFeature, projectLine, projectStatus, threadFeature, tintFor, TV_STATUS_WORD, type TvStatus } from "../ds/tvModel";
import { anyItemEvent, itemProps, useItemEvents, type BlockEvents, type FireItem } from "../render/itemEvents";
import { templateOf, useSlot, useTemplate } from "../render/slots";

type Binding = { action: string; params?: Record<string, unknown> };
/** The registry's context; the block's slots come through SlotsContext (useSlot), its per-row events through events. */
type Ctx = { props: Record<string, unknown>; children?: ReactNode; emit: (e: string) => void; bindings?: Record<string, string>; events?: BlockEvents };

const u = <T,>(v: T | null | undefined): T | undefined => (v === null ? undefined : v);
const kids = (c: ReactNode) => Children.toArray(c);

/** True where the app shows a TV design full screen (App.tsx's TV mode). */
export const TvFullScreenContext = createContext(false);

/** A TV item's per-row events. On a TV the pointer is the focus, so focus and blur are the
 *  hover events (a pointer passing over a card doesn't move focus, so it isn't one). */
function tvItemProps(fire: FireItem, row: unknown): TvItemProps {
  const { onPointerEnter: _enter, onPointerLeave: _leave, ...rest } = itemProps(fire, row);
  return { ...rest, onFocus: (_e: FocusEvent) => fire("itemHoverStart", row), onBlur: (_e: FocusEvent) => fire("itemHoverEnd", row) };
}

/** A header slot drawn with $item {title, caption}, the caption following focus. */
function useHeaderSlot(title: string | undefined): ((caption?: string) => ReactNode) | undefined {
  const slot = useSlot("header");
  return useMemo(() => {
    if (slot === undefined) return undefined;
    const tpl = templateOf(slot);
    return (caption?: string) => tpl({ title, caption }, 0);
  }, [slot, title]);
}

function useRun() {
  const { execute } = useActions();
  return (b?: Binding | null) => { if (b) void execute(b as Parameters<typeof execute>[0]); };
}

// ----- Live sources -----

export function filterThreads(ts: Thread[], filter: string | undefined, project?: string): Thread[] {
  const live = ts.filter((t) => !t.archived && (!project || t.project === project));
  switch (filter) {
    case "working": return live.filter((t) => t.status === "running" || t.status === "working");
    case "waiting": return live.filter((t) => t.status === "idle" && t.connected);
    case "all": return ts.filter((t) => !project || t.project === project);
    default: return live;
  }
}

const toneOf = (t: Thread): TvTone => { const x = threadTone(t); return x === "muted" ? "default" : x; };
const iconOf = (t: Thread) => (t.status === "running" || t.status === "working" ? "bolt" : t.status === "idle" && t.connected ? "bell" : t.status === "failed" ? "close" : "chat");
const subOf = (t: Thread) => [t.project?.replace(/^[^/]+\//, ""), t.branch].filter(Boolean).join(" · ") || undefined;

function useThreadSource(on: boolean, filter?: string, project?: string, limit = 12) {
  const { data } = useThreads();
  return useMemo(() => (on && data ? filterThreads(data, filter, project).slice(0, limit) : []), [on, data, filter, project, limit]);
}

/** Project display names by id (the projects API), for "r-x" rather than "p-rx". */
function useProjectNames(): Record<string, string> {
  const { data } = useProjects();
  return useMemo(() => Object.fromEntries((data ?? []).map((p) => [p.id, p.name])), [data]);
}

const projectName = (t: Thread, names: Record<string, string>) => (t.project ? names[t.project] ?? t.project.replace(/^[^/]+\//, "") : undefined);

/** A live thread as an agent card's props: glyph, project, status, activity line, caption, hero feature. */
export function agentCardOf(t: Thread, names: Record<string, string>) {
  const project = projectName(t, names);
  const status = threadStatus(t as SignalThread) as TvStatus;
  const title = t.title || "Untitled thread";
  const line = t.step || (status === "waiting" ? "Waiting on your answer" : TV_STATUS_WORD[status]);
  const desc = (t as { last?: string }).last || t.prompt || undefined;
  const glyph = project ? monogram(project) : undefined;
  return { title, project, glyph, status, line, caption: captionFor(title, line), feature: { ...threadFeature({ title, project, glyph, status, line, desc: desc && desc !== title ? desc : undefined }), threadId: t.id } };
}

/** What a live thread card's item template sees as $item (termui blocks_tv.go tvThreadRow is the same). */
export function tvThreadRow(t: Thread, names: Record<string, string>) {
  const a = agentCardOf(t, names);
  return { id: t.id, threadId: t.id, kind: "thread", title: a.title, project: a.project, glyph: a.glyph, status: a.status, statusWord: TV_STATUS_WORD[a.status], line: a.line, caption: a.caption };
}

/** What a live project card's item template sees as $item (termui tvProjectRow is the same). */
export function tvProjectRow(r: ProjectRollup) {
  const a = projectCardOf(r);
  return { id: r.id, threadId: r.manager?.id, kind: "project", title: a.title, glyph: a.glyph, status: a.status, statusWord: a.feature.statusWord, line: a.line, caption: a.caption,
    working: r.working, waiting: r.waiting, failed: r.failed, total: r.total };
}

/** A project rollup as a project card's props. */
export function projectCardOf(r: ProjectRollup, desc?: string) {
  const glyph = monogram(r.name);
  const line = projectLine(r);
  return { title: r.name, glyph, status: projectStatus(r), line, caption: captionFor(r.name, line), feature: { ...projectFeature({ ...r, glyph, desc }), threadId: r.manager?.id } };
}

function filterProjects(rs: ProjectRollup[], filter: string | undefined): ProjectRollup[] {
  switch (filter) {
    case "working": return rs.filter((r) => r.working > 0);
    case "waiting": return rs.filter((r) => r.waiting > 0 || r.failed > 0);
    case "active": return rs.filter((r) => r.total > 0 || r.manager);
    default: return rs;
  }
}

// ----- Blocks -----

export function TVScreenBlock(p: Ctx) {
  const full = useContext(TvFullScreenContext);
  const tv = useDevice().device === "tv";
  const pr = p.props;
  return (
    <TVScreen label={String(pr.label ?? "TV")} title={u(pr.title as string)} subtitle={u(pr.subtitle as string)} eyebrow={u(pr.eyebrow as string)}
      focusStyle={u(pr.focusStyle as "lift")} backdrop={u(pr.backdrop as "glow")} fullScreen={full} autoFocus={full || tv}
      header={useSlot("header")} headerEnd={useSlot("headerEnd")} backdropArt={useSlot("backdrop")}>{p.children}</TVScreen>
  );
}

type BarAction = { icon: string; label: string; action?: Binding | null };

/** What a tab's template sees as $item. */
const tabRow = (t: { id: string; label: string; icon?: string; badge?: string | number }, i: number, selected: boolean) =>
  ({ id: t.id, index: i, label: t.label, icon: t.icon, badge: t.badge, selected });

export function TVTabBarBlock(p: Ctx) {
  const run = useRun();
  const tabs = (p.props.tabs as { label: string; icon?: string | null; badge?: string | number | null }[]) ?? [];
  const k = kids(p.children);
  const actions = (p.props.actions as BarAction[] | undefined) ?? [];
  const tpl = useTemplate("tab");
  const fire = useItemEvents(p.events);
  const events = anyItemEvent(p.events);
  const defs = tabs.map((t, i) => ({ id: String(i), label: t.label, icon: u(t.icon), badge: u(t.badge), content: k[i] ?? null }));
  return <TVTabBar label={String(p.props.label ?? "Sections")} variant={u(p.props.variant as "glass")} avatar={u(p.props.avatar as string)}
    onChange={(id) => { p.emit("change"); const i = Number(id); if (defs[i]) fire("select", tabRow(defs[i], i, true)); }}
    leading={useSlot("leading")} trailing={useSlot("trailing")}
    renderTab={tpl ? (t, i, sel) => tpl(tabRow(t, i, sel), i) : undefined}
    tabProps={events ? (t, i, sel) => { const row = tabRow(t, i, sel); return { ...tvItemProps(fire, row), onClick: (e: React.MouseEvent) => fire("itemPress", row, e) }; } : undefined}
    actions={actions.map((a) => ({ icon: a.icon, label: a.label, onPress: () => { run(a.action); p.emit("press"); } }))}
    tabs={defs} />;
}

export function TVSectionBlock(p: Ctx) {
  const title = u(p.props.title as string);
  return <TVSection title={title} caption={u(p.props.caption as string)} columns={u(p.props.columns as number)} gap={u(p.props.gap as "normal")}
    renderHeader={useHeaderSlot(title)}>{p.children}</TVSection>;
}

export function TVShelfBlock(p: Ctx) {
  const run = useRun();
  const pr = p.props;
  const source = u(pr.source as "threads" | "projects");
  const size = u(pr.cardSize as "medium");
  const limit = u(pr.limit as number) ?? 12;
  const names = useProjectNames();
  const ts = useThreadSource(source === "threads", u(pr.filter as string), u(pr.project as string), 60);
  const { rollups } = useProjectRollup();
  const projects = useProjects().data;
  const notes = useMemo(() => Object.fromEntries((projects ?? []).map((x) => [x.id, x.notes])), [projects]);
  const style = (u(pr.cardStyle as TvCardStyle) ?? (source === "projects" ? "project-pill" : source === "threads" ? "agent" : undefined));
  const empty = u(pr.empty as string) ?? (source === "projects" ? "No projects yet" : source ? "No agents here right now" : undefined);
  const tpl = useTemplate("item");
  const createSlot = useSlot("create");
  const fire = useItemEvents(p.events);
  const events = anyItemEvent(p.events);
  // A press on a live card: itemPress, then select the thread it stands for (select fires with it).
  const press = (row: { threadId?: string }) => {
    fire("itemPress", row);
    if (row.threadId) { run({ action: "selectThread", params: { threadId: row.threadId } }); fire("select", row); }
    p.emit("press");
  };
  // The card's shell stays (focus, lift, its feature for a focus hero); the template draws its inside.
  const live = (row: { threadId?: string }, i: number) => ({ onPress: () => press(row), content: tpl?.(row, i), itemProps: events ? tvItemProps(fire, row) : undefined });
  let cards: ReactNode = p.children;
  if (source === "threads") {
    // Agent cards are the threads: the lead (global), the project managers (the project cards) and
    // sub-agents (inside their thread) aren't among them, as on the TV artboards.
    const kinds = new Map(ts.map((t) => [t.id, (t as SignalThread).kind]));
    const sub = (t: Thread) => !!t.parent && kinds.has(t.parent) && kinds.get(t.parent) !== "manager" && kinds.get(t.parent) !== "lead";
    const list = (style === "agent" ? ts.filter((t) => { const l = threadLevel(t as SignalThread); return l !== "lead" && l !== "manager" && !sub(t); }) : ts).slice(0, limit);
    cards = list.map((t, i) => style === "agent"
      ? <TVCard key={t.id} style="agent" size={size} {...agentCardOf(t, names)} {...live(tvThreadRow(t, names), i)} />
      : <TVCard key={t.id} title={t.title || "Untitled thread"} subtitle={subOf(t)} status={statusLabel(t)} tone={toneOf(t)} icon={iconOf(t)} size={size} style={style as "lockup"}
          badge={t.cost ? money(t.cost) : undefined} caption={captionFor(t.title || "Untitled thread", t.step)} {...live(tvThreadRow(t, names), i)} />);
  } else if (source === "projects") {
    const list = filterProjects(rollups, u(pr.filter as string)).slice(0, limit);
    const ps = style === "project-tile" ? "project-tile" : "project-pill";
    cards = [
      ...list.map((r, i) => <TVCard key={r.id} style={ps} tint={tintFor(i)} size={size} {...projectCardOf(r, notes[r.id])} {...live(tvProjectRow(r), i)} />),
      ...(pr.create ? [<TVCard key="__create" style="create" title={u(pr.createLabel as string) ?? "New project"} caption="Point a project agent at a repo, folder or tools" content={createSlot}
        onPress={() => { run((pr.createAction as Binding | undefined) ?? { action: "openBlock", params: { block: "Projects", title: "Projects" } }); p.emit("press"); }} />] : []),
    ];
  }
  const title = u(pr.title as string);
  return <TVShelf title={title} caption={u(pr.caption as string)} empty={empty} cards={style} renderHeader={useHeaderSlot(title)} emptyContent={useSlot("empty")}>{cards}</TVShelf>;
}

export function TVCardBlock(p: Ctx) {
  const run = useRun();
  const pr = p.props;
  const style = u(pr.style as TvCardStyle);
  const title = String(pr.title ?? "");
  const status = u(pr.status as string);
  const line = u(pr.line as string);
  const desc = u(pr.description as string);
  const sig = (["provisioning", "working", "idle", "waiting", "failed", "done"] as const).find((s) => s === status);
  const feature: TvFeature | undefined = style === "agent"
    ? threadFeature({ title, project: u(pr.project as string), glyph: u(pr.glyph as string), status: sig, line, desc })
    : style === "project-pill" || style === "project-tile"
      ? { kind: "project", glyph: u(pr.glyph as string), eyebrow: "project agent", title, status: sig, statusWord: sig === "waiting" ? "Needs you" : sig ? TV_STATUS_WORD[sig] : "Project", line, desc, action: sig === "waiting" ? "Decide now" : "Open project" }
      : undefined;
  return (
    <TVCard title={title} subtitle={u(pr.subtitle as string)} icon={u(pr.icon as string)} tone={u(pr.tone as TvTone)} badge={u(pr.badge as string)}
      status={status} progress={u(pr.progress as number)} size={u(pr.size as "medium")} style={style} autoFocus={u(pr.autofocus as boolean)}
      glyph={u(pr.glyph as string)} project={u(pr.project as string)} line={line} tint={u(pr.tint as number)} caption={u(pr.caption as string) ?? (feature ? captionFor(title, line) : undefined)}
      feature={feature} onPress={() => { run(pr.action as Binding | undefined); p.emit("press"); }}
      parts={{ art: useSlot("art"), body: useSlot("body"), overlay: useSlot("overlay"), footer: useSlot("footer") }} />
  );
}

/** A live stat: the latest sample and the trend of the last samples. */
function useLiveStat(kind: string | undefined): { value?: number; trend?: number[] } {
  const live = useLive();
  const { data } = useThreads();
  return useMemo(() => {
    if (!kind) return {};
    if (kind === "threads") return { value: data ? data.filter((t) => !t.archived).length : undefined };
    const key = kind as "working" | "waiting" | "guests" | "load";
    const pts = live.slice(-40).map((x) => x[key]);
    return { value: pts.length ? pts[pts.length - 1] : undefined, trend: pts.length > 1 ? pts : undefined };
  }, [kind, live, data]);
}

export function TVStatTileBlock(p: Ctx) {
  const run = useRun();
  const pr = p.props;
  const liveKind = u(pr.live as string);
  const live = useLiveStat(liveKind);
  const value = liveKind ? (live.value ?? "–") : (pr.value as string | number | undefined) ?? "–";
  const action = pr.action as Binding | undefined;
  return (
    <TVStatTile label={String(pr.label ?? "")} value={value} unit={u(pr.unit as string)} delta={u(pr.delta as string)} tone={u(pr.tone as TvTone)} icon={u(pr.icon as string)}
      trend={live.trend ?? u(pr.trend as number[])} onPress={action ? () => { run(action); p.emit("press"); } : undefined}
      parts={{ label: useSlot("label"), value: useSlot("value"), footer: useSlot("footer"), trend: useSlot("trend") }} />
  );
}

/** Live chart data: turns per day or hour (server metrics) or host load (live samples). */
function useChartSource(src: string | undefined): { labels: string[]; data: number[]; summary?: string } | null {
  const { data: m } = useMetrics();
  const live = useLive();
  return useMemo(() => {
    if (src === "turns14d" && m) { const d = m.days.slice(-14); return { labels: d.map((x) => x.label), data: d.map((x) => x.turns), summary: `${d.reduce((a, x) => a + x.turns, 0)} turns in two weeks` }; }
    if (src === "turns24h" && m) { const h = m.hours.slice(-24); return { labels: h.map((x) => x.label), data: h.map((x) => x.turns), summary: `${h.reduce((a, x) => a + x.turns, 0)} turns in 24 hours` }; }
    if (src === "load") {
      const pts = live.slice(-24);
      const t = (ms: number) => new Date(ms).toLocaleTimeString([], { hour: "2-digit", minute: "2-digit" });
      return { labels: pts.map((x) => t(x.t)), data: pts.map((x) => x.load), summary: "host load, sampled live" };
    }
    return null;
  }, [src, m, live]);
}

export function TVChartBlock(p: Ctx) {
  const pr = p.props;
  const src = useChartSource(u(pr.source as string));
  const labels = src?.labels ?? (pr.labels as string[] | undefined) ?? [];
  const data = src?.data ?? (pr.data as number[] | undefined) ?? [];
  return <TVChart title={String(pr.title ?? "")} kind={u(pr.kind as "bar")} tone={u(pr.tone as TvTone)} unit={u(pr.unit as string)}
    summary={u(pr.summary as string) ?? src?.summary} labels={labels.length === data.length ? labels : data.map((_, i) => labels[i] ?? String(i + 1))} data={data} header={useSlot("header")} />;
}

type ListItem = { id: string; title: string; subtitle?: string | null; value?: string | null; icon?: string | null; tone?: TvTone | null; action?: Binding | null };

export function TVListBlock(p: Ctx) {
  const run = useRun();
  const pr = p.props;
  const live = pr.source === "threads";
  const ts = useThreadSource(live, u(pr.filter as string), undefined, u(pr.limit as number) ?? 8);
  const tpl = useTemplate("item");
  const fire = useItemEvents(p.events);
  const events = anyItemEvent(p.events);
  // $item: a live row is the thread's row (with threadId and its status); else the item as given, without its action.
  const rows = live
    ? ts.map((t) => ({ row: { id: t.id, threadId: t.id, title: t.title || "Untitled thread", subtitle: subOf(t), value: statusLabel(t), icon: iconOf(t), tone: toneOf(t), status: threadStatus(t as SignalThread) },
        act: () => { run({ action: "selectThread", params: { threadId: t.id } }); return true; } }))
    : ((pr.items as ListItem[] | undefined) ?? []).map((it) => ({ row: { id: it.id, title: it.title, subtitle: u(it.subtitle), value: u(it.value), icon: u(it.icon), tone: u(it.tone) },
        act: () => { run(it.action); return false; } }));
  const items = rows.map(({ row, act }, i) => ({
    ...row, tone: row.tone as TvTone | undefined, content: tpl?.(row, i), itemProps: events ? tvItemProps(fire, row) : undefined,
    onPress: () => { fire("itemPress", row); if (act()) fire("select", row); p.emit("press"); },
  }));
  return <TVList title={u(pr.title as string)} items={items} empty={u(pr.empty as string) ?? (live ? "No agents here right now" : undefined)}
    header={useSlot("header")} emptyContent={useSlot("empty")} />;
}

type ButtonDef = { label: string; icon?: string | null; role?: "default" | "primary" | "destructive" | null; waveform?: boolean | null; agent?: boolean | null; action?: Binding | null };

export function TVButtonRowBlock(p: Ctx) {
  const run = useRun();
  const buttons = (p.props.buttons as ButtonDef[] | undefined) ?? [];
  // Its own buttons, then TVButton children (each its own block, with its own slots and events).
  return <TVButtonRow label={String(p.props.label ?? "Actions")} buttons={buttons.map((b) => ({
    label: b.label, icon: u(b.icon), role: u(b.role), waveform: u(b.waveform), agent: u(b.agent), onPress: () => { run(b.action); p.emit("press"); },
  }))}>{kids(p.children).length ? p.children : undefined}</TVButtonRow>;
}

export function TVButtonBlock(p: Ctx) {
  const run = useRun();
  const pr = p.props;
  return <TVButton label={String(pr.label ?? "")} icon={u(pr.icon as string)} role={u(pr.role as "default")} waveform={u(pr.waveform as boolean)} agent={u(pr.agent as boolean)}
    autoFocus={u(pr.autofocus as boolean)} onPress={() => { run(pr.action as Binding | undefined); p.emit("press"); }}>{useSlot("content")}</TVButton>;
}

type AlertDef = { label: string; role?: "default" | "cancel" | "destructive" | null; action?: Binding | null };

export function TVAlertBlock(p: Ctx) {
  const run = useRun();
  const pr = p.props;
  const bound = p.bindings?.open;
  const [open, setOpen] = useBoundProp<boolean>(pr.open as boolean | undefined, bound);
  return (
    <TVAlert title={String(pr.title ?? "")} message={u(pr.message as string)} triggerLabel={u(pr.triggerLabel as string)} triggerIcon={u(pr.triggerIcon as string)}
      triggerRole={u(pr.triggerRole as "default")} open={bound ? !!open : undefined} onOpenChange={(v) => { if (bound) setOpen(v); p.emit("change"); }}
      actions={((pr.actions as AlertDef[] | undefined) ?? []).map((a) => ({ label: a.label, role: u(a.role), onPress: () => run(a.action) }))}
      body={useSlot("body")} trigger={useSlot("trigger")} />
  );
}

/** The brief's counts from the live threads: working, ready for review (idle), waiting, failed (the lead's own thread aside). */
function useBrief(on: boolean): string | undefined {
  const { data } = useThreads();
  return useMemo(() => {
    if (!on || !data) return undefined;
    const c = { working: 0, idle: 0, waiting: 0, failed: 0 };
    for (const t of data) {
      if (t.archived || threadLevel(t as SignalThread) === "lead") continue;
      const s = threadStatus(t as SignalThread);
      if (s === "working" || s === "idle" || s === "waiting" || s === "failed") c[s]++;
    }
    return briefSummary(c);
  }, [on, data]);
}

export function TVHeroBlock(p: Ctx) {
  const run = useRun();
  const pr = p.props;
  const variant = u(pr.variant as "banner" | "focus") ?? "banner";
  const brief = useBrief(pr.source === "brief" && !pr.summary);
  const { rollups } = useProjectRollup();
  const glyphs = useMemo(() => rollups.slice(0, 3).map((r) => monogram(r.name)), [rollups]);
  const askAction = (pr.askAction as Binding | undefined) ?? { action: "openBlock", params: { block: "LeadChat", title: "Your agent" } };
  const featureSlot = useSlot("feature"), actionsSlot = useSlot("actions");
  // The focus variant draws its slots with $item the focused card's feature (no functions), or
  // {title, desc} from the hero's own props until a card is focused.
  const focusParts = useMemo(() => {
    const asItem = (f: TvFeature | undefined) => (f ? stripPress(f) : { title: u(pr.title as string), desc: u(pr.summary as string) });
    return {
      feature: featureSlot !== undefined ? (f: TvFeature | undefined) => templateOf(featureSlot)(asItem(f), 0) : undefined,
      focusActions: actionsSlot !== undefined ? (f: TvFeature) => templateOf(actionsSlot)(asItem(f), 0) : undefined,
    };
  }, [featureSlot, actionsSlot, pr.title, pr.summary]);
  const bannerParts = { art: useSlot("art"), body: useSlot("body"), actions: actionsSlot, pager: useSlot("pager") };
  return (
    <TVHero variant={variant} eyebrow={u(pr.eyebrow as string)} title={u(pr.title as string)} summary={u(pr.summary as string) ?? brief} icon={u(pr.icon as string)}
      tone={u(pr.tone as TvTone)} pages={u(pr.pages as number)} glyphs={pr.icon ? undefined : glyphs}
      parts={variant === "focus" ? focusParts : bannerParts}
      onAsk={() => { run(askAction); p.emit("ask"); }}>
      {variant === "banner" && kids(p.children).length ? p.children : undefined}
    </TVHero>
  );
}

/** A feature as data: what a template's $item reads (the store adds its card's press). */
function stripPress(f: TvFeature & { onPress?: unknown }): TvFeature {
  const { onPress: _press, ...rest } = f;
  return rest;
}

export function TVVoiceHintBlock(p: Ctx) {
  return <TVVoiceHint label={u(p.props.label as string)} placement={u(p.props.placement as "corner")} />;
}
