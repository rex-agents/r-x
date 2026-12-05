import { test } from "node:test";
import assert from "node:assert/strict";
import { expandLegacy, hasExpression, LEGACY, legacySourceName, upgradeWorkspaces } from "./presets";
import { graphModel } from "../blocks/graphModel";
import { chartData } from "../blocks/chartModel";
import { BLOCKS } from "../render/catalog";
import { READS } from "./catalog";
import { sourceOrder } from "./eval";

type El = { type: string; props?: Record<string, unknown>; children?: string[]; visible?: unknown; repeat?: unknown };
type WS = { name: string; sources?: Record<string, Record<string, unknown>>; panels: Record<string, { title: string; spec: { root: string; elements: Record<string, El> } }> };

const ws = (elements: Record<string, El>, root = Object.keys(elements)[0]): WS => ({ name: "W", panels: { p: { title: "P", spec: { root, elements } } } });

test("every preset expands into catalog blocks only, its sources read real reads, and none loops", () => {
  for (const p of LEGACY) {
    const w = ws({ x: { type: p.type, props: {} } });
    if (p.when) Object.assign(w.panels.p.spec.elements.x.props!, Object.fromEntries(Object.entries(p.when).map(([k, v]) => [k, v[0] ?? undefined]).filter(([, v]) => v !== undefined)));
    assert.ok(expandLegacy(w), p.type);
    const els = w.panels.p.spec.elements;
    for (const [k, e] of Object.entries(els)) {
      assert.ok(e.type in BLOCKS, `${p.type}: ${k} is ${e.type}`);
      for (const c of e.children ?? []) assert.ok(els[c], `${p.type}: ${k} → ${c}`);
    }
    const src = w.sources ?? {};
    for (const [n, d] of Object.entries(src)) if (d.get) assert.ok(String(d.get) in READS, `${p.type}: ${n} reads ${d.get}`);
    assert.deepEqual(sourceOrder(src as never).sort(), Object.keys(src).sort(), `${p.type}: every source runs`);
    // What the elements read is what the expansion named.
    const text = JSON.stringify(els);
    for (const m of text.matchAll(/\/(?:data|sources)\/([A-Za-z][A-Za-z0-9_]*)/g)) assert.ok(m[1] in src, `${p.type} reads ${m[1]}`);
  }
});

test("expansion keeps the element's key, renames its sources by it, fills props, and leaves modern blocks alone", () => {
  const w = ws({
    s: { type: "Stack", children: ["map", "tbl", "mine"] },
    map: { type: "AgentMap", props: { showFinished: true }, visible: { $state: "/ui/show" } },
    tbl: { type: "Table", props: { source: "threads", filter: "working", title: "Busy" } },
    mine: { type: "Table", props: { rows: [{ a: 1 }], columns: [{ key: "a", label: "A" }] } },
  }, "s");
  assert.ok(expandLegacy(w));
  const els = w.panels.p.spec.elements;
  assert.equal(els.map.type, "Graph");
  assert.deepEqual(els.map.visible, { $state: "/ui/show" });
  assert.deepEqual(els.map.props!.nodes, { $state: "/data/map_threads" });
  assert.deepEqual(w.sources!.map_threads.where, { status: { ne: "destroyed" }, archived: null }, "showFinished: archived filters nothing");
  assert.equal(els.tbl.type, "Table");
  assert.equal(els.tbl.props!.title, "Busy");
  assert.deepEqual((w.sources!.tbl_rows.where as Record<string, unknown>).status, ["running", "working"]);
  assert.deepEqual(els.mine.props!.rows, [{ a: 1 }], "a Table of rows isn't legacy");
  assert.deepEqual(els.s.children, ["map", "tbl", "mine"]);
  assert.equal(expandLegacy(w), false, "expanding twice changes nothing");
});

test("upgradeWorkspaces: untouched workspaces stay the same objects; themes survive", () => {
  const theme = { name: "T" };
  const a = { ...ws({ c: { type: "Chat" } }), theme };
  const b = { ...ws({ f: { type: "Fleet" } }), theme };
  const out = upgradeWorkspaces([a, b]);
  assert.equal(out[0], a);
  assert.notEqual(out[1], b);
  assert.equal((out[1] as typeof b).theme, theme);
  assert.equal((out[1] as WS).panels.p.spec.elements.f.type, "Stack");
  const none = [a];
  assert.equal(upgradeWorkspaces(none), none);
});

test("source names: letters, digits and _, unique, at most 32", () => {
  assert.equal(legacySourceName("map", "threads", () => false), "map_threads");
  assert.equal(legacySourceName("1-a b", "x", () => false), "x1_a_b_x");
  const long = legacySourceName("a".repeat(40), "threads", () => false);
  assert.ok(long.length <= 32 && /^[A-Za-z][A-Za-z0-9_]*$/.test(long), long);
  const taken = new Set(["map_threads"]);
  assert.notEqual(legacySourceName("map", "threads", (n) => taken.has(n)), "map_threads");
});

test("hasExpression finds expressions anywhere", () => {
  assert.ok(hasExpression([{ name: "a", data: { $item: "load" } }]));
  assert.ok(!hasExpression([{ name: "a", data: [1, 2] }]));
});

const NOW = Date.parse("2026-12-05T12:00:00Z");
const rows = [
  { id: "lead", title: "Lead", status: "idle", project: "", updated: "2026-12-05T11:00:00Z" },
  { id: "t1", title: "Build", status: "running", project: "p1", updated: "2026-12-05T11:58:00Z" },
  { id: "t2", title: "Docs", status: "failed", project: "p2", updated: "2026-12-05T10:00:00Z" },
  { id: "s1", title: "critic", status: "working", parent: "t1", project: "p1", updated: "2026-12-05T11:59:00Z" },
  { id: "s2", title: "orphan", status: "idle", parent: "gone", project: "p1", updated: "2026-12-05T09:00:00Z" },
];

test("graph: parents link rows, groups gather the tops, siblings newest first, a root over all", () => {
  const g = graphModel(rows, { group: "project", groupLabels: [{ id: "p1", name: "r-x" }], time: "updated", root: "Agents" }, NOW)!;
  assert.equal(g.title, "Agents");
  assert.equal(g.sub, "2 of 5 working");
  assert.deepEqual(g.children.map((c) => c.title), ["r-x", "(none)", "p2"]);
  const p1 = g.children[0];
  assert.deepEqual(p1.children.map((c) => c.id), ["t1", "s2"], "an orphan is a top");
  assert.deepEqual(p1.children[0].children.map((c) => c.id), ["s1"]);
  assert.equal(p1.sub, "2/3 working");
  assert.equal(p1.children[0].sub, "running · 2m ago");
  assert.equal(p1.children[0].tone, "accent");
  assert.ok(p1.children[0].working);
});

test("graph: any fields; no group is a forest; not rows is loading", () => {
  const g = graphModel([{ k: "a", up: "", name: "A", state: "ok" }, { k: "b", up: "a", name: "B" }], { id: "k", parent: "up", title: "name", status: "state", subtitle: "name" }, NOW)!;
  assert.equal(g.title, "");
  assert.deepEqual(g.children.map((c) => c.id), ["a"]);
  assert.equal(g.children[0].children[0].title, "B");
  assert.equal(g.children[0].tone, "success");
  assert.equal(graphModel(null, {}), null);
  assert.equal(graphModel([{ id: "x", parent: "x" }], {})!.children.length, 1, "a self-parent is a top");
});

test("chart data: rows with x and y fields, several series, or labels and series as given", () => {
  const days = [{ label: "Mon", turns: 3, cost: 1 }, { label: "Tue", turns: "4" }];
  assert.deepEqual(chartData({ rows: days, x: "label", y: "turns" }), { labels: ["Mon", "Tue"], series: [{ name: "turns", data: [3, 4] }] });
  assert.deepEqual(chartData({ rows: days, x: "label", y: [{ field: "turns", name: "Turns" }, { field: "cost" }] }).series, [{ name: "Turns", data: [3, 4] }, { name: "cost", data: [1, 0] }]);
  assert.deepEqual(chartData({ labels: ["a"], series: [{ name: "s", data: [1] }] }), { labels: ["a"], series: [{ name: "s", data: [1] }] });
  assert.deepEqual(chartData({}), { labels: [], series: [] });
});
