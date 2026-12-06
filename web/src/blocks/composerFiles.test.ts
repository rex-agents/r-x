import { test } from "node:test";
import assert from "node:assert/strict";
import { admit, fileName, fmtBytes, MAX_FILE_BYTES, MAX_FILES, MAX_TOTAL_BYTES, outgoing } from "./composerFiles";

const f = (name: string, size: number) => ({ name, size });

test("admit takes files under the server's limits and says why it left any out", () => {
  assert.deepEqual(admit([], [f("a", 1), f("b", 2)]), { take: [f("a", 1), f("b", 2)], why: undefined });
  const big = admit([], [f("huge.mov", MAX_FILE_BYTES + 1), f("ok", 1)]);
  assert.deepEqual(big.take, [f("ok", 1)]);
  assert.match(big.why!, /huge\.mov is over 25 MB/);
  const many = admit(Array.from({ length: MAX_FILES - 1 }, () => f("x", 1)), [f("a", 1), f("b", 1)]);
  assert.equal(many.take.length, 1);
  assert.match(many.why!, /At most 10/);
  const total = admit([f("x", MAX_TOTAL_BYTES - 10)], [f("a", 20), f("b", 5)]);
  assert.deepEqual(total.take, [f("b", 5)]);
  assert.match(total.why!, /together/);
});

test("pasted images get a dated name; named files keep theirs", () => {
  const at = new Date(2026, 11, 6, 9, 5, 3);
  assert.equal(fileName({ name: "image.png", type: "image/png" }, at), "pasted-20261206-090503.png");
  assert.equal(fileName({ name: "", type: "image/jpeg" }, at), "pasted-20261206-090503.jpg");
  assert.equal(fileName({ name: "notes.md", type: "text/markdown" }, at), "notes.md");
});

test("outgoing sends only name, mime and data", () => {
  assert.deepEqual(outgoing([{ id: "f1", name: "a.png", mime: "image/png", size: 3, data: "AAA", preview: "blob:x" }]), [{ name: "a.png", mime: "image/png", data: "AAA" }]);
  assert.equal(fmtBytes(512), "512 B");
  assert.equal(fmtBytes(3 << 20), "3.0 MB");
});
