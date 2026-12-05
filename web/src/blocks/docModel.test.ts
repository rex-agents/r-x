import { test } from "node:test";
import assert from "node:assert/strict";
import {
  acceptGhost, activeHeading, agentGrant, applyEdit, changedLines, crumbs, docTakes, editDiff, frontField, frontmatter, isMarkdown,
  outline, propKind, replaceLines, runSummary, splitBlocks, titleFromPath, toggleTask, tokenize, wordCount,
} from "./docModel";
import { docPathOK, DOC_BLOCKS } from "../render/catalogDocs";
import { BLOCKS, describeCatalog } from "../render/catalog";

test("outline: headings in order, code fences skipped, closing hashes and markup dropped", () => {
  const md = "# Workspaces DSL\n\nIntro\n\n## Surfaces ##\n```sh\n# not a heading\n```\n### The **example**\n#### Deep\n##### too deep\n#";
  assert.deepEqual(outline(md), [
    { level: 1, text: "Workspaces DSL", index: 0 }, { level: 2, text: "Surfaces", index: 1 },
    { level: 3, text: "The example", index: 2 }, { level: 4, text: "Deep", index: 3 },
  ]);
  assert.deepEqual(outline("no headings"), []);
});

test("word count ignores markdown markers", () => {
  assert.equal(wordCount("# Title\n\n- one *two* `three`\n\n> four's 4.5"), 6);
  assert.equal(wordCount(""), 0);
});

test("which files a Document takes, and the title it shows without a heading", () => {
  assert.ok(isMarkdown("docs/a.md") && isMarkdown("A.MARKDOWN") && !isMarkdown("a.txt"));
  assert.ok(docTakes("notes/today.md") && docTakes("README") && docTakes("a.txt"));
  assert.ok(!docTakes("art/logo.png") && !docTakes("dist/app.wasm"));
  assert.equal(titleFromPath("docs/workspaces-dsl.md"), "Workspaces dsl");
});

test("paths stay inside the workspace", () => {
  for (const p of ["docs/a.md", "a.md", ".notes/x.md", "a..b.md"]) assert.ok(docPathOK(p), p);
  for (const p of ["", "/etc/passwd", "../secrets.md", "docs/../../x", "a\\b.md"]) assert.ok(!docPathOK(p), p);
});

test("catalog: Document's schema, in the catalog and the composer brief", () => {
  assert.equal(BLOCKS.Document, DOC_BLOCKS.Document);
  const p = DOC_BLOCKS.Document.props;
  assert.ok(p.safeParse({}).success);
  assert.ok(p.safeParse({ path: "docs/workspaces.md", mode: "read", outline: false }).success);
  assert.ok(!p.safeParse({ mode: "edit" }).success);
  assert.ok(!p.safeParse({ path: "" }).success);
  assert.match(describeCatalog(), /Document/);
});

test("frontmatter: flat keys, [a, b] and - item lists; the body after it", () => {
  const f = frontmatter("---\nproject: r-x\ntags: [design, \"workspaces\"]\nagents:\n  - lead: read + write\n  - splitview: read only\n---\n\n# Title\nBody");
  assert.deepEqual(f.fields, [["project", "r-x"], ["tags", ["design", "workspaces"]], ["agents", ["lead: read + write", "splitview: read only"]]]);
  assert.equal(f.bodyStart, 8);
  assert.equal(f.body, "# Title\nBody");
  assert.equal(frontField(f, "maintainer", "project"), "r-x");
  assert.deepEqual(frontmatter("# no front").fields, []);
  assert.equal(frontmatter("---\nunclosed: yes").bodyStart, 0);
  // the outline and word count skip it
  assert.deepEqual(outline("---\ntitle: x\n---\n## A").map((h) => h.text), ["A"]);
  assert.equal(wordCount("---\ntags: [a, b]\n---\none two"), 2);
});

test("property kinds and agent grants", () => {
  assert.equal(propKind("tags", ["a"]), "tags");
  assert.equal(propKind("Project", "r-x"), "project");
  assert.equal(propKind("agents", []), "agents");
  assert.equal(propKind("file", "x.md"), "file");
  assert.equal(propKind("see", "https://x.dev"), "link");
  assert.equal(propKind("status", "draft"), "text");
  assert.deepEqual(agentGrant("lead: read + write"), { name: "lead", detail: "read + write" });
  assert.deepEqual(agentGrant("@splitview"), { name: "splitview" });
});

test("blocks: blank lines split, fences and headings stand alone, lines are the file's", () => {
  const text = "---\na: b\n---\n# T\npara one\nstill one\n\n- [ ] x\n- [x] y\n```js\nconst a = 1;\n\nb();\n```\n| a | b |\n|---|---|";
  const b = splitBlocks(text);
  assert.deepEqual(b.map((x) => [x.kind, x.start, x.end]), [["heading", 3, 4], ["para", 4, 6], ["list", 7, 9], ["fence", 9, 14], ["table", 14, 16]]);
  assert.equal(replaceLines(text, 4, 6, "new"), text.replace("para one\nstill one", "new"));
  assert.equal(toggleTask(text, 7).split("\n")[7], "- [x] x");
  assert.equal(toggleTask(text, 8).split("\n")[8], "- [ ] y");
  assert.equal(toggleTask(text, 4), text);
});

test("crumbs, ghost text, the heading being read", () => {
  assert.deepEqual(crumbs("docs/hig/tv-focus.md"), ["Docs", "Hig"]);
  assert.deepEqual(crumbs("a.md"), []);
  assert.equal(acceptGhost("A theme is only tokens.  \n", "Swap them."), "A theme is only tokens. Swap them.\n");
  assert.equal(acceptGhost("the routing paradigm", ", stays put"), "the routing paradigm, stays put\n");
  assert.equal(activeHeading([0, 400, 900], 96), 0);
  assert.equal(activeHeading([-500, 40, 900], 96), 1);
  assert.equal(activeHeading([], 0), -1);
});

test("suggested edits: applied once, refused when the text moved; the diff trims what's common", () => {
  assert.equal(applyEdit("a\nOn tv, rows keep.\nb", "On tv, rows keep.", "On tv, rows grow."), "a\nOn tv, rows grow.\nb");
  assert.equal(applyEdit("nothing here", "missing", "x"), null);
  assert.equal(applyEdit("x", "", "y"), null);
  assert.deepEqual(editDiff("same\nold", "same\nnew"), [{ sign: " ", text: "same" }, { sign: "-", text: "old" }, { sign: "+", text: "new" }]);
});

test("changed lines: what differs between the common head and tail", () => {
  assert.deepEqual(changedLines("a\nb\nc", "a\nB\nc"), [2]);
  assert.deepEqual(changedLines("a\nc", "a\nb1\nb2\nc"), [2, 3]);
  assert.deepEqual(changedLines("a\nb\nc", "a\nc"), [2]);
  assert.deepEqual(changedLines("same", "same"), []);
});

test("tokens: keywords, strings, JSX tags, numbers, types, comments, JSON keys", () => {
  const roles = (l: string, lang?: string) => tokenize(l, lang).filter((t) => t.role && t.role !== "punct").map((t) => `${t.role}:${t.t}`);
  assert.deepEqual(roles("import { Sidebar } from './panes'; // two"), ["keyword:import", "type:Sidebar", "keyword:from", "string:'./panes'", "comment:// two"]);
  assert.deepEqual(roles("<Detail minTarget={isTV ? 66 : 44}>"), ["tag:<Detail", "number:66", "number:44"]);
  assert.deepEqual(roles('  "theme": "daylight",', "json"), ['property:"theme"', 'string:"daylight"']);
  assert.deepEqual(roles("echo hi # note", "sh"), ["comment:# note"]);
  assert.deepEqual(roles("useBreakpoint();"), ["function:useBreakpoint"]);
  assert.equal(tokenize("const a = 1;").map((t) => t.t).join(""), "const a = 1;");
});

test("run summary", () => {
  assert.equal(runSummary([{ text: "a", status: "done" }, { text: "b", status: "done" }, { text: "c", status: "running" }]), "2 of 3 passed · 1 running");
});

test("catalog: the documents-and-code blocks and their schemas", () => {
  for (const name of ["Document", "Outline", "PropertiesCard", "SuggestedEdit", "CodeEditor", "Terminal", "RunLog"] as const) {
    assert.equal(BLOCKS[name], DOC_BLOCKS[name], name);
    assert.match(describeCatalog(), new RegExp(`- ${name} `));
  }
  const D = DOC_BLOCKS;
  assert.ok(D.Document.props.safeParse({ mode: "write", ghost: "stays put", highlight: ["On tv"], byline: { maintainer: "r-x", reviewed: true }, header: "none", properties: true }).success);
  assert.ok(!D.Document.props.safeParse({ header: "big" }).success);
  assert.ok(D.CodeEditor.props.safeParse({}).success && D.CodeEditor.props.safeParse({ presence: false }).success);
  assert.ok(D.CodeEditor.props.safeParse({ path: "a.tsx", presence: { agent: "splitview", lines: [14, 19], cursor: { line: 19, col: 50 } } }).success);
  assert.ok(!D.CodeEditor.props.safeParse({ presence: { lines: [0] } }).success);
  assert.ok(D.Terminal.props.safeParse({ target: "host", title: "Shell" }).success);
  assert.ok(D.RunLog.props.safeParse({ command: "pnpm test", steps: [{ text: "x", status: "done", detail: "phone" }] }).success);
  assert.ok(!D.RunLog.props.safeParse({ steps: [{ text: "x", status: "ok" }] }).success);
  assert.ok(D.SuggestedEdit.props.safeParse({ path: "docs/a.md", before: "old", after: "new" }).success);
  assert.ok(!D.SuggestedEdit.props.safeParse({ path: "docs/a.md", after: "new" }).success);
  assert.ok(D.PropertiesCard.props.safeParse({ items: [{ label: "tags", value: ["a"], kind: "tags" }] }).success);
  assert.ok(D.Outline.props.safeParse({ position: "sheet" }).success);
});
