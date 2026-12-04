import { test } from "node:test";
import assert from "node:assert/strict";
import { COLLAPSE_PULL, DEFAULTS, dragTo, effectiveWidth, keyTo, mergeSaved, roomFor, sideSpec, splitKey } from "./splitModel";

const sb = sideSpec("sidebar", {});
const insp = sideSpec("inspector", { width: 300, minWidth: 200, maxWidth: 400 });

test("specs clamp to sane limits", () => {
  assert.deepEqual(sb, DEFAULTS.sidebar);
  assert.equal(sideSpec("sidebar", { width: 900 }).width, DEFAULTS.sidebar.max);
  const odd = sideSpec("inspector", { minWidth: 50, maxWidth: 10 });
  assert.equal(odd.min, 120); // floor
  assert.equal(odd.max, 120); // never below min
});

test("the content keeps its minimum width", () => {
  assert.equal(roomFor(sb, 1000, 300, 320), 380);
  assert.equal(roomFor(sb, 600, 300, 320), sb.min); // never below the pane's own minimum
  assert.equal(roomFor(sb, 0, 0, 320), sb.max); // not measured yet
  assert.equal(effectiveWidth(sb, 500, 380), 380);
  assert.equal(effectiveWidth(sb, undefined, 1000), 240);
});

test("dragging resizes within limits; the sidebar grows rightwards, the inspector leftwards", () => {
  assert.deepEqual(dragTo("sidebar", sb, 240, 60, 1000), { width: 300, collapsed: false });
  assert.deepEqual(dragTo("sidebar", sb, 240, 400, 1000), { width: sb.max, collapsed: false });
  assert.deepEqual(dragTo("sidebar", sb, 240, 400, 350), { width: 350, collapsed: false }); // room wins
  assert.deepEqual(dragTo("inspector", insp, 300, -50, 1000), { width: 350, collapsed: false });
  assert.deepEqual(dragTo("inspector", insp, 300, 50, 1000), { width: 250, collapsed: false });
  assert.deepEqual(dragTo("sidebar", sb, 240, -70, 1000), { width: sb.min, collapsed: false }); // stops at min first
});

test("pulling well past the minimum collapses, unless the pane isn't collapsible", () => {
  const dx = -(240 - sb.min + COLLAPSE_PULL + 1);
  assert.equal(dragTo("sidebar", sb, 240, dx, 1000).collapsed, true);
  assert.equal(dragTo("sidebar", { ...sb, collapsible: false }, 240, dx, 1000).collapsed, false);
  assert.equal(dragTo("inspector", insp, 300, 300 - insp.min + COLLAPSE_PULL + 1, 1000).collapsed, true);
});

test("keyboard: arrows move the divider, Home/End jump, Enter collapses and restores", () => {
  assert.deepEqual(keyTo("sidebar", sb, 240, false, "ArrowRight", false, 1000), { width: 248, collapsed: false });
  assert.deepEqual(keyTo("sidebar", sb, 240, false, "ArrowLeft", true, 1000), { width: 200, collapsed: false });
  assert.deepEqual(keyTo("inspector", insp, 300, false, "ArrowLeft", false, 1000), { width: 308, collapsed: false });
  assert.deepEqual(keyTo("sidebar", sb, sb.min, false, "ArrowLeft", false, 1000), { width: sb.min, collapsed: true });
  assert.deepEqual(keyTo("sidebar", sb, 240, true, "ArrowRight", false, 1000), { width: sb.min, collapsed: false }); // reopens at min
  assert.equal(keyTo("sidebar", sb, 240, true, "ArrowLeft", false, 1000), null);
  assert.deepEqual(keyTo("sidebar", sb, 240, false, "End", false, 300), { width: 300, collapsed: false });
  assert.deepEqual(keyTo("sidebar", sb, 240, false, "Home", false, 1000), { width: sb.min, collapsed: false });
  assert.deepEqual(keyTo("sidebar", sb, 240, false, "Enter", false, 1000), { width: 240, collapsed: true });
  assert.deepEqual(keyTo("sidebar", sb, 240, true, "Enter", false, 1000), { width: 240, collapsed: false });
  assert.equal(keyTo("sidebar", { ...sb, collapsible: false }, 240, false, "Enter", false, 1000), null);
  assert.equal(keyTo("sidebar", sb, 240, false, "a", false, 1000), null);
});

test("saved state keeps only what differs from the spec", () => {
  let s = mergeSaved(undefined, "sidebar", sb, { width: 300.4 });
  assert.deepEqual(s, { sidebar: { width: 300 } });
  s = mergeSaved(s, "inspector", insp, { collapsed: true });
  assert.deepEqual(s, { sidebar: { width: 300 }, inspector: { collapsed: true } });
  s = mergeSaved(s, "sidebar", sb, { width: 240, collapsed: false }); // a reset
  assert.deepEqual(s, { inspector: { collapsed: true } });
  // A pane that starts collapsed saves "open" as the difference.
  assert.deepEqual(mergeSaved({}, "inspector", insp, { collapsed: false }, true), { inspector: { collapsed: false } });
  assert.equal(splitKey("browse", undefined), "browse/split");
  assert.equal(splitKey("browse", "mail"), "browse/mail");
});
