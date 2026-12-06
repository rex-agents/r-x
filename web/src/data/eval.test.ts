import { test } from "node:test";
import assert from "node:assert/strict";
import { existsSync, readFileSync } from "node:fs";
import { join } from "node:path";
import { applySource, makeFunctions, pointer, pollSeconds, readURL, sourceOrder, writeRequest, type SourceDef } from "./eval";
import { checkDataRefs, repairSources } from "./validate";
import { dataGuide } from "./guide";
import { READS, WRITES } from "./catalog";

// The cases the Go side runs too (internal/rux/wsdata/wsdata_test.go).
const at = [join(process.cwd(), "..", "internal/rux/wsdata/testdata/cases.json"), join(process.cwd(), "internal/rux/wsdata/testdata/cases.json")].find(existsSync)!;
const C = JSON.parse(readFileSync(at, "utf8"));
const get = (p: string) => pointer(C.state, p);
const ids = (v: unknown) => (v as { id: string }[]).map((r) => r.id);

test("shared cases: sources", () => {
  for (const c of C.sources) {
    const got = applySource("input" in c ? c.input : C.rows, c.def as SourceDef, get);
    if (c.want === "$rows") assert.deepEqual(got, C.rows, c.name);
    else if (c.want) assert.deepEqual(ids(got), c.want, c.name);
    else if ("wantFirst" in c) assert.equal((got as { id: string }).id, c.wantFirst, c.name);
    else if ("wantGroups" in c) assert.deepEqual((got as { key: string; count: number; items: unknown[] }[]).map((g) => [g.key, g.count, ids(g.items)]), c.wantGroups, c.name);
    else assert.deepEqual(got, c.wantRaw, c.name);
  }
});

test("shared cases: urls, polls and order", () => {
  for (const c of C.urls) assert.equal(readURL(c.def, get), c.want, JSON.stringify(c.def));
  for (const c of C.polls) assert.equal(pollSeconds(c.def), c.want, JSON.stringify(c.def));
  for (const c of C.order) assert.deepEqual(sourceOrder(c.defs), c.want, JSON.stringify(c.defs));
});

test("shared cases: functions", () => {
  const fns = makeFunctions(() => Date.parse(C.now));
  for (const c of C.functions) assert.deepEqual(fns[c.fn](c.args), c.want, `${c.fn} ${JSON.stringify(c.args)}`);
});

test("shared cases: writes", () => {
  for (const c of C.writes) {
    const r = writeRequest(c.params);
    if (c.wantError) { assert.ok("error" in r, JSON.stringify(c.params)); assert.equal((r as { error: string }).error, c.wantError); continue; }
    assert.ok(!("error" in r), JSON.stringify(r));
    const { method, url, body } = r as { method: string; url: string; body?: unknown };
    assert.deepEqual({ method, url, ...(body ? { body } : {}) }, c.want);
  }
});

test("repairSources keeps what can run and says what it dropped", () => {
  const problems: string[] = [];
  const out = repairSources({ a: { get: "threads" }, b: { from: "a" }, c: { from: "zz" }, d: { get: "nope" } }, "Team", problems);
  assert.deepEqual(Object.keys(out ?? {}).sort(), ["a", "b"]);
  assert.equal(problems.length, 2);
  assert.match(problems.join("\n"), /source d reads "nope"/);
  assert.match(problems.join("\n"), /source c is from "zz"/);
  assert.equal(repairSources({}, "Team", []), undefined);
});

test("checkDataRefs: undeclared sources and calls rux doesn't allow", () => {
  const problems: string[] = [];
  const spec = { root: "l", elements: {
    l: { type: "Stack", props: { gap: { $state: "/data/gap" } }, repeat: { statePath: "/data/busy" }, children: ["r"] },
    r: { type: "Text", props: { text: { $template: "${title} ${/sources/other/status}" } }, on: { press: [{ action: "api", params: { call: "interrupt" } }, { action: "api", params: { call: "dropTables" } }] } },
  } };
  checkDataRefs([{ where: "Team", spec }], { busy: { get: "threads" } }, problems);
  assert.deepEqual(problems.sort(), [
    "Team: api call \"dropTables\" isn't a write rux allows",
    "Team: reads /data/gap, but the workspace has no source \"gap\" (add it to \"sources\")",
    "Team: reads /sources/other, but the workspace has no source \"other\" (add it to \"sources\")",
  ]);
});

test("the guide names every read, write and function", () => {
  const g = dataGuide();
  for (const n of [...Object.keys(READS), ...Object.keys(WRITES)]) assert.ok(g.includes(`- ${n} `), n);
  assert.match(g, /"repeat": \{"statePath": "\/data\/<name>"/);
  assert.match(g, /- ago \{value: time\}/);
});
