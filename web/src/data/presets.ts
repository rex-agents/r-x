// The blocks rux used to draw from fixed code (Fleet, HostMonitor, Pulse, AgentMap, a Table of
// threads…), now presets: each is data sources plus plain blocks, so a workspace saved with one
// still shows it, and the agent sees how such a view is built. expandLegacy rewrites a workspace in
// place: every legacy element becomes its preset's elements (under the same key, so its parent
// still finds it) and the preset's sources join the workspace's, named after the element.
//
// A preset's values may read the old element's props: {"$prop": "title"} (its value, or "default"),
// {"$prop": "showFinished", "then": a, "else": b} (truthy or not), {"$prop": "range", "map":
// {"24h": a}, "default": b}. A value that comes out undefined is left out.
//
// guide.json carries these ("legacy"), and internal/rux/wsdata/legacy.go expands them the same way
// for the terminal and the server.

export type LegacyPreset = {
  type: string;
  /** Matches only when each prop is one of these values (null: the prop is absent). */
  when?: Record<string, unknown[]>;
  sources: Record<string, unknown>;
  root: string;
  elements: Record<string, unknown>;
};

const P = (name: string, rest: Record<string, unknown> = {}) => ({ $prop: name, ...rest });
const S = (path: string) => ({ $state: path });
const I = (f: string) => ({ $item: f });
const C = (fn: string, args: Record<string, unknown>) => ({ $computed: fn, args });
const on = (cond: unknown) => cond; // readability: visibility conditions
const shown = (prop: string) => P(prop, { map: { false: false }, default: true });

const live = { archived: { ne: true }, status: { ne: "destroyed" } };
const WORKING = ["running", "working"];
const threadRow = {
  type: "ListRow",
  props: {
    title: I("title"), subtitle: I("project"), icon: "bolt",
    value: C("statusLabel", { value: I("status"), connected: I("connected") }),
    iconTone: C("tone", { value: I("status"), connected: I("connected") }),
  },
  on: { press: { action: "selectThread", params: { threadId: I("id") } } },
};
const THREAD_COLUMNS = [
  { key: "title", label: "Thread" },
  { key: "project", label: "Project", kind: "mono", optional: true },
  { key: "status", label: "Status", kind: "status" },
  { key: "updated", label: "Age", kind: "age", align: "right" },
  { key: "cost", label: "Cost", kind: "money", optional: true },
];
const GUEST_COLUMNS = [
  { key: "name", label: "Guest", kind: "mono" },
  { key: "project", label: "Project", kind: "mono", optional: true },
  { key: "phase", label: "State", kind: "status" },
  { key: "cpu", label: "CPU", kind: "number" },
  { key: "mem_bytes", label: "Mem", kind: "bytes", optional: true },
];
const agentTree = (look: "map" | "outline") => ({
  sources: {
    threads: { get: "threads", where: { status: { ne: "destroyed" }, archived: P("showFinished", { then: null, else: { ne: true } }) } },
    projects: { get: "projects" },
  },
  root: "g",
  elements: {
    g: { type: "Graph", props: { nodes: S("/data/threads"), look, group: "project", groupLabels: S("/data/projects"), time: "updated", label: "Agent tree", ...(look === "map" ? { root: "Your agents" } : {}) } },
  },
});

export const LEGACY: LegacyPreset[] = [
  {
    type: "Fleet",
    sources: {
      threads: { get: "threads", where: live },
      working: { from: "threads", where: { status: WORKING }, count: true },
      waiting: { from: "threads", where: { status: "idle", connected: true }, count: true },
      asleep: { from: "threads", where: { status: ["asleep", "sleeping"] }, count: true },
      failed: { from: "threads", where: { status: ["failed", "lost"] }, count: true },
      live: { from: "threads", where: { connected: true, status: ["running", "working", "idle"] }, sort: "updated:desc" },
      liveCount: { from: "live", count: true },
    },
    root: "s",
    elements: {
      s: { type: "Stack", props: { gap: 3, padding: 3, scroll: true }, children: ["h", "g", "l"] },
      h: { type: "Heading", props: { level: 3, text: P("title", { default: "" }) }, visible: P("title", { then: true, else: false }) },
      g: { type: "Grid", props: { minWidth: 110, gap: 3 }, children: ["m1", "m2", "m3", "m4"] },
      m1: { type: "Metric", props: { label: "Working", value: S("/data/working") } },
      m2: { type: "Metric", props: { label: "Waiting for you", value: S("/data/waiting") } },
      m3: { type: "Metric", props: { label: "Asleep", value: S("/data/asleep") } },
      m4: { type: "Metric", props: { label: "Failed", value: S("/data/failed"), tone: { $cond: { $state: "/data/failed", neq: 0 }, $then: "danger", $else: "default" } } },
      l: { type: "ListSection", props: { header: "Live threads" }, repeat: { statePath: "/data/live", key: "id" }, children: ["r"], visible: on({ $state: "/data/liveCount", neq: 0 }) },
      r: threadRow,
    },
  },
  {
    type: "HostMonitor",
    sources: {
      host: { get: "host" },
      guests: { get: "guests" },
      running: { from: "guests", where: { phase: "running" }, count: true },
      total: { from: "guests", count: true },
    },
    root: "s",
    elements: {
      s: { type: "Stack", props: { gap: 3, padding: 3, scroll: true }, children: ["hd", "load", "mets", "gl"] },
      hd: { type: "Row", props: { justify: "between" }, children: ["hn", "hb"] },
      hn: { type: "Heading", props: { level: 3, text: { $template: "${/data/host/name}" } } },
      hb: { type: "Badge", props: { text: { $template: "${/data/host/cpus} CPUs" } } },
      load: { type: "Gauge", props: { label: "Load", value: S("/data/host/load/0"), max: S("/data/host/cpus"), style: "linear" } },
      mets: { type: "Row", props: { gap: 3 }, children: ["m1", "m2"] },
      m1: { type: "Metric", props: { label: "Guests running", value: S("/data/running") } },
      m2: { type: "Metric", props: { label: "Guests total", value: S("/data/total") } },
      gl: { type: "ListSection", props: { header: "Guests" }, repeat: { statePath: "/data/guests", key: "name" }, children: ["gr"], visible: shown("showGuests") },
      gr: {
        type: "ListRow",
        props: { title: I("name"), subtitle: { $template: "${project} · ${phase}" }, value: C("percent", { value: I("cpu") }), icon: "server", iconTone: C("tone", { value: I("phase") }) },
      },
    },
  },
  {
    type: "Usage",
    sources: {
      threads: { get: "threads" },
      spent: { from: "threads", where: { cost: { gt: 0 } } },
      top: { from: "spent", sort: "cost:desc", limit: 6 },
      today: { get: "today" },
    },
    root: "s",
    elements: {
      s: { type: "Stack", props: { gap: 3, padding: 3, scroll: true }, children: ["mets", "bars", "note"] },
      mets: { type: "Row", props: { gap: 5 }, children: ["m1", "m2"] },
      m1: { type: "Metric", props: { label: "All threads", value: C("money", { value: C("sum", { value: S("/data/spent"), field: "cost" }) }) } },
      m2: { type: "Metric", props: { label: "Today", value: C("money", { value: S("/data/today/today_cost") }) } },
      bars: { type: "Stack", props: { gap: 2 }, repeat: { statePath: "/data/top", key: "id" }, children: ["bar"] },
      bar: { type: "Progress", props: { label: I("title"), value: I("cost"), total: S("/data/top/0/cost"), style: "linear" } },
      note: { type: "Text", props: { text: "API-equivalent spend reported by each thread's agent.", size: "sm", tone: "muted" } },
    },
  },
  {
    type: "Projects",
    sources: { projects: { get: "projects" }, n: { from: "projects", count: true } },
    root: "s",
    elements: {
      s: { type: "Stack", props: { gap: 3, padding: 3, scroll: true }, children: ["list", "empty"] },
      list: { type: "ListSection", props: {}, repeat: { statePath: "/data/projects", key: "id" }, children: ["row"] },
      row: {
        type: "ListRow", props: { title: I("name"), value: { $template: "${threads} threads" }, subtitle: C("ago", { value: I("activity") }), icon: "folder" },
        // A template, not {"$item": "id"}: json-render hands a top-level $item action param over as its state path.
        on: { press: { action: "setState", params: { statePath: "/selection/project", value: { $template: "${id}" } } } },
      },
      empty: { type: "Text", props: { text: "No projects yet.", tone: "muted" }, visible: on({ $state: "/data/n", eq: 0 }) },
    },
  },
  {
    type: "Pulse",
    sources: {
      threads: { get: "threads", where: live },
      working: { from: "threads", where: { status: WORKING }, count: true, history: 60 },
      waiting: { from: "threads", where: { status: "idle", connected: true }, count: true, history: 60 },
      host: { get: "host", history: 60 },
      guests: { get: "guests" },
      running: { from: "guests", where: { phase: "running" }, count: true, history: 60 },
    },
    root: "s",
    elements: {
      s: { type: "Stack", props: { gap: 3, padding: 3, scroll: true }, children: ["g", "foot"] },
      g: { type: "Grid", props: { minWidth: 160, gap: 3 }, children: ["t1", "t2", "t3", "t4"] },
      t1: { type: "Metric", props: { label: "Agents working", value: C("last", { value: S("/data/working"), field: "value" }), trend: C("pluck", { value: S("/data/working"), field: "value" }) } },
      t2: { type: "Metric", props: { label: "Waiting for you", value: C("last", { value: S("/data/waiting"), field: "value" }), trend: C("pluck", { value: S("/data/waiting"), field: "value" }) } },
      t3: { type: "Metric", props: { label: "Host load", value: C("number", { value: C("last", { value: S("/data/host"), field: "value/load/0" }), digits: 1 }), trend: C("pluck", { value: S("/data/host"), field: "value/load/0" }) } },
      t4: { type: "Metric", props: { label: "Guests running", value: C("last", { value: S("/data/running"), field: "value" }), trend: C("pluck", { value: S("/data/running"), field: "value" }) } },
      foot: { type: "Text", props: { text: "Live since you opened this workspace.", size: "sm", tone: "muted" } },
    },
  },
  {
    type: "ActivityChart",
    sources: { turns: { get: P("range", { map: { "24h": "activityHours" }, default: "activityDays" }) } },
    root: "s",
    elements: {
      s: { type: "Stack", props: { padding: 3, gap: 2, scroll: true }, children: ["c"] },
      c: {
        type: "Chart",
        props: {
          kind: P("kind", { default: "bar" }), rows: S("/data/turns"), x: "label", y: [{ field: "turns", name: "Agent turns" }],
          title: P("range", { map: { "24h": "Turns, last 24 hours" }, default: "Turns per day" }),
        },
      },
    },
  },
  {
    type: "ProjectActivity",
    sources: { turns: { get: "projectActivity" } },
    root: "s",
    elements: {
      s: { type: "Stack", props: { padding: 3, gap: 2, scroll: true }, children: ["c"] },
      c: { type: "Chart", props: { kind: "rank", title: "Turns by project", subtitle: "all time", rows: S("/data/turns"), x: "project", y: "turns" } },
    },
  },
  {
    type: "HostCharts",
    sources: { hosts: { get: "hostHistory", where: { host: P("host") } }, n: { from: "hosts", count: true } },
    root: "s",
    elements: {
      s: { type: "Stack", props: { padding: 3, gap: 4, scroll: true }, children: ["list", "empty"] },
      list: { type: "Stack", props: { gap: 4 }, repeat: { statePath: "/data/hosts", key: "host" }, children: ["h"] },
      h: { type: "Stack", props: { gap: 3 }, children: ["c1", "c2"] },
      c1: {
        type: "Chart",
        props: {
          kind: "area", title: { $template: "${host}: load and memory" }, subtitle: "last 6 hours", unit: "%", max: 100, labels: I("labels"),
          series: [{ name: "CPU load", data: I("load") }, { name: "Memory", data: I("mem") }],
        },
      },
      c2: { type: "Chart", props: { kind: "area", title: "Guests running", subtitle: "last 6 hours", height: 110, labels: I("labels"), series: [{ name: "Guests", data: I("guests") }] } },
      empty: { type: "Text", props: { text: "No host history yet. Samples arrive every 30 seconds.", tone: "muted" }, visible: on({ $state: "/data/n", eq: 0 }) },
    },
  },
  {
    type: "SubscriptionUsage",
    sources: { windows: { get: "usageWindows" }, n: { from: "windows", count: true } },
    root: "s",
    elements: {
      s: { type: "Stack", props: { padding: 3, gap: 3, scroll: true }, children: ["g", "empty"] },
      g: { type: "Grid", props: { minWidth: 140, gap: 3 }, repeat: { statePath: "/data/windows", key: "name" }, children: ["ring"] },
      ring: { type: "Gauge", props: { label: I("name"), value: I("pct"), max: 100, unit: "%", style: "circular" } },
      empty: {
        type: "Callout",
        props: { tone: "info", title: "Subscription limits aren't available", text: "The token rux uses can't read usage, or an API key has no subscription limits." },
        visible: on({ $state: "/data/n", eq: 0 }),
      },
    },
  },
  {
    type: "HealthPanel",
    sources: {
      threads: { get: "threads", where: live },
      working: { from: "threads", where: { status: WORKING }, count: true },
      waiting: { from: "threads", where: { status: "idle", connected: true }, count: true },
      failed: { from: "threads", where: { status: ["failed", "lost"] }, count: true },
      host: { get: "host" },
      byProject: { from: "threads", groupBy: "project" },
    },
    root: "s",
    elements: {
      s: { type: "Stack", props: { gap: 3, padding: 3, scroll: true }, children: ["h", "nums", "load", "proj"] },
      h: { type: "Heading", props: { level: 3, text: P("title", { default: "" }) }, visible: P("title", { then: true, else: false }) },
      nums: { type: "Grid", props: { minWidth: 90, gap: 3 }, children: ["w", "n", "f"] },
      w: { type: "Metric", props: { label: "working", value: S("/data/working") } },
      n: { type: "Metric", props: { label: "needs you", value: S("/data/waiting"), tone: "warning" } },
      f: { type: "Metric", props: { label: "failed", value: S("/data/failed"), tone: { $cond: { $state: "/data/failed", neq: 0 }, $then: "danger", $else: "default" } } },
      load: { type: "Gauge", props: { label: "cpu", value: S("/data/host/load/0"), max: S("/data/host/cpus"), style: "linear" }, visible: shown("showHost") },
      proj: { type: "Chart", props: { kind: "rank", title: "Threads by project", rows: S("/data/byProject"), x: "key", y: "count" }, visible: shown("showProjects") },
    },
  },
  {
    type: "ProcessMonitor",
    sources: { guests: { get: "guests", where: { phase: P("showAsleep", { then: null, else: "running" }) }, sort: "cpu:desc" } },
    root: "t",
    elements: { t: { type: "Table", props: { title: P("title"), rows: S("/data/guests"), columns: GUEST_COLUMNS, selectPath: "/selection/guest" } } },
  },
  { type: "AgentMap", ...agentTree("map") },
  { type: "ThreadTree", ...agentTree("outline") },
  {
    type: "Table", when: { source: ["guests"] },
    sources: { rows: { get: "guests", limit: P("limit") } },
    root: "t",
    elements: { t: { type: "Table", props: { title: P("title"), rows: S("/data/rows"), columns: GUEST_COLUMNS, sort: P("sort"), selectPath: "/selection/guest" } } },
  },
  {
    type: "Table", when: { source: ["threads", null], rows: [null] },
    sources: {
      rows: {
        get: "threads",
        where: {
          kind: { ne: "lead" }, project: P("project"),
          archived: P("filter", { map: { all: null }, default: { ne: true } }),
          status: P("filter", { map: { working: WORKING, waiting: "idle" } }),
        },
        limit: P("limit"),
      },
    },
    root: "t",
    elements: { t: { type: "Table", props: { title: P("title"), rows: S("/data/rows"), columns: THREAD_COLUMNS, sort: P("sort", { default: "status" }) } } },
  },
  {
    type: "Kanban", when: { source: ["threads", null], lanes: [null], groups: [null] },
    sources: {
      jobs: { get: "threads", where: { kind: { ne: "lead" }, archived: { ne: true }, status: { ne: "destroyed" }, project: P("project") }, sort: "updated:desc" },
      lanes: { from: "jobs", groupBy: P("group", { map: { project: "project" }, default: "status" }) },
    },
    root: "k",
    elements: {
      k: {
        type: "Kanban",
        props: { title: P("title"), groups: S("/data/lanes"), laneOrder: ["running", "working", "provisioning", "idle", "failed", "done"], cardSubtitle: P("group", { map: { project: "status" }, default: "project" }) },
      },
    },
  },
];

// ---------- expansion ----------

type Obj = Record<string, unknown>;
const isObj = (v: unknown): v is Obj => !!v && typeof v === "object" && !Array.isArray(v);
const truthy = (v: unknown) => !(v === undefined || v === null || v === false || v === "" || v === 0);

/** The preset with the element's props filled in; values that come out undefined are left out. */
function fill(v: unknown, props: Obj): unknown {
  if (Array.isArray(v)) return v.map((x) => fill(x, props)).filter((x) => x !== undefined);
  if (!isObj(v)) return v;
  if (typeof v.$prop === "string") {
    const got = props[v.$prop] === null ? undefined : props[v.$prop];
    if (isObj(v.map)) { const k = got === undefined ? "" : String(got); return k in v.map ? v.map[k] : v.default; }
    if ("then" in v || "else" in v) return truthy(got) ? v.then : v.else;
    return got === undefined ? v.default : got;
  }
  const out: Obj = {};
  for (const [k, x] of Object.entries(v)) { const y = fill(x, props); if (y !== undefined) out[k] = y; }
  return out;
}

function matches(p: LegacyPreset, el: Obj): boolean {
  if (el.type !== p.type) return false;
  const props = isObj(el.props) ? el.props : {};
  for (const [k, vals] of Object.entries(p.when ?? {})) {
    const v = props[k] === undefined ? null : props[k];
    if (!vals.some((x) => x === v)) return false;
  }
  return true;
}

/** A source name for element key k's preset source s: letters, digits and _, starting with a letter, at most 32. */
export function legacySourceName(k: string, s: string, taken: (n: string) => boolean): string {
  const base = (/^[A-Za-z]/.test(k) ? "" : "x") + k.replace(/[^A-Za-z0-9_]/g, "_");
  let name = `${base.slice(0, 31 - s.length - 1)}_${s}`.slice(0, 32);
  for (let i = 2; taken(name); i++) name = `${name.slice(0, 29)}${i}`;
  return name;
}

/** Rename /data/<s> and /sources/<s> (also inside "${…}") for every source of a preset. */
function rename(v: unknown, names: Record<string, string>): unknown {
  const text = JSON.stringify(v).replace(/\/(data|sources)\/([A-Za-z][A-Za-z0-9_]*)/g, (m, kind: string, n: string) => (names[n] ? `/${kind}/${names[n]}` : m));
  return JSON.parse(text);
}

/** Expand the legacy elements of one spec; returns whether anything changed. */
function expandSpec(spec: Obj, ws: Obj, presets: readonly LegacyPreset[]): boolean {
  const els = spec.elements as Obj;
  let changed = false;
  for (const key of Object.keys(els).sort()) {
    const el = els[key];
    if (!isObj(el)) continue;
    const p = presets.find((x) => matches(x, el));
    if (!p) continue;
    const props = isObj(el.props) ? el.props : {};
    const sources = (ws.sources = isObj(ws.sources) ? ws.sources : {}) as Obj;
    const names: Record<string, string> = {};
    for (const s of Object.keys(p.sources)) names[s] = legacySourceName(key, s, (n) => n in sources || Object.values(names).includes(n));
    for (const [s, def] of Object.entries(p.sources)) {
      const d = fill(def, props) as Obj;
      if (typeof d.from === "string" && names[d.from]) d.from = names[d.from];
      sources[names[s]] = d;
    }
    const kids = (k: string) => (k === p.root ? key : `${key}__${k}`);
    for (const [k, raw] of Object.entries(p.elements)) {
      const e = rename(fill(raw, props), names) as Obj;
      if (Array.isArray(e.children)) e.children = e.children.map((c) => kids(String(c)));
      if (k === p.root && el.visible !== undefined) e.visible = el.visible;
      els[kids(k)] = e;
    }
    changed = true;
  }
  return changed;
}

/** Whether v holds a json-render expression anywhere ({"$state": …}, {"$item": …}, {"$computed": …}…). */
export function hasExpression(v: unknown): boolean {
  if (Array.isArray(v)) return v.some(hasExpression);
  if (!isObj(v)) return false;
  return Object.keys(v).some((k) => k.startsWith("$")) || Object.values(v).some(hasExpression);
}

/** Every spec in a workspace: its panels, device designs, routes and overlays. */
function specsOf(v: unknown, out: Obj[] = []): Obj[] {
  if (Array.isArray(v)) v.forEach((x) => specsOf(x, out));
  else if (isObj(v)) {
    if (typeof v.root === "string" && isObj(v.elements)) out.push(v);
    else for (const [k, x] of Object.entries(v)) if (k !== "sources" && k !== "theme") specsOf(x, out);
  }
  return out;
}

/** Expand a workspace's legacy blocks in place; returns whether anything changed. */
export function expandLegacy(ws: unknown, presets: readonly LegacyPreset[] = LEGACY): boolean {
  if (!isObj(ws)) return false;
  let changed = false;
  for (const spec of specsOf(ws)) if (expandSpec(spec, ws, presets)) changed = true;
  return changed;
}

/** The legacy block names (for a quick "does this need expanding" check). */
export const LEGACY_TYPES = new Set(LEGACY.map((p) => p.type));

/** Workspaces with their legacy blocks expanded: a workspace that has none is the same object, and
 *  an expanded copy keeps its theme objects (only its specs and sources change). */
export function upgradeWorkspaces<T>(workspaces: T[]): T[] {
  let any = false;
  const out = workspaces.map((w) => {
    const text = JSON.stringify(w);
    if (![...LEGACY_TYPES].some((t) => text.includes(`"${t}"`))) return w;
    const copy = { ...(JSON.parse(text) as Obj), ...(isObj(w) && "theme" in w ? { theme: w.theme } : {}) };
    if (!expandLegacy(copy)) return w;
    any = true;
    return copy as T;
  });
  return any ? out : workspaces;
}
