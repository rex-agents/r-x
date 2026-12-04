// Agent-made interfaces in a conversation: the specs agents send with `rux ui` (forms, charts,
// tables, diffs; the catalog is internal/rux/uispec/catalog.go, the classic app's renderer
// internal/rux/web/ui.js). They're rendered by json-render with their own catalog and registry
// (separate from the workspace's), each block with its own state, from the design system. Any
// action but setState goes to the agent as the user's answer.

import "./threadui.css";
import {
  Children, Component, createContext, useContext, useEffect, useLayoutEffect, useMemo, useRef, useState,
  type ErrorInfo, type ReactNode,
} from "react";
import { defineCatalog } from "@json-render/core";
import { schema } from "@json-render/react/schema";
import {
  ActionProvider, Renderer, StateProvider, VisibilityProvider, createStateStore, defineRegistry, useBoundProp,
  type StateStore,
} from "@json-render/react";
import {
  Button as AriaButton, Checkbox, CheckboxGroup, Dialog, Heading as AriaHeading, Input, Label, ListBox, ListBoxItem,
  Modal, ModalOverlay, Popover, Radio, RadioGroup, Select as AriaSelect, SelectValue, Switch as AriaSwitch,
  TextArea, TextField as AriaTextField,
} from "react-aria-components";
import { z } from "zod";
import { postJSON, safeURL, statusLabel, type UISpec } from "../app/api";
import { uiState } from "../app/store";
import { BarChart, ChartFrame, LineChart, Sparkline, fmt, type Series } from "../ds/charts";
import { Badge, Button, Tabs } from "../ds/components";
import { Icon } from "../ds/icons";
import { Markdown, ZoomImage } from "./md";

// ---------- helpers ----------

const str = (v: unknown): string => (v == null ? "" : typeof v === "object" ? JSON.stringify(v) : String(v));
const num = (v: unknown, d = 0): number => { const n = Number(v); return Number.isFinite(n) ? n : d; };
const same = (a: unknown, b: unknown) => JSON.stringify(a) === JSON.stringify(b);
const fmtNum = (n: number) => (Math.abs(n) >= 1e6 ? (n / 1e6).toFixed(1) + "M" : Math.abs(n) >= 1e4 ? (n / 1e3).toFixed(1) + "k" : Number.isInteger(n) ? String(n) : n.toFixed(Math.abs(n) < 1 ? 2 : 1));
type DSTone = "default" | "muted" | "accent" | "success" | "warning" | "danger" | "info";
/** uispec's tones (green, warn, error, muted, faint) as the design system's. */
const toneOf = (t: unknown): DSTone | undefined => ({ green: "success", warn: "warning", error: "danger", muted: "muted", faint: "muted" } as Record<string, DSTone>)[str(t)];
/** A uispec status (running, idle, done, failed, waiting, starting...) as a tone. */
const statusTone = (s: unknown): DSTone => ({ running: "accent", working: "accent", idle: "success", done: "success", failed: "danger", lost: "danger", waiting: "warning", starting: "info", provisioning: "info" } as Record<string, DSTone>)[str(s)] ?? "muted";

/** Hrefs a List item or link may have (as the classic app's ui.js): an in-app #/ route, http(s), or a thread's file. */
function safeHref(u: unknown): string | null {
  if (typeof u !== "string" || /[\u0000-\u001f\u007f]/.test(u)) return null;
  return /^#\//.test(u) || /^https?:\/\//i.test(u) || /^\/api\/threads\//.test(u) ? u : null;
}
/** Opens a classic #/ route: a thread's selects it here; anything else opens the classic app. */
function openRoute(href: string) {
  const m = /^#\/t\/([^/?]+)/.exec(href);
  if (m) uiState.set("/selection/thread", decodeURIComponent(m[1]));
  else window.open("/" + href, "_blank", "noopener");
}

// ---------- spec translation: uispec conditions into json-render's ----------

type Cond = unknown;
function negate(c: Cond): Cond {
  if (typeof c === "boolean") return !c;
  if (c && typeof c === "object") {
    const o = c as Record<string, unknown>;
    if (Array.isArray(o.$and)) return { $or: o.$and.map(negate) };
    if (Array.isArray(o.$or)) return { $and: o.$or.map(negate) };
    if ("$state" in o) { const { not, ...rest } = o; return not === true ? rest : { ...rest, not: true }; }
  }
  return false;
}
/** uispec: COND is {"$state", eq|neq}, {"not": COND}, or a list (all). json-render: {"$state", eq|neq, not: true}, $and, $or. */
function cond(c: Cond): Cond {
  if (c == null) return true;
  if (typeof c === "boolean") return c;
  if (Array.isArray(c)) return { $and: c.map(cond) };
  if (typeof c !== "object") return !!c;
  const o = c as Record<string, unknown>;
  if ("$state" in o) return o;
  if (Array.isArray(o.$and)) return { $and: o.$and.map(cond) };
  if (Array.isArray(o.$or)) return { $or: o.$or.map(cond) };
  if ("not" in o) return negate(cond(o.not));
  return true;
}
function props(v: unknown): unknown {
  if (Array.isArray(v)) return v.map(props);
  if (!v || typeof v !== "object") return v;
  const o = v as Record<string, unknown>;
  if ("$cond" in o) return { ...o, $cond: cond(o.$cond), $then: props(o.$then), $else: props(o.$else) };
  if ("$state" in o || "$bindState" in o || "$template" in o) return o;
  return Object.fromEntries(Object.entries(o).map(([k, x]) => [k, props(x)]));
}
const actionsOf = (b: unknown): { action?: string }[] => (Array.isArray(b) ? b : b ? [b as { action?: string }] : []);

/** The spec as json-render reads it: conditions translated, and Buttons that only change state marked (they work after answering). */
export function translateSpec(spec: UISpec) {
  const elements: Record<string, { type: string; props: Record<string, unknown>; children?: string[]; visible?: unknown; on?: unknown }> = {};
  for (const [id, el] of Object.entries(spec.elements ?? {})) {
    if (!el || typeof el !== "object") continue;
    const p = (props(el.props ?? {}) ?? {}) as Record<string, unknown>;
    const on = (el.on && typeof el.on === "object" ? el.on : undefined) as Record<string, unknown> | undefined;
    if (el.type === "Button") {
      const acts = actionsOf(on?.press);
      p.__local = acts.length > 0 && acts.every((a) => a.action === "setState");
      if (!acts.length) p.__default = true;
    }
    elements[id] = {
      type: String(el.type), props: p,
      ...(Array.isArray(el.children) ? { children: el.children.filter((k) => typeof k === "string") } : {}),
      ...(el.visible != null ? { visible: cond(el.visible) } : {}),
      ...(on ? { on } : {}),
    };
  }
  return { root: String(spec.root), elements };
}

// ---------- context: the block's thread, lock, and root (for Graph anchors) ----------

type UICtxValue = { threadId: string; locked: boolean; answer: (action: string, params: unknown) => void; root: React.RefObject<HTMLDivElement | null> };
const UICtx = createContext<UICtxValue>({ threadId: "", locked: false, answer: () => {}, root: { current: null } });
const useUI = () => useContext(UICtx);

class Boundary extends Component<{ label: string; children: ReactNode }, { error?: string }> {
  state: { error?: string } = {};
  static getDerivedStateFromError(e: unknown) { return { error: e instanceof Error ? e.message : String(e) }; }
  componentDidCatch(e: unknown, info: ErrorInfo) { console.warn("rux ui:", this.props.label, e, info.componentStack); }
  render() { return this.state.error ? <div className="tui-err" role="note">{this.props.label}: {this.state.error}</div> : this.props.children; }
}

// ---------- the catalog: one entry per uispec component (props stay loose; the server checks them) ----------

const loose = z.record(z.string(), z.any());
const NAMES = ["Card", "Stack", "Grid", "Tabs", "Heading", "Text", "Badge", "Divider", "Stat", "Meter", "KeyValue", "Table", "List", "AgentLink", "PullRequest",
  "Timeline", "Chart", "Graph", "Choice", "Select", "TextInput", "Toggle", "Button", "Buttons", "Code", "Diff", "Image"] as const;
type Name = (typeof NAMES)[number];
const threadUICatalog = defineCatalog(schema, {
  components: Object.fromEntries(NAMES.map((n) => [n, { props: loose, description: n }])) as Record<Name, { props: typeof loose; description: string }>,
  actions: {},
});

// ---------- layout ----------

function TabsBlock({ labels, children }: { labels: string[]; children: ReactNode }) {
  const kids = Children.toArray(children);
  return <Tabs label="Tabs" tabs={labels.map((l, i) => ({ id: String(i), label: l, content: <div className="tui-tabpanel">{kids[i]}</div> }))} />;
}

// ---------- data ----------

function Stat({ p }: { p: Record<string, any> }) {
  const tr = p.trend != null ? num(p.trend) : null;
  return (
    <div className="tui-stat" role="group" aria-label={str(p.label)}>
      <div className="k">{str(p.label)}</div>
      <div className="v" data-tone={toneOf(p.tone)}>{str(p.value)}</div>
      {(p.sub || tr != null) && (
        <div className="s">
          {tr != null && <span className="trend" data-dir={tr >= 0 ? "up" : "down"}><span aria-hidden="true">{tr >= 0 ? "▲" : "▼"}</span><span className="sr-only">{tr >= 0 ? "up" : "down"}</span> {fmtNum(Math.abs(tr))} </span>}
          {str(p.sub)}
        </div>
      )}
    </div>
  );
}

function MeterBlock({ p }: { p: Record<string, any> }) {
  const max = p.max != null ? num(p.max, 1) : num(p.value) > 1 ? 100 : 1;
  const frac = Math.max(0, Math.min(1, num(p.value) / (max || 1)));
  return (
    <div className="tui-meter" role="meter" aria-label={str(p.label)} aria-valuemin={0} aria-valuemax={100} aria-valuenow={Math.round(frac * 100)}>
      <div className="k"><span>{str(p.label)}</span><span>{Math.round(frac * 100)}%</span></div>
      <div className="bar"><i style={{ width: `${(frac * 100).toFixed(1)}%` }} data-tone={frac > 0.9 ? "danger" : frac > 0.75 ? "warning" : undefined} /></div>
      {p.sub && <div className="s">{str(p.sub)}</div>}
    </div>
  );
}

function TableBlock({ p }: { p: Record<string, any> }) {
  const [all, setAll] = useState(false);
  const cols: { key: string; label?: string; align?: string; mono?: boolean }[] = (Array.isArray(p.columns) ? p.columns : []).map((c: any) => (typeof c === "string" ? { key: c, label: c } : { ...c, key: str(c?.key) }));
  const rows: unknown[] = Array.isArray(p.rows) ? p.rows : [];
  const max = num(p.maxRows, 50);
  const shown = all ? rows : rows.slice(0, max);
  const cell = (r: any, c: { key: string }, i: number) => (Array.isArray(r) ? r[i] : r?.[c.key]);
  return (
    <div className="tui-table-wrap">
      <div className="tui-table-scroll ds-scroll" tabIndex={0} role="region" aria-label="Table">
        <table className="tui-table">
          <thead><tr>{cols.map((c, i) => <th key={i} scope="col" data-align={c.align === "right" ? "right" : undefined}>{str(c.label ?? c.key)}</th>)}</tr></thead>
          <tbody>{shown.map((r, ri) => <tr key={ri}>{cols.map((c, i) => <td key={i} data-align={c.align === "right" ? "right" : undefined} data-mono={c.mono || undefined}>{str(cell(r, c, i))}</td>)}</tr>)}</tbody>
        </table>
      </div>
      {rows.length > max && !all && <button type="button" className="tui-mini" onClick={() => setAll(true)}>Show {rows.length - max} more rows</button>}
    </div>
  );
}

function ListBlock({ p }: { p: Record<string, any> }) {
  const items: any[] = Array.isArray(p.items) ? p.items : [];
  return (
    <ul className="tui-list">
      {items.map((raw, i) => {
        const it = raw && typeof raw === "object" ? raw : { title: str(raw) };
        const href = safeHref(it.href);
        const body = (<>
          {it.status && <span className="ds-text" data-tone={statusTone(it.status)} aria-hidden="true"><span className="ds-dot" data-pulse={it.status === "running" || undefined} /></span>}
          <span className="t"><span className="title">{str(it.title)}</span>{it.sub && <span className="sub">{str(it.sub)}</span>}</span>
          {it.status && <span className="sr-only">{str(it.status)}</span>}
          {it.badge && <Badge>{str(it.badge)}</Badge>}
        </>);
        return (
          <li key={i}>
            {href ? (
              <a className="tui-li" href={href.startsWith("#/") ? `?${href}` : href} target={/^https?:/.test(href) ? "_blank" : undefined} rel="noopener noreferrer"
                onClick={href.startsWith("#/") ? (e) => { e.preventDefault(); openRoute(href); } : undefined}>{body}</a>
            ) : <div className="tui-li">{body}</div>}
          </li>
        );
      })}
    </ul>
  );
}

function KeyValueBlock({ p }: { p: Record<string, any> }) {
  const items: any[] = Array.isArray(p.items) ? p.items : [];
  return <dl className="kv tui-kv">{items.map((it, i) => <div key={i}><dt>{str(it?.key ?? it?.k)}</dt><dd>{str(it?.value ?? it?.v)}</dd></div>)}</dl>;
}

// AgentLink: a live card for another agent's conversation (GET /api/links, batched, refreshed).
type LinkInfo = { ref: string; state: string; kind?: string; thread?: string; sub?: string; title?: string; project?: string; project_name?: string; status?: string; updated?: string; error?: string };
const linkCache = new Map<string, { at: number; info: LinkInfo }>();
let linkWant = new Map<string, ((i: LinkInfo) => void)[]>();
let linkTimer: number | undefined;
function resolveLink(ref: string, fresh = false): Promise<LinkInfo> {
  const c = linkCache.get(ref);
  if (c && !fresh && Date.now() - c.at < 15000) return Promise.resolve(c.info);
  return new Promise((res) => {
    linkWant.set(ref, [...(linkWant.get(ref) ?? []), res]);
    clearTimeout(linkTimer);
    linkTimer = window.setTimeout(async () => {
      const want = linkWant; linkWant = new Map();
      const keys = [...want.keys()];
      let got: LinkInfo[] = [];
      try {
        const r = await fetch("/api/links?" + keys.map((k) => "ref=" + encodeURIComponent(k)).join("&"));
        got = r.ok ? await r.json() : [];
      } catch { /* shown as unknown */ }
      keys.forEach((k, i) => {
        const info = got[i] ?? { ref: k, state: "unknown" };
        linkCache.set(k, { at: Date.now(), info });
        want.get(k)?.forEach((f) => f(info));
      });
    }, 40);
  });
}
function ago(iso?: string) {
  const ms = Date.now() - Date.parse(iso ?? "");
  if (!(ms >= 0)) return "";
  const m = Math.round(ms / 60000);
  return m < 1 ? "just now" : m < 60 ? `${m}m ago` : m < 1440 ? `${Math.round(m / 60)}h ago` : `${Math.round(m / 1440)}d ago`;
}
function AgentLinkBlock({ p }: { p: Record<string, any> }) {
  const ref = str(p.ref);
  const [info, setInfo] = useState<LinkInfo | undefined>(linkCache.get(ref)?.info);
  useEffect(() => {
    let live = true;
    const load = (fresh: boolean) => resolveLink(ref, fresh).then((i) => live && setInfo(i));
    load(false);
    const t = setInterval(() => { if (!document.hidden) load(true); }, 15000);
    return () => { live = false; clearInterval(t); };
  }, [ref]);
  const known = !!info && info.state !== "unknown";
  const dead = known && info!.state !== "ok";
  const title = str(p.title) || info?.title || ref;
  const status = !info ? "…" : !known ? "unknown" : info.state === "missing" ? "not found" : info.state === "archived" ? "archived" : info.thread ? statusLabel({ status: info.status ?? "", connected: true } as any) : info.status ?? "";
  const meta = [info?.project_name || info?.project, info?.title && info.title !== title ? info.title : "", !dead && info?.updated ? ago(info.updated) : ""].filter(Boolean).join(" · ");
  const target = info?.thread;
  const open = () => { if (target && !dead) uiState.set("/selection/thread", target); };
  return (
    <button type="button" className="tui-alink" onClick={open} disabled={!target || dead} aria-label={`Open ${info?.kind ?? "agent"} ${title}${status ? `, ${status}` : ""}`}>
      <span className="h">
        <span className="kind"><Icon name={info?.kind === "lead" ? "crown" : info?.kind === "manager" ? "folder" : "sparkle"} />{info?.kind ?? "agent"}</span>
        <b className="title">{title}</b>
        <Badge tone={dead ? "muted" : statusTone(info?.status)} dot={known && !dead} pulse={info?.status === "running"}>{status}</Badge>
      </span>
      {p.summary && <span className="q">{str(p.summary)}</span>}
      <span className="f"><span className="meta">{meta || (info?.state === "missing" ? info.error || ref : "")}</span>{!dead && target && <span className="open">Open ›</span>}</span>
    </button>
  );
}

// PullRequest: GitHub's state, checks, review and size, fetched by the authority (GET /api/github/pr).
type PRInfo = { repo?: string; number?: number; url?: string; state?: string; title?: string; author?: string; base?: string; head?: string; additions?: number; deletions?: number; files?: number;
  checks?: { passing?: number; failing?: number; pending?: number; skipped?: number; failed?: string[] }; review?: string; mergeable?: string; updated?: string; error?: string };
function PullRequestBlock({ p }: { p: Record<string, any> }) {
  const { threadId } = useUI();
  const m = typeof p.url === "string" ? p.url.match(/^https?:\/\/(?:www\.)?github\.com\/([A-Za-z0-9][A-Za-z0-9-]*)\/([A-Za-z0-9._-]+)\/pull\/(\d+)/) : null;
  const repo = m ? `${m[1]}/${m[2]}` : str(p.repo).replace(/#\d+$/, "");
  const n = m ? +m[3] : Math.floor(num(p.number, +(str(p.repo).match(/#(\d+)$/)?.[1] ?? 0)));
  const ok = /^[A-Za-z0-9][A-Za-z0-9-]*\/[A-Za-z0-9._-]+$/.test(repo) && n > 0;
  const [pr, setPR] = useState<PRInfo>();
  useEffect(() => {
    if (!ok) return;
    let live = true;
    const q = new URLSearchParams({ repo, number: String(n) });
    if (threadId) q.set("thread", threadId);
    fetch("/api/github/pr?" + q).then((r) => (r.ok ? r.json() : Promise.reject(new Error(String(r.status)))))
      .then((x: PRInfo) => live && setPR(x)).catch(() => live && setPR({ error: "couldn't ask the authority" }));
    return () => { live = false; };
  }, [repo, n, ok, threadId]);
  if (!ok) return <div className="tui-err">PullRequest needs repo and number, or url</div>;
  const url = `https://github.com/${repo}/pull/${n}`;
  const st = pr?.state ?? "";
  const ch = pr?.checks;
  return (
    <a className="tui-pr" data-state={st || undefined} href={url} target="_blank" rel="noopener noreferrer">
      <span className="h"><Icon name="code" /><span className="repo">{repo} <b>#{n}</b></span><Badge tone={st === "open" ? "success" : st === "merged" ? "accent" : st === "closed" ? "danger" : "muted"}>{!pr ? "…" : st || "GitHub"}</Badge></span>
      {pr?.title && <span className="title">{pr.title}</span>}
      {st && (
        <span className="meta">
          {pr?.author && <span>{pr.author}</span>}
          {(pr?.base || pr?.head) && <span className="br"><code>{pr.base}</code> ← <code>{pr.head}</code></span>}
          {(pr?.additions || pr?.deletions || pr?.files) ? <span><span className="add">+{pr.additions ?? 0}</span> <span className="del">−{pr.deletions ?? 0}</span> · {pr.files ?? 0} file{pr.files === 1 ? "" : "s"}</span> : null}
        </span>
      )}
      {ch && (
        <span className="chips">
          <Badge tone="success">✓ {ch.passing ?? 0}</Badge>
          {!!ch.failing && <Badge tone="danger">✗ {ch.failing}</Badge>}
          {!!ch.pending && <Badge tone="warning">◌ {ch.pending}</Badge>}
          {pr?.review === "approved" && <Badge tone="success">approved</Badge>}
          {pr?.review === "changes_requested" && <Badge tone="danger">changes requested</Badge>}
          {pr?.review === "review_required" && <Badge tone="warning">review required</Badge>}
          {pr?.mergeable === "conflicts" && <Badge tone="danger">conflicts</Badge>}
        </span>
      )}
      {pr?.error && !st && <span className="why">{pr.error}</span>}
      <span className="f"><span>{pr?.updated ? `updated ${ago(pr.updated)}` : url.replace(/^https:\/\//, "")}</span><span className="open">Open on GitHub ↗</span></span>
    </a>
  );
}

function TimelineBlock({ p }: { p: Record<string, any> }) {
  const toTime = (v: unknown) => (typeof v === "number" ? v : Date.parse(str(v)));
  const items = (Array.isArray(p.items) ? p.items : []).map((it: any) => ({ ...it, s: toTime(it?.start), e: it?.end != null ? toTime(it.end) : Date.now() })).filter((it: any) => Number.isFinite(it.s));
  if (!items.length) return <div className="tui-faint">No items</div>;
  const from = p.from != null ? toTime(p.from) : Math.min(...items.map((i: any) => i.s));
  let to = p.to != null ? toTime(p.to) : Math.max(...items.map((i: any) => i.e));
  if (!(to > from)) to = from + 60e3;
  const span = to - from, pct = (t: number) => Math.max(0, Math.min(100, ((t - from) / span) * 100));
  const fmtT = (ms: number) => { const d = new Date(ms); return span > 2 * 86400e3 ? d.toLocaleDateString([], { month: "short", day: "numeric" }) : d.toLocaleTimeString([], span < 600e3 ? { minute: "2-digit", second: "2-digit" } : { hour: "numeric", minute: "2-digit" }); };
  const lanes = [...new Set(items.map((i: any) => str(i.lane ?? i.label)))];
  const now = Date.now();
  return (
    <div className="tui-tl" role="list" aria-label="Timeline">
      {lanes.map((lane) => (
        <div className="row" role="listitem" key={lane}>
          <div className="lane" title={lane}>{lane}</div>
          <div className="track">
            {items.filter((i: any) => str(i.lane ?? i.label) === lane).map((it: any, k: number) => {
              const l = pct(it.s), w = Math.max(0.6, pct(it.e) - l);
              const label = `${str(it.label)}: ${fmtT(it.s)} to ${fmtT(it.e)}${it.status ? `, ${it.status}` : ""}`;
              return <div key={k} className="bar" data-tone={statusTone(it.status)} data-live={it.status === "running" || undefined} style={{ left: `${l}%`, width: `${w}%` }} title={label} aria-label={label} role="img" />;
            })}
            {now > from && now < to && <div className="now" style={{ left: `${pct(now)}%` }} aria-hidden="true" />}
          </div>
        </div>
      ))}
      <div className="axis" aria-hidden="true">{[0, 0.25, 0.5, 0.75, 1].map((f) => <span key={f}>{fmtT(from + span * f)}</span>)}</div>
    </div>
  );
}

// ---------- charts ----------

/** Grouped or stacked bars for several series (charts.tsx's BarChart draws one). */
function MultiBars({ labels, series, stacked, height = 180, unit, title }: { labels: string[]; series: Series[]; stacked: boolean; height?: number; unit?: string; title?: string }) {
  const ref = useRef<HTMLDivElement>(null);
  const [w, setW] = useState(0);
  const [hover, setHover] = useState<number | null>(null);
  useEffect(() => {
    const el = ref.current; if (!el) return;
    const ro = new ResizeObserver(([e]) => setW(Math.round(e.contentRect.width)));
    ro.observe(el); return () => ro.disconnect();
  }, []);
  const n = labels.length;
  const pad = { l: 36, r: 8, t: 10, b: 22 };
  const totals = labels.map((_, i) => (stacked ? series.reduce((a, s) => a + (s.data[i] ?? 0), 0) : Math.max(0, ...series.map((s) => s.data[i] ?? 0))));
  const top = Math.max(1, ...totals) * 1.08;
  const iw = Math.max(10, w - pad.l - pad.r), ih = height - pad.t - pad.b;
  const band = iw / Math.max(1, n);
  const groupW = Math.max(3, Math.min(48, band * 0.78));
  const Y = (v: number) => pad.t + ih - (v / top) * ih;
  const xEvery = Math.max(1, Math.ceil(n / Math.max(2, Math.floor(iw / 56))));
  return (
    <ChartFrame title={title ?? (stacked ? "Stacked bars" : "Bars")} labels={labels} series={series} unit={unit}>
      <div ref={ref} className="viz-plot" style={{ height, position: "relative" }} tabIndex={0} role="group" aria-label={`${title ?? "Bar chart"}. Use left and right arrows to read values.`}
        onKeyDown={(e) => {
          if (e.key === "ArrowRight") { e.preventDefault(); setHover((h) => Math.min(n - 1, (h ?? -1) + 1)); }
          else if (e.key === "ArrowLeft") { e.preventDefault(); setHover((h) => Math.max(0, (h ?? n) - 1)); }
          else if (e.key === "Escape") setHover(null);
        }} onBlur={() => setHover(null)} onMouseLeave={() => setHover(null)}>
        {w > 0 && (
          <svg width={w} height={height} aria-hidden="true">
            {[0, 0.5, 1].map((f) => <g key={f}><line className="viz-grid" x1={pad.l} x2={w - pad.r} y1={Y(top * f / 1.08)} y2={Y(top * f / 1.08)} /><text className="viz-axis" x={pad.l - 6} y={Y(top * f / 1.08) + 3} textAnchor="end">{fmt(top * f / 1.08, unit)}</text></g>)}
            {labels.map((l, i) => {
              const x0 = pad.l + i * band + (band - groupW) / 2;
              let base = 0;
              return (
                <g key={i} onMouseEnter={() => setHover(i)} opacity={hover === null || hover === i ? 1 : 0.55}>
                  <rect x={pad.l + i * band} y={pad.t} width={band} height={ih} fill="transparent" />
                  {series.map((s, k) => {
                    const v = s.data[i] ?? 0;
                    const bw = stacked ? groupW : Math.max(1.5, groupW / series.length - 2);
                    const x = stacked ? x0 : x0 + k * (groupW / series.length);
                    const y1 = Y(stacked ? base + v : v), y0 = Y(stacked ? base : 0);
                    base += v;
                    return <rect key={k} x={x} y={y1} width={bw} height={Math.max(0, y0 - y1 - (stacked ? 1 : 0))} rx={Math.min(3, bw / 2)} fill={`var(--series-${(k % 8) + 1})`} />;
                  })}
                  {i % xEvery === 0 && <text className="viz-axis" x={pad.l + i * band + band / 2} y={height - 6} textAnchor="middle">{l}</text>}
                </g>
              );
            })}
          </svg>
        )}
        {hover !== null && w > 0 && (
          <div className="viz-tip" style={pad.l + hover * band > w * 0.62 ? { right: w - (pad.l + hover * band) + 8 } : { left: pad.l + (hover + 1) * band + 8 }} aria-hidden="true">
            <div className="viz-tip-label">{labels[hover]}</div>
            {series.map((s, k) => <div key={k} className="viz-tip-row"><span className="sw" style={{ background: `var(--series-${(k % 8) + 1})` }} />{s.name}<b>{fmt(s.data[hover] ?? 0, unit)}</b></div>)}
          </div>
        )}
        <div className="sr-only" aria-live="polite">{hover !== null ? `${labels[hover]}: ${series.map((s) => `${s.name} ${fmt(s.data[hover] ?? 0, unit)}`).join(", ")}` : ""}</div>
      </div>
    </ChartFrame>
  );
}

function ChartBlock({ p }: { p: Record<string, any> }) {
  const kind = str(p.kind) || "line";
  const series: Series[] = (Array.isArray(p.series) ? p.series : []).slice(0, 8).map((s: any, i: number) => ({
    name: str(s?.name) || (i ? `Series ${i + 1}` : "Value"),
    data: (Array.isArray(s?.data) ? s.data : []).map((d: any) => num(d && typeof d === "object" ? d.y : d)),
  }));
  const n = Math.max(0, ...series.map((s) => s.data.length));
  if (!n) return <div className="tui-faint">No data</div>;
  const labels: string[] = Array.from({ length: n }, (_, i) => (Array.isArray(p.labels) && p.labels[i] != null ? str(p.labels[i]) : String(i + 1)));
  const unit = p.yUnit ? str(p.yUnit) : undefined;
  const height = Math.max(80, Math.min(400, num(p.height, 180)));
  const title = p.yLabel ? str(p.yLabel) : undefined;
  let body: ReactNode;
  if (kind === "sparkline") body = <Sparkline data={series[0].data} height={40} />;
  else if (kind === "bar" && series.length === 1) body = <BarChart labels={labels} series={series} unit={unit} height={height} title={title ?? series[0].name} />;
  else if (kind === "bar" || kind === "stackedBar") body = <MultiBars labels={labels} series={series} stacked={kind === "stackedBar"} unit={unit} height={height} title={title} />;
  else body = <LineChart labels={labels} series={series} unit={unit} height={height} area={kind === "area"} max={p.max != null ? num(p.max) : undefined} title={title ?? (series.length === 1 ? series[0].name : undefined)} />;
  return <div className="tui-chart">{body}{p.xLabel && <div className="tui-axis-label">{str(p.xLabel)}</div>}</div>;
}

// Graph: nodes in columns (from "col" or the edges, left to right), edges drawn between them.
function GraphBlock({ p }: { p: Record<string, any> }) {
  const { root } = useUI();
  const nodes: any[] = (Array.isArray(p.nodes) ? p.nodes : []).filter((n: any) => n && n.id != null);
  const edges: any[] = (Array.isArray(p.edges) ? p.edges : []).filter((e: any) => e && e.from != null && e.to != null);
  const col = useMemo(() => {
    const c = new Map<string, number>();
    const ids = nodes.map((n) => str(n.id));
    for (const n of nodes) if (n.col != null) c.set(str(n.id), num(n.col));
    for (let pass = 0; pass < ids.length; pass++) {
      let changed = false;
      for (const id of ids) if (!c.has(id) && !edges.some((e) => str(e.to) === id)) { c.set(id, 0); changed = true; }
      for (const e of edges) {
        const f = c.get(str(e.from));
        if (f != null && nodes.find((n) => str(n.id) === str(e.to))?.col == null && (c.get(str(e.to)) ?? -1) < f + 1 && f + 1 < ids.length) { c.set(str(e.to), f + 1); changed = true; }
      }
      if (!changed) break;
    }
    for (const id of ids) if (!c.has(id)) c.set(id, 0);
    return c;
  }, [JSON.stringify(p.nodes), JSON.stringify(p.edges)]); // eslint-disable-line react-hooks/exhaustive-deps
  const ncols = Math.max(0, ...col.values()) + 1;
  const wrap = useRef<HTMLDivElement>(null);
  const boxes = useRef(new Map<string, HTMLElement>());
  const [paths, setPaths] = useState<{ d: string; live?: boolean; dashed?: boolean; label?: string; lx: number; ly: number }[]>([]);
  useLayoutEffect(() => {
    const el = wrap.current; if (!el) return;
    const draw = () => {
      const wr = el.getBoundingClientRect();
      const out: typeof paths = [];
      for (const e of edges) {
        const a = boxes.current.get(str(e.from)), b = boxes.current.get(str(e.to));
        if (!a || !b) continue;
        const ra = a.getBoundingClientRect(), rb = b.getBoundingClientRect();
        const back = rb.left < ra.right;
        let x1 = ra.right - wr.left, y1 = ra.top + ra.height / 2 - wr.top, x2 = rb.left - wr.left, y2 = rb.top + rb.height / 2 - wr.top;
        if (back) { x1 = ra.left + ra.width / 2 - wr.left; y1 = ra.bottom - wr.top; x2 = rb.left + rb.width / 2 - wr.left; y2 = rb.top - wr.top; }
        const dx = Math.max(24, Math.abs(x2 - x1) / 2);
        const d = back ? `M${x1},${y1} C${x1},${y1 + 20} ${x2},${y2 - 20} ${x2},${y2}` : `M${x1},${y1} C${x1 + dx},${y1} ${x2 - dx},${y2} ${x2},${y2}`;
        out.push({ d, live: !!e.live, dashed: !!e.dashed, label: e.label ? str(e.label) : undefined, lx: (x1 + x2) / 2, ly: (y1 + y2) / 2 - 5 });
      }
      setPaths(out);
    };
    draw();
    const ro = new ResizeObserver(draw);
    ro.observe(el);
    return () => ro.disconnect();
  }, [col]); // eslint-disable-line react-hooks/exhaustive-deps
  const go = (anchor: string) => {
    const t = [...(root.current?.querySelectorAll<HTMLElement>("[data-anchor]") ?? [])].find((x) => x.dataset.anchor === anchor);
    if (!t) return;
    t.scrollIntoView({ behavior: "smooth", block: "start" });
    t.classList.remove("tui-flash"); void t.offsetWidth; t.classList.add("tui-flash");
    t.focus({ preventScroll: true });
  };
  return (
    <div className="tui-graph" ref={wrap} style={{ gridTemplateColumns: `repeat(${ncols}, minmax(0, 1fr))` }} role="list" aria-label={`Graph of ${nodes.length} nodes`}>
      <svg aria-hidden="true">
        {paths.map((pp, i) => <g key={i}><path d={pp.d} className="ln" data-live={pp.live || undefined} data-dashed={pp.dashed || undefined} />{pp.label && <text x={pp.lx} y={pp.ly} textAnchor="middle" className="gl">{pp.label}</text>}</g>)}
      </svg>
      {Array.from({ length: ncols }, (_, c) => (
        <div className="col" key={c}>
          {nodes.filter((n) => col.get(str(n.id)) === c).map((n) => {
            const anchor = n.anchor != null ? str(n.anchor) : "";
            const out = edges.filter((e) => str(e.from) === str(n.id)).map((e) => str(nodes.find((x) => str(x.id) === str(e.to))?.label ?? e.to));
            const label = `${str(n.label ?? n.id)}${n.status ? `, ${n.status}` : ""}${n.sub ? `, ${str(n.sub)}` : ""}${out.length ? `; leads to ${out.join(", ")}` : ""}`;
            const inner = (<>
              <span className="n">
                {n.status && <span className="ds-text" data-tone={statusTone(n.status)} aria-hidden="true"><span className="ds-dot" data-pulse={n.status === "running" || undefined} /></span>}
                <span className="l">{str(n.label ?? n.id)}</span>
                {n.badge && <span className="b">{str(n.badge)}</span>}
              </span>
              {n.sub && <span className="s">{str(n.sub)}</span>}
            </>);
            const refFn = (el: HTMLElement | null) => { if (el) boxes.current.set(str(n.id), el); else boxes.current.delete(str(n.id)); };
            return anchor
              ? <button key={str(n.id)} ref={refFn} type="button" role="listitem" className="tui-gnode" data-tone={statusTone(n.status)} data-link aria-label={`${label}. Show its card.`} onClick={() => go(anchor)}>{inner}</button>
              : <div key={str(n.id)} ref={refFn} role="listitem" className="tui-gnode" data-tone={statusTone(n.status)} aria-label={label}>{inner}</div>;
          })}
        </div>
      ))}
    </div>
  );
}

// ---------- inputs ----------

type Opt = { value: unknown; label: string; description?: string };
const optionsOf = (o: unknown): Opt[] => (Array.isArray(o) ? o : []).map((x: any) => (x && typeof x === "object" ? { value: x.value ?? x.label, label: str(x.label ?? x.value), description: x.description ? str(x.description) : undefined } : { value: x, label: str(x) }));

function ChoiceBlock({ p, bindings, emit }: { p: Record<string, any>; bindings?: Record<string, string>; emit: (e: string) => void }) {
  const { locked } = useUI();
  const [value, setValue] = useBoundProp<unknown>(p.value, bindings?.value);
  const opts = optionsOf(p.options);
  const label = p.label ? str(p.label) : undefined;
  const body = (o: Opt, mark: ReactNode) => (<>{mark}<span className="txt"><span>{o.label}</span>{o.description && <span className="d">{o.description}</span>}</span></>);
  if (p.multiple) {
    const cur = Array.isArray(value) ? value : [];
    const sel = opts.map((o, i) => (cur.some((x) => same(x, o.value)) ? String(i) : "")).filter(Boolean);
    return (
      <CheckboxGroup className="tui-choice" value={sel} isDisabled={locked} aria-label={label ? undefined : "Choose any"}
        onChange={(ks) => { setValue(opts.filter((_, i) => ks.includes(String(i))).map((o) => o.value)); emit("change"); }}>
        {label && <Label className="ds-label">{label}</Label>}
        {opts.map((o, i) => <Checkbox key={i} value={String(i)} className="tui-opt">{({ isSelected }) => body(o, <span className="mk box" data-on={isSelected || undefined} aria-hidden="true">{isSelected && <Icon name="check" />}</span>)}</Checkbox>)}
      </CheckboxGroup>
    );
  }
  const idx = opts.findIndex((o) => same(o.value, value));
  return (
    <RadioGroup className="tui-choice" value={idx >= 0 ? String(idx) : null} isDisabled={locked} aria-label={label ? undefined : "Choose one"}
      onChange={(k) => { setValue(opts[Number(k)]?.value ?? null); emit("change"); }}>
      {label && <Label className="ds-label">{label}</Label>}
      {opts.map((o, i) => <Radio key={i} value={String(i)} className="tui-opt">{({ isSelected }) => body(o, <span className="mk dot" data-on={isSelected || undefined} aria-hidden="true" />)}</Radio>)}
    </RadioGroup>
  );
}

function SelectBlock({ p, bindings, emit }: { p: Record<string, any>; bindings?: Record<string, string>; emit: (e: string) => void }) {
  const { locked } = useUI();
  const [value, setValue] = useBoundProp<unknown>(p.value, bindings?.value);
  const opts = optionsOf(p.options);
  const idx = opts.findIndex((o) => same(o.value, value));
  return (
    <AriaSelect className="ds-field" selectedKey={idx >= 0 ? String(idx) : null} isDisabled={locked} placeholder={str(p.placeholder) || "Choose…"}
      aria-label={p.label ? undefined : str(p.placeholder) || "Choose"} onSelectionChange={(k) => { setValue(k == null ? null : opts[Number(k)]?.value ?? null); emit("change"); }}>
      {p.label && <Label className="ds-label">{str(p.label)}</Label>}
      <AriaButton className="ds-button ds-select-button"><SelectValue /><Icon name="chevronDown" /></AriaButton>
      <Popover className="ds-popover" offset={4}>
        <ListBox className="ds-listbox">
          {opts.map((o, i) => <ListBoxItem key={i} id={String(i)} className="ds-option" textValue={o.label}><span>{o.label}</span>{o.description && <span className="ds-help" style={{ marginLeft: "auto" }}>{o.description}</span>}</ListBoxItem>)}
        </ListBox>
      </Popover>
    </AriaSelect>
  );
}

function TextInputBlock({ p, bindings, emit }: { p: Record<string, any>; bindings?: Record<string, string>; emit: (e: string) => void }) {
  const { locked } = useUI();
  const [value, setValue] = useBoundProp<string>(p.value == null ? "" : str(p.value), bindings?.value);
  const label = str(p.label);
  return (
    <AriaTextField className="ds-field" value={value ?? ""} onChange={(v) => { setValue(v); emit("change"); }} isDisabled={locked} aria-label={label ? undefined : str(p.placeholder) || "Answer"}>
      {label && <Label className="ds-label">{label}</Label>}
      {p.multiline ? <TextArea className="ds-textarea" placeholder={str(p.placeholder)} rows={Math.max(2, Math.min(20, num(p.rows, 4)))} /> : <Input className="ds-input" placeholder={str(p.placeholder)} />}
    </AriaTextField>
  );
}

function ToggleBlock({ p, bindings, emit }: { p: Record<string, any>; bindings?: Record<string, string>; emit: (e: string) => void }) {
  const { locked } = useUI();
  const [value, setValue] = useBoundProp<boolean>(!!p.value, bindings?.value);
  return (
    <AriaSwitch className="ds-switch" isSelected={!!value} isDisabled={locked} onChange={(v) => { setValue(v); emit("change"); }}>
      <span className="track" aria-hidden="true" />{str(p.label) || "Toggle"}
    </AriaSwitch>
  );
}

function ButtonBlock({ p, emit }: { p: Record<string, any>; emit: (e: string) => void }) {
  const { locked, answer } = useUI();
  const variant = p.variant === "primary" ? "primary" : p.variant === "danger" ? "danger" : "default";
  const press = () => (p.__default ? answer(p.action ? str(p.action) : "submit", p.params ?? null) : emit("press"));
  return <Button variant={variant} isDisabled={locked && !p.__local} onPress={press}>{str(p.label) || "OK"}</Button>;
}

// ---------- code and diffs ----------

const KW = new Set(("break case catch class const continue default defer delete do else enum export extends false finally for from func function go goto if import in instanceof interface let map new nil null package private protected public range return select static struct super switch this throw true try type typeof undefined var void while with yield async await def elif except lambda pass raise None True False self fn impl mut pub use mod match trait where loop crate as not and or is end then local require module begin rescue unless until echo fi esac done").split(" "));
const HASH_COMMENT = /^(py|python|rb|ruby|sh|bash|zsh|shell|yaml|yml|toml|make|makefile|dockerfile|r|pl|perl|conf|ini|nix|cmake)$/i;
const langOf = (name: string) => { const m = /\.([a-z0-9]+)$/i.exec(name || ""); return m ? m[1].toLowerCase() : /(^|\/)(Makefile|Dockerfile)$/.test(name || "") ? "make" : ""; };
/** A small, generic tokenizer (as ui.js's): comments, strings, numbers, keywords, calls. */
function highlight(line: string, lang: string, st: { block?: boolean }): ReactNode[] {
  if (/^(md|markdown|txt|text|diff|patch|csv|log)$/i.test(lang)) return [line];
  const out: ReactNode[] = [];
  let i = 0, buf = "", k = 0;
  const flush = () => { if (buf) { out.push(buf); buf = ""; } };
  const push = (cls: string, text: string) => { flush(); out.push(<span key={k++} className={cls}>{text}</span>); };
  const hash = HASH_COMMENT.test(lang);
  while (i < line.length) {
    if (st.block) { const e = line.indexOf("*/", i); const end = e < 0 ? line.length : e + 2; push("tk-c", line.slice(i, end)); i = end; if (e >= 0) st.block = false; continue; }
    const rest = line.slice(i), c = line[i];
    if (rest.startsWith("/*") && !hash) { st.block = true; continue; }
    if ((rest.startsWith("//") && !hash) || (c === "#" && hash) || (rest.startsWith("--") && /^(sql|lua|hs|haskell)$/.test(lang))) { push("tk-c", rest); break; }
    if (c === '"' || c === "'" || c === "`") { let j = i + 1; while (j < line.length && line[j] !== c) { if (line[j] === "\\") j++; j++; } push("tk-s", line.slice(i, j + 1)); i = j + 1; continue; }
    const m = /^[A-Za-z_$][\w$]*/.exec(rest);
    if (m) { const w = m[0]; if (KW.has(w)) push("tk-k", w); else if (line[i + w.length] === "(") push("tk-f", w); else buf += w; i += w.length; continue; }
    const nm = /^\d[\d_.xXa-fA-F]*/.exec(rest);
    if (nm && !/[\w$]/.test(line[i - 1] || "")) { push("tk-n", nm[0]); i += nm[0].length; continue; }
    buf += c; i++;
  }
  flush();
  return out;
}

function CopyButton({ text }: { text: string }) {
  const [done, setDone] = useState(false);
  return <button type="button" className="tui-mini" onClick={() => navigator.clipboard?.writeText(text).then(() => { setDone(true); setTimeout(() => setDone(false), 1400); })}>{done ? "Copied" : "Copy"}</button>;
}

function CodeBlock({ p }: { p: Record<string, any> }) {
  const code = str(p.code).replace(/\n$/, "");
  const lang = (str(p.language) || langOf(str(p.filename))).toLowerCase();
  const hl = new Set<number>((Array.isArray(p.highlight) ? p.highlight : []).map(Number));
  const start = num(p.startLine, 1);
  const title = str(p.filename) || lang || "code";
  const lines = useMemo(() => { const st = {}; return code.split("\n").map((l) => highlight(l, lang, st)); }, [code, lang]);
  const [full, setFull] = useState(false);
  const table = (
    <table className="tui-lines"><tbody>
      {lines.map((l, i) => <tr key={i} data-hl={hl.has(start + i) || undefined}><td className="ln" aria-hidden="true">{start + i}</td><td className="c">{l.length ? l : " "}</td></tr>)}
    </tbody></table>
  );
  return (
    <div className="tui-code">
      <div className="tui-code-h"><b title={title}>{title}</b><CopyButton text={str(p.code)} /><button type="button" className="tui-mini" onClick={() => setFull(true)} aria-label="Open full screen"><Icon name="window" /></button></div>
      <div className="tui-code-b ds-scroll" tabIndex={0} role="region" aria-label={`${title} code`}>{table}</div>
      <FullScreen open={full} onClose={() => setFull(false)} title={title}><div className="tui-code-b full ds-scroll" tabIndex={0}>{table}</div></FullScreen>
    </div>
  );
}

function FullScreen({ open, onClose, title, children }: { open: boolean; onClose: () => void; title: string; children: ReactNode }) {
  return (
    <ModalOverlay className="tui-overlay" isDismissable isOpen={open} onOpenChange={(o) => !o && onClose()}>
      <Modal className="tui-modal tui-full">
        <Dialog className="tui-dialog" aria-label={title}>
          <div className="tui-dialog-bar"><AriaHeading slot="title" className="t">{title}</AriaHeading><Button size="sm" variant="ghost" icon="close" label="Close" onPress={onClose} /></div>
          <div className="tui-dialog-body">{children}</div>
        </Dialog>
      </Modal>
    </ModalOverlay>
  );
}

type DiffLine = { t: "add" | "del" | "ctx"; o?: number; n?: number; text: string };
type DiffFile = { from: string; to: string; hunks: { head: string; lines: DiffLine[] }[]; add: number; del: number; status: string; binary: boolean };
export function parseDiff(text: string): DiffFile[] {
  const files: DiffFile[] = [];
  let f: DiffFile | null = null, hunk: DiffFile["hunks"][number] | null = null, oldN = 0, newN = 0;
  for (const line of text.split("\n")) {
    if (line.startsWith("diff --git ")) {
      const m = /^diff --git a\/(.*?) b\/(.*)$/.exec(line);
      f = { from: m ? m[1] : "", to: m ? m[2] : line.slice(11), hunks: [], add: 0, del: 0, status: "modified", binary: false };
      files.push(f); hunk = null; continue;
    }
    if (!f) continue;
    if (line.startsWith("new file mode")) { f.status = "added"; continue; }
    if (line.startsWith("deleted file mode")) { f.status = "deleted"; continue; }
    if (line.startsWith("rename from ")) { f.status = "renamed"; f.from = line.slice(12); continue; }
    if (line.startsWith("rename to ")) { f.to = line.slice(10); continue; }
    if (line.startsWith("Binary files")) { f.binary = true; continue; }
    if ((line.startsWith("--- ") || line.startsWith("+++ ")) && !hunk) {
      const p = line.slice(4).replace(/^[ab]\//, "");
      if (line.startsWith("+++ ") && p !== "/dev/null") f.to = p;
      if (line.startsWith("--- ") && p !== "/dev/null") f.from = p;
      continue;
    }
    const hm = /^@@ -(\d+)(?:,\d+)? \+(\d+)(?:,\d+)? @@(.*)$/.exec(line);
    if (hm) { oldN = +hm[1]; newN = +hm[2]; hunk = { head: line, lines: [] }; f.hunks.push(hunk); continue; }
    if (!hunk) continue;
    const c = line[0];
    if (c === "+") { hunk.lines.push({ t: "add", n: newN++, text: line.slice(1) }); f.add++; }
    else if (c === "-") { hunk.lines.push({ t: "del", o: oldN++, text: line.slice(1) }); f.del++; }
    else if (c === " ") hunk.lines.push({ t: "ctx", o: oldN++, n: newN++, text: line.slice(1) });
  }
  return files;
}

function DiffView({ file, split }: { file: DiffFile; split: boolean }) {
  const name = file.status === "deleted" ? file.from : file.to;
  const lang = langOf(name);
  const LIMIT = 4000;
  if (file.binary) return <div className="tui-faint" style={{ padding: 10 }}>Binary file</div>;
  const sOld = {}, sNew = {};
  const rows: ReactNode[] = [];
  let count = 0, k = 0;
  for (const hk of file.hunks) {
    if (count > LIMIT) break;
    rows.push(<tr key={k++} className="hunk"><td className="ln" /><td className="c" colSpan={split ? 3 : 3}>{hk.head}</td></tr>);
    if (split) {
      const L = hk.lines;
      for (let i = 0; i < L.length;) {
        if (L[i].t === "ctx") { const l = L[i++]; rows.push(<tr key={k++}><td className="ln">{l.o}</td><td className="c">{highlight(l.text, lang, sOld)}</td><td className="ln">{l.n}</td><td className="c">{highlight(l.text, lang, sNew)}</td></tr>); count++; continue; }
        const dels: DiffLine[] = [], adds: DiffLine[] = [];
        while (i < L.length && L[i].t === "del") dels.push(L[i++]);
        while (i < L.length && L[i].t === "add") adds.push(L[i++]);
        for (let j = 0; j < Math.max(dels.length, adds.length); j++) {
          const d = dels[j], a = adds[j];
          rows.push(<tr key={k++}><td className="ln">{d?.o ?? ""}</td><td className="c" data-t={d ? "del" : "empty"}>{d ? highlight(d.text, lang, sOld) : ""}</td><td className="ln">{a?.n ?? ""}</td><td className="c" data-t={a ? "add" : "empty"}>{a ? highlight(a.text, lang, sNew) : ""}</td></tr>);
          count++;
        }
      }
    } else {
      for (const l of hk.lines) {
        rows.push(<tr key={k++} data-t={l.t}><td className="ln">{l.t === "add" ? "" : l.o}</td><td className="ln">{l.t === "del" ? "" : l.n}</td><td className="sg" aria-label={l.t === "add" ? "added" : l.t === "del" ? "removed" : undefined}>{l.t === "add" ? "+" : l.t === "del" ? "−" : " "}</td><td className="c">{highlight(l.text, lang, l.t === "del" ? sOld : sNew)}</td></tr>);
        count++;
      }
    }
  }
  return (<>
    <table className="tui-lines" data-split={split || undefined}><tbody>{rows}</tbody></table>
    {count > LIMIT && <div className="tui-faint" style={{ padding: "8px 10px" }}>Diff truncated; open the raw file for the rest.</div>}
  </>);
}

function DiffBlock({ p }: { p: Record<string, any> }) {
  const [text, setText] = useState<string | null>(typeof p.patch === "string" ? p.patch : null);
  const [err, setErr] = useState<string>();
  const [sel, setSel] = useState(0);
  const [split, setSplit] = useState(p.view === "split");
  const [full, setFull] = useState(false);
  useEffect(() => {
    if (typeof p.patch === "string") { setText(p.patch); return; }
    if (typeof p.src !== "string" || !/^\/api\/threads\//.test(p.src)) { setErr("Diff needs patch or src"); return; }
    let live = true;
    fetch(p.src).then((r) => (r.ok ? r.text() : Promise.reject(new Error(r.statusText || String(r.status))))).then((t) => live && setText(t)).catch((e) => live && setErr(`Couldn't load: ${e.message}`));
    return () => { live = false; };
  }, [p.patch, p.src]);
  const files = useMemo(() => (text ? parseDiff(text) : []), [text]);
  const title = str(p.title) || "Diff";
  const add = files.reduce((a, f) => a + f.add, 0), del = files.reduce((a, f) => a + f.del, 0);
  const name = (f: DiffFile) => (f.status === "deleted" ? f.from : f.to);
  const f = files[Math.min(sel, files.length - 1)];
  const order = files.map((ff, i) => ({ ff, i, n: name(ff) })).sort((a, b) => a.n.localeCompare(b.n));
  const body = (isFull: boolean) => f && (
    <div className="tui-diff-body" data-full={isFull || undefined}>
      {files.length > 1 && (
        <div className="tui-diff-files ds-scroll" role="listbox" aria-label="Changed files">
          {order.map(({ ff, i, n }) => (
            <button key={i} type="button" role="option" aria-selected={i === sel} className="file" onClick={() => setSel(i)} title={n}>
              <span className="fn">{n}</span>
              <span className="st">{ff.status === "added" ? "new " : ff.status === "deleted" ? "del " : ff.status === "renamed" ? "mv " : ""}<span className="a">+{ff.add}</span> <span className="d">−{ff.del}</span></span>
            </button>
          ))}
        </div>
      )}
      <div className="tui-diff-view ds-scroll" tabIndex={0} role="region" aria-label={`Changes in ${name(f)}`}>
        <div className="fh">{name(f)}{f.status !== "modified" && <span className="tag">{f.status === "renamed" ? `renamed from ${f.from}` : f.status}</span>}</div>
        <DiffView file={f} split={split} />
      </div>
    </div>
  );
  return (
    <div className="tui-diff">
      <div className="tui-diff-h">
        <b title={title}>{title}</b>
        {err ? <span className="tui-err-text">{err}</span> : !text ? <span className="tui-faint">Loading…</span> : !files.length ? <span className="tui-faint">No changes</span> : (<>
          <span>{files.length} file{files.length === 1 ? "" : "s"} <span className="add">+{add}</span> <span className="del">−{del}</span></span>
          <button type="button" className="tui-mini" aria-pressed={split} onClick={() => setSplit((s) => !s)}>{split ? "Unified" : "Split"}</button>
          <button type="button" className="tui-mini" onClick={() => setFull(true)} aria-label="Open full screen"><Icon name="window" /></button>
        </>)}
      </div>
      {body(false)}
      <FullScreen open={full} onClose={() => setFull(false)} title={title}>{body(true)}</FullScreen>
    </div>
  );
}

function ImageBlock({ p }: { p: Record<string, any> }) {
  const raw = str(p.src);
  const src = /^\/api\/threads\//.test(raw) || /^data:image\//.test(raw) || /^https:\/\//.test(raw) ? safeURL(raw, true) : null;
  if (!src) return <div className="tui-err">Image src must be a shared file URL</div>;
  const caption = p.caption ? str(p.caption) : undefined;
  if (/^https:/.test(src)) { // another site's image isn't loaded by itself (it would see who's reading): a link to open it
    let host = "another site";
    try { host = new URL(src).host; } catch { /* keep */ }
    return <figure className="tui-figure"><a className="tui-extimg" href={src} target="_blank" rel="noopener noreferrer"><Icon name="image" />Image from {host} · open ↗</a>{caption && <figcaption>{caption}</figcaption>}</figure>;
  }
  return <figure className="tui-figure"><ZoomImage src={src} alt={str(p.alt) || caption || ""} name={caption} />{caption && <figcaption>{caption}</figcaption>}</figure>;
}

// ---------- the registry ----------

type Ctx = { props: Record<string, any>; children?: ReactNode; emit: (e: string) => void; bindings?: Record<string, string> };
function safe(name: Name, render: (c: Ctx) => ReactNode) {
  const Inner = ({ c }: { c: Ctx }) => <>{render(c)}</>;
  return (c: Ctx) => <Boundary label={name}><Inner c={c} /></Boundary>;
}

const gapPx = (g: unknown) => `${Math.min(6, num(g, 2)) * 4 + 2}px`;
const { registry: threadUIRegistry } = defineRegistry(threadUICatalog, {
  components: {
    Card: safe("Card", ({ props: p, children }) => (
      <section className="tui-card" data-tone={toneOf(p.tone)} data-anchor={p.anchor != null ? str(p.anchor) : undefined} tabIndex={p.anchor != null ? -1 : undefined} aria-label={p.title ? str(p.title) : undefined}>
        {(p.title || p.subtitle) && <header className="tui-card-h">{p.title && <div className="t">{str(p.title)}</div>}{p.subtitle && <div className="s">{str(p.subtitle)}</div>}</header>}
        {children}
      </section>
    )),
    Stack: safe("Stack", ({ props: p, children }) => (
      <div className="tui-stack" data-dir={p.direction === "horizontal" ? "row" : undefined} data-wrap={p.wrap || undefined}
        style={{ gap: gapPx(p.gap), alignItems: ({ start: "flex-start", end: "flex-end", center: "center", stretch: "stretch" } as Record<string, string>)[str(p.align)] }}>{children}</div>
    )),
    Grid: safe("Grid", ({ props: p, children }) => {
      const cols = Math.max(1, Math.min(6, num(p.columns, 2))), mw = num(p.minWidth, 150);
      const fit = Children.count(children) < cols ? "auto-fill" : "auto-fit";
      return <div className="tui-grid" style={{ gridTemplateColumns: `repeat(${fit}, minmax(max(min(${mw}px, 100%), calc((100% - ${(cols - 1) * 12}px) / ${cols})), 1fr))` }}>{children}</div>;
    }),
    Tabs: safe("Tabs", ({ props: p, children }) => <TabsBlock labels={(Array.isArray(p.tabs) ? p.tabs : []).map(str)}>{children}</TabsBlock>),
    Heading: safe("Heading", ({ props: p }) => { const L = Math.max(1, Math.min(3, num(p.level, 2))); const Tag = (`h${L + 2}`) as "h3"; return <Tag className="tui-h" data-level={L}>{str(p.text)}</Tag>; }),
    Text: safe("Text", ({ props: p }) => p.mono ? <pre className="tui-text tui-mono" data-tone={toneOf(p.tone)}>{str(p.text)}</pre> : <div className="tui-text" data-tone={toneOf(p.tone)}><Markdown text={str(p.text)} /></div>),
    Badge: safe("Badge", ({ props: p }) => <Badge tone={toneOf(p.tone) ?? "default"}>{str(p.text)}</Badge>),
    Divider: safe("Divider", () => <hr className="ds-divider" />),
    Stat: safe("Stat", ({ props: p }) => <Stat p={p} />),
    Meter: safe("Meter", ({ props: p }) => <MeterBlock p={p} />),
    KeyValue: safe("KeyValue", ({ props: p }) => <KeyValueBlock p={p} />),
    Table: safe("Table", ({ props: p }) => <TableBlock p={p} />),
    List: safe("List", ({ props: p }) => <ListBlock p={p} />),
    AgentLink: safe("AgentLink", ({ props: p }) => <AgentLinkBlock p={p} />),
    PullRequest: safe("PullRequest", ({ props: p }) => <PullRequestBlock p={p} />),
    Timeline: safe("Timeline", ({ props: p }) => <TimelineBlock p={p} />),
    Chart: safe("Chart", ({ props: p }) => <ChartBlock p={p} />),
    Graph: safe("Graph", ({ props: p }) => <GraphBlock p={p} />),
    Choice: safe("Choice", ({ props: p, bindings, emit }) => <ChoiceBlock p={p} bindings={bindings} emit={emit} />),
    Select: safe("Select", ({ props: p, bindings, emit }) => <SelectBlock p={p} bindings={bindings} emit={emit} />),
    TextInput: safe("TextInput", ({ props: p, bindings, emit }) => <TextInputBlock p={p} bindings={bindings} emit={emit} />),
    Toggle: safe("Toggle", ({ props: p, bindings, emit }) => <ToggleBlock p={p} bindings={bindings} emit={emit} />),
    Button: safe("Button", ({ props: p, emit }) => <ButtonBlock p={p} emit={emit} />),
    Buttons: safe("Buttons", ({ children }) => <div className="tui-btns">{children}</div>),
    Code: safe("Code", ({ props: p }) => <CodeBlock p={p} />),
    Diff: safe("Diff", ({ props: p }) => <DiffBlock p={p} />),
    Image: safe("Image", ({ props: p }) => <ImageBlock p={p} />),
  },
});

// ---------- one UI block in a conversation ----------

const clone = <T,>(v: T): T => (v == null ? v : JSON.parse(JSON.stringify(v)));

/** A `rux ui` block: the agent's interface, live, with its own state. Answers go to the agent. */
export function ThreadUI({ threadId, ui, spec, ask, answered }: { threadId: string; ui: string; spec: UISpec; ask: boolean; answered?: { action: string; state?: unknown } }) {
  const root = useRef<HTMLDivElement>(null);
  const [sent, setSent] = useState<string>(); // an answer this page sent, before the event comes back
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<string>();
  const locked = ask && (!!answered || !!sent);
  const translated = useMemo(() => translateSpec(spec), [spec]);
  // A fresh store per block; an answered ask shows the state that was sent.
  const answeredState = answered?.state && typeof answered.state === "object" ? answered.state : undefined;
  const store: StateStore = useMemo(() => createStateStore(clone((answeredState ?? spec.state ?? {}) as Record<string, unknown>)), [ui, answeredState]); // eslint-disable-line react-hooks/exhaustive-deps
  const lockedRef = useRef(locked);
  lockedRef.current = locked;
  const answerRef = useRef<(action: string, params: unknown) => void>(() => {});
  answerRef.current = async (action: string, params: unknown) => {
    if (lockedRef.current || busy) return;
    setBusy(true); setErr(undefined);
    try {
      await postJSON(`/api/threads/${encodeURIComponent(threadId)}/ui/${encodeURIComponent(ui)}/answer`, { action, params: params ?? null, state: clone(store.getSnapshot()) });
      if (ask) setSent(action);
    } catch (e) { setErr((e as Error).message); }
    finally { setBusy(false); }
  };
  // Every action but json-render's built-ins (setState...) is an answer to the agent.
  const handlers = useMemo(() => new Proxy({}, {
    get: (_t, name) => (typeof name === "string" && name !== "then" ? (params: Record<string, unknown>) => Promise.resolve(answerRef.current(name, params)) : undefined),
    has: (_t, name) => typeof name === "string",
  }) as Record<string, (p: Record<string, unknown>) => Promise<void>>, []);
  const ctx = useMemo<UICtxValue>(() => ({ threadId, locked, answer: (a, p) => answerRef.current(a, p), root }), [threadId, locked]);
  return (
    <div className="tui" ref={root} data-locked={locked || undefined} aria-busy={busy || undefined}>
      <UICtx.Provider value={ctx}>
        <StateProvider store={store}>
          <VisibilityProvider>
            <ActionProvider handlers={handlers}>
              <Boundary label="This interface">
                <Renderer spec={translated as never} registry={threadUIRegistry} fallback={({ element }) => <div className="tui-err">Unknown component {element.type}</div>} />
              </Boundary>
            </ActionProvider>
          </VisibilityProvider>
        </StateProvider>
      </UICtx.Provider>
      <div role="status" aria-live="polite" className="tui-status">
        {busy && <span className="tui-faint">Sending…</span>}
        {err && <span className="tui-err-text">Couldn't send: {err}</span>}
        {!answered && sent && <span className="tui-ans"><Icon name="check" /> Sent · {sent}</span>}
      </div>
    </div>
  );
}

/** The card a UI block sits in, in the conversation: its title, and "needs you" until an ask is answered. */
export function ThreadUICard({ threadId, item }: { threadId: string; item: { ui: string; title?: string; ask: boolean; spec: UISpec; answered?: { action: string; state?: unknown } } }) {
  const waiting = item.ask && !item.answered;
  return (
    <section className="tui-block" data-ask={item.ask || undefined} data-waiting={waiting || undefined} data-answered={item.answered ? true : undefined} aria-label={item.title || (item.ask ? "Question from the agent" : "Interface from the agent")}>
      {(item.title || item.ask || item.answered) && (
        <header className="tui-block-h">
          <Icon name={item.ask ? "chat" : "grid"} />
          <b>{item.title || (item.ask ? "Question" : "Interface")}</b>
          {waiting && <Badge tone="warning" dot pulse>needs you</Badge>}
          {item.answered && <Badge tone="success">answered · {item.answered.action}</Badge>}
        </header>
      )}
      <ThreadUI threadId={threadId} ui={item.ui} spec={item.spec} ask={item.ask} answered={item.answered} />
    </section>
  );
}
