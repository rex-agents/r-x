import { test } from "node:test";
import assert from "node:assert/strict";
import { z } from "zod";
import {
  arrivalPointer, backTarget, findNext, focusEffect, FocusMemory, initialFocus, isBackKey, isSelectKey, keyToDir, move,
  orderTvAlertActions, type FocusNode,
} from "./tvModel";
import { BLOCKS, describeCatalog } from "../render/catalog";
import { TV_BLOCK_NAMES, TV_BLOCKS } from "../render/catalogTv";
import { parseSetup } from "../shell/compose";
import { STARTERS, TV_DASHBOARD, tvFullScreenPanel, type WorkspaceDef } from "../shell/setup";

// A TV screen on the 1920×1080 canvas: a tab bar, a row of four focusable stat tiles (a grid)
// and a shelf of cards whose last two are scrolled out of view.
const node = (id: string, x: number, y: number, w: number, h: number, group?: string, clipped?: boolean): FocusNode => ({ id, rect: { x, y, w, h }, group, clipped });
const tabs = [node("tab0", 760, 60, 120, 68, "tabs"), node("tab1", 900, 60, 120, 68, "tabs"), node("tab2", 1040, 60, 120, 68, "tabs")];
const grid = [80, 520, 960, 1400].map((x, i) => node(`tile${i}`, x, 200, 400, 220, "grid"));
const shelf = [80, 530, 980, 1430, 1880, 2330].map((x, i) => node(`card${i}`, x, 520, 410, 230, "shelf", x >= 1880));
const screen = [...tabs, ...grid, ...shelf];
const at = (id: string) => screen.find((n) => n.id === id)!;
const go = (from: string, dir: "up" | "down" | "left" | "right", memory?: FocusMemory) => move(at(from), screen, dir, memory)?.id ?? null;

test("spatial focus: down from the tab bar into the grid, and from the grid into the shelf, keeps the column", () => {
  assert.equal(go("tab1", "down"), "tile2"); // tab1 overlaps tile2 most closely (centres 960 vs 1160)
  assert.equal(go("tile0", "down"), "card0");
  assert.equal(go("tile2", "down"), "card2");
  assert.equal(go("tile3", "down"), "card3");
  assert.equal(go("card2", "up"), "tile2");
  assert.equal(go("tile0", "up"), "tab0"); // the nearest tab above
});

test("spatial focus: left and right move along a row, including onto a shelf's scrolled-out cards", () => {
  assert.equal(go("tile1", "right"), "tile2");
  assert.equal(go("tile2", "left"), "tile1");
  assert.equal(go("card3", "right"), "card4"); // clipped, but in the same shelf: the shelf scrolls
  assert.equal(go("card4", "right"), "card5");
  assert.equal(go("tab0", "right"), "tab1");
});

test("spatial focus: moving down into a shelf never lands on a card scrolled out of view", () => {
  const offRight = node("far", 1900, 200, 100, 220, "grid");
  assert.equal(move(offRight, [...screen, offRight], "down")?.id, "card3");
});

test("spatial focus: edges stop focus (nothing beyond), and an item above-left isn't 'left'", () => {
  assert.equal(go("card0", "left"), null); // tile0 is above it, not to its left
  assert.equal(go("tile0", "left"), null);
  assert.equal(go("card5", "right"), null);
  assert.equal(go("card1", "down"), null);
  assert.equal(go("tab1", "up"), null);
  assert.equal(go("tab2", "right"), null);
});

test("focus memory: coming back into a row returns to the item last focused there", () => {
  const memory = new FocusMemory();
  memory.remember(at("tile0"));
  memory.remember(at("card3"));
  assert.equal(go("card3", "up", memory), "tile0"); // geometrically tile3, but the grid remembers tile0
  memory.remember(at("tile0"));
  assert.equal(go("tile0", "down", memory), "card3"); // back to where the shelf was left
  // Moving within a row ignores memory; a remembered card that's scrolled out of view is skipped.
  assert.equal(go("card3", "left", memory), "card2");
  memory.remember(at("card5"));
  assert.equal(go("tile2", "down", memory), "card2");
  memory.forget("card5");
  assert.equal(memory.recall("shelf"), undefined);
});

test("initial focus: the item marked autofocus, else the top-left visible one", () => {
  assert.equal(initialFocus([...grid, ...shelf])?.id, "tile0");
  assert.equal(initialFocus(shelf)?.id, "card0");
  assert.equal(initialFocus(shelf, "card2")?.id, "card2");
  assert.equal(initialFocus(shelf, "missing")?.id, "card0");
  assert.equal(initialFocus([node("a", 500, 300, 10, 10), node("b", 100, 302, 10, 10)])?.id, "b"); // same row (within 8px): leftmost
  assert.equal(initialFocus([]), null);
});

test("Menu/Back: closes an alert, returns content focus to the selected tab, and does nothing on the tab bar", () => {
  assert.deepEqual(backTarget({ inModal: true, currentGroup: "shelf", tabBarGroup: "tabs", selectedTabId: "tab0" }), { kind: "dismiss" });
  assert.deepEqual(backTarget({ inModal: false, currentGroup: "shelf", tabBarGroup: "tabs", selectedTabId: "tab1" }), { kind: "focus", id: "tab1" });
  assert.deepEqual(backTarget({ inModal: false, currentGroup: "tabs", tabBarGroup: "tabs", selectedTabId: "tab1" }), { kind: "none" });
  assert.deepEqual(backTarget({ inModal: false, currentGroup: "shelf" }), { kind: "none" }); // no tab bar: the platform's Back
});

test("remote keys: arrows and D-pad keys move, Escape/Backspace/TV Back keys go back, Enter selects", () => {
  assert.equal(keyToDir("ArrowLeft"), "left");
  assert.equal(keyToDir("Down"), "down"); // older TV browsers
  assert.equal(keyToDir("a"), null);
  for (const e of [{ key: "Escape" }, { key: "Backspace" }, { key: "GoBack" }, { key: "Unidentified", keyCode: 461 }, { key: "Unidentified", keyCode: 10009 }]) assert.ok(isBackKey(e), JSON.stringify(e));
  assert.ok(!isBackKey({ key: "Enter" }));
  assert.ok(isSelectKey({ key: "Enter" }) && isSelectKey({ key: " " }) && !isSelectKey({ key: "Escape" }));
});

test("focus effect: a focused card lifts, casts a shadow and tilts toward the input, within a few degrees", () => {
  const rest = focusEffect({ focused: false, reducedMotion: false });
  assert.deepEqual([rest.scale, rest.tiltX, rest.tiltY, rest.shadow], [1, 0, 0, "none"]);
  const f = focusEffect({ focused: true, reducedMotion: false, pointer: { x: 1, y: -1 } });
  assert.equal(f.scale, 1.08);
  assert.equal(f.shadow, "lifted");
  assert.ok(f.shine && f.transition);
  assert.equal(f.tiltY, 6);
  assert.equal(f.tiltX, 6);
  assert.equal(focusEffect({ focused: true, reducedMotion: false, pointer: { x: 9, y: 0 } }).tiltY, 6); // clamped
  assert.equal(focusEffect({ focused: true, reducedMotion: false, size: "large" }).scale, 1.05);
  assert.equal(focusEffect({ focused: true, reducedMotion: false, size: "small" }).scale, 1.1);
  // Focus arriving from the left leans the card right, then it settles.
  assert.ok(focusEffect({ focused: true, reducedMotion: false, pointer: arrivalPointer("right") }).tiltY > 0);
  assert.deepEqual(arrivalPointer(null), { x: 0, y: 0 });
});

test("reduce motion: no parallax, no sheen, no animation; a highlighted, slightly larger card instead", () => {
  for (const pointer of [undefined, { x: 1, y: 1 }, arrivalPointer("left")]) {
    const f = focusEffect({ focused: true, reducedMotion: true, pointer, size: "small" });
    assert.deepEqual(f, { scale: 1.04, tiltX: 0, tiltY: 0, shine: false, shadow: "lifted", transition: false });
  }
  assert.equal(focusEffect({ focused: false, reducedMotion: true }).transition, false);
});

test("TV alerts: default on top, destructive next, Cancel at the bottom, at most three", () => {
  const order = orderTvAlertActions([{ label: "Cancel", role: "cancel" }, { label: "Stop", role: "destructive" }, { label: "Pause" }, { label: "Extra" }]);
  assert.deepEqual(order.map((a) => a.label), ["Pause", "Stop", "Cancel"]);
  assert.deepEqual(orderTvAlertActions([]).map((a) => a.label), ["OK"]);
});

test("the TV blocks are a catalog group with typed schemas", () => {
  for (const n of TV_BLOCK_NAMES) assert.equal((BLOCKS as Record<string, { group: string }>)[n]?.group, "tv", n);
  assert.deepEqual(Object.keys(TV_BLOCKS).sort(), [...TV_BLOCK_NAMES].sort());
  const card = BLOCKS.TVCard.props as z.ZodType;
  assert.ok(card.safeParse({ title: "Fix login", tone: "success", progress: 0.5, action: { action: "selectThread", params: { threadId: "x" } } }).success);
  assert.ok(!card.safeParse({ title: "x", progress: 2 }).success);
  assert.ok(!card.safeParse({ title: "x", size: "huge" }).success);
  assert.ok(!(BLOCKS.TVTabBar.props as z.ZodType).safeParse({ label: "x", tabs: [{ label: "Only" }] }).success);
  assert.ok(!(BLOCKS.TVButtonRow.props as z.ZodType).safeParse({ label: "x", buttons: [] }).success);
  assert.ok(!(BLOCKS.TVAlert.props as z.ZodType).safeParse({ title: "x", actions: [{ label: "a" }, { label: "b" }, { label: "c" }, { label: "d" }] }).success);
  assert.ok(!(BLOCKS.TVSection.props as z.ZodType).safeParse({ columns: 7 }).success);
  const guide = describeCatalog();
  assert.match(guide, /TV BLOCKS \(ONLY inside a workspace's adapt\.tv design/);
  assert.match(guide, /- TVShelf \{/);
});

test("the sample TV dashboard is valid, full screen on a TV, and survives the parser", () => {
  for (const [k, el] of Object.entries(TV_DASHBOARD.elements)) {
    const def = (BLOCKS as Record<string, { props: z.ZodType }>)[el.type];
    assert.ok(def, `${k}: ${el.type}`);
    assert.ok(def.props.safeParse(el.props).success, `${k}: ${JSON.stringify(def.props.safeParse(el.props).error?.issues)}`);
  }
  const ws = STARTERS[0].setup.workspaces.find((w) => w.name === "TV")!;
  assert.equal(tvFullScreenPanel({ ...ws, id: "w" } as WorkspaceDef), "tv");
  assert.equal(tvFullScreenPanel({ ...STARTERS[0].setup.workspaces[0], id: "x" } as WorkspaceDef), null);
  const { setup, problems } = parseSetup(JSON.stringify({ workspaces: [ws] }));
  assert.deepEqual(problems, []);
  assert.equal(setup.workspaces[0].adapt?.tv?.panels?.tv.spec.elements[setup.workspaces[0].adapt!.tv!.panels!.tv.spec.root].type, "TVScreen");
});

test("TV blocks outside a TV design, and dense controls in a TVScreen, are dropped", () => {
  const out = parseSetup(JSON.stringify({
    workspaces: [{
      name: "Mixed", layout: "p",
      panels: { p: { title: "Desk", spec: { root: "s", elements: { s: { type: "Stack", props: {}, children: ["c", "m"] }, c: { type: "TVCard", props: { title: "x" } }, m: { type: "Metric", props: { label: "a", value: 1 } } } } } },
      adapt: { tv: { layout: "t", panels: { t: { title: "TV", spec: { root: "r", elements: { r: { type: "TVScreen", props: { label: "TV" }, children: ["f", "c"] }, f: { type: "TextField", props: { label: "Name" } }, c: { type: "TVCard", props: { title: "ok" } } } } } } } },
    }],
  }));
  assert.ok(out.problems.some((p) => /TVCard is a TV block; it only belongs in adapt\.tv/.test(p)), out.problems.join("\n"));
  assert.ok(out.problems.some((p) => /TextField is too dense for a TV screen/.test(p)), out.problems.join("\n"));
  const w = out.setup.workspaces[0];
  assert.deepEqual(Object.values(w.panels.p.spec.elements).map((e) => e.type).sort(), ["Metric", "Stack"]);
  assert.deepEqual(Object.values(w.adapt!.tv!.panels!.t.spec.elements).map((e) => e.type).sort(), ["TVCard", "TVScreen"]);
});
