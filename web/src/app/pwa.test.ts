import { test } from "node:test";
import assert from "node:assert/strict";
import { LEAD_ADDRESS, parseAddress, threadAddress } from "./pwa";

// The addresses notifications carry (internal/rux/push.go pushRoute) and what the app opens for them.
test("notification addresses open a thread's conversation or your agent's chat", () => {
  assert.equal(threadAddress("t 1/x"), "/next/?thread=t%201%2Fx");
  assert.deepEqual(parseAddress(threadAddress("t 1/x")), { thread: "t 1/x", lead: undefined });
  assert.equal(LEAD_ADDRESS, "/next/?lead=1");
  assert.deepEqual(parseAddress(LEAD_ADDRESS), { thread: undefined, lead: true });
  assert.deepEqual(parseAddress("https://jarvis.ts.net/next/?thread=abc"), { thread: "abc", lead: undefined });
  assert.deepEqual(parseAddress("/next/"), { thread: undefined, lead: undefined });
});
