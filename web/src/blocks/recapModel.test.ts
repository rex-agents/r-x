import "../testing/browserGlobals";
import { test } from "node:test";
import assert from "node:assert/strict";
import { buildRecap, dayHeader, dayKey, daysBefore, recapRow, recapState, STUCK_MS, type RecapThread } from "./recapModel";
import { mergeThreads } from "./recap";
import { BLOCKS, blockSchemas, describeCatalog } from "../render/catalog";
import { systemPrompt } from "../shell/compose";
import { STARTERS } from "../shell/setup";

// Saturday 2026-12-05, 15:00 in New York (20:00 UTC).
const TZ = "America/New_York";
const NOW = Date.parse("2026-12-05T20:00:00Z");
const at = (minsAgo: number) => new Date(NOW - minsAgo * 60_000).toISOString();
const th = (id: string, status: string, minsAgo: number, more: Partial<RecapThread> = {}): RecapThread =>
  ({ id, title: `Thread ${id}`, project: "p-rx", status, updated: at(minsAgo), created: at(minsAgo + 30), ...more });
const opts = { now: NOW, tz: TZ };
const ids = (s: { rows: { id: string }[] }) => s.rows.map((r) => r.id);

test("states: decisions and questions wait, failures and stuck starts need you", () => {
  assert.equal(recapState(th("a", "idle", 1, { decision: { question: "Which PR?" } }), NOW), "decision");
  assert.equal(recapState(th("a", "idle", 1, { needs_input: true }), NOW), "question");
  assert.equal(recapState(th("a", "failed", 1), NOW), "failed");
  assert.equal(recapState(th("a", "lost", 1), NOW), "failed");
  assert.equal(recapState(th("a", "starting", 9), NOW), "starting");
  assert.equal(recapState(th("a", "provisioning", STUCK_MS / 60_000 + 1), NOW), "stuck");
  assert.equal(recapState(th("a", "waking", 30), NOW), "stuck");
  assert.equal(recapState(th("a", "running", 1), NOW), "working");
  assert.equal(recapState(th("a", "idle", 1), NOW), "done");
  assert.equal(recapState(th("a", "asleep", 1), NOW), "asleep");
  // Archived never needs you, even with a question pending.
  assert.equal(recapState(th("a", "idle", 1, { archived: true, needs_input: true }), NOW), "archived");
  assert.equal(recapState(th("a", "archived", 1), NOW), "archived");
});

test("needs you: waiting first, then failed, then stuck; newest first within each", () => {
  const s = buildRecap([
    th("stuck", "starting", 45),
    th("fail-old", "failed", 300),
    th("fail-new", "failed", 20),
    th("q", "idle", 50, { needs_input: true }),
    th("dec", "idle", 90, { decision: { question: "Keep A or B?" } }),
    th("work", "running", 1),
  ], opts);
  assert.equal(s[0].header, "Needs you");
  assert.deepEqual(ids(s[0]), ["dec", "q", "fail-new", "fail-old", "stuck"]);
  assert.deepEqual(ids(s[1]), ["work"]); // shown once: needs-you threads aren't repeated in Today
});

test("needs you: waiting threads stay whatever their age; old failures and stuck starts don't", () => {
  const week = 7 * 24 * 60;
  const s = buildRecap([
    th("q-old", "idle", week, { needs_input: true }),
    th("fail-old", "failed", week),
    th("stuck-old", "starting", week),
  ], opts);
  assert.deepEqual(s.map((x) => x.id), ["needs", "today"]);
  assert.deepEqual(ids(s[0]), ["q-old"]);
  assert.equal(s[1].rows.length, 0);
});

test("today: working first, then starting, then the rest, newest activity first", () => {
  const s = buildRecap([
    th("done-new", "idle", 2),
    th("work-old", "running", 200),
    th("start", "starting", 3),
    th("work-new", "running", 5),
    th("asleep", "asleep", 60),
  ], opts);
  const today = s.find((x) => x.id === "today")!;
  assert.deepEqual(ids(today), ["work-new", "work-old", "start", "done-new", "asleep"]);
  assert.equal(today.rows[0].running, true);
  assert.equal(today.rows[2].running, false);
});

test("day sections: one per earlier day in the authority's zone, newest first, within days", () => {
  const ago = (d: number, h = 0) => (d * 24 + h) * 60;
  // 15:00 local now; 16 hours ago is 23:00 yesterday local but already 04:00 today in UTC.
  const threads = [
    th("y1", "idle", 16 * 60),
    th("y2", "idle", ago(1, 2)),
    th("d2", "idle", ago(2)),
    th("d5", "idle", ago(5)),
    th("t", "idle", 10),
  ];
  let s = buildRecap(threads, opts);
  assert.deepEqual(s.map((x) => x.header), ["Today", "Yesterday · Dec 4"]);
  assert.deepEqual(ids(s[1]), ["y1", "y2"]);
  s = buildRecap(threads, { ...opts, days: 7 });
  assert.deepEqual(s.map((x) => x.header), ["Today", "Yesterday · Dec 4", "Dec 3", "Nov 30"]);
  // In UTC, y1 (04:00 Dec 5) counts as today.
  s = buildRecap(threads, { ...opts, tz: "UTC" });
  assert.deepEqual(ids(s[0]), ["t", "y1"]);
  // Days with nothing in them have no section; days: 1 is today alone.
  assert.deepEqual(buildRecap(threads, { ...opts, days: 1 }).map((x) => x.id), ["today"]);
});

test("day keys and headers", () => {
  assert.equal(dayKey(NOW, TZ), "2026-12-05");
  assert.equal(dayKey(Date.parse("2026-12-06T03:00:00Z"), TZ), "2026-12-05");
  assert.equal(dayKey(Date.parse("2026-12-06T03:00:00Z"), "UTC"), "2026-12-06");
  assert.equal(daysBefore("2026-03-01", 1), "2026-02-28");
  assert.equal(daysBefore("2026-01-01", 1), "2025-12-31");
  assert.equal(dayHeader("2026-12-05", "2026-12-05"), "Today");
  assert.equal(dayHeader("2026-12-04", "2026-12-05"), "Yesterday · Dec 4");
  assert.equal(dayHeader("2026-12-01", "2026-12-05"), "Dec 1");
  assert.equal(dayHeader("2025-12-31", "2026-01-02"), "Dec 31, 2025");
});

test("filters: project by id or name, showFinished, and what isn't a thread", () => {
  const threads = [
    th("a", "running", 1, { project: "p-rx" }),
    th("b", "idle", 2, { project: "p-site" }),
    th("c", "idle", 3, { project: "p-rx" }),
    th("mgr", "running", 1, { kind: "manager" }),
    th("lead", "idle", 1, { kind: "lead" }),
    th("past", "idle", 1, { kind: "lead.past" }),
    th("agent", "running", 1, { name: "scout-1", parent: "a" }),
  ];
  const names = { "p-rx": "r-x", "p-site": "site" };
  assert.deepEqual(ids(buildRecap(threads, opts)[0]), ["a", "b", "c"]);
  assert.deepEqual(ids(buildRecap(threads, { ...opts, project: "p-site", projectNames: names })[0]), ["b"]);
  assert.deepEqual(ids(buildRecap(threads, { ...opts, project: "R-X", projectNames: names })[0]), ["a", "c"]);
  assert.deepEqual(ids(buildRecap(threads, { ...opts, project: "nope", projectNames: names })[0]), []);
  // showFinished false keeps threads at work, and Needs you.
  const s = buildRecap([...threads, th("q", "idle", 4, { needs_input: true }), th("s", "starting", 2)], { ...opts, showFinished: false });
  assert.deepEqual(s.map((x) => [x.id, ids(x)]), [["needs", ["q"]], ["today", ["a", "s"]]]);
});

test("the cap: limit rows, then N more; an expanded section shows them all", () => {
  const many = Array.from({ length: 15 }, (_, i) => th(`t${i}`, "idle", i + 1));
  let today = buildRecap(many, opts)[0];
  assert.equal(today.rows.length, 6);
  assert.equal(today.more, 9);
  assert.equal(today.total, 15);
  assert.deepEqual(ids(today).slice(0, 2), ["t0", "t1"]);
  today = buildRecap(many, { ...opts, limit: 10 })[0];
  assert.equal(today.more, 5);
  today = buildRecap(many, { ...opts, expanded: new Set(["today"]) })[0];
  assert.equal(today.rows.length, 15);
  assert.equal(today.more, 0);
});

test("rows: icon and tone from the status, project and snippet, PR number or status", () => {
  const names = { "p-rx": "r-x" };
  let r = recapRow(th("a", "running", 1, { title: "  Fix   the login\nbug ", last: "Pushed\nthe fix.", pr: { pr: 99 } }), NOW, { projectNames: names });
  assert.deepEqual([r.title, r.subtitle, r.value, r.icon, r.tone, r.running], ["Fix the login bug", "r-x · Pushed the fix.", "#99", "bolt", "accent", true]);
  r = recapRow(th("b", "idle", 1, { task_pr: { pr: 7 } }), NOW); // the local view's field
  assert.equal(r.value, "#7");
  r = recapRow(th("c", "idle", 1, { decision: { question: "Merge A or B?" }, last: "Both pass." }), NOW, { projectNames: names });
  assert.deepEqual([r.value, r.subtitle, r.icon, r.tone], ["Decision", "r-x · Merge A or B?", "bell", "warning"]);
  r = recapRow(th("d", "starting", 125), NOW);
  assert.deepEqual([r.value, r.icon, r.tone], ["Stuck 2h", "clock", "warning"]);
  r = recapRow(th("e", "lost", 1, { project: undefined }), NOW);
  assert.deepEqual([r.value, r.tone, r.subtitle], ["Lost", "danger", undefined]);
  r = recapRow(th("f", "running", 1, { last: "", step: "Bash go test ./..." }), NOW, { projectNames: names });
  assert.equal(r.subtitle, "r-x · Bash go test ./...");
  // A thread on another authority names it.
  r = recapRow(th("g", "idle", 1, { authority: "friday", last: "Done." }), NOW, { projectNames: names, localAuthority: "jarvis" });
  assert.equal(r.subtitle, "r-x · friday · Done.");
  r = recapRow({ id: "h", status: "idle" }, NOW);
  assert.deepEqual([r.title, r.value, r.icon], ["h", "Done", "check"]);
});

test("local threads override the pack's copies; the pack adds other authorities'", () => {
  const merged = mergeThreads(
    [th("a", "running", 5, { authority: "jarvis", last: "old" }), th("r", "idle", 5, { authority: "friday" })],
    [th("a", "idle", 1, { authority: "jarvis", needs_input: true })],
  );
  assert.deepEqual(merged.map((t) => [t.id, t.status, t.authority]), [["a", "idle", "jarvis"], ["r", "idle", "friday"]]);
  assert.equal(merged[0].needs_input, true);
});

test("catalog: ThreadRecap's schema, in the guide and the composer brief", () => {
  const p = BLOCKS.ThreadRecap.props;
  assert.equal(BLOCKS.ThreadRecap.group, "rux");
  assert.ok(p.safeParse({}).success);
  assert.ok(p.safeParse({ days: 3, project: "r-x", showFinished: false }).success);
  for (const bad of [{ days: 0 }, { days: 15 }, { days: 1.5 }, { showFinished: "yes" }, { project: "" }]) assert.ok(!p.safeParse(bad).success, JSON.stringify(bad));
  const js = blockSchemas().ThreadRecap as { properties: Record<string, { type?: string; minimum?: number; maximum?: number }> };
  assert.deepEqual(Object.keys(js.properties), ["days", "project", "showFinished"]);
  assert.equal(js.properties.days.minimum, 1);
  assert.equal(js.properties.days.maximum, 14);
  assert.match(describeCatalog(), /- ThreadRecap \{ days\?: integer/);
  assert.match(systemPrompt(), /use the live ThreadRecap block, never hand-written ListRows/);
});

test("the Today starter workspace uses ThreadRecap beside Chat", () => {
  const today = STARTERS[0].setup.workspaces.find((w) => w.name === "Today");
  assert.ok(today, "no Today workspace");
  const els = Object.values(today!.panels.today.spec.elements);
  assert.ok(els.some((e) => e.type === "ThreadRecap"));
  assert.ok(els.some((e) => e.type === "Chat"));
  assert.ok(!els.some((e) => e.type === "ListRow"), "a daily brief of hand-written rows goes stale");
});
