import { test } from "node:test";
import assert from "node:assert/strict";
import { docTakes, isMarkdown, outline, titleFromPath, wordCount } from "./docModel";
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
