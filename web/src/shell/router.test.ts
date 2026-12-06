// The router against a fake address bar: picking a thread opens its route, Back (in-app or the
// browser's) leaves it without bouncing, and picking again opens it again.
import "../testing/browserGlobals";
import { test } from "node:test";
import assert from "node:assert/strict";
import type { WorkspaceDef } from "./setup";

// ---------- A fake address bar (location + history + popstate) ----------

const g = globalThis as Record<string, unknown>;
const listeners = new Map<string, Set<() => void>>();
g.addEventListener = (type: string, f: () => void) => { if (!listeners.has(type)) listeners.set(type, new Set()); listeners.get(type)!.add(f); };
g.removeEventListener = (type: string, f: () => void) => { listeners.get(type)?.delete(f); };
const loc = { pathname: "/next", search: "", hash: "#/agents" }; // a workspace, not home
g.location = loc;
let entries = [loc.hash];
let at = 0;
const urlHash = (url: string) => { const i = url.indexOf("#"); return i < 0 ? "" : url.slice(i); };
g.history = {
  state: null,
  pushState(_s: unknown, _t: string, url: string) { entries = [...entries.slice(0, at + 1), urlHash(url)]; at = entries.length - 1; loc.hash = entries[at]; },
  replaceState(_s: unknown, _t: string, url: string) { entries[at] = urlHash(url); loc.hash = entries[at]; },
};
/** The browser's Back button: the previous entry, then popstate. */
function browserBack() { at = Math.max(0, at - 1); loc.hash = entries[at]; listeners.get("popstate")?.forEach((f) => f()); }

const { setApp, uiState } = await import("../app/store");
const { back, navigate, pathOf, startRouter } = await import("./router");
const { blockActions } = await import("../render/actions");

const one = (type: string) => ({ root: "a", elements: { a: { type, props: {} } } });
const routed: WorkspaceDef = {
  id: "agents", name: "Agents",
  layout: "list", panels: { list: { title: "Agents", spec: one("ThreadList") } },
  routes: { "/:thread": { title: "Agent", scene: one("Chat") } },
} as WorkspaceDef;
const plain: WorkspaceDef = {
  id: "plain", name: "Plain",
  layout: { split: "row", children: ["list", "chat"] },
  panels: { list: { title: "Threads", spec: one("ThreadList") }, chat: { title: "Chat", spec: one("Chat") } },
} as WorkspaceDef;

const pick = (id: string | null) => uiState.set("/selection/thread", id);
const sel = () => uiState.get("/selection/thread");

setApp({ workspaces: [routed, plain], active: routed.id });
startRouter();

test("pick opens the thread's route", () => {
  pick("97");
  assert.equal(pathOf(routed.id), "/97");
  assert.equal(loc.hash, "#/agents/97");
});

test("in-app back stays on the list", () => {
  back();
  assert.equal(pathOf(routed.id), "/");
  assert.equal(loc.hash, "#/agents");
  uiState.set("/ui/unrelated", 1); // any later state change mustn't replay the old pick
  assert.equal(pathOf(routed.id), "/");
});

test("re-picking the same thread opens it again", () => {
  pick("97");
  assert.equal(pathOf(routed.id), "/97");
});

test("browser back behaves like in-app back", () => {
  browserBack();
  assert.equal(loc.hash, "#/agents");
  assert.equal(pathOf(routed.id), "/");
  uiState.set("/ui/unrelated", 2);
  assert.equal(pathOf(routed.id), "/");
  pick("97");
  assert.equal(pathOf(routed.id), "/97");
});

test("the selectThread action opens the route too", async () => {
  back();
  assert.equal(pathOf(routed.id), "/");
  await blockActions.selectThread({ threadId: "97" });
  assert.equal(pathOf(routed.id), "/97");
});

test('navigate("..") and navigate("/") don\'t bounce', () => {
  navigate("..");
  assert.equal(pathOf(routed.id), "/");
  pick("98");
  assert.equal(pathOf(routed.id), "/98");
  navigate("/");
  assert.equal(pathOf(routed.id), "/");
  uiState.set("/ui/unrelated", 3);
  assert.equal(pathOf(routed.id), "/");
});

test("a selection alone doesn't open a route when one renders", () => {
  // Selected elsewhere (a workspace without routes), then the routed one shows: it stays on "/".
  setApp({ active: plain.id });
  pick("42");
  setApp({ active: routed.id });
  uiState.set("/ui/unrelated", 4);
  assert.equal(pathOf(routed.id), "/");
});

test("forward to a thread route selects its thread", () => {
  pick("50");
  assert.equal(pathOf(routed.id), "/50");
  browserBack();
  assert.equal(pathOf(routed.id), "/");
  at += 1; loc.hash = entries[at]; listeners.get("popstate")?.forEach((f) => f()); // Forward
  assert.equal(pathOf(routed.id), "/50");
  assert.equal(sel(), "50");
});

test("a workspace without routes keeps its selection (Chat follows it)", () => {
  setApp({ active: plain.id });
  pick("7");
  uiState.set("/ui/unrelated", 5);
  assert.equal(sel(), "7");
  assert.equal(pathOf(plain.id), "/");
});
