import { test } from "node:test";
import assert from "node:assert/strict";
import { createElement as h } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { helperOf, presenceTip, youInitial } from "./presenceModel";
import { PresenceStack } from "./presence";

test("the lead's popover: its name, its state, how to talk to it", () => {
  assert.deepEqual(presenceTip({ kind: "lead", name: "Your agent", status: "Working", pressable: true }), ["Your agent", "working", "Your lead agent: tap to talk"]);
  assert.deepEqual(presenceTip({ kind: "lead", name: "friday", status: "Ready" }), ["friday", "ready", "Your lead agent"]);
});

test("a helper's popover: title, project, status; missing parts are left out", () => {
  assert.deepEqual(presenceTip({ kind: "helper", title: "Fix login", project: "web", status: "working" }), ["Fix login", "web", "working"]);
  assert.deepEqual(presenceTip({ kind: "helper", title: "Fix login" }), ["Fix login"]);
  assert.deepEqual(helperOf({ id: "t1", status: "running", title: "" }, "api"), { title: "t1", project: "api", status: "working" });
  assert.deepEqual(helperOf({ id: "t2", status: "waiting", title: "Ship it" }), { title: "Ship it", project: undefined, status: "waiting" });
});

test("your popover: You and the initial, with a hint when it's the stand-in", () => {
  assert.deepEqual(youInitial("chris"), { initial: "C", fallback: false });
  assert.deepEqual(youInitial(undefined), { initial: "Y", fallback: true });
  assert.deepEqual(youInitial("  "), { initial: "Y", fallback: true });
  assert.deepEqual(presenceTip({ kind: "you", initial: "C" }), ["You", "Initial C"]);
  const tip = presenceTip({ kind: "you", initial: "Y", fallback: true });
  assert.equal(tip.length, 3);
  assert.match(tip[2], /"you" prop/);
});

test("every circle is focusable and described by its own role=tooltip popover", () => {
  const html = renderToStaticMarkup(h(PresenceStack, {
    state: "working", helpers: [{ title: "Fix login", project: "web", status: "working" }], you: "Y", youFallback: true, onLead: () => {},
  }));
  const tips = [...html.matchAll(/<span class="presence-tip" role="tooltip" id="([^"]+)" hidden=""/g)].map((m) => m[1]);
  assert.equal(tips.length, 3);
  for (const id of tips) assert.ok(html.includes(`aria-describedby="${id}"`), `a circle points at ${id}`);
  assert.equal(new Set(tips).size, 3);
  assert.match(html, /<button type="button" class="presence-avatar lead" aria-label="Your agent" aria-describedby=/);
  assert.equal((html.match(/tabindex="0"/g) ?? []).length, 2, "the helper and you circles take focus (the lead is a button)");
  assert.ok(html.includes("Your lead agent: tap to talk") && html.includes("Fix login") && html.includes("web") && html.includes("set the &quot;you&quot; prop"));
});
