import { test } from "node:test";
import assert from "node:assert/strict";

test("screens classify as phone, tablet, desktop or tv", async () => {
  // device.ts touches window at load; give it just enough.
  const g = globalThis as Record<string, unknown>;
  g.window = { innerWidth: 1280, addEventListener() {} };
  g.matchMedia = () => ({ matches: false, addEventListener() {} });
  g.localStorage = { getItem: () => null, setItem() {}, removeItem() {} };
  g.document = { documentElement: { dataset: {} } };
  Object.defineProperty(g, "navigator", { value: { userAgent: "" }, configurable: true });
  const { classify } = await import("./device");
  const ua = "Mozilla/5.0";
  assert.equal(classify({ width: 390, coarse: true, hover: false, ua }), "phone");
  assert.equal(classify({ width: 1024, coarse: true, hover: false, ua }), "tablet");
  assert.equal(classify({ width: 1024, coarse: false, hover: true, ua }), "desktop"); // a small laptop window
  assert.equal(classify({ width: 1440, coarse: false, hover: true, ua }), "desktop");
  assert.equal(classify({ width: 1920, coarse: true, hover: false, ua }), "tv");
  // iPads in landscape are tablets, as Apple treats them (11" is 1194 px wide, 13" is 1366 px).
  assert.equal(classify({ width: 1194, coarse: true, hover: false, ua }), "tablet");
  assert.equal(classify({ width: 1366, coarse: true, hover: false, ua }), "tablet");
  assert.equal(classify({ width: 1599, coarse: true, hover: false, ua }), "tablet");
  // A touch laptop or an iPad with a trackpad hovers: desktop once it's past the old tablet width.
  assert.equal(classify({ width: 1366, coarse: true, hover: true, ua }), "desktop");
  assert.equal(classify({ width: 1024, coarse: true, hover: true, ua }), "tablet");
  assert.equal(classify({ width: 1280, coarse: false, hover: true, ua: "Mozilla/5.0 (SMART-TV; Linux; Tizen 6.0)" }), "tv");
  assert.equal(classify({ width: 960, coarse: false, hover: false, ua: "Mozilla/5.0 (Linux; Android 9; AFTMM) Silk" }), "tv");
});
