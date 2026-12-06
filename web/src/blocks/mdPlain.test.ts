import { test } from "node:test";
import assert from "node:assert/strict";
import { plainText } from "./mdText";

test("plainText: a preview of Markdown without its markers", () => {
  assert.equal(plainText("**SplitView** is close: `make web` runs [first](https://x.dev)."), "SplitView is close: make web runs first.");
  assert.equal(plainText("Both checked:\n\n- **one**\n- *two*\n\n```sh\nmake install\n```"), "Both checked: one two make install");
  assert.equal(plainText("## Heading\n> quoted\n1. first\n- [x] done"), "Heading quoted first done");
  assert.equal(plainText("| a | b |\n| --- | --- |\n| 1 | 2 |"), "a b 1 2");
  assert.equal(plainText("snake_case_name and 2*3*4"), "snake_case_name and 2*3*4", "no italics inside words");
});
