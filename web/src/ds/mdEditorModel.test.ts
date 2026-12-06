import { test } from "node:test";
import assert from "node:assert/strict";
import { docFor, emptyDoc, formatted, mdSchema, parseMarkdown, plainDoc, toMarkdown } from "./mdEditorModel";

const round = (text: string) => toMarkdown(docFor(text));

test("plain text goes out as it was typed: no escaping, newlines kept", () => {
  for (const t of ["a_b and 2*3 [x]", "in r-x: ", "line one\nline two", "# not a heading?".slice(2), "snake_case_name"]) {
    assert.equal(toMarkdown(plainDoc(t)), t.trim());
  }
  assert.equal(formatted(plainDoc("**not parsed**")), false);
});

test("formatting is written out as Markdown", () => {
  assert.equal(round("**bold** and *it* and `code`"), "**bold** and *it* and `code`");
  assert.equal(round("# Title\n\nbody"), "# Title\n\nbody");
  assert.equal(round("- one\n- two"), "- one\n- two");
  assert.equal(round("1. one\n2. two"), "1. one\n2. two");
  assert.equal(round("> quoted"), "> quoted");
  assert.equal(round("```go\nfmt.Println()\n```"), "```go\nfmt.Println()\n```");
  assert.equal(round("[docs](https://example.com)"), "[docs](https://example.com)");
});

test("a single newline in Markdown is a line break, sent as a newline", () => {
  const doc = parseMarkdown("**a**\nb");
  assert.ok(doc.firstChild!.content.content.some((n) => n.type === mdSchema.nodes.hard_break));
  assert.equal(toMarkdown(doc), "**a**\nb");
});

test("lists are tight unless their Markdown is loose", () => {
  assert.equal(parseMarkdown("- a\n- b").firstChild!.attrs.tight, true);
  assert.equal(parseMarkdown("- a\n\n- b").firstChild!.attrs.tight, false);
});

test("emptyDoc: only an empty paragraph", () => {
  assert.equal(emptyDoc(plainDoc("")), true);
  assert.equal(emptyDoc(plainDoc("x")), false);
  assert.equal(emptyDoc(parseMarkdown("# h")), false);
});
