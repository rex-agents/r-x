import { test } from "node:test";
import assert from "node:assert/strict";
import { dropFromLayout, forDevice, type WorkspaceDef } from "./setup";
import { mergeTheme } from "../ds/theme";
import { composePrompt, parseSetup, systemPrompt } from "./compose";

const chat = { title: "Chat", spec: { root: "c", elements: { c: { type: "Chat", props: {} } } } };
const list = { title: "Threads", spec: { root: "l", elements: { l: { type: "ThreadList", props: {} } } } };
const map = { title: "Map", spec: { root: "m", elements: { m: { type: "AgentMap", props: {} } } } };
const ws: WorkspaceDef = {
  id: "w", name: "Main", layout: { split: "row", children: ["list", "chat"] }, panels: { list, chat },
  adapt: {
    tv: { layout: { split: "row", children: ["map", "chat"] }, panels: { map }, theme: { type: { size: 20 } } },
    phone: { panels: { list: { ...list, title: "Compact" } } },
  },
};

test("a device's design picks its layout and panels; others use the base", () => {
  const tv = forDevice(ws, "tv");
  assert.deepEqual(Object.keys(tv.panels).sort(), ["chat", "map"]); // only what the tv layout names
  assert.equal(tv.theme?.type?.size, 20);
  const phone = forDevice(ws, "phone");
  assert.equal(phone.layout, ws.layout);
  assert.equal(phone.panels.list.title, "Compact"); // replaced by id
  const desk = forDevice(ws, "desktop");
  assert.equal(desk.adapted, false);
  assert.equal(desk.panels, ws.panels);
});

test("dropping a panel from a layout collapses what's left", () => {
  assert.equal(dropFromLayout({ split: "row", sizes: [30, 70], children: ["a", "b"] }, "a"), "b");
  assert.deepEqual(dropFromLayout({ split: "row", sizes: [20, 30, 50], children: ["a", { tabs: ["b", "c"] }, "d"] }, "b"),
    { split: "row", children: ["a", { tabs: ["c"] }, "d"], sizes: [20, 30, 50] });
  assert.equal(dropFromLayout("a", "a"), null);
});

test("themes layer group by group; a new background starts a new palette", () => {
  const app = { name: "Paper", mode: "light" as const, colors: { background: "#f6f3ee", text: "#1d1b18", accent: "#b4441c" }, type: { size: 16, scale: 1.25 } };
  const t = mergeTheme(app, { colors: { accent: "#0055ff" }, type: { size: 18 } });
  assert.deepEqual(t.colors, { background: "#f6f3ee", text: "#1d1b18", accent: "#0055ff" });
  assert.deepEqual(t.type, { size: 18, scale: 1.25 });
  const dark = mergeTheme(app, { colors: { background: "#101010", accent: "#ffcc00" } });
  assert.deepEqual(dark.colors, { background: "#101010", accent: "#ffcc00" }); // no light text left behind
  assert.equal(dark.mode, undefined); // follows the new background
  assert.equal(mergeTheme(app, undefined).name, "Paper");
});

test("the parser keeps scope, workspace themes and device designs, and repairs variants", () => {
  const raw = {
    scope: "workspace", theme: { name: "Night" },
    workspaces: [{
      name: "Main", layout: "chat", panels: { chat }, theme: { colors: { accent: "#ff0000" } },
      adapt: {
        tv: { layout: { split: "row", children: ["chat", "ghost", "map"] }, panels: { map, bad: { title: "Bad", spec: { root: "x", elements: { x: { type: "Nope", props: {} } } } } }, theme: { density: "comfortable" } },
        tablet: { layout: "ghost" },
      },
    }],
  };
  const { setup, problems } = parseSetup(JSON.stringify(raw));
  assert.equal(setup.scope, "workspace");
  const w = setup.workspaces[0];
  assert.equal(w.theme?.colors?.accent, "#ff0000");
  assert.deepEqual(w.adapt?.tv?.layout, { split: "row", children: ["chat", "map"] });
  assert.deepEqual(Object.keys(w.adapt?.tv?.panels ?? {}), ["map"]);
  assert.equal(w.adapt?.tablet, undefined);
  assert.ok(problems.some((p) => p.includes('"Nope" isn\'t a block')), problems.join("\n"));
  assert.ok(problems.some((p) => p.includes("tablet: its layout named no panels")), problems.join("\n"));
  // A theme-only answer (restyle without reshaping) needs no workspaces, whatever the scope.
  assert.equal(parseSetup(JSON.stringify({ scope: "workspace", theme: { name: "Warm" }, workspaces: [] })).setup.theme?.name, "Warm");
  assert.throws(() => parseSetup(JSON.stringify({ workspaces: [] })));
  assert.equal(parseSetup(JSON.stringify({ scope: "bar", theme: { name: "Bar" }, workspaces: [] })).setup.theme?.name, "Bar");
});

test("the prompt names the workspace on screen and the scope", () => {
  const cur = { workspaces: [{ name: "Main", layout: "chat", panels: { chat } }] };
  assert.match(composePrompt("calmer", cur, "Main", "auto"), /looking at the workspace "Main"[\s\S]*"workspace" \(only "Main"\) unless they explicitly ask/);
  assert.match(composePrompt("x", cur, "Main", "bar"), /"scope": "bar" and "workspaces": \[\]/);
  assert.equal(composePrompt("x", undefined, undefined, "auto"), "The person's request: x");
  const sys = systemPrompt();
  assert.match(sys, /SCOPE/);
  assert.match(sys, /ADAPTIVE DESIGN/);
  // The library's look is the default: no app top bar, the workspace draws its own header.
  assert.match(sys, /There is no app top bar[^.]*set "chrome": "none" on every workspace/);
  const ex = JSON.parse(sys.slice(sys.indexOf("{", sys.indexOf("EXAMPLE workspace"))));
  assert.equal(ex.chrome, "none");
  assert.ok(JSON.stringify(ex).includes('"WorkspaceHeader"'));
});
