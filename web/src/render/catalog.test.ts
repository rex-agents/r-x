import { test } from "node:test";
import assert from "node:assert/strict";
import { z } from "zod";
import { ACTION_NAMES, ACTIONS, BLOCKS, blockSchemas, describeCatalog } from "./catalog";
import { STARTERS } from "../shell/setup";
import { parseSetup } from "../shell/compose";

test("every catalog action can be bound from a pane header", () => {
  for (const a of Object.keys(ACTIONS)) assert.ok((ACTION_NAMES as readonly string[]).includes(a), a);
});

test("SplitView and SplitPane props validate", () => {
  const pane = BLOCKS.SplitPane.props as z.ZodType;
  assert.ok(pane.safeParse({ title: "Threads", tabs: ["List", "Tree"], actions: [{ icon: "plus", label: "New", action: { action: "openBlock", params: { block: "NewThread" } } }] }).success);
  assert.ok(pane.safeParse({ actions: [{ icon: "dots", label: "More", menu: [{ label: "Refresh", action: { action: "askAgent", params: { prompt: "x" } } }] }] }).success);
  assert.ok(!pane.safeParse({ tabs: ["Only one"] }).success);
  assert.ok(!pane.safeParse({ role: "footer" }).success);
  assert.ok(!pane.safeParse({ width: 40 }).success);
  assert.ok(!pane.safeParse({ actions: [{ icon: "nope", label: "x" }] }).success);
  assert.ok(!pane.safeParse({ actions: [{ icon: "plus", label: "x", action: { action: "launchMissiles" } }] }).success);
  const view = BLOCKS.SplitView.props as z.ZodType;
  assert.ok(view.safeParse({ id: "mail", stackBelow: 0 }).success);
  assert.ok(!view.safeParse({ id: "has space" }).success);
});

test("the server gets a JSON Schema per block, and the guide documents SplitPane's header", () => {
  const s = blockSchemas() as Record<string, { properties?: Record<string, unknown>; additionalProperties?: boolean }>;
  assert.deepEqual(Object.keys(s).sort(), Object.keys(BLOCKS).sort());
  assert.ok(s.SplitPane.properties?.actions);
  assert.equal(s.SplitPane.additionalProperties, false);
  const guide = describeCatalog();
  assert.match(guide, /- SplitView \{/);
  assert.match(guide, /actions\?: \[\{icon, label, action\?, menu\?\}\]/);
});

test("the Browse starter (a SplitView) survives the agent-output parser untouched", () => {
  const setup = STARTERS[0].setup;
  const { setup: out, problems } = parseSetup(JSON.stringify(setup));
  assert.deepEqual(problems, []);
  const browse = out.workspaces.find((w) => w.name === "Browse")!;
  const els = Object.values(browse.panels.browse.spec.elements);
  assert.equal(els.filter((e) => e.type === "SplitPane").length, 3);
});
