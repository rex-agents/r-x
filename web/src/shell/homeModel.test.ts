import { test } from "node:test";
import assert from "node:assert/strict";
import { homeFromAddress } from "./homeState";
import { atQuery, autocompleteKey, dropAtQuery, firstRunIdeas, glyphOf, homeIdeas, ideaStyle, IDEA_ROW, leadMessage, matchWorkspaces, presenceLine, type HomeWorkspace, type PresenceInput } from "./homeModel";

const WS: HomeWorkspace[] = ["Messages", "Team", "Code", "Wiki", "Notebook", "Living Room"].map((name, i) => ({ id: String(i), name, glyph: glyphOf(name), desc: "" }));

test("glyphs: initials for several words, first letter and next consonant for one", () => {
  assert.deepEqual(WS.map((w) => w.glyph), ["MS", "TM", "CD", "WK", "NT", "LR"]);
  assert.equal(glyphOf("  "), "··");
  assert.equal(glyphOf("io"), "IO");
});

test("atQuery: an @ at the start or after a space opens; an email doesn't", () => {
  assert.equal(atQuery("@"), "");
  assert.equal(atQuery("@co"), "co");
  assert.equal(atQuery("fix the build @Co"), "Co");
  assert.equal(atQuery("mail a@b"), null);
  assert.equal(atQuery("@code then more"), null);
  assert.equal(atQuery(""), null);
  assert.equal(dropAtQuery("fix it @co"), "fix it ");
  assert.equal(dropAtQuery("@co"), "");
});

test("matching: case-insensitive, prefix matches first, the hit split out", () => {
  const m = matchWorkspaces(WS, "o");
  assert.deepEqual(m.map((w) => w.name), ["Code", "Notebook", "Living Room"]);
  const n = matchWorkspaces(WS, "NO")[0];
  assert.deepEqual([n.pre, n.hit, n.post], ["", "No", "tebook"]);
  const r = matchWorkspaces(WS, "room")[0];
  assert.deepEqual([r.pre, r.hit, r.post], ["Living ", "Room", ""]);
  assert.equal(matchWorkspaces(WS, "").length, WS.length);
  assert.equal(matchWorkspaces(WS, "zzz").length, 0);
});

test("keyboard: arrows wrap, enter and tab pick, esc closes, other keys pass through", () => {
  assert.deepEqual(autocompleteKey("ArrowDown", 0, 3), { kind: "move", active: 1 });
  assert.deepEqual(autocompleteKey("ArrowDown", 2, 3), { kind: "move", active: 0 });
  assert.deepEqual(autocompleteKey("ArrowUp", 0, 3), { kind: "move", active: 2 });
  assert.deepEqual(autocompleteKey("End", 0, 3), { kind: "move", active: 2 });
  assert.deepEqual(autocompleteKey("Enter", 1, 3), { kind: "pick", index: 1 });
  assert.deepEqual(autocompleteKey("Tab", 9, 3), { kind: "pick", index: 2 }); // a stale index clamps
  assert.deepEqual(autocompleteKey("Escape", 0, 3), { kind: "close" });
  assert.equal(autocompleteKey("a", 0, 3), null);
  assert.equal(autocompleteKey("Enter", 0, 0), null);
  assert.deepEqual(autocompleteKey("Escape", 0, 0), { kind: "close" });
});

test("ideas: waiting threads first, one per workspace from its blocks, no duplicates", () => {
  const ideas = homeIdeas({ waiting: 2, workspaces: [{ name: "Code", blocks: ["FileExplorer", "CodeEditor"] }, { name: "Ops", blocks: ["Fleet", "HostMonitor"] }, { name: "Empty", blocks: [] }] });
  assert.equal(ideas[0].text, "Show the 2 threads waiting on me");
  assert.deepEqual(ideas.filter((i) => i.ws).map((i) => i.ws), ["Code", "Ops"]);
  assert.equal(new Set(ideas.map((i) => i.text)).size, ideas.length);
  assert.ok(homeIdeas({ waiting: 0, workspaces: [] }).length >= 6);
  assert.equal(homeIdeas({ waiting: 0, workspaces: [] }, 3).length, 3);
});

test("idea style: the top one is whole; below shrink and fade; above fade fast", () => {
  assert.deepEqual(ideaStyle(0, 0), { scale: 1, opacity: 1, blur: 0 });
  const far = ideaStyle(5, 0);
  assert.ok(far.scale < 1 && far.opacity < 1 && far.blur > 0);
  assert.ok(ideaStyle(10, 0).opacity < 0.2);
  const past = ideaStyle(0, IDEA_ROW);
  assert.equal(past.opacity, 0);
  assert.equal(ideaStyle(3, 3 * IDEA_ROW).opacity, 1);
});

test("presence line: listening while you type, ready in a workspace, else what it watches", () => {
  const base: PresenceInput = { open: false, text: "", awake: true, projects: 3, working: 2, waiting: 1 };
  assert.equal(presenceLine(base), "Awake · 3 projects, 2 working, 1 waiting for you");
  assert.equal(presenceLine({ ...base, awake: false, projects: 1, working: 0, waiting: 0 }), "Resting · 1 project");
  assert.equal(presenceLine({ ...base, open: true }), "Listening · pick a workspace");
  assert.equal(presenceLine({ ...base, text: "hi" }), "Listening…");
  assert.equal(presenceLine({ ...base, text: "hi", chip: "Code" }), "Listening · in Code");
  assert.equal(presenceLine({ ...base, chip: "Code" }), "Ready in Code");
  assert.equal(presenceLine({ ...base, sent: "sent" }), "On it · it’ll answer in your conversation");
});

test("lead message: says which workspace when one is picked", () => {
  assert.equal(leadMessage("  hi "), "hi");
  assert.equal(leadMessage("tidy up", "Code"), "tidy up\n\n(About my “Code” workspace.)");
});

test("first run: setups to describe, then the starters; only the starters with no agent", () => {
  const st = [{ id: "focus", name: "Focus" }, { id: "ops", name: "Ops" }];
  const ideas = firstRunIdeas(["A calm setup", "A dense one"], st, true);
  assert.deepEqual(ideas.map((i) => i.text), ["A calm setup", "A dense one", "Start from the Focus setup", "Start from the Ops setup"]);
  assert.equal(ideas[2].starter, "focus");
  assert.deepEqual(firstRunIdeas(["A calm setup"], st, false).map((i) => i.starter), ["focus", "ops"]);
});

test("first run: the line says what the composer will do", () => {
  const base: PresenceInput = { open: false, text: "", awake: false, projects: 0, working: 0, waiting: 0 };
  assert.equal(presenceLine({ ...base, design: { agent: "Claude" } }), "Ready · designing with Claude · describe the workspace you want");
  assert.equal(presenceLine({ ...base, design: {} }), "Waking up… · describe the workspace you want");
  assert.equal(presenceLine({ ...base, text: "dark", design: { agent: "Claude" } }), "Listening…");
  assert.equal(presenceLine({ ...base, text: "dark", design: { agent: "Claude", composing: true } }), "Composing your workspace…");
  assert.match(presenceLine({ ...base, design: { noAgent: true } }), /install Claude Code or Codex/);
});

test("the root of /next is always home; only an address naming a workspace opens one", () => {
  assert.equal(homeFromAddress("", ""), true);
  assert.equal(homeFromAddress("?appearance=dark", "#nolive"), true);
  assert.equal(homeFromAddress("", "#/messages"), false);
  assert.equal(homeFromAddress("", "#/messages/t/abc"), false);
  assert.equal(homeFromAddress("?workspace=Code", ""), false);
  assert.equal(homeFromAddress("?starter=homescreen&home=1", ""), true);
  assert.equal(homeFromAddress("?home=0", ""), false);
});
