import { test } from "node:test";
import assert from "node:assert/strict";
import { z } from "zod";
import { BLOCKS } from "../render/catalog";
import { WORKSPACE_PRESETS } from "../ds/presets";
import { parseSetup } from "./compose";
import { forDevice, setupSchema, STARTERS, tvFullScreenPanel, type WorkspaceDef } from "./setup";

const starter = () => STARTERS.find((s) => s.id === "homescreen")!;

test("the homescreen starter has the canvas's seven workspaces, each with its artboard's theme", () => {
  const s = starter();
  assert.ok(s, "?starter=homescreen exists");
  const names = s.setup.workspaces.map((w) => [w.name, w.theme?.name]);
  assert.deepEqual(names, [
    ["Messages", "Daylight"], ["Team", "Dusk"], ["Code", "Graphite"], ["Wiki", "Paper"], ["Notebook", "Ink"], ["Living Room", "Cinema"], ["Den", "Ember"],
  ]);
  for (const w of s.setup.workspaces) assert.ok(Object.values(WORKSPACE_PRESETS).includes(w.theme as never), w.name);
  // Every starter stays under the setup's workspace cap.
  for (const st of STARTERS) assert.ok(setupSchema.safeParse(st.setup).success, st.id);
});

test("every element of the homescreen starter is a catalog block with valid props, and it survives the parser", () => {
  const s = starter();
  for (const w of s.setup.workspaces) {
    const panels = [...Object.values(w.panels), ...Object.values(w.adapt?.tv?.panels ?? {})];
    for (const p of panels) {
      for (const [k, el] of Object.entries(p.spec.elements)) {
        const def = (BLOCKS as Record<string, { props: z.ZodType }>)[el.type];
        assert.ok(def, `${w.name} ${k}: ${el.type}`);
        // A prop bound to state ({$state: path}) is resolved at render time; check the literal ones.
        const literal = Object.fromEntries(Object.entries(el.props ?? {}).filter(([, v]) => !(v && typeof v === "object" && "$state" in v)));
        const r = def.props.safeParse(literal);
        assert.ok(r.success, `${w.name} ${k}: ${JSON.stringify(r.error?.issues)}`);
      }
    }
  }
  const { setup, problems } = parseSetup(JSON.stringify(s.setup));
  assert.deepEqual(problems, []);
  assert.equal(setup.workspaces.length, 7);
});

test("Wiki reads and Notebook writes a Document beside a FileExplorer; the TV rooms fill a TV", () => {
  const ws = starter().setup.workspaces;
  const types = (name: string) => Object.values(Object.values(ws.find((w) => w.name === name)!.panels)[0].spec.elements).map((e) => [e.type, (e.props as { mode?: string }).mode]);
  assert.ok(types("Wiki").some(([t, m]) => t === "Document" && m === "read"));
  assert.ok(types("Notebook").some(([t, m]) => t === "Document" && m === "write"));
  for (const n of ["Wiki", "Notebook"]) assert.ok(types(n).some(([t]) => t === "FileExplorer"), n);
  for (const n of ["Living Room", "Den"]) {
    const w = { ...ws.find((x) => x.name === n)!, id: n } as WorkspaceDef;
    assert.equal(tvFullScreenPanel(w), "tv", n);
    assert.equal(forDevice(w, "desktop").adapted, false, `${n} keeps panels off the TV`);
  }
});
