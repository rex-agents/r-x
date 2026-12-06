import { test } from "node:test";
import assert from "node:assert/strict";
import { projectRollups } from "./rollup";
import type { Thread } from "./api";

const th = (id: string, p: Partial<Thread> & Record<string, unknown>): Thread => ({ id, title: id, status: "running", connected: true, ...p }) as Thread;

// The same fixture as internal/rux/termui/rollup_test.go, so the two stay twins.
const threads = [
  th("a", { project: "rx", status: "running", updated: "2026-01-02T00:00:00Z" }),
  th("b", { project: "rx", status: "idle", decision: { question: "?" } }),
  th("c", { project: "rx", status: "lost" }),
  th("d", { project: "rx", status: "running", archived: true }),
  th("e", { project: "rx", status: "destroyed" }),
  th("m", { project: "rx", kind: "manager", status: "idle", updated: "2026-01-03T00:00:00Z" }),
  th("l", { project: "rx", kind: "lead" }),
  th("f", { project: "zz", status: "asleep" }),
  th("g", { project: "hl", status: "idle", needs_input: true }),
  th("n", { status: "running" }),
];
const projects = [{ id: "hl", name: "Homelab" }, { id: "rx", name: "r-x" }, { id: "empty", name: "Empty" }];

test("project rollups count live threads per status, in project order", () => {
  const r = projectRollups(threads, projects);
  assert.deepEqual(r.map((x) => x.id), ["hl", "rx", "empty", "zz"]);
  const rx = r[1];
  assert.equal(rx.name, "r-x");
  assert.equal(rx.total, 3);
  assert.deepEqual([rx.working, rx.waiting, rx.failed], [1, 1, 1]);
  assert.equal(rx.manager?.id, "m");
  assert.equal(rx.updated, "2026-01-03T00:00:00Z");
  assert.equal(r[0].waiting, 1);
  assert.equal(r[2].total, 0);
  assert.equal(r[2].counts.done, 0);
  assert.equal(r[3].name, "zz");
  assert.equal(r[3].counts.idle, 1);
});

test("no projects: rollups from the threads alone, by id", () => {
  assert.deepEqual(projectRollups(threads).map((x) => x.id), ["hl", "rx", "zz"]);
});
