import { test } from "node:test";
import assert from "node:assert/strict";
import { byRound, countsLine, liveLinks, reactOf, reviewLine, reviewer, scope, sendLabel, sortReviews, whereOf, type ReviewInfo, type ReviewNote, type ReviewQueue } from "./reviewsModel";

const rv = (id: string, o: Partial<ReviewInfo> = {}): ReviewInfo => ({
  id, thread: "t1", title: id, port: 5173, path: "/", kind: "web", placement: "tunnel", round: 0, created: "2026-12-01T10:00:00Z", links: [], counts: {}, ...o,
});
const note = (id: string, o: Partial<ReviewNote> = {}): ReviewNote => ({ id, review: "rv-a", kind: "pin", comment: id, url: "https://h/shop?x=1", at: "2026-12-01T10:00:00Z", status: "new", round: 0, ...o });

test("a Reviews block naming a review shows only that review's notes", () => {
  const q: ReviewQueue = { reviews: [rv("rv-a"), rv("rv-b")], notes: [note("n1"), note("n2", { review: "rv-b" })] };
  assert.deepEqual(scope(q, "rv-b").notes.map((n) => n.id), ["n2"]);
  assert.deepEqual(scope(q, "rv-b").reviews.map((r) => r.id), ["rv-b"]);
  assert.equal(scope(q).notes.length, 2);
});

test("one review in its first round has no round headings; later rounds come first, the current one marked", () => {
  assert.equal(byRound([note("n1"), note("n2")], [rv("rv-a")])[0].heading, undefined);
  const gs = byRound([note("old", { round: 0 }), note("new", { round: 1 })], [rv("rv-a", { round: 1 })]);
  assert.deepEqual(gs.map((g) => g.heading), ["Round 2 · now", "Round 1 · before the agent's changes"]);
  assert.deepEqual(gs.map((g) => g.notes[0].id), ["new", "old"]);
});

test("notes say where they were left and who left them", () => {
  assert.equal(whereOf(note("n", { element: { selector: "button.buy" } })), "/shop?x=1 · button.buy");
  assert.equal(whereOf(note("n", { sim: { name: "iPhone 16", app_name: "Shop", element: { role: "button", label: "Buy" } }, point: { x: 10.4, y: 20.6 } })), "iPhone 16 · Shop · button “Buy” · 10,21 px");
  assert.equal(reactOf(note("n", { element: { components: ["Card", "Grid"], source: "src/Card.tsx:3:1" } })), "<Card> in <Grid> · src/Card.tsx:3:1");
  assert.equal(reactOf(note("n")), "");
  assert.deepEqual(reviewer(note("n", { reviewer: { kind: "tailnet", name: "Sam" } })), { name: "Sam", badge: "verified", verified: true });
  assert.equal(reviewer(note("n", { reviewer: { kind: "link", name: "Ana" } })).badge, "via link");
});

test("reviews: live first, their state, counts and links that still work", () => {
  const rs = sortReviews([rv("old", { stopped: true, created: "2026-12-02T00:00:00Z" }), rv("live")]);
  assert.deepEqual(rs.map((r) => r.id), ["live", "old"]);
  assert.equal(reviewLine(rv("a", { round: 1 })), "round 2 · port 5173");
  assert.equal(reviewLine(rv("a", { kind: "sim", device_name: "iPhone 16", placement: "host" })), "round 1 · 📱 iPhone 16 on this host");
  assert.equal(reviewLine(rv("a", { stopped: true })), "stopped");
  assert.equal(countsLine(rv("a", { counts: { new: 2, sent: 1 } })), "2 new · 1 sent · 0 done · 0 dismissed");
  const links = [{ id: "l1", state: "open" }, { id: "l2", state: "revoked" }, { id: "l3", state: "claimed" }] as ReviewInfo["links"];
  assert.deepEqual(liveLinks(rv("a", { links })).map((l) => l.id), ["l1", "l3"]);
  assert.equal(sendLabel(0), "Pick notes to send");
  assert.equal(sendLabel(3), "Send 3 to the agent");
});
