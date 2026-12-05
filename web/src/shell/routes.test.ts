import { test } from "node:test";
import assert from "node:assert/strict";
import type { WorkspaceDef } from "./setup";
import { STARTERS } from "./setup";
import { parseSetup, systemPrompt } from "./compose";
import { MESSAGES_WORKSPACE } from "./starterMessages";
import {
  backPath, decisionOwner, fillPath, formatHash, matchRoute, parseHash, pathForSelection, presentationFor, resolveLink, resolveRoute, routeChain, surfaceShowsDecision, validPattern,
} from "./routes";

const one = (type: string, props: Record<string, unknown> = {}) => ({ root: "a", elements: { a: { type, props } } });
const ws: WorkspaceDef = {
  id: "m", name: "Messages",
  layout: { split: "row", children: ["list", "home"] },
  panels: { list: { title: "Threads", spec: one("ThreadList") }, home: { title: "Home", spec: one("Text", { text: "Pick one" }) } },
  theme: { colors: { accent: "#2f6bff" } },
  overlays: { filters: { kind: "drawer", title: "Filters", spec: one("Text", { text: "f" }), anchor: "end" } },
  routes: {
    "/t/:thread": { title: "Conversation", layout: { split: "row", children: ["list", "chat"] }, panels: { chat: { title: "Chat", spec: one("Chat") } }, overlays: { more: { kind: "menu", title: "More", spec: one("Text", { text: "m" }) } }, theme: { density: "compact" } },
    "/t/:thread/files": { title: "Files", layout: { split: "row", children: ["files", "chat"] }, panels: { files: { title: "Files", spec: one("FileExplorer") } } },
    "/t/:thread/info": { title: "Details", present: "dialog", scene: one("ThreadInfo") },
    "/t/new": { title: "Odd one", scene: one("Text", { text: "static wins" }) },
    "/new": { title: "New thread", present: "sheet", over: "/", scene: one("NewThread") },
    "/p/:project": { title: "Project", scene: one("ThreadList", { project: { $state: "/route/params/project" } }) },
  },
};

test("route patterns: lowercase words and :params, nothing else", () => {
  for (const p of ["/", "/new", "/t/:thread", "/t/:thread/files", "/p/:project"]) assert.ok(validPattern(p), p);
  for (const p of ["", "new", "/t/", "/T", "/t/:", "/a/:x/:x", "/a b", "/1/2/3/4/5/6/7"]) assert.ok(!validPattern(p), p);
});

test("a path matches the most specific route, and params fill back", () => {
  assert.deepEqual(matchRoute(ws, "/t/97"), { pattern: "/t/:thread", params: { thread: "97" } });
  assert.deepEqual(matchRoute(ws, "/t/new"), { pattern: "/t/new", params: {} }); // static beats :thread
  assert.deepEqual(matchRoute(ws, "/t/97/files"), { pattern: "/t/:thread/files", params: { thread: "97" } });
  assert.equal(matchRoute(ws, "/nope"), null);
  assert.equal(fillPath("/t/:thread/files", { thread: "a b" }), "/t/a%20b/files");
  assert.equal(fillPath("/t/:thread", {}), null);
  assert.deepEqual(routeChain(ws, "/t/:thread/files"), ["/", "/t/:thread", "/t/:thread/files"]);
  assert.deepEqual(routeChain(ws, "/new"), ["/", "/new"]);
});

test("v1 workspaces resolve to their base layout at every path", () => {
  const v1: WorkspaceDef = { id: "a", name: "A", layout: "list", panels: { list: ws.panels.list } };
  const r = resolveRoute(v1, "/t/97", "desktop");
  assert.equal(r.pattern, "/");
  assert.equal(r.surface.kind, "panels");
  assert.equal(r.surface.kind === "panels" && r.surface.layout, "list");
  assert.equal(backPath(v1, r), null);
});

test("children inherit: overlays, theme, panels and the surface", () => {
  const conv = resolveRoute(ws, "/t/97", "desktop");
  assert.equal(conv.surface.kind === "panels" && Object.keys(conv.surface.panels).join(), "list,chat");
  assert.deepEqual(Object.keys(conv.overlays).sort(), ["filters", "more"]);
  assert.equal(conv.theme?.density, "compact");
  const files = resolveRoute(ws, "/t/97/files", "desktop");
  // Its layout names its own panel and its parent's (chat).
  assert.equal(files.surface.kind === "panels" && Object.keys(files.surface.panels).join(), "files,chat");
  assert.deepEqual(Object.keys(files.overlays).sort(), ["filters", "more"]);
  assert.equal(files.theme?.density, "compact");
  assert.equal(backPath(ws, files), "/t/97");
  assert.equal(backPath(ws, conv), "/");
});

test("a presented route opens over the route under it, and keeps its address", () => {
  const info = resolveRoute(ws, "/t/97/info", "desktop");
  assert.equal(info.present, "dialog");
  assert.equal(info.under?.path, "/t/97"); // the nearest page above it
  assert.equal(info.surface, info.under?.surface);
  assert.equal(info.content?.spec.elements.a.type, "ThreadInfo");
  assert.equal(backPath(ws, info), "/t/97");
  const sheet = resolveRoute(ws, "/new", "desktop");
  assert.equal(sheet.under?.path, "/");
  assert.equal(sheet.present, "sheet");
});

test("links fill from the current route; '..' goes back", () => {
  const conv = resolveRoute(ws, "/t/97", "desktop");
  assert.equal(resolveLink(ws, conv, "/t/:thread/files"), "/t/97/files");
  assert.equal(resolveLink(ws, conv, "files"), "/t/97/files");
  assert.equal(resolveLink(ws, conv, ".."), "/");
  assert.equal(resolveLink(ws, resolveRoute(ws, "/", "desktop"), "/t/:thread"), null); // nothing to fill it with
  assert.equal(resolveLink(ws, conv, "/p/:project", { project: "rx" }), "/p/rx");
});

test("a selection moves a routed workspace to that thread", () => {
  assert.equal(pathForSelection(ws, { pattern: "/", params: {} }, "thread", "42"), "/t/42");
  assert.equal(pathForSelection(ws, { pattern: "/t/:thread/files", params: { thread: "97" } }, "thread", "42"), "/t/42/files");
  assert.equal(pathForSelection(ws, { pattern: "/t/:thread", params: { thread: "42" } }, "thread", "42"), null);
  assert.equal(pathForSelection({ routes: {} }, { pattern: "/", params: {} }, "thread", "42"), null);
});

test("addresses: #/<workspace><path>", () => {
  assert.equal(formatHash("Messages", "/t/97/files"), "#/messages/t/97/files");
  assert.equal(formatHash("Command center", "/"), "#/command-center");
  assert.deepEqual(parseHash("#/messages/t/97/files"), { workspace: "messages", path: "/t/97/files" });
  assert.deepEqual(parseHash("#/messages"), { workspace: "messages", path: "/" });
  assert.equal(parseHash("#nolive"), null);
});

test("each overlay kind adapts to phones", () => {
  assert.equal(presentationFor("dialog", "phone"), "card");
  assert.equal(presentationFor("popover", "phone"), "bottomSheet");
  assert.equal(presentationFor("drawer", "phone"), "fullSheet");
  assert.equal(presentationFor("toast", "phone"), "banner");
  assert.equal(presentationFor("menu", "phone"), "actionSheet");
  assert.equal(presentationFor("popover", "desktop"), "popover");
});

test("decisions show in one place: inline when the route draws it, else the workspace's dialog, else the lead's", () => {
  // /t/97 shows a Chat that follows the route's thread: the decision is already in the conversation, no dialog.
  const conv = resolveRoute(ws, "/t/97", "desktop");
  assert.equal(decisionOwner(conv, "97"), "inline");
  assert.equal(decisionOwner(conv, "12"), "system");
  // Its dialog over the same conversation (/t/97/info) sits on that surface: still inline.
  assert.equal(decisionOwner(resolveRoute(ws, "/t/97/info", "desktop"), "97"), "inline");
  // Without the surface (older callers), or a surface that doesn't draw it: the workspace's dialog.
  assert.equal(decisionOwner({ params: { thread: "97" } }, "97"), "workspace");
  assert.equal(decisionOwner(resolveRoute(ws, "/", "desktop"), "12", { selected: "12" }), "workspace");
  assert.equal(decisionOwner(resolveRoute(ws, "/", "desktop"), "12", { shown: ["3", "12"] }), "workspace");
  // A Chat or Decision pinned to another thread doesn't draw this one; one pinned to it does.
  const pinned = (spec: ReturnType<typeof one>) => ({ ...ws, routes: { "/t/:thread": { title: "T", scene: spec } } }) as WorkspaceDef;
  assert.equal(decisionOwner(resolveRoute(pinned(one("Chat", { threadId: "5" })), "/t/97", "desktop"), "97"), "workspace");
  assert.equal(decisionOwner(resolveRoute(pinned(one("Decision", { thread: "97", variant: "row" })), "/t/97", "desktop"), "97"), "inline");
  assert.equal(decisionOwner(resolveRoute(pinned(one("Decision", { question: "Static?", options: [{ label: "x" }] })), "/t/97", "desktop"), "97"), "workspace");
  assert.equal(decisionOwner(resolveRoute(pinned(one("AgentSession", { agent: "thread/97" })), "/t/97", "desktop"), "97"), "inline");
});

test("the composer's routes are repaired like its panels", () => {
  const answer = {
    workspaces: [{
      name: "Mail", layout: "list", panels: { list: { title: "Threads", spec: one("ThreadList") } },
      overlays: { bad: { kind: "dialog", title: "Bad", spec: one("Bogus") } },
      routes: {
        "/t/:thread": { layout: { split: "row", children: ["list", "ghost", "chat"] }, panels: { chat: { title: "Chat", spec: one("Chat") } } },
        "/x/": { scene: one("Text", { text: "x" }) },
        "/sheet": { present: "sheet" },
        "/both": { scene: one("Text", { text: "s" }), layout: "list" },
        "/over": { present: "dialog", over: "/nowhere", scene: one("Text", { text: "o" }) },
      },
    }],
  };
  const { setup, problems } = parseSetup(JSON.stringify(answer));
  const w = setup.workspaces[0];
  assert.deepEqual(Object.keys(w.routes ?? {}).sort(), ["/both", "/over", "/sheet", "/t/:thread"]);
  assert.deepEqual(w.routes?.["/t/:thread"].layout, { split: "row", children: ["list", "chat"] });
  assert.equal(w.routes?.["/sheet"].present, undefined);
  assert.equal(w.routes?.["/both"].layout, undefined);
  assert.equal(w.routes?.["/over"].over, undefined);
  assert.equal(w.overlays, undefined);
  const all = problems.join("\n");
  for (const want of [`"/x/" isn't a route path`, "a sheet route needs a scene", "a scene or a layout, not both", `over names "/nowhere"`, `overlay "bad" had nothing valid left`]) {
    assert.ok(all.includes(want), `missing ${want} in\n${all}`);
  }
});

test("the composer is told about routes, and the Messages starter is valid", () => {
  assert.match(systemPrompt(), /ROUTES AND OVERLAYS/);
  assert.ok(STARTERS.some((s) => s.id === "messages"));
  const { setup, problems } = parseSetup(JSON.stringify({ workspaces: [MESSAGES_WORKSPACE] }));
  assert.deepEqual(problems, []);
  assert.deepEqual(Object.keys(setup.workspaces[0].routes ?? {}).sort(), ["/new", "/p/:project", "/t/:thread", "/t/:thread/files", "/t/:thread/info"]);
  const m = { ...MESSAGES_WORKSPACE, id: "m" } as WorkspaceDef;
  assert.equal(resolveRoute(m, "/t/97", "desktop").surface.kind, "scene");
  assert.equal(resolveRoute(m, "/t/97/files", "desktop").surface.kind, "panels");
  assert.equal(resolveRoute(m, "/new", "phone").under?.path, "/");
});

test("a Conversation on the route's thread draws its decision inline, so no dialog repeats it", () => {
  const surface = (props: Record<string, unknown>) => ({ kind: "scene", from: "/t/:thread", spec: one("Conversation", props) }) as never;
  assert.equal(surfaceShowsDecision(surface({ density: "bubbles" }), "t1", "t1"), true);
  assert.equal(surfaceShowsDecision(surface({ thread: "t2" }), "t1", "t1"), false);
  assert.equal(surfaceShowsDecision(surface({ decision: "none" }), "t1", "t1"), false);
});
