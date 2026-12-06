#!/usr/bin/env node
// A stand-in rux authority for previews and screenshots: every endpoint the /next web app calls,
// with deterministic fixture data shaped like the homescreen artboards
// (docs/design/agentic-os-homescreen). No dependencies; nothing touches a real authority.
//
//   node scripts/mock-api.mjs [--port 7790] [--doc FILE|empty|starter:<id>] [--files FILE] [--slow MS] [--quiet]
//   RUX_API=http://127.0.0.1:7790 npm run dev     # then open http://localhost:5173/next/
//
// --doc picks the workspace document the server starts with: empty (the default: no workspaces,
// the first run), starter:<id> (a starter from src/shell/setup.ts, e.g. starter:homescreen,
// compiled with the esbuild vite already ships) or a JSON file ({workspaces, theme?, ...}).
// --files FILE seeds fixture files: {"<thread id | project id | rx | cm | rm>": {"<path>": "<text>"}},
// added to (or replacing) the files of that thread's project; a --doc file may carry the same map
// as its top-level "files". scripts/fixtures/homescreen-files.json (the pages, note, release notes
// and editor file the homescreen examples open) is always seeded first.
// --slow MS delays the threads and projects lists, so the blocks' loading skeletons show.
// POST /api/__mock/building {name, done?} (or ?name=NAME[&done]) stands in for the lead's rux workspace building NAME.
// State (workspace versions, messages, decisions) lives in memory and resets on restart.
// Times are relative to when the server started, so "2m ago" stays "2m ago" in every run.

import http from "node:http";
import crypto from "node:crypto";
import fs from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";
import { createRequire } from "node:module";

const HERE = path.dirname(fileURLToPath(import.meta.url));
const WEB = path.resolve(HERE, "..");

// ---------- args ----------

function parseArgs(argv) {
  const o = { port: 7790, doc: "empty", quiet: false, host: "127.0.0.1" };
  for (let i = 0; i < argv.length; i++) {
    const a = argv[i], v = () => argv[++i];
    if (a === "--port") o.port = Number(v());
    else if (a.startsWith("--port=")) o.port = Number(a.slice(7));
    else if (a === "--doc") o.doc = v();
    else if (a.startsWith("--doc=")) o.doc = a.slice(6);
    else if (a === "--files") o.files = JSON.parse(fs.readFileSync(path.resolve(v()), "utf8"));
    else if (a.startsWith("--files=")) o.files = JSON.parse(fs.readFileSync(path.resolve(a.slice(8)), "utf8"));
    else if (a === "--host") o.host = v();
    else if (a === "--quiet") o.quiet = true;
    else if (a === "--slow") o.slow = Number(v());
    else if (a === "-h" || a === "--help") { console.log("node scripts/mock-api.mjs [--port 7790] [--doc FILE|empty|starter:<id>] [--files FILE] [--quiet]"); process.exit(0); }
    else { console.error(`mock-api: unknown argument ${a}`); process.exit(2); }
  }
  return o;
}

// ---------- time ----------

const T0 = Date.now();
const MIN = 60_000, HOUR = 60 * MIN, DAY = 24 * HOUR;
const ago = (ms) => new Date(T0 - ms).toISOString();
const isoNow = () => new Date().toISOString();
const ymd = (d) => `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, "0")}-${String(d.getDate()).padStart(2, "0")}`;

// ---------- fixtures: projects, threads ----------

const AUTH = "jarvis";
const PROJECTS = [
  { id: "p-rx", name: "r-x", repo: "https://github.com/rex-agents/r-x.git", branch: "main", dir: "~/Developer/r-x", authority: AUTH, notes: "rux, rox and the /next web app." },
  { id: "p-rm", name: "rox-macos", repo: "https://github.com/rex-agents/rox-macos.git", branch: "main", dir: "~/Developer/rox-macos", authority: AUTH, notes: "The macOS app. Signed builds, auto-update." },
  { id: "p-cm", name: "chrisdmacrae.com", repo: "https://github.com/chrisdmacrae/chrisdmacrae.com.git", branch: "main", dir: "~/Developer/chrisdmacrae.com", authority: AUTH, notes: "The personal site and its docs." },
];

/** A thread as GET /api/threads gives it (threadView: threadMeta plus the pack fields). */
function th(o) {
  return {
    id: o.id, title: o.title, project: o.project ?? "", kind: o.kind, parent: o.parent, depth: o.parent ? 1 : undefined,
    archived: o.archived || undefined, repo: o.repo ?? "", branch: o.branch ?? "", model: o.model, prompt: o.prompt ?? o.title,
    status: o.status, guest: o.guest ?? "", backend: o.guest ? "rox" : "local", runtime: o.guest ? "container" : undefined,
    created: ago(o.created ?? HOUR), updated: ago(o.updated ?? 5 * MIN), replied: o.replied ? ago(o.replied) : undefined,
    prompt_sent: true, connected: o.connected ?? (o.status === "running" || o.status === "idle"),
    day: o.day, name: o.name, role: o.role,
    decision: o.decision, task_pr: o.task_pr, last_decision: undefined,
    authority: AUTH, placement: {}, subagents: o.subagents ?? [], cost: o.cost ?? 0,
    agents: o.agents, step: o.step, tokens: o.tokens, needs_input: o.needs_input || undefined, last: o.last,
    cost_today: o.cost ?? 0, cost_week: (o.cost ?? 0) * 3,
  };
}

const RX = "https://github.com/rex-agents/r-x.git", RM = "https://github.com/rex-agents/rox-macos.git", CM = "https://github.com/chrisdmacrae/chrisdmacrae.com.git";

const threads = [
  th({ id: "lead-today", title: "Lead", kind: "lead", status: "idle", connected: true, created: 9 * HOUR, updated: 2 * MIN, replied: 2 * MIN, day: ymd(new Date(T0)), model: "opus", cost: 1.84,
    last: "One decision is waiting: the signing certificate in rox-macos. The docs build failed; the log is in its thread." }),
  th({ id: "mgr-rx", title: "r-x manager", kind: "manager", project: "p-rx", repo: RX, branch: "main", status: "idle", connected: false, created: 6 * DAY, updated: 40 * MIN, cost: 0.92, last: "Two tasks running: SplitView and tui-next." }),
  th({ id: "mgr-rm", title: "rox-macos manager", kind: "manager", project: "p-rm", repo: RM, branch: "main", status: "idle", connected: false, created: 5 * DAY, updated: 34 * MIN, cost: 0.41,
    last: "Build 412 is signed with a new certificate. Waiting on you to trust it.",
    decision: { id: "dec-cert", question: "Trust the new signing certificate for auto-update?", default: "trust", created: ago(3 * DAY + HOUR),
      options: [
        { id: "trust", label: "Trust", detail: "Pin the new certificate for build 412 and later", does: "approve a signing change" },
        { id: "diff", label: "Diff", detail: "Show what changed between the two certificates" },
      ] } }),
  th({ id: "mgr-cm", title: "chrisdmacrae.com manager", kind: "manager", project: "p-cm", repo: CM, branch: "main", status: "idle", connected: false, created: 9 * DAY, updated: 66 * MIN, cost: 0.12, last: "The docs rebuild failed at deploy." }),
  th({ id: "t-splitview", title: "SplitView component", project: "p-rx", parent: "mgr-rx", repo: RX, branch: "feat/splitview", status: "running", guest: "vm-3", model: "opus", cost: 0.31, tokens: 182400,
    created: 3 * HOUR, updated: 1 * MIN, step: "Bash npm run test:tv -- --size 1920x1080", last: "Testing 66pt rows at 1920×1080. One decision for you.",
    task_pr: { pr: 97, url: "https://github.com/rex-agents/r-x/pull/97", repo: "rex-agents/r-x", branch: "feat/splitview" },
    decision: { id: "dec-stack", question: "#96 hasn’t merged yet. Open a PR for feat/splitview now, stacked on it?", default: "open", created: ago(4 * MIN),
      options: [
        { id: "open", label: "Open stacked PR", detail: "feat/splitview onto #96", action: { type: "open_pr" } },
        { id: "wait", label: "Wait for #96", detail: "Open it once #96 merges" },
      ] } }),
  th({ id: "t-tuinext", title: "tui-next: component TUI", project: "p-rx", parent: "mgr-rx", repo: RX, branch: "tui-next", status: "running", guest: "vm-2", model: "opus", cost: 2.14, created: 2 * HOUR, updated: 3 * MIN,
    step: "Task critic: comparing impl-claude and impl-codex", last: "Racing two renderers. The critic picks the winner.",
    subagents: [{ id: "t-impl-claude", name: "impl-claude", status: "running", guest: "vm-4" }, { id: "t-impl-codex", name: "impl-codex", status: "running", guest: "vm-5" }, { id: "t-critic", name: "critic", status: "provisioning", guest: "vm-6" }],
    agents: [
      { id: "t-impl-claude", name: "impl-claude", role: "implementer", title: "impl-claude", status: "running", model: "opus", step: "Edit internal/rux/termui/focus.go" },
      { id: "t-impl-codex", name: "impl-codex", role: "implementer", title: "impl-codex", status: "running", engine: "codex", model: "gpt-5-codex", step: "Bash go test ./internal/rux/termui/..." },
      { id: "t-critic", name: "critic", role: "reviewer", title: "critic", status: "provisioning", model: "opus" },
    ] }),
  th({ id: "t-impl-claude", title: "impl-claude", name: "impl-claude", role: "implementer", project: "p-rx", parent: "t-tuinext", repo: RX, branch: "tui-next-impl-claude", status: "running", guest: "vm-4", model: "opus", cost: 0.88, created: 2 * HOUR, updated: 2 * MIN, step: "Edit internal/rux/termui/focus.go", last: "Diffing is in; wiring focus." }),
  th({ id: "t-impl-codex", title: "impl-codex", name: "impl-codex", role: "implementer", project: "p-rx", parent: "t-tuinext", repo: RX, branch: "tui-next-impl-codex", status: "running", guest: "vm-5", model: "gpt-5-codex", cost: 0.64, created: 2 * HOUR, updated: 2 * MIN, step: "Bash go test ./internal/rux/termui/...", last: "Renderer core done; tests running." }),
  th({ id: "t-critic", title: "critic", name: "critic", role: "reviewer", project: "p-rx", parent: "t-tuinext", repo: RX, branch: "tui-next", status: "provisioning", guest: "vm-6", model: "opus", cost: 0, created: 4 * MIN, updated: 1 * MIN, last: "" }),
  th({ id: "t-docs", title: "Rebuild the docs site", project: "p-cm", parent: "mgr-cm", repo: CM, branch: "docs-rebuild", status: "failed", guest: "vm-7", model: "sonnet", cost: 0.22, created: 90 * MIN, updated: 66 * MIN, connected: false,
    last: "Failed at the deploy step. The log is in the thread." }),
  th({ id: "t-green", title: "Green theme", project: "p-cm", parent: "mgr-cm", repo: CM, branch: "feat/green-theme", status: "idle", guest: "vm-8", model: "sonnet", cost: 0.18, created: 2 * HOUR, updated: 76 * MIN, connected: true,
    last: "Ready on feat/green-theme. Waiting for your next message." }),
  th({ id: "t-hig", title: "HIG component audit", project: "p-rx", parent: "mgr-rx", repo: RX, branch: "hig-audit", status: "idle", guest: "", model: "opus", cost: 1.07, created: 30 * HOUR, updated: 26 * HOUR, connected: false, archived: true,
    task_pr: { pr: 95, url: "https://github.com/rex-agents/r-x/pull/95", repo: "rex-agents/r-x" }, last: "Combined the PR into ui-next." }),
  th({ id: "t-notary", title: "Notarize build 412", project: "p-rm", parent: "mgr-rm", repo: RM, branch: "release/412", status: "idle", guest: "mac-1", model: "sonnet", cost: 0.09, created: 5 * HOUR, updated: 4 * HOUR, connected: false,
    last: "Notarized and stapled. Waiting on the certificate decision before publishing." }),
];
const byId = (id) => threads.find((t) => t.id === id);

// ---------- fixtures: conversations ----------

let evSeq = 1000;
const events = new Map(); // thread id -> StoredEvent[]
function push(id, ev, at = Date.now(), src = "runner") {
  const se = { id: ++evSeq, ts: at, src, ev };
  if (!events.has(id)) events.set(id, []);
  events.get(id).push(se);
  return se;
}
const user = (id, text, at, mid = crypto.randomBytes(4).toString("hex")) => push(id, { type: "rux_user", text, mid }, at, "rux");
const say = (id, text, at) => push(id, { type: "assistant", message: { content: [{ type: "text", text }] } }, at);
const tools = (id, at, ...uses) => push(id, { type: "assistant", message: { content: uses.map(([name, input]) => ({ type: "tool_use", id: "tu" + evSeq, name, input })) } }, at);
const turn = (id, at, cost, ms) => push(id, { type: "result", total_cost_usd: cost, duration_ms: ms }, at);
const status = (id, s, at) => push(id, { type: "rux_status", status: s }, at, "rux");
const ui = (id, at, uiId, spec, title) => push(id, { type: "rux_ui", ui: uiId, title, spec }, at, "rux");

function seedConversations() {
  // The lead: today's session.
  const L = "lead-today", l0 = T0 - 9 * HOUR;
  user(L, "Morning. What happened overnight?", l0);
  tools(L, l0 + 20_000, ["list_threads", { description: "List every thread on jarvis" }], ["read_thread", { description: "Read rox-macos manager's last turn" }]);
  say(L, "Three things moved overnight. **SplitView** is close: impl is done and it's testing TV sizes. **tui-next** is racing two renderers (impl-claude and impl-codex) with a critic to pick. **rox-macos** build 412 is signed with a new certificate and wants your OK before auto-update trusts it.", l0 + 60_000);
  turn(L, l0 + 61_000, 0.41, 58_000);
  // Markdown both ways: the chats render it (lists, code, a table, a link) in every chat surface.
  user(L, "Can you check **two** things:\n\n1. Is `make web` part of `make install` now?\n2. Which branch has the [PWA work](https://github.com/rex-agents/r-x/pull/104)?", T0 - 40 * MIN);
  say(L, "Both checked:\n\n- **`make web`** runs first in `make install`, `make test` and `make vet`.\n- The PWA work is on `ui-next-homescreen`, merged into *ui-next-all*.\n\n```sh\nmake install   # builds web/ first\n```\n\n| Target | Builds the web app |\n| --- | --- |\n| install | yes |\n| test | yes |", T0 - 39 * MIN);
  turn(L, T0 - 39 * MIN + 1_000, 0.02, 7_000);
  // The lead answers "who's running?" with an Agents roster: pressing a row drills into that
  // agent's conversation right in the lead chat (blocks/agents.tsx).
  user(L, "Who's working right now? I want to check on tui-next.", T0 - 20 * MIN);
  say(L, "Here's everyone that's working. Press one to open its conversation here, sub-agents included.", T0 - 19 * MIN);
  ui(L, T0 - 19 * MIN + 1_000, "roster", { root: "a", elements: { a: { type: "Agents", props: { status: "working" } } } }, "Agents");
  turn(L, T0 - 19 * MIN + 2_000, 0.03, 9_000);
  user(L, "What needs me?", T0 - 3 * MIN);
  tools(L, T0 - 3 * MIN + 8_000, ["list_threads", { description: "Find threads waiting on you" }], ["Bash", { command: "rux logs t-docs --tail 40" }]);
  say(L, "One decision is waiting: the signing certificate in rox-macos. The docs build failed; the log is in its thread. Everything else is working.", T0 - 2 * MIN);
  turn(L, T0 - 2 * MIN + 1_000, 0.12, 52_000);

  // SplitView: the Messages artboard's conversation.
  const S = "t-splitview", s0 = T0 - 3 * HOUR;
  user(S, "Build a SplitView component for packages/hig: a sidebar, a content pane and an optional inspector. It should collapse below 900px and become a sheet on phones. Stack it on #96.", s0);
  status(S, "running", s0 + 1_000);
  tools(S, s0 + 30_000, ["Read", { file_path: "packages/hig/index.ts" }], ["Grep", { pattern: "SplitPane", path: "packages/hig" }]);
  say(S, "Starting from the existing pane primitives. I'll keep the sizes in one model so the TV and phone layouts share it.", s0 + 40_000);
  tools(S, s0 + 50 * MIN, ["Write", { file_path: "packages/hig/SplitView.tsx" }], ["Edit", { file_path: "packages/hig/index.ts" }], ["Bash", { command: "npm test -- SplitView" }]);
  say(S, "SplitView is done and stacked on #96. The sidebar collapses below 900px and becomes a sheet on phones.", s0 + 80 * MIN);
  ui(S, s0 + 80 * MIN + 2_000, "pr97", { root: "pr", elements: { pr: { type: "PullRequest", props: { repo: "rex-agents/r-x", number: 97 } } } }, "Pull request #97");
  turn(S, s0 + 80 * MIN + 3_000, 0.22, 4_780_000);
  user(S, "Does it follow HIG for the TV layout?", T0 - 30 * MIN);
  tools(S, T0 - 29 * MIN, ["Read", { file_path: "docs/hig/tvos-focus.md" }]);
  say(S, "Mostly. Focus uses the system lift, but the sidebar rows are too small to hit on tvOS. Want me to fix that before merge?", T0 - 28 * MIN);
  turn(S, T0 - 28 * MIN + 1_000, 0.04, 61_000);
  user(S, "Yes, then merge after #96", T0 - 12 * MIN);
  tools(S, T0 - 11 * MIN, ["Edit", { file_path: "packages/hig/SplitView.tsx" }], ["Bash", { command: "npm run test:tv -- --size 1920x1080", description: "Testing 66pt rows at 1920×1080…" }]);
  say(S, "Rows are 66pt on TV now. I can't merge from here, and #96 is still open: there's a decision for you on how to ship it.", T0 - 5 * MIN);

  // tui-next: a task with agents.
  const U = "t-tuinext", u0 = T0 - 2 * HOUR;
  user(U, "Port the TUI to components: one renderer, focus, diffing. Race two implementations and have a critic pick.", u0);
  tools(U, u0 + 20_000, ["start_thread", { description: "impl-claude: renderer with a retained tree" }], ["start_thread", { description: "impl-codex: renderer with immediate diffing" }]);
  say(U, "Racing two renderers. The critic picks the winner.", u0 + 40_000);
  ui(U, u0 + 41_000, "agents", { root: "s", elements: {
    s: { type: "Stack", props: { gap: 2 }, children: ["a", "b"] },
    a: { type: "AgentLink", props: { ref: "rux:thread/t-tuinext/impl-claude", summary: "Diffing is in; wiring focus." } },
    b: { type: "AgentLink", props: { ref: "rux:thread/t-tuinext/impl-codex", summary: "Renderer core done; tests running." } },
  } }, "Agents");
  status(U, "running", u0 + 42_000);

  for (const [id, line] of [["t-impl-claude", "Diffing is in; wiring focus."], ["t-impl-codex", "Renderer core done; tests running."]]) {
    user(id, "Implement the component renderer for internal/rux/termui.", u0 + 60_000);
    tools(id, u0 + 90_000, ["Read", { file_path: "internal/rux/termui/render.go" }], ["Bash", { command: "go test ./internal/rux/termui/..." }]);
    say(id, line, T0 - 2 * MIN);
  }
  user("t-critic", "Compare impl-claude and impl-codex when both report.", T0 - 4 * MIN);

  // The failed docs build.
  const D = "t-docs", d0 = T0 - 90 * MIN;
  user(D, "Rebuild the docs site with the new sidebar and deploy it.\n\n- keep the **search** box\n- use `astro build`", d0);
  tools(D, d0 + 60_000, ["Bash", { command: "npm run build" }], ["Bash", { command: "npm run deploy" }]);
  say(D, "The build passed, but the **deploy** step failed: the Pages token expired.\n\n1. `astro build` ✓\n2. `wrangler pages deploy` ✗\n\n```\nError: Authentication error [code: 10000]\n```", T0 - 67 * MIN);
  push(D, { type: "rux_error", text: "deploy failed: 401 Unauthorized from pages.dev (token expired). The log is above." }, T0 - 66 * MIN, "rux");

  // The rest: a line or two each.
  user("t-green", "Try a green theme for the site. Keep contrast AA.", T0 - 2 * HOUR);
  tools("t-green", T0 - 2 * HOUR + 30_000, ["Edit", { file_path: "src/styles/tokens.css" }]);
  say("t-green", "Ready on feat/green-theme. All text passes AA. Want me to open a PR?", T0 - 76 * MIN);
  turn("t-green", T0 - 76 * MIN + 1_000, 0.18, 300_000);
  // A review of the site (rux review): round 1's note was sent and acted on, round 2's are waiting.
  user("t-green", "Let Ana try it on her phone.", T0 - 40 * MIN);
  tools("t-green", T0 - 39 * MIN, ["Bash", { command: "rux review --port 4321 -t \"Green theme\" -- npm run dev" }]);
  push("t-green", { type: "rux_review", review: "rv-green", state: "started", title: "Green theme", port: 4321, round: 0, kind: "web" }, T0 - 39 * MIN + 500, "rux");
  say("t-green", "The review is up; notes go to your queue. I'll pick them up when you send them.", T0 - 38 * MIN);
  user("t-green", "Review notes on “Green theme”:\n1. Chris: The header green fails contrast on hover.", T0 - 20 * MIN);
  tools("t-green", T0 - 18 * MIN, ["Edit", { file_path: "src/styles/tokens.css" }], ["Bash", { command: "rux review again" }]);
  push("t-green", { type: "rux_review", review: "rv-green", state: "again", title: "Green theme", round: 1 }, T0 - 17 * MIN, "rux");
  say("t-green", "Darkened the hover green to pass AA and started round 2 on the same link.", T0 - 16 * MIN);
  turn("t-green", T0 - 16 * MIN + 1_000, 0.06, 90_000);
  // The authority posts the queue when its first note waits (internal/rux/review_ui.go).
  ui("t-green", T0 - 4 * MIN, "ui-rvgreen", { root: "q", elements: { q: { type: "Reviews", props: { review: "rv-green" } } } });
  user("t-hig", "Audit the HIG components against Apple's guidance and combine the fixes.", T0 - 30 * HOUR);
  say("t-hig", "Combined the PR into ui-next.", T0 - 26 * HOUR);
  user("t-notary", "Notarize build 412.", T0 - 5 * HOUR);
  tools("t-notary", T0 - 5 * HOUR + 60_000, ["Bash", { command: "xcrun notarytool submit build/412/rox.zip --wait" }]);
  say("t-notary", "Notarized and stapled. Waiting on the certificate decision before publishing.", T0 - 4 * HOUR);
  for (const m of ["mgr-rx", "mgr-rm", "mgr-cm"]) {
    user(m, "What's the state of the project?", T0 - 6 * HOUR);
    say(m, byId(m).last, T0 - 40 * MIN);
  }
}
seedConversations();

// ---------- fixtures: the review queue (GET /api/threads/{id}/reviews; internal/rux/review.go) ----------

const REVIEWS = {
  "t-green": {
    reviews: [{ id: "rv-green", thread: "t-green", title: "Green theme", port: 4321, path: "/", kind: "web", placement: "tunnel", round: 1, created: ago(39 * MIN),
      url: "https://jarvis.tail1234.ts.net:8443/__review/t/rv-green",
      links: [{ id: "lk-ana", review: "rv-green", name: "Ana", created: ago(30 * MIN), expires: new Date(T0 + 7 * DAY).toISOString(), max_devices: 1, devices: 1, state: "claimed" }], counts: {} }],
    notes: [
      { id: "n-1", review: "rv-green", kind: "pin", comment: "The nav links wrap onto two lines at phone width.", url: "https://jarvis.tail1234.ts.net:8443/",
        element: { selector: "header nav > a:nth-child(3)", tag: "a", text: "Writing and talks", components: ["NavLink", "SiteHeader"], source: "src/components/SiteHeader.tsx:18:9" },
        reviewer: { kind: "tailnet", login: "chris@example.com", name: "Chris" }, at: ago(4 * MIN), status: "new", round: 1, shot: "/api/threads/t-green/review-notes/n-1/shot" },
      { id: "n-2", review: "rv-green", kind: "drawing", comment: "The footer feels heavier than the rest; lighter green?", url: "https://jarvis.tail1234.ts.net:8443/about",
        reviewer: { kind: "link", link: "lk-ana", name: "Ana" }, at: ago(3 * MIN), status: "new", round: 1, shot_note: "rendering" },
      { id: "n-3", review: "rv-green", kind: "note", comment: "Love the new accent on links.", url: "https://jarvis.tail1234.ts.net:8443/writing",
        reviewer: { kind: "link", link: "lk-ana", name: "Ana" }, at: ago(2 * MIN), status: "new", round: 1 },
      { id: "n-0", review: "rv-green", kind: "pin", comment: "The header green fails contrast on hover.", url: "https://jarvis.tail1234.ts.net:8443/writing",
        element: { selector: "header nav > a:hover", tag: "a" }, reviewer: { kind: "tailnet", name: "Chris" }, at: ago(24 * MIN), status: "done", round: 0 },
    ],
  },
};
const reviewQueue = (id) => {
  const q = REVIEWS[id] ?? { reviews: [], notes: [] };
  for (const r of q.reviews) { r.counts = {}; for (const n of q.notes) if (n.review === r.id) r.counts[n.status] = (r.counts[n.status] ?? 0) + 1; }
  return q;
};
// A note's screenshot: a phone-sized page with the reviewer's pin in red (the real one is a PNG).
const SHOT_SVG = `<svg xmlns="http://www.w3.org/2000/svg" width="390" height="300" viewBox="0 0 390 300"><rect width="390" height="300" fill="#f6f5f2"/><rect width="120" height="300" fill="#e9e6df"/>${[40, 80, 120, 160].map((y) => `<rect x="14" y="${y}" width="92" height="22" rx="5" fill="#d6d1c7"/>`).join("")}<rect x="140" y="30" width="220" height="18" rx="4" fill="#cfcac0"/><rect x="140" y="64" width="230" height="110" rx="10" fill="#fff" stroke="#ddd"/><rect x="10" y="116" width="104" height="30" rx="6" fill="none" stroke="#e5383b" stroke-width="3"/><circle cx="104" cy="131" r="9" fill="#e5383b"/></svg>`;

// ---------- fixtures: files ----------

const FILES = {
  rx: {
    root: "/work/r-x",
    files: {
      "README.md": "# r-x\n\nrux runs AI agents in guests (rox) and gives you one place to talk to them.\n\n- `rux` — the authority, the TUI and the web app\n- `rox` — guests: containers, VMs, macOS\n- `web/` — the /next web app\n",
      "docs/workspaces.md": "# Workspaces\n\nA workspace is a document: a theme, panels and a layout tree. Agents write it; you arrange it.\n\n## Routes\n\nA workspace can be a tree of routes (`/`, `/t/:thread`, `/t/:thread/files`) with overlays every route can open.\n\n## Devices\n\nEach workspace adapts per device: phone, tablet, desktop, TV and terminal.\n",
      "docs/hig/tvos-focus.md": "# tvOS focus\n\nRows are at least 66pt tall at 1920×1080. Focus lifts the row with the system shadow.\n",
      "packages/hig/index.ts": "export { SplitView } from \"./SplitView\";\nexport { SplitPane } from \"./SplitPane\";\n",
      "packages/hig/SplitView.tsx": "import { useState } from \"react\";\nimport { SplitPane } from \"./SplitPane\";\n\nexport type SplitViewProps = { sidebar: React.ReactNode; children: React.ReactNode; inspector?: React.ReactNode };\n\n/** A sidebar, the content and an optional inspector. Below 900px the sidebar collapses; on phones it is a sheet. */\nexport function SplitView({ sidebar, children, inspector }: SplitViewProps) {\n  const [collapsed, setCollapsed] = useState(false);\n  return (\n    <div className=\"split-view\" data-collapsed={collapsed || undefined}>\n      <SplitPane role=\"navigation\" onCollapse={setCollapsed}>{sidebar}</SplitPane>\n      <main>{children}</main>\n      {inspector && <SplitPane role=\"complementary\">{inspector}</SplitPane>}\n    </div>\n  );\n}\n",
      "packages/hig/SplitPane.tsx": "export function SplitPane(props: { role: string; children: React.ReactNode; onCollapse?: (c: boolean) => void }) {\n  return <aside role={props.role}>{props.children}</aside>;\n}\n",
      "packages/hig/SplitView.test.tsx": "import { SplitView } from \"./SplitView\";\n\ntest(\"collapses below 900px\", () => {\n  expect(SplitView).toBeDefined();\n});\n",
      "internal/rux/server.go": "package rux\n\n// server is the authority: threads, projects and the web app.\ntype server struct {\n\tdataDir string\n}\n",
      "internal/rux/termui/render.go": "package termui\n\n// Render draws a component tree into a grid of cells.\nfunc Render(root Node, w, h int) Grid {\n\treturn Grid{W: w, H: h}\n}\n",
      "go.mod": "module github.com/rex-agents/r-x\n\ngo 1.24\n",
      "web/package.json": "{\n  \"name\": \"rux-web-next\",\n  \"private\": true\n}\n",
    },
  },
  cm: {
    root: "/work/chrisdmacrae.com",
    files: {
      "README.md": "# chrisdmacrae.com\n\nThe site and its docs.\n",
      "notes/Workspaces as a DSL.md": "# Workspaces as a DSL\n\nWhat if a workspace were a few lines you could write by hand?\n\n- a name and a theme\n- panels, each a block from the catalog\n- a layout tree\n\nLinks: [[workspaces.md]], [[SplitView]]\n",
      "notes/Today.md": "# Today\n\n- [ ] Trust the rox-macos certificate (or diff it first)\n- [ ] Renew the Pages token for the docs deploy\n- [x] Review SplitView on TV\n",
      "src/styles/tokens.css": ":root {\n  --accent: #1fc488;\n  --bg: #ffffff;\n}\n",
      "deploy.log": "> npm run deploy\nUploading 214 files…\nError: 401 Unauthorized (token expired)\n",
    },
  },
  rm: {
    root: "/work/rox-macos",
    files: {
      "README.md": "# rox-macos\n\nThe macOS app. Build 412 is signed with a new certificate.\n",
      "Sources/Updater/Trust.swift": "import Foundation\n\n/// The certificates auto-update trusts.\nstruct Trust {\n    static let pinned = [\"A1:B2:…\", \"C3:D4:…\"]\n}\n",
      "build/412/notes.md": "# Build 412\n\n- New signing certificate\n- Faster guest boot\n",
    },
  },
};
const filesFor = (thread) => {
  const t = byId(thread);
  const p = t?.project ?? (thread === "host" ? "p-rx" : "");
  return p === "p-cm" ? FILES.cm : p === "p-rm" ? FILES.rm : FILES.rx;
};

const PROJECT_FILES = { "p-rx": "rx", "p-cm": "cm", "p-rm": "rm" };
/** Seed fixture files: {"<thread id | project id | rx | cm | rm>": {"<path>": "<text>"}}. */
function seedFiles(map) {
  for (const [key, files] of Object.entries(map ?? {})) {
    const bucket = FILES[key] ?? FILES[PROJECT_FILES[key]] ?? (byId(key) ? filesFor(key) : null);
    if (!bucket) throw new Error(`mock-api: --files: "${key}" is no thread, project or rx/cm/rm`);
    Object.assign(bucket.files, files);
  }
}

// ---------- the workspace document (next_workspace.go, in memory) ----------

const ws = { rev: 0, cursor: 0, next: 1, entries: [], docs: new Map(), viewing: null, building: new Map() };
let slowMs = 0;

/** Workspaces being built (next_building.go): ended by a commit that has one by that name. */
function setBuilding(b, by) {
  const name = String(b.name ?? "").trim();
  if (!name) throw new Error("say which workspace");
  if (b.done) ws.building.delete(name.toLowerCase());
  else ws.building.set(name.toLowerCase(), { name, by, since: ws.building.get(name.toLowerCase())?.since ?? new Date().toISOString() });
  return [...ws.building.values()];
}

function statsOf(doc) {
  const w = doc?.workspaces ?? [];
  const panels = w.reduce((n, x) => n + Object.keys(x.panels ?? {}).length, 0);
  const theme = doc?.theme?.name;
  return { workspaces: w.length, panels, ...(theme ? { theme } : {}), ...(w.length ? { names: w.map((x) => x.name) } : {}) };
}
const entryOf = (v) => ws.entries.find((e) => e.v === v);
const childrenOf = (v) => ws.entries.filter((e) => e.parent === v && e.v !== v);
const canUndo = () => { const e = entryOf(ws.cursor); return !!e && e.parent !== 0 && !!entryOf(e.parent); };
const redoTarget = () => { let best = 0, at = ""; for (const c of childrenOf(ws.cursor)) if (!best || c.at > at) { best = c.v; at = c.at; } return best; };

function wsCommit(doc, by, who, label, coalesce) {
  const cur = entryOf(ws.cursor);
  if (coalesce && cur && cur.by === by && cur.label === label && Date.now() - Date.parse(cur.at) < 90_000 && !childrenOf(cur.v).length) {
    ws.docs.set(cur.v, doc); cur.at = isoNow(); cur.stats = statsOf(doc); ws.rev++; return cur;
  }
  const e = { v: ws.next++, parent: ws.cursor, at: isoNow(), by, ...(who ? { who } : {}), label: String(label).slice(0, 120), stats: statsOf(doc) };
  ws.docs.set(e.v, doc); ws.entries.push(e); ws.cursor = e.v; ws.rev++;
  for (const w of doc?.workspaces ?? []) ws.building.delete(String(w.name ?? "").toLowerCase());
  return e;
}
function wsState(since = 0) {
  const out = { rev: ws.rev, cursor: ws.cursor, canUndo: canUndo(), canRedo: redoTarget() !== 0 };
  if (ws.building.size) out.building = [...ws.building.values()];
  if (since > 0 && since === ws.rev) return { ...out, unchanged: true };
  const e = entryOf(ws.cursor);
  if (e) out.entry = e;
  if (ws.cursor) out.doc = ws.docs.get(ws.cursor);
  return out;
}
function wsMove(op, v) {
  let target = 0;
  if (op === "undo") { if (!canUndo()) throw new Error("nothing to undo"); target = entryOf(ws.cursor).parent; }
  else if (op === "redo") { if (!(target = redoTarget())) throw new Error("nothing to redo"); }
  else if (op === "restore") { if (!entryOf(v)) throw new Error(`no version ${v}`); target = v; }
  else throw new Error("op is undo, redo or restore");
  if (target !== ws.cursor) { ws.cursor = target; ws.rev++; }
}
function lineage() {
  const out = [], seen = new Set();
  for (let v = ws.cursor; v && !seen.has(v);) { seen.add(v); out.unshift(v); const e = entryOf(v); if (!e) break; v = e.parent; }
  return out;
}

// Starters come from the app's own source, compiled with the esbuild vite already depends on.
let startersCache;
async function starters() {
  if (startersCache) return startersCache;
  const require = createRequire(path.join(WEB, "package.json"));
  const esbuild = require("esbuild");
  const r = await esbuild.build({ entryPoints: [path.join(WEB, "src/shell/setup.ts")], bundle: true, write: false, format: "esm", platform: "neutral", mainFields: ["module", "main"], loader: { ".css": "empty" }, logLevel: "silent" });
  const mod = await import("data:text/javascript;base64," + Buffer.from(r.outputFiles[0].text).toString("base64"));
  return (startersCache = mod.STARTERS);
}
let idSeq = 0;
const docFromSetup = (setup) => ({
  ...(setup.summary ? { summary: setup.summary } : {}), ...(setup.theme ? { theme: setup.theme } : {}),
  workspaces: setup.workspaces.map((w) => ({ id: w.id || `ws${(++idSeq).toString(36).padStart(4, "0")}`, ...w })), layouts: {}, splits: {},
});

async function loadInitialDoc(spec) {
  if (!spec || spec === "empty") return;
  if (spec.startsWith("starter:")) {
    const id = spec.slice(8);
    const s = (await starters()).find((x) => x.id === id);
    if (!s) throw new Error(`no starter "${id}" (have: ${(await starters()).map((x) => x.id).join(", ")})`);
    wsCommit(docFromSetup(s.setup), "starter", s.name, s.name, false);
    return;
  }
  const doc = JSON.parse(fs.readFileSync(path.resolve(spec), "utf8"));
  const d = doc.doc ?? doc.setup ?? doc; // a GET /api/next/workspace answer, a setup or a doc
  if (doc.files) seedFiles(doc.files);
  const { files: _files, ...rest } = d;
  wsCommit(docFromSetup(rest), "you", "", `Loaded ${path.basename(spec)}`, false);
}

// ---------- design / compose (canned) ----------

const designs = new Map();
async function startDesign(req) {
  const id = req.conversation && designs.has(req.conversation) ? req.conversation : "dc" + crypto.randomBytes(3).toString("hex");
  const c = designs.get(id) ?? { id, title: String(req.prompt ?? "").slice(0, 60) || "Design", status: "idle", turns: [], workspace: req.workspace };
  c.turns.push({ role: "user", text: req.prompt });
  c.status = "composing"; c.phase = "composing";
  designs.set(id, c);
  setTimeout(async () => {
    let version;
    try {
      // The canned answer: the homescreen starter, replacing everything (the composer's scope "all").
      const s = (await starters()).find((x) => x.id === "homescreen");
      version = wsCommit(docFromSetup(s.setup), "composer", "", "Designed: homescreen", false).v;
    } catch { /* no starters: answer without a version */ }
    c.turns.push({ role: "agent", text: "Seven workspaces in one language, each with its own theme: Messages, Team, Code, Wiki, Notebook, Living Room and Den. (mock composer)", version, scope: "all", problems: [] });
    c.status = "idle"; delete c.phase;
  }, 1200);
  return id;
}
const composeJobs = new Map();

// ---------- live: SSE and the terminal websocket ----------

const sse = new Map(); // thread id -> Set<res>
function broadcast(id, se) { for (const res of sse.get(id) ?? []) res.write(`data: ${JSON.stringify(se)}\n\n`); }
function emit(id, ev, src) { const se = push(id, ev, Date.now(), src); broadcast(id, se); return se; }

function wsAccept(req, socket, greet) {
  const key = req.headers["sec-websocket-key"];
  if (!key) { socket.destroy(); return; }
  const accept = crypto.createHash("sha1").update(key + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11").digest("base64");
  socket.write(`HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: ${accept}\r\n\r\n`);
  const frame = (buf, op = 2) => {
    const n = buf.length;
    const head = n < 126 ? Buffer.from([0x80 | op, n]) : n < 65536 ? Buffer.from([0x80 | op, 126, n >> 8, n & 255]) : null;
    if (head) socket.write(Buffer.concat([head, buf]));
  };
  frame(Buffer.from(greet));
  socket.on("data", (d) => { if ((d[0] & 0x0f) === 8) socket.end(); }); // a close frame; input is ignored
  socket.on("error", () => undefined);
}

// ---------- metrics, overview, pack ----------

function metrics() {
  const days = [], hours = [];
  const turnsByDay = [18, 24, 9, 31, 42, 27, 12, 8, 36, 51, 44, 29, 38, 47];
  for (let i = 13; i >= 0; i--) {
    const d = new Date(T0 - i * DAY);
    days.push({ date: ymd(d), label: d.toLocaleDateString("en-US", { weekday: "short" }), turns: turnsByDay[13 - i] });
  }
  for (let i = 23; i >= 0; i--) {
    const t = T0 - i * HOUR;
    hours.push({ t, label: new Date(t).toLocaleTimeString("en-US", { hour: "numeric" }), turns: [0, 0, 1, 0, 0, 0, 2, 4, 6, 3, 5, 7, 4, 2, 6, 8, 5, 3, 4, 6, 9, 7, 5, 3][23 - i] });
  }
  const load = Array.from({ length: 48 }, (_, i) => Math.round((2.2 + Math.sin(i / 5) * 0.9 + (i % 7) * 0.08) * 10) / 10);
  const mem = Array.from({ length: 48 }, (_, i) => Math.round((0.52 + Math.sin(i / 9) * 0.08) * 100) / 100);
  const guests = Array.from({ length: 48 }, (_, i) => 4 + (i % 5 === 0 ? 1 : 0) + (i > 30 ? 2 : 0));
  return {
    at: Date.now(), turns_total: turnsByDay.reduce((a, b) => a + b, 0), days, hours,
    projects: [{ project: "r-x", turns: 212 }, { project: "rox-macos", turns: 96 }, { project: "chrisdmacrae.com", turns: 58 }],
    usage: { windows: [{ name: "5-hour", pct: 38, resets: new Date(T0 + 2 * HOUR).toISOString() }, { name: "Weekly", pct: 61, resets: new Date(T0 + 3 * DAY).toISOString() }], note: "Claude Max · mock" },
    hosts: [
      { host: "jarvis", labels: hours.map((h) => h.label).concat(hours.map((h) => h.label)), load, mem, guests, samples: 48 },
      { host: "rox-mini", labels: hours.map((h) => h.label).concat(hours.map((h) => h.label)), load: load.map((x) => Math.round(x * 4) / 10), mem: mem.map((x) => Math.round(x * 60) / 100), guests: guests.map((g) => Math.max(1, g - 3)), samples: 48 },
    ],
  };
}
const GiB = 1024 ** 3;
function overview() {
  const guests = threads.filter((t) => t.guest).map((t, i) => ({
    name: t.guest, phase: t.status === "failed" ? "stopped" : t.archived ? "stopped" : t.status === "provisioning" ? "starting" : "running",
    cpu: t.status === "running" ? 38 + i * 7 % 50 : 2, mem_bytes: (1.2 + (i % 4) * 0.7) * GiB, mem_limit: 8 * GiB, procs: 12 + i * 3,
    thread_id: t.id, thread_title: t.title, status: t.status, connected: t.connected, streaming: t.status === "running",
  }));
  return { at: Date.now(), host: { name: AUTH, cpus: 16, mem_bytes: 64 * GiB, load: [2.41, 2.18, 1.96] }, guests };
}
const pack = () => ({
  leader: AUTH,
  authorities: [
    { name: AUTH, status: "ok", host: { cpus: 16, load: 2.41, guests_used: overview().guests.filter((g) => g.phase === "running").length, guests_max: 12 } },
    { name: "rox-mini", status: "ok", host: { cpus: 8, load: 0.62, guests_used: 1, guests_max: 4 } },
  ],
});

// ---------- HTTP ----------

const json = (res, code, body) => { const b = JSON.stringify(body); res.writeHead(code, { "Content-Type": "application/json", "Cache-Control": "no-store" }); res.end(b); };
const err = (res, code, msg) => json(res, code, { error: msg });
async function bodyOf(req) {
  const chunks = [];
  for await (const c of req) chunks.push(c);
  const s = Buffer.concat(chunks).toString("utf8");
  if (!s) return {};
  try { return JSON.parse(s); } catch { return {}; }
}
const clean = (o) => JSON.parse(JSON.stringify(o)); // drop undefined
const listView = () => clean([...threads].sort((a, b) => Date.parse(b.updated) - Date.parse(a.updated)));
const summaryView = () => listView().map((t) => ({ ...t, status: t.archived ? "archived" : t.status, pr: t.task_pr ? { pr: t.task_pr.pr, url: t.task_pr.url } : undefined }));

function linkInfo(ref) {
  // rux:thread/<id>[/<sub name>]
  const m = /^rux:thread\/([^/]+)(?:\/(.+))?$/.exec(ref);
  if (!m) return { ref, state: "missing", error: "not a rux link" };
  let t = byId(m[1]);
  if (t && m[2]) t = threads.find((x) => x.parent === t.id && x.name === m[2]);
  if (!t) return { ref, state: "missing", error: "no such thread" };
  const p = PROJECTS.find((x) => x.id === t.project);
  return { ref, state: t.archived ? "archived" : "ok", kind: t.kind || "thread", thread: t.id, title: t.title, project: t.project, project_name: p?.name, status: t.status, updated: t.updated };
}

function replyLater(id, text) {
  const t = byId(id);
  if (!t) return;
  t.status = "running"; t.updated = isoNow();
  emit(id, { type: "rux_status", status: "running" }, "rux");
  setTimeout(() => {
    emit(id, { type: "assistant", message: { content: [{ type: "tool_use", id: "tu" + evSeq, name: "Read", input: { description: "Looking at the thread's context" } }] } });
  }, 600);
  setTimeout(() => {
    emit(id, { type: "assistant", message: { content: [{ type: "text", text }] } });
    emit(id, { type: "result", total_cost_usd: 0.01, duration_ms: 1500 });
    t.status = "idle"; t.updated = isoNow(); t.last = text;
    emit(id, { type: "rux_status", status: "idle" }, "rux");
  }, 1500);
}

// ---------- fixtures: push notifications (docs/rux/notifications.md) ----------

// Two registered devices, one failing, as GET /api/push/devices gives them (authapi.PushDevice).
const pushDevices = [
  { id: "a1b2c3d4e5f6", label: "iPhone · Safari", user_agent: "Mozilla/5.0 (iPhone; CPU iPhone OS 18_1 like Mac OS X) Safari/604.1", service: "web.push.apple.com",
    prefs: { input: true, finished: true, errors: true }, created: new Date(T0 - 9 * DAY).toISOString(), last_sent: new Date(T0 - 12 * MIN).toISOString() },
  { id: "0f9e8d7c6b5a", label: "Mac · Chrome", service: "fcm.googleapis.com", prefs: { input: true, finished: false, errors: true },
    created: new Date(T0 - 30 * DAY).toISOString(), last_sent: new Date(T0 - 2 * DAY).toISOString(), last_error: "push service: 500 Internal Server Error", failing_since: new Date(T0 - 2 * DAY).toISOString() },
];
let pushContact = { contact: "https://github.com/rex-agents/r-x", default: true };
const pushDeviceId = (endpoint) => crypto.createHash("sha256").update(String(endpoint)).digest("hex").slice(0, 12);

// The setup the lead sends when you ask about notifications (agentprompt.go leadNotifications).
const NOTIFY_SPEC = { root: "n", elements: { n: { type: "Notifications" } } };
const asksAboutNotifications = (text) => /notif/i.test(String(text));
function replyWithNotifications(id) {
  const t = byId(id);
  if (!t) return;
  setTimeout(() => {
    emit(id, { type: "assistant", message: { content: [{ type: "text", text: "Here's the setup: tap Turn on for this device, then send a test." }] } });
    emit(id, { type: "rux_ui", ui: "notify-" + evSeq, spec: NOTIFY_SPEC }, "rux");
    emit(id, { type: "result", total_cost_usd: 0.01, duration_ms: 900 });
    t.updated = isoNow(); t.last = "Here's the setup: tap Turn on for this device, then send a test.";
  }, 400);
}

// ---------- drive: agents using the person's screens (internal/rux/drive.go, docs/rux/drive.md) ----------
// The broker's wire format, in memory: screens connect a stream, post their state and each
// command's result; commands run one at a time per screen, in arrival order (FIFO across agents).
// Test hooks: POST /__mock/drive/act {screen?, agent, action, args} runs one command and answers
// its result; POST /__mock/drive/demo {screen?} scripts two agents (the lead and impl-claude) on
// the Messages workspace. Both are also under /api/__mock/… so they work through vite's proxy.

const drive = { clients: new Map(), seq: 0 };
const DRIVE_STOPPED = "the person took the screen back";
const NO_SCREEN = "No rux screen is open. Ask the person to open rux (the web app or the terminal) — agents can only use a screen they have open.";

function driveClient(id) { return drive.clients.get(id); }
function driveWrite(c, event, data) { if (c.res) c.res.write(`event: ${event}\ndata: ${JSON.stringify(data)}\n\n`); }
function driveList() {
  return [...drive.clients.values()].map((c) => ({ client: c.id, device: c.device, workspace: c.state.workspace ?? "", route: c.state.route ?? "", visible: !!c.state.visible, title: c.state.title ?? "", lastSeen: new Date(c.lastSeen).toISOString(), driving: [...c.driving.values()] }));
}
/** Which screen: a client id or device named, else the visible one seen last (web before terminal). */
function pickScreen(want) {
  const all = [...drive.clients.values()].filter((c) => c.res);
  if (want) return all.find((c) => c.id === want) ?? all.filter((c) => c.device === want).sort((a, b) => b.lastSeen - a.lastSeen)[0];
  return all.sort((a, b) => (!!b.state.visible - !!a.state.visible) || (b.lastSeen - a.lastSeen) || ((a.device === "terminal") - (b.device === "terminal")))[0];
}
function drivePump(c) {
  if (c.busy || !c.queue.length) return;
  const job = c.queue.shift();
  c.busy = job;
  c.driving.set(job.cmd.agent.id, job.cmd.agent.name);
  driveWrite(c, "drive", job.cmd);
  job.timer = setTimeout(() => { driveWrite(c, "cancel", { id: job.cmd.id }); driveDone(c, { id: job.cmd.id, ok: false, error: `the screen didn't answer in ${job.cmd.timeoutMs / 1000}s` }); }, job.cmd.timeoutMs);
}
function driveDone(c, r) {
  const job = c.busy;
  if (!job || job.cmd.id !== r.id) return;
  clearTimeout(job.timer);
  c.busy = null;
  if (job.cmd.action === "release") c.driving.delete(job.cmd.agent.id);
  job.resolve(r);
  drivePump(c);
}
/** Send a command to a screen; resolves with the result. */
function driveSend({ screen, agent, action, args = {}, timeoutMs }) {
  const c = pickScreen(screen);
  if (!c) return Promise.resolve({ ok: false, error: NO_SCREEN });
  if (Date.now() < c.stoppedUntil) return Promise.resolve({ ok: false, error: DRIVE_STOPPED });
  const cmd = { id: `d-${++drive.seq}`, agent, action, args, timeoutMs: timeoutMs ?? (action === "look" ? 10_000 : 30_000) };
  return new Promise((resolve) => { c.queue.push({ cmd, resolve }); drivePump(c); });
}

const LEAD_AGENT = { id: "lead-today", name: "Lead", kind: "lead" };
const IMPL_AGENT = { id: "t-tuinext/t-impl-claude", name: "impl-claude", kind: "helper" };
const pause = (ms) => new Promise((r) => setTimeout(r, ms));
const findEl = (screen, role, name) => screen?.elements?.find((e) => (!role || role.test(e.role)) && name.test(e.name));

/**
 * Two agents on the Messages workspace, alternating as the broker's FIFO would interleave them:
 * the lead opens the SplitView thread and drafts a reply in its composer (without sending it),
 * while impl-claude looks over the search field and the waiting decision. Ends with both releasing.
 */
async function driveDemo(screen, log = () => undefined) {
  const as = (agent) => async (action, args) => {
    const r = await driveSend({ screen, agent, action, args });
    log(`${agent.name} ${action} ${JSON.stringify(args ?? {})} → ${r.ok ? "ok" : r.error}`);
    return r.screen;
  };
  const lead = as(LEAD_AGENT), impl = as(IMPL_AGENT);
  let s = await lead("navigate", { workspace: "Messages" });
  let me = await impl("look");
  const search = findEl(me, /searchbox|textbox/, /search/i);
  if (search) await impl("hover", { ref: search.ref });
  // Open the thread, unless it's already open (a link straight to #/messages/t/t-splitview).
  const row = findEl(s, /option|row|button|link/, /SplitView component/);
  if (row && !findEl(s, /textbox/, /^Message SplitView/)) s = await lead("click", { ref: row.ref });
  // Wait for the conversation (a phone pushes it in over the list).
  for (let i = 0; i < 3 && !findEl(s, /textbox/, /^Message/); i++) { await pause(500); s = await lead("look"); }
  me = await impl("look");
  const choice = findEl(me, /button/, /Wait for #96/) ?? findEl(me, /button/, /^r-x/);
  if (choice) await impl("hover", { ref: choice.ref });
  // Draft a reply in the composer (not sent: sending is the person's call).
  const box = findEl(s, /textbox/, /^Message/);
  if (box) await lead("type", { ref: box.ref, text: "Looks good. Open the stacked PR once #96 merges, and send me the preview link." });
  await pause(4000);
  await impl("release");
  await lead("release");
}

function route(o) {
  return async (req, res) => {
    const u = new URL(req.url, "http://x");
    const p = u.pathname, m = req.method;
    let g;
    const log = () => { if (!o.quiet) console.log(`${m} ${u.pathname}${u.search}`); };
    log();

    // Test hooks for drive (see driveDemo), straight or through vite's /api proxy.
    if ((g = /^(?:\/api)?\/__mock\/drive\/(act|demo)$/.exec(p)) && m === "POST") {
      const b = await bodyOf(req).catch(() => ({}));
      if (g[1] === "act") return json(res, 200, await driveSend({ ...b, agent: b.agent ?? LEAD_AGENT }));
      if (!pickScreen(b.screen)) return err(res, 409, NO_SCREEN);
      driveDemo(b.screen, o.quiet ? undefined : (l) => console.log("drive demo: " + l)).catch((e) => console.error("drive demo: " + e.message));
      return json(res, 202, { started: true });
    }
    if (!p.startsWith("/api/")) {
      if (p === "/" || p === "/healthz") return json(res, 200, { ok: true, mock: true, port: o.port });
      return err(res, 404, "the mock serves /api only; open the app through vite (RUX_API=… npm run dev)");
    }


    // drive (agents using the person's screens)
    if (p === "/api/next/drive/stream" && m === "GET") {
      const id = u.searchParams.get("client") || "c-" + crypto.randomBytes(3).toString("hex");
      const c = driveClient(id) ?? { id, state: {}, queue: [], busy: null, driving: new Map(), stoppedUntil: 0 };
      c.device = u.searchParams.get("device") || "desktop"; c.lastSeen = Date.now(); c.res = res;
      drive.clients.set(id, c);
      res.writeHead(200, { "Content-Type": "text/event-stream", "Cache-Control": "no-store", Connection: "keep-alive" });
      driveWrite(c, "hello", { client: id });
      const keep = setInterval(() => res.write(": ping\n\n"), 15000);
      req.on("close", () => {
        clearInterval(keep);
        if (c.res !== res) return;
        c.res = null;
        for (const job of [c.busy, ...c.queue].filter(Boolean)) { clearTimeout(job.timer); job.resolve({ id: job.cmd.id, ok: false, error: "the screen was closed" }); }
        c.busy = null; c.queue = [];
        drive.clients.delete(id);
      });
      return;
    }
    if (p === "/api/next/drive/state" && m === "POST") {
      const b = await bodyOf(req), c = driveClient(b.client);
      if (c) { c.state = { workspace: b.workspace, route: b.route, visible: b.visible, title: b.title }; c.lastSeen = Date.now(); }
      res.writeHead(204); return res.end();
    }
    if (p === "/api/next/drive/result" && m === "POST") {
      const b = await bodyOf(req);
      for (const c of drive.clients.values()) driveDone(c, b);
      res.writeHead(204); return res.end();
    }
    if (p === "/api/next/drive/stop" && m === "POST") {
      const b = await bodyOf(req), c = driveClient(b.client);
      if (c) {
        c.stoppedUntil = Date.now() + 60_000;
        for (const job of c.queue.splice(0)) job.resolve({ id: job.cmd.id, ok: false, error: DRIVE_STOPPED });
        if (c.busy) { clearTimeout(c.busy.timer); c.busy.resolve({ id: c.busy.cmd.id, ok: false, error: DRIVE_STOPPED }); c.busy = null; }
        c.driving.clear();
      }
      res.writeHead(204); return res.end();
    }
    if (p === "/api/next/drive" && m === "GET") return json(res, 200, driveList());

    // threads
    if (slowMs && m === "GET" && (p === "/api/threads" || p === "/api/projects")) await new Promise((r) => setTimeout(r, slowMs));
    if (p === "/api/threads" && m === "GET") return json(res, 200, u.searchParams.get("authority") ? summaryView() : listView());
    if (p === "/api/threads" && m === "POST") {
      const b = await bodyOf(req);
      const id = "t-" + crypto.randomBytes(3).toString("hex");
      const t = th({ id, title: b.title || String(b.prompt ?? "New thread").split("\n")[0].slice(0, 60), project: b.project || "p-rx", status: "provisioning", guest: "vm-9", model: b.model, created: 0, updated: 0 });
      t.created = t.updated = isoNow();
      threads.push(t);
      push(id, { type: "rux_user", text: b.prompt ?? "", mid: id }, Date.now(), "rux");
      setTimeout(() => { t.status = "running"; replyLater(id, "Guest is up. Starting on it."); }, 1500);
      return json(res, 200, { id });
    }
    if ((g = /^\/api\/threads\/([^/]+)$/.exec(p)) && m === "GET") { const t = byId(g[1]); return t ? json(res, 200, clean(t)) : err(res, 404, "no such thread"); }
    if ((g = /^\/api\/threads\/([^/]+)\/events\/page$/.exec(p))) {
      if (!byId(g[1])) return err(res, 404, "no such thread");
      return json(res, 200, { events: events.get(g[1]) ?? [], more: false });
    }
    if ((g = /^\/api\/threads\/([^/]+)\/events$/.exec(p))) {
      const id = g[1], after = Number(u.searchParams.get("after") ?? 0);
      res.writeHead(200, { "Content-Type": "text/event-stream", "Cache-Control": "no-store", Connection: "keep-alive" });
      for (const se of events.get(id) ?? []) if (se.id > after) res.write(`data: ${JSON.stringify(se)}\n\n`);
      res.write("event: caughtup\ndata: {}\n\n");
      if (!sse.has(id)) sse.set(id, new Set());
      sse.get(id).add(res);
      const keep = setInterval(() => res.write(": keepalive\n\n"), 15000);
      req.on("close", () => { clearInterval(keep); sse.get(id)?.delete(res); });
      return;
    }
    if ((g = /^\/api\/threads\/([^/]+)\/messages$/.exec(p)) && m === "POST") {
      const t = byId(g[1]); if (!t) return err(res, 404, "no such thread");
      const b = await bodyOf(req);
      emit(t.id, { type: "rux_user", text: String(b.text ?? ""), mid: crypto.randomBytes(4).toString("hex") }, "rux");
      if (asksAboutNotifications(b.text)) replyWithNotifications(t.id);
      else replyLater(t.id, `Got it: “${String(b.text ?? "").slice(0, 80)}”. (mock reply)`);
      return json(res, 200, { ok: true });
    }
    if ((g = /^\/api\/threads\/([^/]+)\/interrupt$/.exec(p)) && m === "POST") {
      const t = byId(g[1]); if (!t) return err(res, 404, "no such thread");
      t.status = "idle"; emit(t.id, { type: "rux_status", status: "idle" }, "rux");
      return json(res, 200, { ok: true });
    }
    if ((g = /^\/api\/threads\/([^/]+)\/decision$/.exec(p)) && m === "POST") {
      const t = byId(g[1]); if (!t) return err(res, 404, "no such thread");
      const b = await bodyOf(req);
      if (!t.decision || t.decision.id !== b.id) return err(res, 409, "that decision isn't waiting any more");
      const op = t.decision.options.find((x) => x.id === b.option);
      if (!b.decline && !op) return err(res, 400, "no such option");
      const out = b.decline ? { id: b.id, declined: true, label: "Not now", at: isoNow() }
        : { id: b.id, option: op.id, label: op.label, at: isoNow(), result: op.action?.type === "open_pr" ? "Opened PR #98 (stacked on #96). Nothing merged." : `Answered: ${op.label}.` };
      t.last_decision = out; t.decision = undefined; t.updated = isoNow();
      emit(t.id, { type: "rux_user", text: b.decline ? "Not now." : `Decision: ${op.label}`, mid: crypto.randomBytes(4).toString("hex") }, "rux");
      return json(res, 200, out);
    }
    // the review queue
    if ((g = /^\/api\/threads\/([^/]+)\/reviews$/.exec(p)) && m === "GET") return byId(g[1]) ? json(res, 200, reviewQueue(g[1])) : err(res, 404, "no such thread");
    if ((g = /^\/api\/threads\/([^/]+)\/review-notes\/([^/]+)\/shot$/.exec(p)) && m === "GET") {
      if (!reviewQueue(g[1]).notes.some((n) => n.id === g[2] && n.shot)) return err(res, 404, "no screenshot");
      res.writeHead(200, { "Content-Type": "image/svg+xml", "Cache-Control": "no-store" });
      return res.end(SHOT_SVG);
    }
    if ((g = /^\/api\/threads\/([^/]+)\/review-notes\/send$/.exec(p)) && m === "POST") {
      const q = reviewQueue(g[1]), b = await bodyOf(req);
      const picked = q.notes.filter((n) => (b.notes ?? []).includes(n.id));
      if (!picked.length || picked.length !== (b.notes ?? []).length) return err(res, 404, "no such note in this thread");
      picked.forEach((n) => { n.status = "sent"; });
      const text = [b.text, ...picked.map((n, i) => `${i + 1}. ${n.reviewer?.name ?? "A reviewer"}: ${n.comment}`)].filter(Boolean).join("\n");
      emit(g[1], { type: "rux_user", text: `Review notes on “${q.reviews[0]?.title ?? "the app"}”:\n${text}`, mid: crypto.randomBytes(4).toString("hex") }, "rux");
      return json(res, 202, { ok: true, waking: false });
    }
    if ((g = /^\/api\/threads\/([^/]+)\/review-notes\/([^/]+)$/.exec(p)) && m === "PATCH") {
      const n = reviewQueue(g[1]).notes.find((x) => x.id === g[2]); if (!n) return err(res, 404, "no such note in this thread");
      const b = await bodyOf(req);
      if (!["new", "dismissed", "done"].includes(b.status)) return err(res, 400, "status must be new, dismissed or done");
      n.status = b.status;
      return json(res, 200, { ok: true });
    }
    if ((g = /^\/api\/threads\/([^/]+)\/reviews\/([^/]+)\/links$/.exec(p)) && m === "POST") {
      const r = reviewQueue(g[1]).reviews.find((x) => x.id === g[2]); if (!r) return err(res, 404, "no such review");
      if (r.stopped) return err(res, 409, "the review has stopped");
      const b = await bodyOf(req);
      const l = { id: "lk-" + crypto.randomBytes(3).toString("hex"), review: r.id, name: String(b.name || "a reviewer"), created: isoNow(), expires: new Date(Date.now() + (b.days || 7) * DAY).toISOString(), max_devices: b.devices || 1, devices: 0, state: "open" };
      r.links.push(l);
      return json(res, 201, { link: l, url: `https://jarvis.tail1234.ts.net:10000/__review/r/${crypto.randomBytes(16).toString("hex")}` });
    }
    if ((g = /^\/api\/threads\/([^/]+)\/reviews\/([^/]+)\/links\/([^/]+)$/.exec(p)) && m === "DELETE") {
      const l = reviewQueue(g[1]).reviews.find((x) => x.id === g[2])?.links.find((x) => x.id === g[3]); if (!l) return err(res, 404, "no such link");
      l.state = "revoked";
      return json(res, 200, { ok: true });
    }
    if ((g = /^\/api\/threads\/([^/]+)\/reviews\/([^/]+)$/.exec(p)) && m === "DELETE") {
      const r = reviewQueue(g[1]).reviews.find((x) => x.id === g[2]); if (!r) return err(res, 404, "no such review");
      r.stopped = true; r.url = undefined; r.links.forEach((l) => { l.state = "revoked"; });
      return json(res, 200, { ok: true });
    }
    if ((g = /^\/api\/threads\/([^/]+)\/ui\/([^/]+)\/answer$/.exec(p)) && m === "POST") {
      const b = await bodyOf(req);
      emit(g[1], { type: "rux_ui_answer", ui: decodeURIComponent(g[2]), action: b.action ?? "submit", state: b.state }, "rux");
      return json(res, 200, { ok: true });
    }
    if ((g = /^\/api\/threads\/([^/]+)\/(archive|sleep|wake|restart|destroy)$/.exec(p)) && m === "POST") {
      const t = byId(g[1]); if (!t) return err(res, 404, "no such thread");
      if (g[2] === "archive") t.archived = true;
      if (g[2] === "sleep") t.status = "asleep";
      if (g[2] === "wake") t.status = "idle";
      return json(res, 200, { ok: true });
    }
    if (p === "/api/lead" && m === "POST") {
      const b = await bodyOf(req);
      emit("lead-today", { type: "rux_user", text: String(b.text ?? ""), mid: crypto.randomBytes(4).toString("hex") }, "rux");
      if (asksAboutNotifications(b.text)) replyWithNotifications("lead-today");
      else replyLater("lead-today", "On it. I'll tell you when something needs you. (mock reply)");
      return json(res, 200, { id: "lead-today" });
    }

    // projects, overview, pack, days, metrics
    // push (authapi/push.go): a browser that subscribes joins the list; the test always "arrives".
    if (p === "/api/push/key") return json(res, 200, { public_key: "BCVxsr7N_eNgVRqvHtD0zTZsEc6-VV-JvLexhqUzORcxaOzi6-AYWXvTBHm4bjyPjs7Vd8pZGH6SRpkNtoIAiw4" });
    if (p === "/api/push/subscribe" && m === "POST") {
      const b = await bodyOf(req);
      const id = pushDeviceId(b.endpoint);
      let d = pushDevices.find((x) => x.id === id);
      if (!d) { d = { id, label: "this browser", service: (() => { try { return new URL(b.endpoint).hostname; } catch { return "push"; } })(), prefs: { input: true, finished: true, errors: true }, created: isoNow() }; pushDevices.push(d); }
      d.user_agent = b.user_agent;
      return json(res, 200, d);
    }
    if (p === "/api/push/subscribe" && m === "DELETE") {
      const b = await bodyOf(req);
      const i = pushDevices.findIndex((x) => x.id === pushDeviceId(b.endpoint));
      if (i < 0) return err(res, 404, "no such subscription");
      pushDevices.splice(i, 1); res.writeHead(204); return res.end();
    }
    if (p === "/api/push/devices" && m === "GET") {
      const mine = u.searchParams.get("endpoint") ? pushDeviceId(u.searchParams.get("endpoint")) : "";
      return json(res, 200, pushDevices.map((d) => ({ ...d, this: d.id === mine || undefined })));
    }
    if ((g = /^\/api\/push\/devices\/([^/]+)$/.exec(p))) {
      const i = pushDevices.findIndex((x) => x.id === g[1]);
      if (i < 0) return err(res, 404, "no such device");
      if (m === "DELETE") { pushDevices.splice(i, 1); res.writeHead(204); return res.end(); }
      if (m === "PATCH") {
        const b = await bodyOf(req);
        if (typeof b.label === "string") pushDevices[i].label = b.label.trim().slice(0, 60);
        if (b.prefs) pushDevices[i].prefs = b.prefs;
        return json(res, 200, pushDevices[i]);
      }
    }
    if (p === "/api/push/test" && m === "POST") {
      const b = await bodyOf(req);
      const to = pushDevices.filter((d) => !b.id || d.id === b.id);
      if (!to.length) return err(res, 404, "no registered device");
      for (const d of to) { d.last_sent = isoNow(); d.last_error = undefined; d.failing_since = undefined; }
      return json(res, 200, to.map((d) => ({ id: d.id, label: d.label, status: 201 })));
    }
    if (p === "/api/push/viewing" && m === "POST") { await bodyOf(req); res.writeHead(204); return res.end(); }
    if (p === "/api/push/contact" && m === "GET") return json(res, 200, pushContact);
    if (p === "/api/push/contact" && m === "PUT") {
      const b = await bodyOf(req);
      const c = String(b.contact ?? "").trim();
      if (c && !/^(mailto:|https:)/.test(c) && !c.includes("@")) return err(res, 400, "the contact must be a mailto: address or an https: URL");
      pushContact = c ? { contact: c.includes("@") && !c.startsWith("mailto:") ? "mailto:" + c : c, default: false } : { contact: "https://github.com/rex-agents/r-x", default: true };
      return json(res, 200, pushContact);
    }

    if (p === "/api/projects" && m === "GET") return json(res, 200, PROJECTS);
    if ((g = /^\/api\/projects\/([^/]+)$/.exec(p)) && m === "GET") { const x = PROJECTS.find((q) => q.id === g[1]); return x ? json(res, 200, x) : err(res, 404, "no such project"); }
    if (p === "/api/overview") return json(res, 200, overview());
    if (p === "/api/pack") return json(res, 200, pack());
    if (p === "/api/days") {
      const today = ymd(new Date(T0));
      const tz = Intl.DateTimeFormat().resolvedOptions().timeZone;
      return json(res, 200, { today, tz, days: [{ date: today, label: "Today", short: "Today", long: "Today", threads: [], projects: [] }] });
    }
    if (p === "/api/next/metrics") return json(res, 200, metrics());
    if (p === "/api/links") return json(res, 200, u.searchParams.getAll("ref").map(linkInfo));
    if (p === "/api/github/pr") {
      const repo = u.searchParams.get("repo"), n = Number(u.searchParams.get("number"));
      const PRS = {
        97: { title: "SplitView component", state: "open", head: "feat/splitview", base: "ui-next-96", additions: 412, deletions: 38, files: 9, checks: { passing: 11, failing: 0, pending: 1, skipped: 0 }, review: "review_required", mergeable: "mergeable" },
        96: { title: "HIG panes and focus", state: "open", head: "ui-next-96", base: "main", additions: 880, deletions: 120, files: 21, checks: { passing: 12, failing: 0, pending: 0 }, review: "approved", mergeable: "mergeable" },
        95: { title: "HIG component audit", state: "merged", head: "hig-audit", base: "ui-next", additions: 233, deletions: 190, files: 14, checks: { passing: 12 }, review: "approved" },
      };
      const x = PRS[n] ?? { title: `PR #${n}`, state: "open", head: "feature", base: "main", additions: 10, deletions: 2, files: 1, checks: { passing: 3 } };
      return json(res, 200, { repo, number: n, url: `https://github.com/${repo}/pull/${n}`, author: "rux-bot", updated: ago(20 * MIN), ...x });
    }

    // the IDE
    if (p === "/api/next/access") {
      const entries = [
        { kind: "host", id: "host", title: `${AUTH} (this machine)`, files: true, terminal: true, work_dir: "~/Developer" },
        ...threads.filter((t) => !t.archived && t.guest).map((t) => ({ kind: "thread", id: t.id, title: t.title, role: t.role, project: PROJECTS.find((x) => x.id === t.project)?.name, status: t.status, backend: "rox", guest: t.guest, work_dir: filesFor(t.id).root, files: true, terminal: t.status !== "failed", note: t.status === "failed" ? "the guest stopped" : undefined })),
      ];
      return json(res, 200, { entries: clean(entries) });
    }
    if (p === "/api/next/files") {
      const f = filesFor(u.searchParams.get("thread"));
      return json(res, 200, { root: f.root, paths: Object.keys(f.files).sort(), truncated: false });
    }
    if (p === "/api/next/file" && m === "GET") {
      const f = filesFor(u.searchParams.get("thread")), fp = u.searchParams.get("path") ?? "";
      const c = f.files[fp];
      if (c === undefined) return err(res, 404, `no such file: ${fp}`);
      return json(res, 200, { path: fp, content: c, size: Buffer.byteLength(c) });
    }
    if (p === "/api/next/file" && m === "PUT") {
      const b = await bodyOf(req);
      filesFor(b.thread).files[b.path] = String(b.content ?? "");
      return json(res, 200, { ok: true });
    }

    // agents, compose, design
    if (p === "/api/next/agents") return json(res, 200, { agents: [{ id: "claude", name: "Claude Code", available: true }, { id: "codex", name: "Codex", available: false }] });
    if (p === "/api/next/compose" && m === "POST") {
      const job = "cj" + crypto.randomBytes(3).toString("hex");
      let text = "{}";
      try { const s = (await starters()).find((x) => x.id === "homescreen"); text = JSON.stringify(s.setup); } catch { /* fine */ }
      composeJobs.set(job, { status: "done", text });
      return json(res, 200, { job });
    }
    if ((g = /^\/api\/next\/compose\/([^/]+)$/.exec(p))) { const j = composeJobs.get(g[1]); return j ? json(res, 200, j) : err(res, 404, "no such job"); }
    if (p === "/api/next/design" && m === "POST") return json(res, 200, { conversation: await startDesign(await bodyOf(req)) });
    if (p === "/api/next/design" && m === "GET") return json(res, 200, [...designs.values()].map(({ turns, ...c }) => c));
    if ((g = /^\/api\/next\/design\/([^/]+)$/.exec(p))) { const c = designs.get(g[1]); return c ? json(res, 200, c) : err(res, 404, "no conversation"); }

    // the workspace document
    if (p === "/api/next/workspace" && m === "GET") return json(res, 200, wsState(Number(u.searchParams.get("rev") ?? 0)));
    if (p === "/api/next/workspace" && m === "POST") {
      const b = await bodyOf(req);
      if (!b.doc) return err(res, 400, "expected {doc, label}");
      wsCommit(b.doc, ["you", "composer", "starter"].includes(b.by) ? b.by : "you", String(b.who ?? "").slice(0, 60), b.label || "Changed the workspace", !!b.coalesce);
      const { doc: _d, ...out } = wsState(0);
      return json(res, 200, out);
    }
    if (p === "/api/next/workspace/move" && m === "POST") {
      const b = await bodyOf(req);
      try { wsMove(b.op, Number(b.v) || 0); } catch (e) { res.writeHead(409, { "Content-Type": "text/plain" }); return res.end(e.message); }
      return json(res, 200, wsState(0));
    }
    if (p === "/api/next/workspace/history") return json(res, 200, { rev: ws.rev, cursor: ws.cursor, lineage: lineage(), entries: ws.entries });
    if ((g = /^\/api\/next\/workspace\/v\/(\d+)$/.exec(p))) { const d = ws.docs.get(Number(g[1])); return d ? json(res, 200, d) : err(res, 404, "no such version"); }
    if (p === "/api/next/workspace/building" && m === "POST") { try { return json(res, 200, { building: setBuilding(await bodyOf(req), "composer") }); } catch (e) { return err(res, 400, e.message); } }
    if (p === "/api/__mock/building" && m === "POST") { try { const b = await bodyOf(req).catch(() => ({})); return json(res, 200, { building: setBuilding({ name: u.searchParams.get("name") ?? undefined, done: u.searchParams.has("done") || undefined, ...(b ?? {}) }, "lead") }); } catch (e) { return err(res, 400, e.message); } }
    if (p === "/api/next/workspace/viewing" && m === "POST") { ws.viewing = await bodyOf(req); res.writeHead(204); return res.end(); }

    if (!o.quiet) console.warn(`mock-api: no fixture for ${m} ${p}`);
    return err(res, 404, `mock-api: no fixture for ${m} ${p}`);
  };
}

export async function startMockApi(opts = {}) {
  const o = { port: 7790, doc: "empty", quiet: true, host: "127.0.0.1", ...opts };
  slowMs = Number(o.slow) || 0;
  // The homescreen examples' pages, note, release notes and editor file (scripts/fixtures), then --files.
  seedFiles(JSON.parse(fs.readFileSync(path.join(HERE, "fixtures", "homescreen-files.json"), "utf8")));
  await loadInitialDoc(o.doc);
  if (o.files) seedFiles(o.files);
  const server = http.createServer(route(o));
  server.on("upgrade", (req, socket) => {
    const u = new URL(req.url, "http://x");
    if (u.pathname !== "/api/next/term") { socket.destroy(); return; }
    const target = u.searchParams.get("target") ?? "host";
    const t = byId(target);
    const where = t ? `${t.guest || AUTH}:${filesFor(target).root.replace("/work/", "~/")}` : `${AUTH}:~/Developer`;
    wsAccept(req, socket, `\x1b[2m(mock terminal: input is ignored)\x1b[0m\r\n\x1b[32m${where}\x1b[0m $ `);
  });
  await new Promise((resolve, reject) => { server.once("error", reject); server.listen(o.port, o.host, resolve); });
  return { server, port: server.address().port, close: () => new Promise((r) => { for (const s of sse.values()) for (const res of s) res.end(); server.close(() => r()); server.closeAllConnections?.(); }) };
}

if (import.meta.url === `file://${process.argv[1]}` || process.argv[1]?.endsWith("mock-api.mjs")) {
  const o = parseArgs(process.argv.slice(2));
  startMockApi(o).then(({ port }) => {
    console.log(`mock-api: rux stand-in on http://${o.host}:${port} (doc: ${o.doc}). Run the app with RUX_API=http://${o.host}:${port} npm run dev`);
  }).catch((e) => { console.error(`mock-api: ${e.message}`); process.exit(1); });
}
