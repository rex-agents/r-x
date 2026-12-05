import "../testing/browserGlobals";
import { test } from "node:test";
import assert from "node:assert/strict";
import type { ChatItem } from "../app/api";
import {
  agentName, agentRole, attachmentItem, buildRows, messageItem, checklistSummary, dayWord, headerChips, parseChecklist, planOf, shapeOf,
  sourcesOf, toolLines, toolSummary, toolVerb, workingText, SEPARATOR_GAP_MS,
} from "./conversationModel";

const NOW = new Date(2026, 11, 5, 22, 50).getTime();
const at = (minsAgo: number) => NOW - minsAgo * 60_000;

test("agent names: the short mono name the artboards use", () => {
  assert.equal(agentName({ title: "SplitView component" }), "splitview");
  assert.equal(agentName({ title: "tui-next: component TUI" }), "tui-next");
  assert.equal(agentName({ kind: "lead", title: "Lead" }), "Your agent");
  assert.equal(agentName({ kind: "manager", title: "r-x manager", projectName: "r-x" }), "r-x");
  assert.equal(agentName({ name: "impl-claude", title: "impl-claude" }), "impl-claude");
  assert.equal(agentName(undefined), "agent");
  assert.equal(agentRole({ kind: "lead" }), "lead");
  assert.equal(agentRole({ kind: "manager" }), "project agent");
  assert.equal(agentRole({ title: "SplitView", projectName: "r-x" }), "thread · r-x");
  assert.equal(agentRole({ name: "critic", projectName: "r-x" }), "sub-agent · r-x");
});

test("tool lines: past-tense verbs, the target, and the live one running", () => {
  assert.equal(toolVerb("Read"), "read");
  assert.equal(toolVerb("Bash"), "ran");
  assert.equal(toolVerb("MultiEdit"), "edited");
  assert.equal(toolVerb("mcp__github__list_prs"), "listed");
  assert.equal(toolVerb("frobnicate_widget"), "frobnicate widget");
  const lines = toolLines([
    { key: "1", name: "Read", summary: "packages/hig/index.ts" },
    { key: "2", name: "Bash", summary: "npm test", error: true },
    { key: "3", name: "Edit", summary: "Edit" },
  ], true);
  assert.deepEqual(lines.map((l) => [l.state, l.verb, l.target]), [["done", "read", "packages/hig/index.ts"], ["failed", "ran", "npm test"], ["running", "edited", ""]]);
  assert.equal(toolSummary([...lines, { key: "4", state: "done", verb: "read", target: "x" }]), "read ×2, ran, edited");
});

test("sources: services from MCP tools, files from reads and writes, never commands", () => {
  const s = sourcesOf([
    { name: "mcp__github__get_pr", summary: "rex-agents/r-x#97" },
    { name: "Read", summary: "packages/hig/index.ts" },
    { name: "Bash", summary: "npm test -- SplitView" },
    { name: "Grep", summary: "src/**/*.tsx" },
    { name: "Read", summary: "packages/hig/index.ts" },
  ]);
  assert.deepEqual(s, [{ kind: "service", label: "github" }, { kind: "file", label: "packages/hig/index.ts" }, { kind: "folder", label: "src" }]);
  assert.equal(sourcesOf([{ name: "Read", summary: "a/b" }, { name: "Read", summary: "c/d" }], 1).length, 1);
});

test("day words", () => {
  assert.equal(dayWord(at(10), NOW), "Today");
  assert.equal(dayWord(at(60 * 24), NOW), "Yesterday");
  assert.match(dayWord(at(60 * 24 * 3), NOW), /day$/);
});

const items: ChatItem[] = [
  { kind: "user", key: "u1", text: "Build it", ts: at(180) },
  { kind: "tool", key: "t1", name: "Read", summary: "packages/hig/index.ts", ts: at(179) },
  { kind: "assistant", key: "a1", text: "Done.", ts: at(178) },
  { kind: "ui", key: "ui1", ui: "pr", ask: false, spec: { root: "pr", elements: {} } as never, ts: at(178) },
  { kind: "turn", key: "r1", ts: at(178), cost: 0.2 },
  { kind: "user", key: "u2", text: "Again?", ts: at(20) },
  { kind: "assistant", key: "a2", text: "On it.", ts: at(19) },
  { kind: "tool", key: "t2", name: "Bash", summary: "npm run test:tv", ts: at(18) },
];

test("rows: separators, your messages, and the agent's turns with their parts and sources", () => {
  const rows = buildRows(items, { now: NOW, live: true, showTools: true });
  assert.deepEqual(rows.map((r) => r.kind), ["day", "you", "agent", "day", "you", "agent"]);
  const first = rows[2] as Extract<typeof rows[number], { kind: "agent" }>;
  assert.deepEqual(first.parts.map((p) => p.kind), ["tools", "text", "ui"]);
  assert.deepEqual(first.sources, [{ kind: "file", label: "packages/hig/index.ts" }]);
  assert.equal(first.live, false);
  const last = rows[5] as Extract<typeof rows[number], { kind: "agent" }>;
  assert.equal(last.live, true);
  const tools = last.parts[1];
  assert.ok(tools.kind === "tools" && tools.lines[0].state === "running");
  assert.equal((rows[0] as { day: string }).day, "Today");
});

test("rows: hidden tools still give sources; turns only when asked; no separators when off", () => {
  const rows = buildRows(items, { now: NOW, live: false, showTools: false, showTurns: true, separators: false });
  assert.deepEqual(rows.map((r) => r.kind), ["you", "agent", "turn", "you", "agent"]);
  const first = rows[1] as Extract<typeof rows[number], { kind: "agent" }>;
  assert.deepEqual(first.parts.map((p) => p.kind), ["text", "ui"]);
  assert.deepEqual(first.sources, [{ kind: "file", label: "packages/hig/index.ts" }]);
  assert.equal((rows[4] as { live: boolean }).live, false);
});

test("rows: a separator after an hour's quiet within one turn", () => {
  const rows = buildRows([
    { kind: "assistant", key: "a", text: "x", ts: at(200) },
    { kind: "assistant", key: "b", text: "y", ts: at(200) + SEPARATOR_GAP_MS + 1 },
  ], { now: NOW, live: false, showTools: true });
  assert.deepEqual(rows.map((r) => r.kind), ["day", "agent", "day", "agent"]);
});

test("working text reads the step", () => {
  assert.equal(workingText("Bash npm run test:tv -- --size 1920x1080"), "Running npm run test:tv -- --size 1920x1080…");
  assert.equal(workingText("Testing 66pt rows at 1920×1080…"), "Testing 66pt rows at 1920×1080…");
  assert.equal(workingText("Polishing the Shipped section"), "Polishing the Shipped section…");
  assert.equal(workingText(undefined), "Working…");
});

test("checklists: markdown tasks with states and owners", () => {
  const c = parseChecklist("# Plan\n- [x] Parse workspace layout\n- [X] Map HIG components\n- [~] Renderer core @tui-next\n- [ ] Snapshot tests\n- [!] Deploy\nnot a task\n* [ ] Other bullet");
  assert.deepEqual(c.map((i) => i.state), ["done", "done", "active", "pending", "failed", "pending"]);
  assert.equal(c[2].label, "Renderer core");
  assert.equal(c[2].owner, "tui-next");
  assert.equal(checklistSummary(c), "2 of 6 done");
});

test("plan: sub-agents by status, else the step, else nothing", () => {
  assert.deepEqual(planOf({ agents: [{ name: "impl", status: "running", step: "Edit focus.go" }, { name: "critic", status: "done" }] }).map((i) => [i.label, i.state, i.detail]),
    [["impl", "active", "Editing focus.go"], ["critic", "done", undefined]]);
  assert.deepEqual(planOf({ status: "running", step: "Bash go test" }), [{ label: "Running go test", state: "active" }]);
  assert.deepEqual(planOf({ status: "idle" }), []);
});

test("header chips come from the thread", () => {
  const chips = headerChips({ repo: "https://github.com/rex-agents/r-x.git", branch: "feat/splitview", guest: "vm-3", model: "opus", cost: 0.31, task_pr: { pr: 97 } }, "~/Developer/r-x");
  assert.deepEqual(chips.map((c) => c.label), ["~/Developer/r-x", "github · PR #97", "feat/splitview · guest vm-3", "opus · $0.31"]);
  assert.deepEqual(headerChips({ repo: "https://github.com/a/b.git" }).map((c) => c.label), ["~/b"]);
  assert.equal(shapeOf("running"), "working");
  assert.equal(shapeOf("weird", "done"), "done");
});

test("slot rows: a message, a tool line and an attachment as plain objects ($item)", () => {
  const items: ChatItem[] = [
    { kind: "user", key: "u1", text: "Fix the build", ts: at(10), pending: true, files: [{ name: "log.txt", url: "/f/log.txt" }] },
    { kind: "assistant", key: "a1", text: "On it.", ts: at(9) },
    { kind: "tool", key: "t1", name: "Read", summary: "web/package.json", ts: at(9) },
    { kind: "assistant", key: "a2", text: "Done.", ts: at(8) },
    { kind: "ui", key: "ui1", ui: "x", ask: false, ts: at(8), spec: { root: "r", elements: { r: { type: "PullRequest", props: { title: "Fix build", url: "https://github.com/o/r/pull/9" } } } } },
    { kind: "asset", key: "s1", url: "/f/a.png", name: "a.png", mime: "image/png", inline: true, ts: at(8) },
  ];
  const rows = buildRows(items, { now: NOW, live: false, showTools: true, separators: false });
  const you = rows[0], agent = rows[1];
  assert.ok(you.kind === "you" && agent.kind === "agent");
  const y = messageItem(you, undefined);
  assert.deepEqual([y.from, y.name, y.text, y.pending, y.files], ["you", "You", "Fix the build", true, [{ name: "log.txt", url: "/f/log.txt" }]]);
  const a = messageItem(agent, { title: "SplitView component", projectName: "r-x" });
  assert.deepEqual([a.from, a.name, a.role, a.text], ["agent", "splitview", "thread · r-x", "On it.\n\nDone."]);
  assert.deepEqual(a.tools, [{ verb: "read", target: "web/package.json", state: "done" }]);
  const ui = agent.parts.find((p) => p.kind === "ui"), asset = agent.parts.find((p) => p.kind === "asset");
  assert.ok(ui?.kind === "ui" && asset?.kind === "asset");
  assert.deepEqual(attachmentItem(ui), { key: "ui1", kind: "pr", title: "Fix build", url: "https://github.com/o/r/pull/9", name: "", mime: "" });
  assert.deepEqual(attachmentItem(asset), { key: "s1", kind: "image", title: "a.png", url: "/f/a.png", name: "a.png", mime: "image/png" });
});
