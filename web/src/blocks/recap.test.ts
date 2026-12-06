import "../testing/browserGlobals";
import { test } from "node:test";
import assert from "node:assert/strict";
import { isValidElement, type ReactElement, type ReactNode } from "react";
import { createStateStore } from "@json-render/react";
import { ListRow, ListSection } from "../ds/hig";
import { RecapList } from "./recap";
import { buildRecap, type RecapThread } from "./recapModel";

type Props = Record<string, unknown> & { children?: ReactNode };

/** Every element of a type in a rendered tree (RecapList has no hooks, so calling it renders it). */
function find(node: ReactNode, type: unknown, out: ReactElement<Props>[] = []): ReactElement<Props>[] {
  if (Array.isArray(node)) { node.forEach((n) => find(n, type, out)); return out; }
  if (!isValidElement<Props>(node)) return out;
  if (node.type === type) out.push(node);
  find(node.props.children, type, out);
  return out;
}

const NOW = Date.parse("2026-12-05T20:00:00Z");
const threads: RecapThread[] = [
  { id: "t1", title: "Fix login", project: "rx", status: "running", updated: new Date(NOW - 60_000).toISOString() },
  { id: "t2", title: "Docs", project: "rx", status: "idle", updated: new Date(NOW - 120_000).toISOString(), task_pr: { pr: 12 } },
  { id: "t3", title: "Which?", project: "rx", status: "idle", needs_input: true, updated: new Date(NOW - 180_000).toISOString() },
];

test("tapping a row sets /selection/thread, and the selected row shows as selected", () => {
  // The block passes the /selection/thread binding's setter; this is the same store write.
  const store = createStateStore({ selection: { thread: null as string | null } });
  const sections = buildRecap(threads, { now: NOW, tz: "UTC" });
  const render = () => RecapList({
    sections, selected: store.get("/selection/thread") as string | null,
    onSelect: (id) => store.set("/selection/thread", id), onMore: () => undefined,
  });
  let rows = find(render(), ListRow);
  assert.deepEqual(rows.map((r) => r.props.title), ["Which?", "Fix login", "Docs"]);
  assert.ok(rows.every((r) => r.props.accessory === "disclosure" && r.props.selected === false));
  (rows[2].props.onPress as () => void)();
  assert.equal(store.get("/selection/thread"), "t2");
  rows = find(render(), ListRow);
  assert.deepEqual(rows.map((r) => r.props.selected), [false, false, true]);
  assert.equal(rows[2].props.value, "#12");
  (rows[0].props.onPress as () => void)();
  assert.equal(store.get("/selection/thread"), "t3");
});

test("sections are insetGrouped ListSections; N more expands; an empty day says so", () => {
  const many: RecapThread[] = Array.from({ length: 9 }, (_, i) => ({ id: `m${i}`, title: `M${i}`, status: "idle", updated: new Date(NOW - (i + 1) * 60_000).toISOString() }));
  let expandedId = "";
  const tree = RecapList({ sections: buildRecap(many, { now: NOW, tz: "UTC" }), onSelect: () => undefined, onMore: (id) => { expandedId = id; } });
  const secs = find(tree, ListSection);
  assert.deepEqual(secs.map((s) => [s.props.header, s.props.style]), [["Today", "insetGrouped"]]);
  const rows = find(tree, ListRow);
  assert.equal(rows.length, 7);
  assert.equal(rows[6].props.title, "3 more");
  (rows[6].props.onPress as () => void)();
  assert.equal(expandedId, "today");

  const empty = find(RecapList({ sections: buildRecap([], { now: NOW }), onSelect: () => undefined, onMore: () => undefined, emptyToday: "Nothing yet today" }), ListRow);
  assert.equal(empty.length, 1);
  assert.equal(empty[0].props.title, "Nothing yet today");
  assert.equal(empty[0].props.onPress, undefined);
});

test("slots: group and item templates draw per section and row; a press selects and fires select + itemPress", () => {
  const sections = buildRecap(threads, { now: NOW, tz: "UTC" });
  const seen: unknown[] = [], fired: [string, unknown][] = [];
  let picked = "";
  const tree = RecapList({
    sections, onSelect: (id) => { picked = id; }, onMore: () => undefined,
    slots: { group: (s) => { seen.push(s); return "G"; }, item: (r) => { seen.push(r); return "R"; } },
    fire: (name, row) => { fired.push([name, row]); return true; },
  });
  assert.equal(find(tree, ListRow).length, 0);
  assert.deepEqual(find(tree, ListSection).map((s) => s.props.header), [undefined, undefined]);
  assert.deepEqual(seen.filter((x) => (x as { header?: string }).header).map((x) => x), [
    { id: "needs", header: "Needs you", total: 1, more: 0 }, { id: "today", header: "Today", total: 2, more: 0 }]);
  const buttons = find(tree, "button");
  (buttons[1].props.onClick as () => void)();
  assert.equal(picked, "t1");
  assert.deepEqual(fired.map(([n, r]) => [n, (r as { id: string }).id]), [["select", "t1"], ["itemPress", "t1"]]);
});
