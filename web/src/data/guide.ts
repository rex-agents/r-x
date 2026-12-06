// The composer's DATA section (shell/compose.ts systemPrompt): how to give a workspace live data
// and design its own UI for it, written from the endpoint catalog so the agent only reads and
// calls what exists.

import { FUNCTIONS, READS, WRITES, type ReadEndpoint, type WriteEndpoint } from "./catalog";
import { LEGACY } from "./presets";

/** A preset as a recipe: its sources and elements, with the old block's props at their defaults. */
function recipe(type: string): string {
  const p = LEGACY.find((x) => x.type === type);
  if (!p) return "";
  const fill = (v: unknown): unknown => {
    if (Array.isArray(v)) return v.map(fill).filter((x) => x !== undefined);
    if (!v || typeof v !== "object") return v;
    const o = v as Record<string, unknown>;
    if (typeof o.$prop === "string") return "map" in o || !("then" in o || "else" in o) ? o.default : o.else;
    return Object.fromEntries(Object.entries(o).map(([k, x]) => [k, fill(x)]).filter(([, x]) => x !== undefined));
  };
  return JSON.stringify({ sources: fill(p.sources), root: p.root, elements: fill(p.elements) });
}

const EXAMPLE = {
  sources: {
    threads: { get: "threads" },
    busy: { from: "threads", where: { status: ["running", "working"], kind: { ne: "lead" }, "*": { contains: { $state: "/ui/find" } } }, sort: "updated:desc", limit: 20 },
    busyCount: { from: "busy", count: true },
  },
  elements: {
    list: { type: "ListSection", props: { header: { $template: "Working now · ${/data/busyCount}" } }, repeat: { statePath: "/data/busy", key: "id" }, children: ["row"] },
    row: {
      type: "ListRow",
      props: { title: { $item: "title" }, subtitle: { $template: "${project} · ${last}" }, value: { $computed: "ago", args: { value: { $item: "updated" } } }, icon: "bolt", iconTone: { $computed: "tone", args: { value: { $item: "status" } } }, accessory: "disclosure",
        swipeActions: [{ label: "Stop", icon: "stop", tone: "danger", action: { action: "api", params: { call: "interrupt", thread: { $item: "id" } } } }] },
      on: { press: { action: "selectThread", params: { threadId: { $item: "id" } } } },
    },
    empty: { type: "Text", props: { text: "Nothing is running.", tone: "muted" }, visible: { $state: "/data/busyCount", eq: 0 } },
  },
};

export function dataGuide(): string {
  const reads = Object.entries(READS as Record<string, ReadEndpoint>).map(([name, r]) => {
    const params = r.params ? ` params {${Object.entries(r.params).map(([k, v]) => `${k}: ${v}`).join("; ")}}` : "";
    const fields = Object.entries(r.fields).map(([k, v]) => `${k} (${v})`).join(", ");
    return `- ${name} [${r.shape}, every ${r.poll}s]${params}: ${r.description} Fields: ${fields}`;
  }).join("\n");
  const writes = Object.entries(WRITES as Record<string, WriteEndpoint>).map(([name, w]) => {
    const args = [...Object.keys(w.params ?? {}), ...Object.entries(w.body ?? {}).map(([k, v]) => `${k} (${v})`)];
    return `- ${name}${args.length ? ` {${args.join(", ")}}` : ""}: ${w.description}${w.confirm ? " Asks the person first." : ""}`;
  }).join("\n");
  const fns = Object.entries(FUNCTIONS).map(([n, d]) => `- ${n} ${d}`).join("\n");
  return `DATA (live data you design the UI for, instead of a fixed widget):
Rux's data reaches the screen through "sources". A few blocks read rux on their own because they do more than show it (ThreadList, ThreadRecap, Chat, Conversation, LogStream, DiffView, the IDE blocks); everything else you build from a source and the views that draw any data: Graph (anything with a parent: the agent tree), Table, Kanban, Chart, Metric (with a sparkline), Gauge, Progress, ListSection + ListRow, Badge, Text. There are no fixed dashboard widgets: compose what the person asked for.
- "sources": { "<name>": Source } on the workspace (beside "layout"). Each source's value is at /data/<name>, and its state at /sources/<name> ({status: loading|ready|error|waiting, error}).
- Source: { "get": "<read>", "params"?: {...}, "poll"?: seconds } reads the rux API; { "from": "<source>" } reshapes another source of the workspace. Either may add, applied in this order: "where": {field: value | [values] | {eq|ne|gt|gte|lt|lte|in|contains|exists: v}} ("*" searches every field; a value may be {"$state": "/path"}, and an unset or empty one filters nothing, so a search field bound to /ui/find shows everything until the person types), "sort": "field" | "field:desc" | [...], "limit": n, "groupBy": "field" (rows become [{key, count, items}]), "first": true (one row or null), "count": true (a number). Fields nest with "/" ("usage/usd").
- Showing rows: put "repeat": {"statePath": "/data/<name>", "key": "id"} on a container (a Stack, ListSection, Grid or Row) and give it one child as the template: inside it {"$item": "field"} reads the row, {"$index": true} its position. A groupBy source repeats groups ({"$item": "key"}, {"$item": "count"}); inside a group's template, a container with "repeat": {"statePath": {"$item": "items"}} repeats that group's rows.
- Text from data: {"$template": "\${title} · \${/data/busyCount}"} (a bare name reads the row, a /path reads state); {"$state": "/data/today/today_cost"} reads one value; {"$computed": "<function>", "args": {"value": {"$item": "updated"}}} formats one.
- FUNCTIONS for $computed:
${fns}
- Showing nothing: "visible": {"$state": "/data/busyCount", "eq": 0} on an empty-state Text; {"$state": "/sources/busy/status", "eq": "loading"} for a loading line.
- Selecting: on.press {"action": "selectThread", "params": {"threadId": {"$item": "id"}}} (Chat, ThreadInfo and sources with {"$state": "/selection/thread"} params follow it).
- Changing things: on.press {"action": "api", "params": {"call": "<write>", "thread": {"$item": "id"}, ...}}: path params and body fields go beside "call". /calls/<write> has its outcome. The sources it changes reload by themselves; {"action": "refresh"} reloads every source now.
READS:
${reads}
WRITES (the only calls "api" makes):
${writes}
EXAMPLE (sources on the workspace, then elements of a panel's spec; a search TextField bound to /ui/find would filter it):
${JSON.stringify(EXAMPLE)}
RECIPES (each: sources for the workspace, then a panel's spec; rename and restyle freely):
- The agent tree, a big panel beside Chat: ${recipe("AgentMap")}
- Live tiles with sparklines: ${recipe("Pulse")}
- The host and its guests: ${recipe("HostMonitor")}
- Agent turns per day: ${recipe("ActivityChart")}
- Jobs on a board by status: ${recipe("Kanban")}`;
}
