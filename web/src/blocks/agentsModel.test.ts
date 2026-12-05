import { test } from "node:test";
import assert from "node:assert/strict";
import { agentsRoster, drillBack, drillEntry, drillInto, linkTarget, type DrillEntry } from "./agentsModel";
import type { ListThread } from "./navModel";

const NOW = Date.parse("2026-12-05T22:50:00");
const at = (minAgo: number) => new Date(NOW - minAgo * 60_000).toISOString();
const th = (id: string, p: Partial<ListThread>): ListThread => ({ id, title: id, status: "running", ...p }) as ListThread;

// The mock authority's shape (web/scripts/mock-api.mjs): a lead, managers, a task with sub-agents.
const threads: ListThread[] = [
  th("lead", { kind: "lead", status: "idle", updated: at(1) }),
  th("mgr-rx", { kind: "manager", project: "p-rx", status: "idle", updated: at(40) }),
  th("split", { title: "SplitView", project: "p-rx", parent: "mgr-rx", updated: at(2), step: "Bash npm test", last: "Testing rows." }),
  th("tui", { title: "tui-next", project: "p-rx", parent: "mgr-rx", updated: at(3), step: "racing" }),
  th("impl-a", { title: "impl-claude", name: "impl-claude", project: "p-rx", parent: "tui", updated: at(4), step: "Edit focus.go" }),
  th("impl-b", { title: "impl-codex", name: "impl-codex", project: "p-rx", parent: "tui", status: "idle", updated: at(5), last: "Done." }),
  th("docs", { title: "Docs", project: "p-cm", parent: "mgr-cm", status: "failed", updated: at(70), last: "Deploy failed." }),
  th("old", { title: "Old", project: "p-rx", status: "idle", archived: true, updated: at(900) }),
];
const names = { "p-rx": "r-x", "p-cm": "chrisdmacrae.com" };

test("the roster: every live agent, sub-agents under their task, the lead never", () => {
  const rows = agentsRoster(threads, {}, names);
  assert.deepEqual(rows.map((r) => `${"  ".repeat(r.depth)}${r.id}`), ["split", "tui", "  impl-a", "  impl-b", "docs"]);
  assert.equal(rows[0].doing, "Bash npm test", "a working agent shows its step");
  assert.equal(rows[3].doing, "Done.", "an idle one its last message");
  assert.equal(rows[2].level, "subagent");
  assert.equal(rows[0].project, "r-x");
});

test("scopes: a project by name or id, a thread's sub-agents, a status, a cap", () => {
  assert.deepEqual(agentsRoster(threads, { project: "chrisdmacrae.com" }, names).map((r) => r.id), ["docs"]);
  assert.deepEqual(agentsRoster(threads, { project: "p-cm" }, names).map((r) => r.id), ["docs"]);
  const subs = agentsRoster(threads, { thread: "tui" }, names);
  assert.deepEqual(subs.map((r) => [r.id, r.depth, r.level]), [["impl-a", 0, "subagent"], ["impl-b", 0, "subagent"]]);
  assert.deepEqual(agentsRoster(threads, { status: "failed" }, names).map((r) => r.id), ["docs"]);
  assert.deepEqual(agentsRoster(threads, { status: "working" }, names).map((r) => r.id), ["split", "tui", "impl-a"]);
  assert.ok(agentsRoster(threads, { status: "all" }, names).some((r) => r.id === "old"), "all includes archived");
  assert.equal(agentsRoster(threads, { max: 2 }, names).length, 2);
});

test("an AgentLink drills into the sub-agent itself, else the thread", () => {
  assert.equal(linkTarget({ thread: "tui", sub: "impl-a" }), "impl-a");
  assert.equal(linkTarget({ thread: "tui" }), "tui");
  assert.equal(linkTarget(undefined), undefined);
});

test("the drill stack: in, further in, back, back to one on the stack, and the lead clears it", () => {
  const e = (id: string): DrillEntry => drillEntry(id, threads);
  let s = drillInto([], e("tui"), "lead");
  s = drillInto(s, e("impl-a"), "lead");
  assert.deepEqual(s.map((x) => x.id), ["tui", "impl-a"]);
  assert.equal(s[1].title, "impl-claude");
  assert.deepEqual(drillBack(s).map((x) => x.id), ["tui"]);
  assert.deepEqual(drillInto(s, e("tui"), "lead").map((x) => x.id), ["tui"], "pressing one on the stack goes back to it");
  assert.deepEqual(drillInto(s, e("lead"), "lead"), [], "pressing the lead goes home");
  assert.deepEqual(drillBack([]), []);
});
