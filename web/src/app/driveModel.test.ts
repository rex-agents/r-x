import { test } from "node:test";
import assert from "node:assert/strict";
import {
  announce, backoff, bendOf, budgetText, clip, CURSOR_FILLS, cursorColor, curvePoint, drivingLabel, fnv1a, inkFor, isPrintable, moveDuration, nameOf, parseKey, readingOrder, roleOf, staleRef,
} from "./driveModel";

test("fnv1a is the 32-bit FNV-1a the terminal uses", () => {
  assert.equal(fnv1a(""), 2166136261);
  assert.equal(fnv1a("a"), 0xe40c292c);
  assert.equal(fnv1a("t-tuinext/t-impl-claude"), 3842594016);
});

test("cursor colours: the lead is the theme's mint, helpers hash over the terminal's palette", () => {
  assert.deepEqual([...CURSOR_FILLS], ["#5b8def", "#e8a23b", "#a77bf3", "#e5607a", "#22b2c9", "#ec7f42", "#5fae5a", "#d36fc6"]);
  assert.equal(cursorColor({ id: "lead-today", kind: "lead" }), null);
  // Pinned: the same ids get the same colours in the terminal (internal/rux/tuinext).
  assert.equal(cursorColor({ id: "t-tuinext/t-impl-claude", kind: "helper" })!.fill, "#5b8def"); // 3842594016 % 8 = 0
  assert.equal(cursorColor({ id: "t-impl-codex", kind: "helper" })!.fill, "#a77bf3"); // % 8 = 2
  assert.equal(cursorColor({ id: "a", kind: "helper" })!.fill, "#22b2c9"); // % 8 = 4
  // Stable across calls.
  assert.deepEqual(cursorColor({ id: "x/y", kind: "helper" }), cursorColor({ id: "x/y", kind: "helper" }));
});

test("ink reads on its fill", () => {
  assert.equal(inkFor("#ffffff"), "#14110F");
  assert.equal(inkFor("#000000"), "#FFFFFF");
  assert.equal(inkFor("#e8a23b"), "#14110F");
});

test("parseKey: names, modifiers, mod per platform", () => {
  assert.deepEqual(parseKey("mod+k", true), { key: "k", code: "KeyK", meta: true, ctrl: false, shift: false, alt: false });
  assert.deepEqual(parseKey("mod+k", false), { key: "k", code: "KeyK", meta: false, ctrl: true, shift: false, alt: false });
  const st = parseKey("shift+Tab", true);
  assert.equal(st.key, "Tab"); assert.equal(st.shift, true);
  assert.equal(parseKey("esc", true).key, "Escape");
  assert.equal(parseKey("pagedown", true).key, "PageDown");
  assert.equal(parseKey("ArrowDown", true).code, "ArrowDown");
  assert.equal(parseKey("space", true).key, " ");
  assert.equal(parseKey("space", true).code, "Space");
  assert.equal(parseKey("shift+a", true).key, "A");
  assert.equal(parseKey("+", true).key, "+");
  assert.equal(parseKey("ctrl++", true).key, "+");
  assert.equal(parseKey("f5", true).key, "F5");
  assert.equal(isPrintable(parseKey("a", true)), true);
  assert.equal(isPrintable(parseKey("mod+a", true)), false);
  assert.equal(isPrintable(parseKey("Enter", true)), false);
});

test("roleOf: role attribute first, else the tag", () => {
  assert.equal(roleOf({ tag: "DIV", role: "option" }), "option");
  assert.equal(roleOf({ tag: "DIV", role: "tab extra" }), "tab");
  assert.equal(roleOf({ tag: "BUTTON", role: "presentation" }), "button");
  assert.equal(roleOf({ tag: "A", href: true }), "link");
  assert.equal(roleOf({ tag: "INPUT", type: "checkbox" }), "checkbox");
  assert.equal(roleOf({ tag: "INPUT", type: "search" }), "searchbox");
  assert.equal(roleOf({ tag: "INPUT" }), "textbox");
  assert.equal(roleOf({ tag: "INPUT", type: "range" }), "slider");
  assert.equal(roleOf({ tag: "TEXTAREA" }), "textbox");
  assert.equal(roleOf({ tag: "SELECT" }), "combobox");
  assert.equal(roleOf({ tag: "DIV", editable: true }), "textbox");
  assert.equal(roleOf({ tag: "DIV" }), "generic");
});

test("nameOf: the first source with text, collapsed and clipped to 80", () => {
  assert.equal(nameOf({ ariaLabel: "  Archive ", text: "x" }), "Archive");
  assert.equal(nameOf({ ariaLabel: "", labelledBy: "Your  name", text: "x" }), "Your name");
  assert.equal(nameOf({ text: "\n Send \n" }), "Send");
  assert.equal(nameOf({ placeholder: "Search" }), "Search");
  const long = nameOf({ text: "a ".repeat(100) });
  assert.ok(long.length <= 80 && long.endsWith("…"));
  assert.equal(clip("abc", 2), "a…");
});

test("readingOrder: rows top to bottom, then left to right, with slack", () => {
  const items = [{ id: "c", top: 100, left: 0 }, { id: "b", top: 12, left: 50 }, { id: "a", top: 10, left: 5 }];
  assert.deepEqual(readingOrder(items).map((x) => x.id), ["a", "b", "c"]);
  assert.deepEqual(readingOrder([{ id: "r", top: 14, left: 5 }, { id: "l", top: 10, left: 90 }]).map((x) => x.id), ["r", "l"]);
});

test("budgetText: dedupes, joins and cuts at the budget", () => {
  assert.deepEqual(budgetText(["# Title", " a  b ", "# Title", ""]), { text: "# Title\na b", truncated: false });
  const r = budgetText(["x".repeat(60), "y".repeat(60)], 100);
  assert.equal(r.truncated, true);
  assert.ok(r.text.length <= 101);
});

test("the cursor's curve starts and ends on its points and bows to one side", () => {
  const a = { x: 0, y: 0 }, b = { x: 400, y: 0 };
  assert.deepEqual(curvePoint(a, b, 0, 0.5), a);
  const end = curvePoint(a, b, 1, 0.5);
  assert.ok(Math.abs(end.x - 400) < 1e-9 && Math.abs(end.y) < 1e-9);
  assert.ok(curvePoint(a, b, 0.5, 0.5).y > 10);
  assert.ok(curvePoint(a, b, 0.5, -0.5).y < -10);
  assert.ok(moveDuration(a, a) === 350 && moveDuration(a, { x: 5000, y: 0 }) === 700);
  const bend = bendOf("t-x");
  assert.ok(Math.abs(bend) >= 0.3 && Math.abs(bend) <= 0.7 && bend === bendOf("t-x"));
});

test("announcements and labels", () => {
  assert.equal(announce("impl-claude", "click", "Archive"), "impl-claude clicked Archive");
  assert.equal(announce("Lead", "type", "Message", { text: "hi", submit: true }), "Lead typed “hi” in Message and sent it");
  assert.equal(announce("Lead", "press", "", { key: "Escape" }), "Lead pressed Escape");
  assert.equal(announce("Lead", "hover", "x"), null);
  assert.equal(drivingLabel(1), "1 agent is using your screen");
  assert.equal(drivingLabel(2), "2 agents are using your screen");
  assert.equal(staleRef("e12"), "stale ref e12: look again");
  assert.equal(backoff(1, 0.5), 1000);
  assert.equal(backoff(20, 0.5), 30000);
});
