import "../testing/browserGlobals";
import { test } from "node:test";
import assert from "node:assert/strict";
import type { ChatItem, Metrics, Overview, Thread } from "../app/api";
import { projectRollups } from "../app/rollup";
import {
  boardMove, filterLines, guestRows, healthModel, lanesByProject, lanesByStatus, nextSort, orderSources, parseSort, processModel,
  sortRows, sourcesSummary, splitRows, staticLanes, staticLogLines, staticRows, threadLogLines, threadRows, THREAD_COLUMNS, type SourceItem,
} from "./dataModel";
import { BLOCKS, blockSchemas } from "../render/catalog";
import { DATA_BLOCKS } from "../render/catalogData";

const NOW = Date.parse("2026-12-05T20:00:00Z");
const at = (m: number) => new Date(NOW - m * 60_000).toISOString();
const th = (id: string, status: string, m: number, more: Partial<Thread> & Record<string, unknown> = {}): Thread =>
  ({ id, title: `T ${id}`, status, connected: true, project: "p-rx", updated: at(m), ...more }) as Thread;

const threads: Thread[] = [
  th("t-97", "running", 12, { cost: 0.31 }),
  th("t-12", "idle", 3 * 1440, { project: "p-rm", decision: { question: "Trust?" } } as never),
  th("t-41", "idle", 300, { project: "p-cm" }),
  th("t-07", "failed", 120),
  th("t-96", "idle", 1440, { archived: true }),
  th("lead", "running", 1, { kind: "lead", project: undefined }),
  th("mgr", "idle", 5, { kind: "manager" }),
];

test("thread rows leave out the lead and managers, and archived threads unless all", () => {
  assert.deepEqual(threadRows(threads, NOW).map((r) => r.id), ["t-97", "t-12", "t-41", "t-07"]);
  assert.deepEqual(threadRows(threads, NOW, { filter: "all" }).map((r) => r.id), ["t-97", "t-12", "t-41", "t-07", "t-96"]);
  assert.deepEqual(threadRows(threads, NOW, { filter: "waiting" }).map((r) => r.id), ["t-12"]);
  const r = threadRows(threads, NOW)[0];
  assert.equal(r.cells.status, "working");
  assert.equal(r.cells.age, "12m");
  assert.equal(r.cells.project, "p-rx");
});

test("sorting: status by what moves first, age by recency, desc, blanks last, stable", () => {
  const rows = threadRows(threads, NOW);
  assert.deepEqual(sortRows(rows, { key: "status", dir: "asc" }).map((r) => r.cells.status), ["working", "waiting", "failed", "idle"]);
  assert.deepEqual(sortRows(rows, { key: "age", dir: "asc" }).map((r) => r.id), ["t-97", "t-07", "t-41", "t-12"]);
  assert.deepEqual(sortRows(rows, { key: "cost", dir: "desc" }).map((r) => r.id)[0], "t-97");
  assert.deepEqual(sortRows(rows, { key: "cost", dir: "asc" }).map((r) => r.id), ["t-97", "t-12", "t-41", "t-07"]); // blanks keep order, last
  assert.deepEqual(parseSort("cost:desc"), { key: "cost", dir: "desc" });
  assert.deepEqual(nextSort({ key: "cost", dir: "asc" }, "cost"), { key: "cost", dir: "desc" });
  assert.deepEqual(nextSort({ key: "cost", dir: "desc" }, "cost"), { key: "cost", dir: "asc" });
  assert.deepEqual(nextSort(undefined, "title"), { key: "title", dir: "asc" });
});

test("static rows read a status column; numbers sort numerically", () => {
  const cols = [{ key: "name", label: "Name" }, { key: "state", label: "State", kind: "status" as const }, { key: "n", label: "N", kind: "number" as const }];
  const rows = staticRows(cols, [{ name: "b", state: "idle", n: 10 }, { name: "a", state: "working", n: 9 }, { name: "c", state: "bogus", n: 100 }]);
  assert.equal(rows[2].status, undefined);
  assert.deepEqual(sortRows(rows, { key: "n", dir: "asc" }).map((r) => r.cells.name), ["a", "b", "c"]);
  assert.deepEqual(sortRows(rows, { key: "state", dir: "asc" }).map((r) => r.cells.name), ["a", "b", "c"]);
});

test("kanban by status: lanes in order, failed only when any, done capped, cards newest first", () => {
  const lanes = lanesByStatus(threads, NOW);
  assert.deepEqual(lanes.map((l) => `${l.title} ${l.cards.length}`), ["working 1", "waiting 1", "failed 1", "idle 1", "done 1"]);
  assert.equal(lanes[1].cards[0].sub, "p-rx".replace("p-rx", "p-rm") + " · 3d");
  assert.deepEqual(lanesByStatus(threads.filter((t) => t.status !== "failed"), NOW, { showDone: false }).map((l) => l.id), ["working", "waiting", "idle"]);
  const many = Array.from({ length: 9 }, (_, i) => th(`d${i}`, "idle", i, { archived: true }));
  assert.equal(lanesByStatus(many, NOW).find((l) => l.id === "done")!.cards.length, 5);
});

test("kanban by project follows the rollup; static lanes give cards their lane's status", () => {
  const rollups = projectRollups(threads, [{ id: "p-rx", name: "r-x" }, { id: "p-rm", name: "rox-macos" }, { id: "p-empty", name: "empty" }]);
  const lanes = lanesByProject(threads, rollups, NOW);
  assert.deepEqual(lanes.map((l) => l.title), ["r-x", "rox-macos", "p-cm"]);
  assert.equal(lanes[1].status, "waiting");
  const st = staticLanes([{ title: "waiting", status: "waiting", cards: [{ title: "a" }, { title: "b", status: "failed" }] }]);
  assert.deepEqual(st[0].cards.map((c) => c.status), ["waiting", "failed"]);
});

test("board keys skip empty lanes and clamp the card", () => {
  const lanes = staticLanes([{ title: "a", cards: [{ title: "1" }, { title: "2" }, { title: "3" }] }, { title: "b" }, { title: "c", cards: [{ title: "x" }] }]);
  assert.deepEqual(boardMove(lanes, [0, 2], "ArrowRight"), [2, 0]);
  assert.deepEqual(boardMove(lanes, [2, 0], "ArrowLeft"), [0, 0]);
  assert.deepEqual(boardMove(lanes, [0, 2], "ArrowDown"), [0, 2]);
  assert.deepEqual(boardMove(lanes, [0, 0], "ArrowUp"), [0, 0]);
  assert.deepEqual(boardMove(lanes, [2, 0], "ArrowRight"), [2, 0]);
});

test("log lines from a conversation: tools, the agent's first line, notes; not your messages", () => {
  const ts = Date.parse("2026-12-05T22:41:02");
  const items: ChatItem[] = [
    { kind: "user", key: "u", text: "hi", ts },
    { kind: "tool", key: "a", name: "Bash", summary: "pnpm test", ts },
    { kind: "tool", key: "b", name: "Edit", summary: "Edit", ts, error: true },
    { kind: "assistant", key: "c", text: "\nRow height 44 < 66\nmore", ts },
    { kind: "note", key: "d", text: "stopped", ts, tone: "danger" },
    { kind: "turn", key: "e", ts },
  ];
  const lines = threadLogLines(items, "splitview");
  assert.deepEqual(lines.map((l) => [l.level, l.text]), [["info", "Bash pnpm test"], ["error", "Edit"], ["info", "Row height 44 < 66"], ["error", "stopped"]]);
  assert.equal(lines[0].time, "22:41:02");
  assert.equal(lines[2].agent, true);
  assert.deepEqual(filterLines(lines, ["error"]).map((l) => l.id), ["b", "d"]);
  assert.deepEqual(filterLines(lines, [], "pnpm").map((l) => l.id), ["a"]);
  const st = staticLogLines([{ text: "collapses", step: "ok", meta: "phone" }, { text: "x", step: "fail" }, { text: "y", level: "warn", source: "lead" }]);
  assert.deepEqual(st.map((l) => [l.level, l.step, l.agent]), [["info", "ok", false], ["error", "fail", false], ["warn", undefined, true]]);
});

const overview: Overview = {
  at: NOW, host: { name: "jarvis", cpus: 10, mem_bytes: 64 * 2 ** 30, load: [3.1, 2, 1] },
  guests: [
    { name: "rux-a", phase: "running", cpu: 12, mem_bytes: 2 ** 30, mem_limit: 0, procs: 4, thread_id: "t-97", streaming: true },
    { name: "rux-b", phase: "running", cpu: 40, mem_bytes: 2 ** 31, mem_limit: 0, procs: 4, thread_id: "t-12" },
    { name: "rux-c", phase: "stopped", cpu: 0, mem_bytes: 0, mem_limit: 0, procs: 0 },
  ],
};

test("health: counts, host meters with tones, projects ranked with their tone", () => {
  const metrics = { usage: { windows: [{ name: "seven_day", pct: 20, resets: "" }, { name: "five_hour", pct: 95, resets: "" }] } } as unknown as Metrics;
  const rollups = projectRollups(threads, [{ id: "p-rx", name: "r-x" }, { id: "p-rm", name: "rox-macos" }]);
  const h = healthModel({ threads, overview, metrics, rollups, live: [{ load: 1 }, { load: 2 }, { load: 3 }], stats: [{ label: "tests", value: "98.4%", tone: "agent" }] });
  assert.deepEqual(h.stats.map((s) => `${s.label} ${s.value}`), ["tests 98.4%", "working 1", "needs you 1", "failed 1"]);
  assert.deepEqual(h.meters.map((m) => [m.label, m.value, m.tone]), [["cpu", "31%", "agent"], ["mem", "5%", "you"], ["tok", "95% of 5-hour", "danger"]]);
  assert.deepEqual(h.meters[0].spark, [1, 2, 3]);
  assert.deepEqual(h.projects.map((p) => [p.label, p.value, p.tone]), [["r-x", 2, "danger"], ["rox-macos", 1, "needs"], ["p-cm", 1, "agent"]]);
  assert.deepEqual(healthModel({ threads, overview, show: { host: false, projects: false }, rollups }).meters, []);
});

test("process monitor: running guests as agents, busiest first; guests as rows", () => {
  const p = processModel(overview, threads);
  assert.deepEqual(p.rows.map((r) => [r.guest, r.agent, r.status, r.cpu]), [["rux-b", "T t-12", "waiting", 40], ["rux-a", "T t-97", "working", 12]]);
  assert.equal(p.summary, "2 running · 1 waiting · 1 asleep");
  assert.equal(Math.round(p.cpu * 100), 31);
  assert.deepEqual(guestRows(overview, threads).map((r) => r.cells.status), ["working", "waiting", "idle"]);
  assert.deepEqual(processModel(undefined).rows, []);
});

test("sources: folders first, a summary", () => {
  const items: SourceItem[] = [{ name: "github", kind: "service", state: "connected" }, { name: "~/r-x", kind: "folder", state: "watching" }, { name: "linear", kind: "service", state: "sign-in" }];
  assert.deepEqual(orderSources(items).map((i) => i.name), ["~/r-x", "github", "linear"]);
  assert.equal(sourcesSummary(items), "1 folder · 2 services");
});

test("split diff rows pair removals with the additions after them", () => {
  const rows = splitRows([{ t: "ctx", o: 1, n: 1, text: "a" }, { t: "del", o: 2, text: "b" }, { t: "del", o: 3, text: "c" }, { t: "add", n: 2, text: "B" }, { t: "ctx", o: 4, n: 3, text: "d" }, { t: "add", n: 4, text: "e" }]);
  assert.deepEqual(rows.map((r) => [r.left?.text ?? "", r.right?.text ?? ""]), [["a", "a"], ["b", "B"], ["c", ""], ["d", "d"], ["", "e"]]);
});

test("the data blocks are in the catalog, with schemas that check their props", () => {
  for (const name of ["Table", "Kanban", "DiffView", "LogStream", "HealthPanel", "ProcessMonitor", "SourcesPanel"]) {
    assert.ok(name in BLOCKS, name);
    assert.ok(name in DATA_BLOCKS, name);
  }
  assert.ok(blockSchemas().Table);
  const T = DATA_BLOCKS.Table.props;
  assert.ok(T.safeParse({ source: "threads", sort: "status" }).success);
  assert.ok(T.safeParse({ source: "static", columns: [{ key: "a", label: "A" }], rows: [{ a: 1 }] }).success);
  assert.ok(!T.safeParse({ source: "nope" }).success);
  assert.ok(DATA_BLOCKS.SourcesPanel.props.safeParse({ items: [{ name: "github", kind: "service", state: "sign-in" }] }).success);
  assert.ok(!DATA_BLOCKS.SourcesPanel.props.safeParse({ items: [{ name: "github", kind: "service", state: "bad" }] }).success);
  assert.ok(DATA_BLOCKS.LogStream.props.safeParse({ source: "static", lines: [{ text: "ok", step: "ok" }] }).success);
  assert.deepEqual(THREAD_COLUMNS.map((c) => c.key), ["id", "title", "project", "status", "age", "cost"]);
});
