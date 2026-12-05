import { test } from "node:test";
import assert from "node:assert/strict";
import { workspaceGlyph, agentPath, clockTime, filterOptions, matchParts, metaLine, moveCursor, pathsToItems, threadRows, treeRows, variantFor, type ListThread } from "./navModel";

const NOW = Date.parse("2026-12-05T22:50:00");
const at = (minAgo: number) => new Date(NOW - minAgo * 60_000).toISOString();
const th = (id: string, p: Partial<ListThread>): ListThread => ({ id, title: id, status: "running", ...p }) as ListThread;

// The same fixture as internal/rux/termui/blocks_nav_test.go (navThreads), so the twins agree.
const threads: ListThread[] = [
  th("lead", { kind: "lead", status: "idle", updated: at(1) }),
  th("mgr-rx", { kind: "manager", project: "p-rx", status: "idle", updated: at(40) }),
  th("mgr-rm", { kind: "manager", project: "p-rm", status: "idle", decision: { q: 1 }, updated: at(30) }),
  th("split", { title: "SplitView component", project: "p-rx", parent: "mgr-rx", branch: "feat/splitview", cost: 0.31, updated: at(2), last: "Testing 66pt rows." }),
  th("tui", { title: "tui-next", project: "p-rx", parent: "mgr-rx", branch: "tui-next", updated: at(50), step: "racing" }),
  th("impl-a", { title: "impl-claude", name: "impl-claude", project: "p-rx", parent: "tui", guest: "vm-4", updated: at(51) }),
  th("impl-b", { title: "impl-codex", name: "impl-codex", project: "p-rx", parent: "tui", guest: "vm-5", updated: at(52) }),
  th("docs", { title: "Rebuild the docs site", project: "p-cm", parent: "mgr-cm", status: "failed", guest: "vm-7", updated: at(70) }),
  th("old", { title: "HIG audit", project: "p-rx", status: "idle", archived: true, updated: at(900) }),
];
const names = { "p-rx": "r-x", "p-rm": "rox-macos", "p-cm": "chrisdmacrae.com" };

test("threadRows: newest first, sub-agents nested, no lead, managers only while waiting", () => {
  const rows = threadRows(threads, { names });
  assert.deepEqual(rows.map((r) => `${"  ".repeat(r.depth)}${r.id}`), ["split", "mgr-rm", "tui", "  impl-a", "  impl-b", "docs"]);
  assert.equal(rows[0].meta, "r-x · feat/splitview · $0.31");
  assert.equal(rows[0].glyph, "rx");
  assert.equal(rows[0].preview, "Testing 66pt rows.");
  assert.equal(rows[1].status, "waiting");
  assert.equal(rows[2].meta, "r-x · tui-next".replace("tui-next", "task · 2 sub-agents"));
  assert.equal(rows[3].meta, "sub-agent · guest vm-4");
  assert.equal(rows[3].level, "subagent");
  assert.equal(rows[0].level, "thread");
  assert.equal(rows[5].meta, "chrisdmacrae.com · guest vm-7");
});

test("threadRows: nest false hides sub-agents; flat keeps them on top", () => {
  assert.deepEqual(threadRows(threads, { names, nest: false }).map((r) => r.id), ["split", "mgr-rm", "tui", "docs"]);
  assert.deepEqual(threadRows(threads, { names, nest: "flat" }).map((r) => r.id), ["split", "mgr-rm", "tui", "impl-a", "impl-b", "docs"]);
});

test("threadRows: filters, project and query", () => {
  assert.deepEqual(threadRows(threads, { filter: "waiting" }).map((r) => r.id), ["mgr-rm"]);
  assert.deepEqual(threadRows(threads, { filter: "all", project: "p-rx", nest: false }).map((r) => r.id), ["split", "tui", "old"]);
  // A query matching only a sub-agent keeps its task as context.
  assert.deepEqual(threadRows(threads, { names, query: "codex" }).map((r) => r.id), ["tui", "impl-b"]);
  assert.deepEqual(threadRows(threads, { names, query: "rox" }).map((r) => r.id), ["mgr-rm"]);
});

test("metaLine drops main and tiny costs", () => {
  assert.equal(metaLine(th("x", { branch: "main", cost: 0.001, guest: "vm-1" }), "r-x", 0), "r-x · guest vm-1");
  assert.equal(metaLine(th("x", { guest: "vm-2" }), "", 0, true), "sub-agent · guest vm-2");
});

test("clockTime", () => {
  assert.match(clockTime(at(4), NOW), /^10:46\s?PM$/);
  assert.equal(clockTime(new Date(NOW - 26 * 3600_000).toISOString(), NOW), "Yesterday");
  assert.equal(clockTime(undefined, NOW), "");
});

test("variantFor: phones get flat rows; legacy compact is dense", () => {
  assert.equal(variantFor("rich", false, true), "flat");
  assert.equal(variantFor("rich", false, false), "rich");
  assert.equal(variantFor(undefined, true, false), "dense");
  assert.equal(variantFor(undefined, false, false), "list");
  assert.equal(variantFor("cards", false, true), "cards");
});

test("agentPath: lead › project › task › sub-agent", () => {
  const p = agentPath(threads.find((t) => t.id === "impl-a"), threads, names);
  assert.deepEqual(p.map((c) => `${c.level}:${c.label}`), ["lead:Lead", "manager:r-x", "thread:tui-next", "subagent:impl-claude"]);
  assert.equal(p[0].id, "lead");
  assert.equal(p[1].id, "mgr-rx");
  assert.equal(p[1].glyph, "rx");
  assert.deepEqual(agentPath(undefined, threads).map((c) => c.level), ["lead"]);
  assert.deepEqual(agentPath(threads[2], threads, names).map((c) => c.label), ["Lead", "rox-macos"]);
});

test("options: match parts, ranking, cursor", () => {
  assert.deepEqual(matchParts("Messages", "sag"), ["Mes", "sag", "es"]);
  assert.equal(matchParts("Messages", "zz"), null);
  const items = [{ id: "a", label: "Team" }, { id: "b", label: "Messages", detail: "team chat" }, { id: "c", label: "Steam" }];
  assert.deepEqual(filterOptions(items, "team").map((i) => i.id), ["a", "c", "b"]);
  assert.equal(moveCursor(2, "ArrowDown", 3), 0);
  assert.equal(moveCursor(0, "ArrowUp", 3), 2);
  assert.equal(moveCursor(5, "x", 3), 2);
});

test("trees: paths to items, rows through open folders, project groups open", () => {
  const items = pathsToItems(["b.ts", "src/a.ts", "src/lib/c.ts", "README.md"], { "src/a.ts": { marker: "M" } });
  assert.deepEqual(items.map((i) => i.label), ["src", "b.ts", "README.md"]);
  const open = new Set(["src/"]);
  const rows = treeRows(items, (id) => open.has(id));
  assert.deepEqual(rows.map((r) => `${r.depth}${r.label}`), ["0src", "1lib", "1a.ts", "0b.ts", "0README.md"]);
  assert.equal(rows[2].item.marker, "M");
  const grouped = treeRows([{ label: "r-x", glyph: "rx", children: [{ label: "Architecture" }] }, { label: "Inbox", children: [{ label: "x" }] }], (_id, d) => d);
  assert.deepEqual(grouped.map((r) => `${r.group ? "G" : ""}${r.label}`), ["Gr-x", "Architecture", "Inbox", "x"]);
});

test("workspaceGlyph", () => {
  assert.deepEqual(["Messages", "Team", "Code", "Wiki", "Notebook", "Living Room", "Den", "io"].map(workspaceGlyph), ["MS", "TM", "CD", "WK", "NT", "LR", "DN", "IO"]);
});
