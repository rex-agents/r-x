import "../testing/browserGlobals";
import { test } from "node:test";
import assert from "node:assert/strict";
import type { ChatItem, Thread } from "../app/api";
import {
  boardMove, filterLines, groupLanes, laneItem, logItem, nextSort, orderSources, parseSort, sortRows, sourcesSummary, splitRows, staticLanes, staticLogLines,
  staticRows, threadLogLines, type SourceItem, type TableColumn,
} from "./dataModel";
import { applySource } from "../data/eval";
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

const COLS: TableColumn[] = [
  { key: "title", label: "Thread" }, { key: "status", label: "Status", kind: "status" },
  { key: "updated", label: "Age", kind: "age" }, { key: "cost", label: "Cost", kind: "money" }, { key: "usage/usd", label: "USD", kind: "number" },
];

test("rows of any data: status words map to signals, times to ages, nested fields; selection reads thread, else id", () => {
  const rows = staticRows(COLS, threads, NOW);
  assert.deepEqual(rows.map((r) => r.cells.status), ["working", "idle", "idle", "failed", "idle", "working", "idle"]);
  assert.equal(rows[0].cells.updated, "12m");
  assert.equal(rows[0].thread, "t-97");
  const nested = staticRows(COLS, [{ id: "x", usage: { usd: 3 }, thread: "t9" }], NOW);
  assert.equal(nested[0].cells["usage/usd"], 3);
  assert.equal(nested[0].thread, "t9");
  assert.equal(staticRows(COLS, [{ id: "x", name: "n" }], NOW, "name")[0].thread, "n");
  assert.equal(staticRows(COLS, [{ status: "bogus" }], NOW)[0].cells.status, "idle");
  assert.equal(staticRows([{ key: "m", label: "M", kind: "bytes" }], [{ m: 2048 }], NOW)[0].cells.m, "2K");
});

test("sorting: status by what moves first, age by recency, desc, blanks last, stable", () => {
  const rows = staticRows(COLS, threads.slice(0, 4), NOW);
  assert.deepEqual(sortRows(rows, { key: "status", dir: "asc" }).map((r) => r.cells.status), ["working", "failed", "idle", "idle"]);
  assert.deepEqual(sortRows(rows, { key: "updated", dir: "asc" }).map((r) => r.id), ["t-97", "t-07", "t-41", "t-12"]);
  assert.deepEqual(sortRows(rows, { key: "cost", dir: "desc" }).map((r) => r.id)[0], "t-97");
  assert.deepEqual(sortRows(rows, { key: "cost", dir: "asc" }).map((r) => r.id), ["t-97", "t-12", "t-41", "t-07"]); // blanks keep order, last
  assert.deepEqual(parseSort("cost:desc"), { key: "cost", dir: "desc" });
  assert.deepEqual(nextSort({ key: "cost", dir: "asc" }, "cost"), { key: "cost", dir: "desc" });
  assert.deepEqual(nextSort({ key: "cost", dir: "desc" }, "cost"), { key: "cost", dir: "asc" });
  assert.deepEqual(nextSort(undefined, "title"), { key: "title", dir: "asc" });
});

test("static rows: numbers sort numerically", () => {
  const cols = [{ key: "name", label: "Name" }, { key: "state", label: "State", kind: "status" as const }, { key: "n", label: "N", kind: "number" as const }];
  const rows = staticRows(cols, [{ name: "b", state: "idle", n: 10 }, { name: "a", state: "working", n: 9 }, { name: "c", state: "done", n: 100 }]);
  assert.deepEqual(sortRows(rows, { key: "n", dir: "asc" }).map((r) => r.cells.name), ["a", "b", "c"]);
  assert.deepEqual(sortRows(rows, { key: "state", dir: "asc" }).map((r) => r.cells.name), ["a", "b", "c"]);
});

test("kanban lanes from a groupBy source: laneOrder first, status keys take their look, cards read the fields", () => {
  const groups = applySource(threads, { groupBy: "status" }, () => undefined);
  const lanes = groupLanes(groups, { order: ["failed", "running"], subtitle: "project" });
  assert.deepEqual(lanes.map((l) => `${l.title} ${l.cards.length}`), ["failed 1", "running 2", "idle 4"]);
  assert.equal(lanes[1].status, "working");
  assert.deepEqual(lanes[2].cards.map((c) => c.sub), ["p-rm", "p-cm", "p-rx", "p-rx"]);
  assert.equal(lanes[0].cards[0].thread, "t-07");
  const byProject = groupLanes(applySource(threads, { groupBy: "project" }, () => undefined), { status: "status" });
  assert.equal(byProject[0].title, "p-rx");
  assert.equal(byProject[0].status, "idle"); // not a status word
  assert.deepEqual(groupLanes("loading"), []);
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
  for (const name of ["Table", "Kanban", "DiffView", "LogStream", "SourcesPanel"]) {
    assert.ok(name in BLOCKS, name);
    assert.ok(name in DATA_BLOCKS, name);
  }
  for (const gone of ["HealthPanel", "ProcessMonitor"]) assert.ok(!(gone in BLOCKS), gone);
  assert.ok(blockSchemas().Table);
  const T = DATA_BLOCKS.Table.props;
  assert.ok(T.safeParse({ rows: [{ a: 1 }], columns: [{ key: "a", label: "A", kind: "bytes" }] }).success);
  assert.ok(!T.safeParse({ columns: [{ key: "a", label: "A" }] }).success, "rows are required");
  assert.ok(DATA_BLOCKS.SourcesPanel.props.safeParse({ items: [{ name: "github", kind: "service", state: "sign-in" }] }).success);
  assert.ok(!DATA_BLOCKS.SourcesPanel.props.safeParse({ items: [{ name: "github", kind: "service", state: "bad" }] }).success);
  assert.ok(DATA_BLOCKS.LogStream.props.safeParse({ source: "static", lines: [{ text: "ok", step: "ok" }] }).success);
});

// What the data views' template slots see as $item (blocks_data.go builds the same shapes).
test("template rows: a table row and a card carry their source row; lanes and lines are plain objects", () => {
  const src = { id: "x", title: "T", status: "running", usage: { usd: 3 } };
  assert.equal(staticRows([{ key: "title", label: "T" }], [src])[0].row, src);
  const lanes = groupLanes([{ key: "running", items: [src] }]);
  assert.equal(lanes[0].cards[0].row, src);
  assert.deepEqual(laneItem(lanes[0]), { key: "running", title: "running", count: 1, status: "working" });
  const st = staticLanes([{ title: "Todo", cards: [{ title: "a", thread: "t1" }] }]);
  assert.deepEqual(st[0].cards[0].row, { title: "a", thread: "t1" });
  assert.deepEqual(laneItem(st[0]), { key: "Todo", title: "Todo", count: 1, status: "" });
  const [l] = staticLogLines([{ time: "09:00", text: "built", step: "ok", source: "lead" }]);
  assert.deepEqual(logItem(l), { time: "09:00", level: "info", source: "lead", text: "built", step: "ok", agent: true });
});
