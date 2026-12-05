import "../testing/browserGlobals";
import { test } from "node:test";
import assert from "node:assert/strict";
import {
  CORNER, CORNER_IDLE, cornerDistance, cornerProximity, decisionKey, disarm, firstDecision, freshMessage, inHotCorner,
  isSwipeUp, leadPresence, leadThread, leakGeometry, needsOf, shouldOpen, trackCorner, versionLine, type LeadThread,
} from "./leadModel";

const W = 1440, H = 900;
const NOW = Date.parse("2026-12-05T20:00:00Z");
const at = (minsAgo: number) => new Date(NOW - minsAgo * 60_000).toISOString();
const th = (id: string, status: string, more: Partial<LeadThread> = {}): LeadThread => ({ id, status, updated: at(1), created: at(30), ...more });

test("proximity: 0 far away, 1 in the corner, in 0.1 steps", () => {
  assert.equal(cornerDistance(W, H, W, H), 0);
  assert.equal(cornerDistance(W - 3, H - 4, W, H), 5);
  assert.equal(cornerProximity(0, 0, W, H), 0);
  assert.equal(cornerProximity(W - 240, H, W, H), 0);
  assert.equal(cornerProximity(W, H, W, H), 1);
  assert.equal(cornerProximity(W - 120, H, W, H), 0.5);
  assert.equal(cornerProximity(W - 100, H, W, H), 0.6); // 0.583 rounds to 0.6
  // A pointer past the edge (a drag out of the window) counts as in the corner.
  assert.equal(cornerProximity(W + 10, H + 10, W, H), 1);
  for (let x = W - 300; x <= W; x += 7) {
    const p = cornerProximity(x, H - 20, W, H);
    assert.ok(p >= 0 && p <= 1);
    assert.equal(Math.round(p * 10) / 10, p);
  }
});

test("the hot corner is the very corner", () => {
  assert.ok(inHotCorner(W - 1, H - 1, W, H));
  assert.ok(inHotCorner(W - 3, H - 3, W, H));
  assert.ok(!inHotCorner(W - 4, H - 1, W, H));
  assert.ok(!inHotCorner(W - 1, H - 10, W, H));
});

test("the light leak grows and brightens with proximity", () => {
  assert.deepEqual(leakGeometry(0), { size: 200, opacity: 0.45 });
  assert.deepEqual(leakGeometry(1), { size: 360, opacity: 1 });
  assert.deepEqual(leakGeometry(0.5), { size: 280, opacity: 0.73 });
  assert.deepEqual(leakGeometry(7), leakGeometry(1));
});

test("dwell: pushing into the corner opens after DWELL ms, once, until the pointer leaves", () => {
  let s = trackCorner(CORNER_IDLE, { x: W - 50, y: H - 50, w: W, h: H, t: 0 });
  assert.equal(s.dwellAt, null);
  assert.ok(s.prox > 0);
  s = trackCorner(s, { x: W - 1, y: H - 1, w: W, h: H, t: 100 });
  assert.equal(s.dwellAt, 100 + CORNER.dwellMs);
  assert.ok(!shouldOpen(s, 200));
  // More samples in the corner don't push the deadline back.
  s = trackCorner(s, { x: W - 2, y: H - 1, w: W, h: H, t: 200 });
  assert.equal(s.dwellAt, 100 + CORNER.dwellMs);
  assert.ok(shouldOpen(s, 250));
  // Opened: disarmed while the pointer stays.
  s = disarm(s);
  s = trackCorner(s, { x: W - 1, y: H - 1, w: W, h: H, t: 400 });
  assert.ok(!shouldOpen(s, 10_000));
  // Leaving the corner re-arms it.
  s = trackCorner(s, { x: W - 30, y: H - 30, w: W, h: H, t: 500 });
  assert.ok(s.armed);
  s = trackCorner(s, { x: W, y: H, w: W, h: H, t: 600 });
  assert.ok(shouldOpen(s, 600 + CORNER.dwellMs));
});

test("dwell: passing through the corner doesn't open it", () => {
  let s = trackCorner(CORNER_IDLE, { x: W - 1, y: H - 1, w: W, h: H, t: 0 });
  s = trackCorner(s, { x: W - 40, y: H - 1, w: W, h: H, t: 60 });
  assert.equal(s.dwellAt, null);
  assert.ok(!shouldOpen(s, 1000));
});

test("touch: a swipe up from the corner opens, sideways or down doesn't", () => {
  assert.ok(isSwipeUp({ x: 380, y: 800 }, { x: 370, y: 740 }));
  assert.ok(!isSwipeUp({ x: 380, y: 800 }, { x: 380, y: 790 }));
  assert.ok(!isSwipeUp({ x: 380, y: 800 }, { x: 300, y: 760 }));
  assert.ok(!isSwipeUp({ x: 380, y: 700 }, { x: 380, y: 800 }));
});

test("needs: decisions and questions wait, failures count, archived never", () => {
  const ts = [
    th("a", "idle", { decision: { question: "Trust it?", options: [{ id: "y", label: "Trust" }] } }),
    th("b", "idle", { needs_input: true }),
    th("c", "failed"),
    th("d", "failed", { archived: true }),
    th("e", "running"),
  ];
  const n = needsOf(ts, NOW);
  assert.deepEqual(n.waiting.map((t) => t.id), ["a", "b"]);
  assert.deepEqual(n.failed.map((t) => t.id), ["c"]);
  assert.equal(n.label, "2 waiting · 1 failed");
  assert.equal(needsOf([th("x", "failed")], NOW).label, "1 failed");
  assert.equal(needsOf([], NOW).label, "");
});

test("the first decision is the one waiting longest, with options", () => {
  const d = (id: string, minsAgo: number, options = [{ id: "1", label: "Yes" }]) =>
    th(id, "idle", { decision: { question: "Q " + id, options, created: at(minsAgo) } });
  assert.equal(firstDecision([d("new", 5), d("old", 300), d("none", 900, [])])?.id, "old");
  assert.equal(firstDecision([th("x", "idle")]), undefined);
});

test("decision keys: 1-9 pick, 0 declines, others nothing", () => {
  const opts = [{ id: "trust" }, { id: "diff" }];
  assert.deepEqual(decisionKey("1", opts), { option: "trust" });
  assert.deepEqual(decisionKey("2", opts), { option: "diff" });
  assert.equal(decisionKey("3", opts), null);
  assert.deepEqual(decisionKey("0", opts), { decline: true });
  assert.equal(decisionKey("a", opts), null);
});

test("presence: needs you wins, then the lead's own state, then its agents", () => {
  const lead = th("L", "idle", { kind: "lead" });
  assert.equal(leadPresence(undefined, [], NOW).state, "asleep");
  assert.equal(leadPresence(lead, [lead], NOW).state, "ready");
  assert.deepEqual(leadPresence({ ...lead, status: "running", step: "Reading pull requests" }, [], NOW), { state: "thinking", caption: "Reading pull requests" });
  assert.equal(leadPresence({ ...lead, status: "waking" }, [], NOW).state, "thinking");
  assert.deepEqual(leadPresence(lead, [lead, th("w", "running"), th("v", "working")], NOW), { state: "working", caption: "2 agents working" });
  assert.equal(leadPresence({ ...lead, status: "asleep" }, [], NOW).state, "asleep");
  assert.equal(leadPresence(lead, [lead, th("w", "running"), th("f", "failed")], NOW).state, "needs");
});

test("today's lead is the newest lead thread", () => {
  const ts = [th("old", "idle", { kind: "lead", created: at(2000) }), th("new", "idle", { kind: "lead", created: at(10) }), th("w", "running"), th("gone", "destroyed", { kind: "lead", created: at(1) })];
  assert.equal(leadThread(ts)?.id, "new");
  assert.equal(leadThread([]), undefined);
});

test("version line and fresh messages", () => {
  assert.equal(versionLine({ v: 79, by: "composer" }), "v79 · composer");
  assert.equal(versionLine({ v: 3, by: "lead", who: "jarvis" }), "v3 · jarvis");
  assert.equal(versionLine(undefined), "");
  const lead = th("L", "idle", { kind: "lead", last: "Draft ready." });
  assert.equal(freshMessage(null, lead), null); // first sight
  assert.equal(freshMessage({ id: "L", last: "Draft ready." }, lead), null);
  assert.deepEqual(freshMessage({ id: "L", last: "On it." }, lead), { id: "L", last: "Draft ready." });
  assert.equal(freshMessage({ id: "other", last: "x" }, lead), null);
});
