import { hasExpression } from "../data/presets";
import { test } from "node:test";
import assert from "node:assert/strict";
import { z } from "zod";
import type { Spec } from "@json-render/core";
import { BLOCKS } from "../render/catalog";
import { WORKSPACE_PRESETS } from "../ds/presets";
import { readFileSync } from "node:fs";
import { join } from "node:path";
import { parseSetup } from "./compose";
import { examplesDoc } from "./examplesDoc";
import { barePanel, chromeOf, drawsOwnChrome, forDevice, setupSchema, STARTERS, tvFullScreenPanel, type WorkspaceDef } from "./setup";

const starter = () => STARTERS.find((s) => s.id === "homescreen")!;
const ws = (name: string) => ({ ...starter().setup.workspaces.find((w) => w.name === name)!, id: name }) as WorkspaceDef;

/** Every spec of a workspace: its panels, device designs, routes and overlays. */
function specsOf(w: Omit<WorkspaceDef, "id">): [string, Spec][] {
  const out: [string, Spec][] = [];
  for (const [id, p] of Object.entries(w.panels)) out.push([`${w.name}/${id}`, p.spec]);
  for (const [d, v] of Object.entries(w.adapt ?? {})) for (const [id, p] of Object.entries(v?.panels ?? {})) out.push([`${w.name}/${d}/${id}`, p.spec]);
  for (const [r, rd] of Object.entries(w.routes ?? {})) {
    if (rd.scene) out.push([`${w.name}${r}`, rd.scene]);
    for (const [id, p] of Object.entries(rd.panels ?? {})) out.push([`${w.name}${r}/${id}`, p.spec]);
    for (const [id, o] of Object.entries(rd.overlays ?? {})) out.push([`${w.name}${r}#${id}`, o.spec]);
  }
  for (const [id, o] of Object.entries(w.overlays ?? {})) out.push([`${w.name}#${id}`, o.spec]);
  return out;
}

test("the homescreen starter has the canvas's eight example workspaces, each with its artboard's preset", () => {
  const s = starter();
  assert.ok(s, "?starter=homescreen exists");
  const names = s.setup.workspaces.map((w) => [w.name, w.theme?.name]);
  assert.deepEqual(names, [
    ["Messages", "Daylight"], ["Release Room", "Void"], ["Team", "Dusk"], ["Code", "Graphite"], ["Wiki", "Paper"], ["Notebook", "Ink"], ["Living Room", "Cinema"], ["Den", "Ember"],
  ]);
  for (const w of s.setup.workspaces) assert.ok(Object.values(WORKSPACE_PRESETS).includes(w.theme as never), w.name);
  // Every starter stays under the setup's workspace cap.
  for (const st of STARTERS) assert.ok(setupSchema.safeParse(st.setup).success, st.id);
});

test("every element of every example (routes, overlays, device designs) is a catalog block with valid props, and it survives the parser", () => {
  const s = starter();
  for (const w of s.setup.workspaces) {
    for (const [where, sp] of specsOf(w)) {
      assert.ok(sp.elements[sp.root], `${where}: root`);
      for (const [k, el] of Object.entries(sp.elements)) {
        const def = (BLOCKS as Record<string, { props: z.ZodType }>)[el.type];
        assert.ok(def, `${where} ${k}: ${el.type}`);
        // A prop bound to state ({$state}, {$bindState}) is resolved at render time; check the literal ones.
        // A prop holding an expression ({$state}, {$item}, {$computed}…) is resolved at render time; check the rest.
        const props = (el.props ?? {}) as Record<string, unknown>;
        const r = def.props.safeParse(props);
        const issues = (r.error?.issues ?? []).filter((i) => !hasExpression(props[String(i.path[0])]));
        assert.ok(!issues.length, `${where} ${k} (${el.type}): ${JSON.stringify(issues)}`);
        for (const c of el.children ?? []) assert.ok(sp.elements[c], `${where} ${k}: child ${c}`);
      }
    }
  }
  const { setup, problems } = parseSetup(JSON.stringify(s.setup));
  assert.deepEqual(problems, []);
  assert.equal(setup.workspaces.length, 8);
  // The parser keeps each example's chrome.
  assert.deepEqual(setup.workspaces.map((w) => w.chrome ?? "app"), s.setup.workspaces.map((w) => w.chrome ?? "app"));
});

test("an example that draws its own header or rail has no app top bar; each has a terminal design", () => {
  for (const w of starter().setup.workspaces) {
    if (drawsOwnChrome(w)) assert.equal(chromeOf(w), "none", `${w.name} draws its own header or rail`);
    assert.ok(w.adapt?.terminal?.layout, `${w.name}: adapt.terminal`);
  }
  // As on the canvas, only the TV rooms (whose TV design fills the screen anyway) keep the app bar
  // elsewhere; Messages's large-title Sidebar is its header.
  assert.deepEqual(starter().setup.workspaces.filter((w) => chromeOf(w) === "app").map((w) => w.name), ["Living Room", "Den"]);
  // The single-panel examples fill the screen with no tab strip; Messages's "/" is its own scene.
  for (const n of ["Release Room", "Team", "Code", "Wiki", "Notebook"]) assert.equal(barePanel(ws(n), "desktop"), Object.keys(ws(n).panels)[0], n);
  assert.equal(barePanel(ws("Living Room"), "desktop"), null, "the TV rooms tile on a desktop, under the app bar");
});

test("the examples use the library blocks INVENTORY §3 names for them", () => {
  const types = (name: string) => new Set(specsOf(ws(name)).flatMap(([, sp]) => Object.values(sp.elements).map((e) => e.type)));
  const want: Record<string, string[]> = {
    "Release Room": ["WorkspaceHeader", "Notification", "Document", "Checklist", "Decision", "StatusPill", "LeadChat"],
    Messages: ["Sidebar", "PinnedStrip", "ThreadList", "Conversation", "NewThread", "ThreadInspector"],
    Team: ["Sidebar", "SidebarSection", "ThreadList", "Conversation", "ThreadInspector"],
    Code: ["WorkspaceHeader", "TreeList", "CodeEditor", "RunLog", "ConversationHeader", "ThreadList", "Conversation", "StatusBar"],
    Wiki: ["WorkspaceHeader", "TreeList", "Document", "Outline", "SuggestedEdit", "Composer"],
    Notebook: ["Sidebar", "TreeList", "TabStrip", "Document", "StatusBar", "Outline"],
    "Living Room": ["TVScreen", "TVHero", "TVShelf", "TVVoiceHint"],
    Den: ["TVScreen", "TVTabBar", "TVHero", "TVButtonRow", "TVShelf", "TVVoiceHint"],
  };
  for (const [n, list] of Object.entries(want)) for (const t of list) assert.ok(types(n).has(t), `${n} uses ${t}`);
  // Nothing outside the library: no generic Chat or FileExplorer stands in any more.
  for (const n of Object.keys(want)) for (const t of ["Chat", "FileExplorer"]) assert.ok(!types(n).has(t), `${n} uses ${t}`);
});

test("the Go side's copy of the examples (termui/testdata/homescreen.json) is current: npm run examples", () => {
  const file = JSON.parse(readFileSync(join(process.cwd(), "..", "internal", "rux", "termui", "testdata", "homescreen.json"), "utf8"));
  assert.deepEqual(file, JSON.parse(JSON.stringify(examplesDoc())));
});

test("Wiki reads and Notebook writes a Document; the TV rooms fill a TV", () => {
  const docMode = (name: string) => specsOf(ws(name)).flatMap(([, sp]) => Object.values(sp.elements)).filter((e) => e.type === "Document").map((e) => (e.props as { mode?: string }).mode);
  assert.ok(docMode("Wiki").includes("read"));
  assert.ok(docMode("Notebook").includes("write"));
  for (const n of ["Living Room", "Den"]) {
    assert.equal(tvFullScreenPanel(ws(n)), "tv", n);
    assert.equal(forDevice(ws(n), "desktop").adapted, false, `${n} keeps panels off the TV`);
  }
});
