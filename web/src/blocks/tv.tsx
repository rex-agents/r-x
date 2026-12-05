// Catalog wrappers for the TV components (src/ds/tv.tsx): props from the agent's spec, action
// bindings run through json-render, `open` two-way bound to state, events emitted (press, change)
// so specs can wire on.<event>, and the live sources (threads, live samples, metrics).

import { Children, createContext, useContext, useMemo, type ReactNode } from "react";
import { useActions, useBoundProp } from "@json-render/react";
import { statusLabel, threadTone, useLive, useMetrics, useProjects, useThreads, money, type Thread } from "../app/api";
import { useDevice } from "../app/device";
import { useProjectRollup, type ProjectRollup } from "../app/rollup";
import { monogram, threadLevel, threadStatus, type SignalThread } from "../ds/signalsModel";
import {
  TVAlert, TVButtonRow, TVCard, TVChart, TVHero, TVList, TVScreen, TVSection, TVShelf, TVStatTile, TVTabBar, TVVoiceHint,
  type TvCardStyle, type TvFeature, type TvTone,
} from "../ds/tv";
import { briefSummary, captionFor, projectFeature, projectLine, projectStatus, threadFeature, tintFor, TV_STATUS_WORD, type TvStatus } from "../ds/tvModel";

type Binding = { action: string; params?: Record<string, unknown> };
type Ctx = { props: Record<string, unknown>; children?: ReactNode; emit: (e: string) => void; bindings?: Record<string, string> };

const u = <T,>(v: T | null | undefined): T | undefined => (v === null ? undefined : v);
const kids = (c: ReactNode) => Children.toArray(c);

/** True where the app shows a TV design full screen (App.tsx's TV mode). */
export const TvFullScreenContext = createContext(false);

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
  return { title, project, glyph, status, line, caption: captionFor(title, line), feature: threadFeature({ title, project, glyph, status, line, desc: desc && desc !== title ? desc : undefined }) };
}

/** A project rollup as a project card's props. */
export function projectCardOf(r: ProjectRollup, desc?: string) {
  const glyph = monogram(r.name);
  const line = projectLine(r);
  return { title: r.name, glyph, status: projectStatus(r), line, caption: captionFor(r.name, line), feature: projectFeature({ ...r, glyph, desc }) };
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
      focusStyle={u(pr.focusStyle as "lift")} backdrop={u(pr.backdrop as "glow")} fullScreen={full} autoFocus={full || tv}>{p.children}</TVScreen>
  );
}

type BarAction = { icon: string; label: string; action?: Binding | null };

export function TVTabBarBlock(p: Ctx) {
  const run = useRun();
  const tabs = (p.props.tabs as { label: string; icon?: string | null; badge?: string | number | null }[]) ?? [];
  const k = kids(p.children);
  const actions = (p.props.actions as BarAction[] | undefined) ?? [];
  return <TVTabBar label={String(p.props.label ?? "Sections")} onChange={() => p.emit("change")} variant={u(p.props.variant as "glass")} avatar={u(p.props.avatar as string)}
    actions={actions.map((a) => ({ icon: a.icon, label: a.label, onPress: () => { run(a.action); p.emit("press"); } }))}
    tabs={tabs.map((t, i) => ({ id: String(i), label: t.label, icon: u(t.icon), badge: u(t.badge), content: k[i] ?? null }))} />;
}

export function TVSectionBlock(p: Ctx) {
  return <TVSection title={u(p.props.title as string)} caption={u(p.props.caption as string)} columns={u(p.props.columns as number)} gap={u(p.props.gap as "normal")}>{p.children}</TVSection>;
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
  const select = (threadId?: string) => { if (threadId) run({ action: "selectThread", params: { threadId } }); p.emit("press"); };
  let cards: ReactNode = p.children;
  if (source === "threads") {
    // Agent cards are the threads: the lead (global), the project managers (the project cards) and
    // sub-agents (inside their thread) aren't among them, as on the TV artboards.
    const kinds = new Map(ts.map((t) => [t.id, (t as SignalThread).kind]));
    const sub = (t: Thread) => !!t.parent && kinds.has(t.parent) && kinds.get(t.parent) !== "manager" && kinds.get(t.parent) !== "lead";
    const list = (style === "agent" ? ts.filter((t) => { const l = threadLevel(t as SignalThread); return l !== "lead" && l !== "manager" && !sub(t); }) : ts).slice(0, limit);
    cards = list.map((t) => style === "agent"
      ? <TVCard key={t.id} style="agent" size={size} {...agentCardOf(t, names)} onPress={() => select(t.id)} />
      : <TVCard key={t.id} title={t.title || "Untitled thread"} subtitle={subOf(t)} status={statusLabel(t)} tone={toneOf(t)} icon={iconOf(t)} size={size} style={style as "lockup"}
          badge={t.cost ? money(t.cost) : undefined} caption={captionFor(t.title || "Untitled thread", t.step)} onPress={() => select(t.id)} />);
  } else if (source === "projects") {
    const list = filterProjects(rollups, u(pr.filter as string)).slice(0, limit);
    const ps = style === "project-tile" ? "project-tile" : "project-pill";
    cards = [
      ...list.map((r, i) => <TVCard key={r.id} style={ps} tint={tintFor(i)} size={size} {...projectCardOf(r, notes[r.id])} onPress={() => select(r.manager?.id)} />),
      ...(pr.create ? [<TVCard key="__create" style="create" title={u(pr.createLabel as string) ?? "New project"} caption="Point a project agent at a repo, folder or tools"
        onPress={() => { run((pr.createAction as Binding | undefined) ?? { action: "openBlock", params: { block: "Projects", title: "Projects" } }); p.emit("press"); }} />] : []),
    ];
  }
  return <TVShelf title={u(pr.title as string)} caption={u(pr.caption as string)} empty={empty} cards={style}>{cards}</TVShelf>;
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
      feature={feature} onPress={() => { run(pr.action as Binding | undefined); p.emit("press"); }} />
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
      trend={live.trend ?? u(pr.trend as number[])} onPress={action ? () => { run(action); p.emit("press"); } : undefined} />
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
    summary={u(pr.summary as string) ?? src?.summary} labels={labels.length === data.length ? labels : data.map((_, i) => labels[i] ?? String(i + 1))} data={data} />;
}

type ListItem = { id: string; title: string; subtitle?: string | null; value?: string | null; icon?: string | null; tone?: TvTone | null; action?: Binding | null };

export function TVListBlock(p: Ctx) {
  const run = useRun();
  const pr = p.props;
  const live = pr.source === "threads";
  const ts = useThreadSource(live, u(pr.filter as string), undefined, u(pr.limit as number) ?? 8);
  const items = live
    ? ts.map((t) => ({ id: t.id, title: t.title || "Untitled thread", subtitle: subOf(t), value: statusLabel(t), icon: iconOf(t), tone: toneOf(t), onPress: () => { run({ action: "selectThread", params: { threadId: t.id } }); p.emit("press"); } }))
    : ((pr.items as ListItem[] | undefined) ?? []).map((it) => ({ id: it.id, title: it.title, subtitle: u(it.subtitle), value: u(it.value), icon: u(it.icon), tone: u(it.tone), onPress: () => { run(it.action); p.emit("press"); } }));
  return <TVList title={u(pr.title as string)} items={items} empty={u(pr.empty as string) ?? (live ? "No agents here right now" : undefined)} />;
}

type ButtonDef = { label: string; icon?: string | null; role?: "default" | "primary" | "destructive" | null; waveform?: boolean | null; agent?: boolean | null; action?: Binding | null };

export function TVButtonRowBlock(p: Ctx) {
  const run = useRun();
  const buttons = (p.props.buttons as ButtonDef[] | undefined) ?? [];
  return <TVButtonRow label={String(p.props.label ?? "Actions")} buttons={buttons.map((b) => ({
    label: b.label, icon: u(b.icon), role: u(b.role), waveform: u(b.waveform), agent: u(b.agent), onPress: () => { run(b.action); p.emit("press"); },
  }))} />;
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
      actions={((pr.actions as AlertDef[] | undefined) ?? []).map((a) => ({ label: a.label, role: u(a.role), onPress: () => run(a.action) }))} />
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
  return (
    <TVHero variant={variant} eyebrow={u(pr.eyebrow as string)} title={u(pr.title as string)} summary={u(pr.summary as string) ?? brief} icon={u(pr.icon as string)}
      tone={u(pr.tone as TvTone)} pages={u(pr.pages as number)} glyphs={pr.icon ? undefined : glyphs}
      onAsk={() => { run(askAction); p.emit("ask"); }}>
      {variant === "banner" && kids(p.children).length ? p.children : undefined}
    </TVHero>
  );
}

export function TVVoiceHintBlock(p: Ctx) {
  return <TVVoiceHint label={u(p.props.label as string)} placement={u(p.props.placement as "corner")} />;
}
