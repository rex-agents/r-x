// Catalog wrappers for the TV components (src/ds/tv.tsx): props from the agent's spec, action
// bindings run through json-render, `open` two-way bound to state, events emitted (press, change)
// so specs can wire on.<event>, and the live sources (threads, live samples, metrics).

import { Children, createContext, useContext, useMemo, type ReactNode } from "react";
import { useActions, useBoundProp } from "@json-render/react";
import { statusLabel, threadTone, useLive, useMetrics, useThreads, money, type Thread } from "../app/api";
import { useDevice } from "../app/device";
import {
  TVAlert, TVButtonRow, TVCard, TVChart, TVHero, TVList, TVScreen, TVSection, TVShelf, TVStatTile, TVTabBar, type TvTone,
} from "../ds/tv";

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

// ----- Blocks -----

export function TVScreenBlock(p: Ctx) {
  const full = useContext(TvFullScreenContext);
  const tv = useDevice().device === "tv";
  return <TVScreen label={String(p.props.label ?? "TV")} title={u(p.props.title as string)} eyebrow={u(p.props.eyebrow as string)} fullScreen={full} autoFocus={full || tv}>{p.children}</TVScreen>;
}

export function TVTabBarBlock(p: Ctx) {
  const tabs = (p.props.tabs as { label: string; icon?: string | null; badge?: string | number | null }[]) ?? [];
  const k = kids(p.children);
  return <TVTabBar label={String(p.props.label ?? "Sections")} onChange={() => p.emit("change")}
    tabs={tabs.map((t, i) => ({ id: String(i), label: t.label, icon: u(t.icon), badge: u(t.badge), content: k[i] ?? null }))} />;
}

export function TVSectionBlock(p: Ctx) {
  return <TVSection title={u(p.props.title as string)} columns={u(p.props.columns as number)}>{p.children}</TVSection>;
}

export function TVShelfBlock(p: Ctx) {
  const run = useRun();
  const live = p.props.source === "threads";
  const size = u(p.props.cardSize as "medium");
  const ts = useThreadSource(live, u(p.props.filter as string), u(p.props.project as string), u(p.props.limit as number) ?? 12);
  const empty = u(p.props.empty as string) ?? (live ? "No agents here right now" : undefined);
  return (
    <TVShelf title={u(p.props.title as string)} empty={empty}>
      {live ? ts.map((t) => (
        <TVCard key={t.id} title={t.title || "Untitled thread"} subtitle={subOf(t)} status={statusLabel(t)} tone={toneOf(t)} icon={iconOf(t)} size={size}
          badge={t.cost ? money(t.cost) : undefined} onPress={() => { run({ action: "selectThread", params: { threadId: t.id } }); p.emit("press"); }} />
      )) : p.children}
    </TVShelf>
  );
}

export function TVCardBlock(p: Ctx) {
  const run = useRun();
  const pr = p.props;
  return (
    <TVCard title={String(pr.title ?? "")} subtitle={u(pr.subtitle as string)} icon={u(pr.icon as string)} tone={u(pr.tone as TvTone)} badge={u(pr.badge as string)}
      status={u(pr.status as string)} progress={u(pr.progress as number)} size={u(pr.size as "medium")} style={u(pr.style as "lockup")} autoFocus={u(pr.autofocus as boolean)}
      onPress={() => { run(pr.action as Binding | undefined); p.emit("press"); }} />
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

type ButtonDef = { label: string; icon?: string | null; role?: "default" | "primary" | "destructive" | null; action?: Binding | null };

export function TVButtonRowBlock(p: Ctx) {
  const run = useRun();
  const buttons = (p.props.buttons as ButtonDef[] | undefined) ?? [];
  return <TVButtonRow label={String(p.props.label ?? "Actions")} buttons={buttons.map((b) => ({ label: b.label, icon: u(b.icon), role: u(b.role), onPress: () => { run(b.action); p.emit("press"); } }))} />;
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

export function TVHeroBlock(p: Ctx) {
  const pr = p.props;
  return <TVHero eyebrow={u(pr.eyebrow as string)} title={String(pr.title ?? "")} summary={u(pr.summary as string)} icon={u(pr.icon as string)} tone={u(pr.tone as TvTone)}>{kids(p.children).length ? p.children : undefined}</TVHero>;
}
