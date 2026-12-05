import { test } from "node:test";
import assert from "node:assert/strict";
import { composeWithAgent } from "./api";

type Call = { url: string; method: string; body?: string };
function fakeFetch(answers: ((c: Call) => { status: number; body: unknown })[]) {
  const calls: Call[] = [];
  globalThis.fetch = (async (url: string, init?: RequestInit) => {
    const c = { url, method: init?.method ?? "GET", body: init?.body as string | undefined };
    calls.push(c);
    const a = answers.shift();
    if (!a) throw new Error("unexpected fetch " + url);
    const { status, body } = a(c);
    return new Response(JSON.stringify(body), { status });
  }) as typeof fetch;
  return calls;
}

test("compose starts an async run and polls it in short requests", async () => {
  const calls = fakeFetch([
    () => ({ status: 202, body: { job: "j1" } }),
    () => ({ status: 200, body: { status: "running" } }),
    () => ({ status: 502, body: "bad gateway" }), // a proxy blip is retried
    () => ({ status: 200, body: { status: "done", text: "{\"workspaces\":[]}" } }),
  ]);
  const text = await composeWithAgent({ agent: "claude", system: "s", prompt: "p" }, { pollMs: 1 });
  assert.equal(text, "{\"workspaces\":[]}");
  assert.equal(JSON.parse(calls[0].body!).async, true);
  assert.equal(calls[1].url, "/api/next/compose/j1");
});

test("compose reports the agent's error, and works with an older rux that answers at once", async () => {
  fakeFetch([() => ({ status: 202, body: { job: "j2" } }), () => ({ status: 200, body: { status: "error", error: "not signed in" } })]);
  await assert.rejects(composeWithAgent({ agent: "claude", system: "s", prompt: "p" }, { pollMs: 1 }), /not signed in/);
  fakeFetch([() => ({ status: 200, body: { text: "sync answer" } })]);
  assert.equal(await composeWithAgent({ agent: "claude", system: "s", prompt: "p" }), "sync answer");
});
