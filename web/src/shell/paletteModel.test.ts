import { test } from "node:test";
import assert from "node:assert/strict";
import { matches, moveActive, paletteRows, paletteSections, type PaletteInput } from "./paletteModel";

const base: PaletteInput = {
  query: "", canAsk: true, canDesign: true, voidKey: "⌘⇧H", here: "cd",
  workspaces: [{ id: "ms", name: "Messages", glyph: "MS", sub: "Threads and projects" }, { id: "cd", name: "Code", glyph: "CD", sub: "r-x in an editor" }],
  needs: [{ id: "t1", title: "trust the signing certificate?", sub: "rox-macos", status: "waiting" }, { id: "t2", title: "Rebuild the docs site", sub: "failed at deploy", status: "failed" }],
  sources: [{ id: "p-rx", name: "r-x", where: "~/Developer/r-x" }],
  commands: [{ id: "undo", label: "Undo the last workspace change", hint: "⌘Z", icon: "undo" }],
};

test("palette, no query: go to (the void first, you're here) and needs you; no ask, sources or commands", () => {
  const s = paletteSections(base);
  assert.deepEqual(s.map((x) => x.id), ["goto", "needs"]);
  const go = s[0].rows;
  assert.equal(go[0].kind, "void");
  assert.equal(go[0].trail, "⌘⇧H");
  assert.equal(go.find((r) => r.id === "ws:cd")?.trail, "you’re here");
  assert.equal(go.find((r) => r.id === "ws:ms")?.trail, undefined);
  assert.equal(s[1].rows[0].label, "Decision: trust the signing certificate?");
  assert.equal(s[1].rows[1].status, "failed");
});

test("palette, a query: ask the lead first, then design, sources, filtered places and commands", () => {
  const s = paletteSections({ ...base, query: "r-x" });
  assert.deepEqual(s.map((x) => x.id), ["ask", "sources", "goto"]);
  assert.equal(s[0].rows[0].label, "Ask your agent: “r-x”");
  assert.equal(s[0].rows[1].kind, "design");
  assert.equal(s[2].rows.map((r) => r.label).join(), "Code"); // "r-x in an editor"
  const u = paletteSections({ ...base, query: "undo" });
  assert.deepEqual(u.map((x) => x.id), ["ask", "commands"]);
  // Without the lead or a composer there's nothing to ask.
  assert.deepEqual(paletteSections({ ...base, query: "undo", canAsk: false, canDesign: false }).map((x) => x.id), ["commands"]);
  assert.equal(paletteRows(u).length, 3);
});

test("matching and moving", () => {
  assert.ok(matches("the vo", "The void"));
  assert.ok(!matches("void x", "The void"));
  assert.ok(matches("", "anything"));
  assert.equal(moveActive(0, -1, 4), 3);
  assert.equal(moveActive(3, 1, 4), 0);
  assert.equal(moveActive(2, 1, 0), 0);
});
