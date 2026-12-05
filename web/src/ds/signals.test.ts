import "../testing/browserGlobals";
import { test } from "node:test";
import assert from "node:assert/strict";
import { createElement, isValidElement, type ReactNode } from "react";
import { z } from "zod";
import { contrast, parseHex } from "./color";
import { floors, resolveTheme } from "./theme";
import { AgentMark, answerByKey, DECISION_VARIANTS, DecisionCard, decisionOptionRows, StatusBadge, StatusShape, type DecisionOptionRow } from "./signals";
import {
  decisionBody, decisionKey, decisionSource, decisionView, monogram, pickDecisionThread, recapStatus, shortAge, staticDecision,
  SIGNAL_STATUSES, STATUS_LOOK, threadLevel, threadStatus, type DecisionAnswer, type DecisionData,
} from "./signalsModel";
import { BLOCKS, blockSchemas, describeCatalog } from "../render/catalog";
import { SIGNAL_BLOCKS, SIGNAL_BLOCK_NAMES } from "../render/catalogSignals";

const NOW = Date.parse("2026-12-05T20:00:00Z");
const DECISION: DecisionData = {
  id: "d1", question: "Trust the new signing certificate for auto-update?", default: "ship",
  created: new Date(NOW - 3 * 86_400_000).toISOString(),
  options: [
    { id: "ship", label: "Trust and ship build 412", action: { type: "open_pr" } },
    { id: "diff", label: "Show the diff", detail: "the certificate change" },
  ],
};

test("thread statuses come from the API's status, needs_input and decision", () => {
  const cases: [Parameters<typeof threadStatus>[0], string][] = [
    [{ status: "provisioning" }, "provisioning"], [{ status: "starting" }, "provisioning"], [{ status: "waking" }, "provisioning"],
    [{ status: "running" }, "working"], [{ status: "working" }, "working"], [{ status: "native" }, "working"],
    [{ status: "idle" }, "idle"], [{ status: "asleep" }, "idle"], [{ status: "something-new" }, "idle"],
    [{ status: "idle", needs_input: true }, "waiting"], [{ status: "running", decision: DECISION }, "waiting"], [{ status: "waiting" }, "waiting"],
    [{ status: "failed" }, "failed"], [{ status: "lost" }, "failed"],
    [{ status: "done" }, "done"], [{ status: "destroyed" }, "done"], [{ status: "idle", archived: true, needs_input: true }, "done"],
  ];
  for (const [t, want] of cases) assert.equal(threadStatus(t), want, JSON.stringify(t));
  // Every status has its own glyph and word, so none is told apart by color alone.
  assert.equal(new Set(SIGNAL_STATUSES.map((s) => STATUS_LOOK[s].glyph)).size, 6);
  assert.equal(new Set(SIGNAL_STATUSES.map((s) => STATUS_LOOK[s].label)).size, 6);
  assert.deepEqual(SIGNAL_STATUSES.map((s) => STATUS_LOOK[s].glyph), ["·", "●", "○", "?", "✕", "✓"]);
});

test("levels: lead and manager by kind, sub-agents by parent or task name", () => {
  assert.equal(threadLevel({ kind: "lead" }), "lead");
  assert.equal(threadLevel({ kind: "manager" }), "manager");
  assert.equal(threadLevel({ parent: "t1" }), "subagent");
  assert.equal(threadLevel({ name: "impl-claude" }), "subagent");
  assert.equal(threadLevel({}), "thread");
  assert.equal(monogram("rox-macos"), "rm");
  assert.equal(monogram("r-x"), "rx");
  assert.equal(monogram("Home"), "ho");
  assert.equal(monogram("chrisdmacrae.com"), "cm"); // a domain drops its TLD; a long run-together name takes its middle
  assert.equal(monogram("rux.dev"), "ru");
  assert.equal(monogram("my-site.io"), "ms");
  assert.equal(recapStatus("decision"), "waiting");
  assert.equal(recapStatus("stuck"), "provisioning");
  assert.equal(recapStatus("archived"), "done");
});

test("a decision reads 'Decision · source · age', numbers its options and 0 declines", () => {
  const v = decisionView(DECISION, { source: "rox-macos manager", now: NOW });
  assert.equal(v.header, "Decision · rox-macos manager · 3d");
  assert.deepEqual(v.options.map((o) => [o.key, o.id, o.suggested, o.opensPR]), [["1", "ship", true, true], ["2", "diff", false, false]]);
  assert.equal(v.decline.label, "Not now");
  assert.deepEqual(decisionKey("2", v), { option: "diff", index: 1 });
  assert.deepEqual(decisionKey("0", v), { decline: true });
  assert.equal(decisionKey("3", v), null); // no third option
  assert.equal(decisionKey("a", v), null);
  assert.deepEqual(decisionBody("d1", { option: "diff", index: 1 }), { id: "d1", option: "diff" });
  assert.deepEqual(decisionBody("d1", { decline: true }), { id: "d1", decline: true });
  // More than nine options: the rest can't be numbered.
  const many = decisionView({ id: "x", question: "?", options: Array.from({ length: 11 }, (_, i) => ({ id: `o${i}`, label: `O${i}` })) });
  assert.equal(many.options.length, 9);
  assert.equal(many.hidden, 2);
  assert.equal(decisionView({ ...DECISION, created: undefined }).header, "Decision");
  assert.equal(shortAge(NOW - 30_000, NOW), "now");
  assert.equal(shortAge(NOW - 5 * 60_000, NOW), "5m");
  assert.equal(shortAge(NOW - 3 * 3_600_000, NOW), "3h");
  assert.equal(decisionSource({ kind: "manager", project: "p1" }, { p1: "rox-macos" }), "rox-macos manager");
  assert.equal(decisionSource({ kind: "lead" }), "lead");
  assert.equal(decisionSource({ title: "Fix  login" }), "Fix login");
});

test("a live Decision picks the given, the selected or the oldest waiting thread", () => {
  const ts = [
    { id: "a", decision: { ...DECISION, id: "da", created: new Date(NOW - 1000).toISOString() } },
    { id: "b", decision: { ...DECISION, id: "db", created: new Date(NOW - 9000).toISOString() } },
    { id: "c" },
    { id: "d", archived: true, decision: DECISION },
  ];
  assert.equal(pickDecisionThread(ts, "next", null)?.id, "b");
  assert.equal(pickDecisionThread(ts, undefined, "a")?.id, "a");
  assert.equal(pickDecisionThread(ts, "selected", "c"), undefined);
  assert.equal(pickDecisionThread(ts, "a", "b")?.id, "a");
  assert.equal(pickDecisionThread(ts, "d", null), undefined);
});

type Props = Record<string, unknown> & { children?: ReactNode };
/** A rendered tree as markup, expanding the hookless components (others show as <component>). */
function markup(node: ReactNode): string {
  if (node === null || node === undefined || typeof node === "boolean") return "";
  if (typeof node === "string" || typeof node === "number") return String(node);
  if (Array.isArray(node)) return node.map(markup).join("");
  if (!isValidElement<Props>(node)) return "";
  if (node.type === StatusShape || node.type === StatusBadge || node.type === AgentMark) return markup((node.type as (p: Props) => ReactNode)(node.props));
  const tag = typeof node.type === "string" ? node.type : "component";
  const attrs = Object.entries(node.props).filter(([k, v]) => k !== "children" && (typeof v === "string" || typeof v === "number" || v === true))
    .map(([k, v]) => ` ${k === "className" ? "class" : k}="${v}"`).join("");
  return `<${tag}${attrs}>${markup(node.props.children)}</${tag}>`;
}
function find(node: ReactNode, pred: (p: Props) => boolean, out: Props[] = []): Props[] {
  if (Array.isArray(node)) { node.forEach((n) => find(n, pred, out)); return out; }
  if (!isValidElement<Props>(node)) return out;
  if (pred(node.props)) out.push(node.props);
  find(node.props.children, pred, out);
  return out;
}
const card = (p: Partial<Parameters<typeof DecisionCard>[0]> & { onAnswer: (a: DecisionAnswer) => void }) =>
  DecisionCard({ decision: DECISION, qid: "q1", view: decisionView(DECISION, { source: "rox-macos manager", now: NOW }), ...p });

test("the Decision card: header, numbered options with key shortcuts, decline, and the no-merge note", () => {
  const answers: DecisionAnswer[] = [];
  const tree = card({ onAnswer: (a) => answers.push(a) });
  const html = markup(tree);
  assert.match(html, /role="group"/);
  assert.match(html, /aria-labelledby=/);
  assert.match(html, /Decision<\/strong>/);
  assert.match(html, /· rox-macos manager/);
  assert.match(html, />3d</);
  assert.match(html, /aria-keyshortcuts="1"/);
  assert.match(html, /aria-keyshortcuts="2"/);
  assert.match(html, /aria-keyshortcuts="0"/);
  assert.match(html, /Not now/);
  assert.match(html, /Opens a pull request/);
  assert.match(html, /Nothing ever merges from a decision/);
  assert.match(html, /Press 1–2 to answer, 0 to decline/);
  // Pressing an option or decline answers; so do the number keys, but not while typing or with a modifier.
  (find(tree, (p) => p["aria-keyshortcuts"] === "2")[0].onPress as () => void)();
  (find(tree, (p) => p["aria-keyshortcuts"] === "0")[0].onPress as () => void)();
  const key = (k: string, extra: Partial<KeyboardEvent> = {}) => {
    let prevented = false;
    const ok = answerByKey({ key: k, metaKey: false, ctrlKey: false, altKey: false, target: null, preventDefault: () => { prevented = true; }, ...extra }, decisionView(DECISION), (a) => answers.push(a));
    return ok && prevented;
  };
  assert.ok(key("1"));
  assert.ok(!key("1", { metaKey: true }));
  assert.ok(!key("7"));
  assert.ok(key("0"));
  assert.deepEqual(answers, [{ option: "diff", index: 1 }, { decline: true }, { option: "ship", index: 0 }, { decline: true }]);
  const done = markup(card({ answered: "Opened PR #97", onAnswer: () => undefined }));
  assert.match(done, /role="status">Opened PR #97/);
  assert.doesNotMatch(done, /aria-keyshortcuts/);
  assert.match(markup(card({ busy: true, onAnswer: () => undefined })), /aria-busy="true"/);
});

test("status badges carry a word, and compact ones keep it for screen readers", () => {
  for (const s of SIGNAL_STATUSES) {
    const html = markup(createElement(StatusBadge, { status: s }));
    assert.ok(html.includes(STATUS_LOOK[s].label), s);
    assert.ok(html.includes(`data-status="${s}"`), s);
  }
  assert.match(markup(createElement(StatusBadge, { status: "failed", compact: true })), /class="sr-only">Failed</);
  const mark = markup(createElement(AgentMark, { level: "manager", label: "rox-macos" }));
  assert.match(mark, /role="img"/);
  assert.match(mark, /aria-label="Manager, rox-macos"/);
  assert.match(mark, />rm</);
  assert.match(markup(createElement(AgentMark, { level: "thread", status: "waiting" })), /aria-label="Thread, waiting for you"/);
});

test("the theme emits the signal tokens, separate from the accent, and holds their contrast", () => {
  for (const mode of ["dark", "light"] as const) {
    const t = resolveTheme({ mode });
    for (const k of ["--agent", "--agent-text", "--agent-soft", "--agent-glow", "--needs", "--needs-soft", "--needs-border", "--material-leak", "--backdrop-orbit", "--you"]) assert.ok(t.vars[k], `${mode} ${k}`);
    assert.notEqual(t.vars["--agent"], t.vars["--accent"]);
    assert.equal(t.vars["--you"], t.vars["--accent"]);
    for (const k of ["--agent", "--needs"]) {
      assert.ok(contrast(parseHex(t.vars[k])!, parseHex(t.vars["--bg"])!) >= floors(false).ui - 0.01, `${mode} ${k} on bg`);
      assert.ok(contrast(parseHex(t.vars[k])!, parseHex(t.vars["--surface"])!) >= floors(false).ui - 0.01, `${mode} ${k} on surface`);
    }
  }
  assert.equal(resolveTheme({ mode: "dark" }).vars["--agent"], "#3ee0a0");
  // A seed too faint for its background is pushed, and the fix is reported.
  const r = resolveTheme({ mode: "light", colors: { agent: "#f0fff0", needs: "#fff8e0", you: "#ff00ff" } });
  assert.ok(r.fixes.some((f) => f.token === "agent"));
  assert.ok(r.fixes.some((f) => f.token === "needs"));
  assert.ok(contrast(parseHex(r.vars["--agent"])!, parseHex(r.vars["--bg"])!) >= 3 - 0.01);
  assert.notEqual(r.vars["--you"], r.vars["--accent"]);
  assert.ok(r.checks.some((c) => c.pair === "agent on background"));
  // More contrast: the needs border turns opaque. Flat themes drop the glow.
  assert.match(resolveTheme({ mode: "dark" }, { moreContrast: true }).vars["--needs-border"], /^#/);
  assert.equal(resolveTheme({ mode: "dark", elevation: 0 }).vars["--agent-glow"], "none");
  assert.ok(resolveTheme({ mode: "dark", colors: { agent: "nope" } }).fixes.some((f) => f.token === "agent"));
});

test("signals are in the catalog, the server's schemas and the agent's guide", () => {
  const schemas = blockSchemas() as Record<string, { additionalProperties?: boolean; properties?: Record<string, unknown> }>;
  const guide = describeCatalog();
  for (const name of SIGNAL_BLOCK_NAMES) {
    assert.ok(name in BLOCKS, name);
    assert.equal(schemas[name]?.additionalProperties, false, name);
    assert.match(guide, new RegExp(`- ${name} \\{`), name);
  }
  const dec = SIGNAL_BLOCKS.Decision.props as z.ZodType;
  assert.ok(dec.safeParse({}).success);
  assert.ok(dec.safeParse({ thread: "next" }).success);
  assert.ok(dec.safeParse({ question: "Ship?", source: "r-x manager", age: "3d", options: [{ label: "Ship", action: { action: "askAgent", params: { prompt: "ship it" } } }], declineLabel: "Later" }).success);
  assert.ok(!dec.safeParse({ question: "Too many?", options: Array.from({ length: 10 }, (_, i) => ({ label: `o${i}` })) }).success);
  assert.ok(!dec.safeParse({ options: [{ label: "x", action: { action: "merge" } }] }).success);
  const badge = SIGNAL_BLOCKS.StatusBadge.props as z.ZodType;
  assert.ok(badge.safeParse({ status: "waiting" }).success);
  assert.ok(!badge.safeParse({ status: "blocked" }).success);
  const mark = SIGNAL_BLOCKS.AgentMark.props as z.ZodType;
  assert.ok(mark.safeParse({ level: "subagent", status: "working", label: "impl-codex" }).success);
  assert.ok(!mark.safeParse({ level: "boss" }).success);
});

test("the Decision variants: one group, the same keys and decline; the body between question and options", () => {
  for (const variant of DECISION_VARIANTS) {
    const answers: DecisionAnswer[] = [];
    const tree = card({ onAnswer: (a) => answers.push(a), variant, body: createElement("pre", null, "- old\n+ new") });
    const html = markup(tree);
    assert.match(html, new RegExp(`data-variant="${variant}"`));
    assert.match(html, /role="group"/);
    for (const k of ["1", "2", "0"]) assert.match(html, new RegExp(`aria-keyshortcuts="${k}"`), `${variant} ${k}`);
    if (variant === "row") assert.doesNotMatch(html, /sig-decision-body/); // no room: a row summarises
    else assert.match(html, /<\/p><div class="sig-decision-body"><pre>- old\n\+ new<\/pre><\/div><div class="sig-decision-options">/);
    assert.match(html, /Nothing ever merges from a decision/);
    (find(tree, (p) => p["aria-keyshortcuts"] === "1")[0].onPress as () => void)();
    (find(tree, (p) => p["aria-keyshortcuts"] === "0")[0].onPress as () => void)();
    assert.deepEqual(answers, [{ option: "ship", index: 0 }, { decline: true }], variant);
  }
  assert.doesNotMatch(markup(card({ onAnswer: () => undefined })), /sig-decision-body/);
  // The words differ by frame; the suggested option is the primary in every one.
  assert.match(markup(card({ onAnswer: () => undefined, variant: "tv" })), /Decide now/);
  const row = markup(card({ onAnswer: () => undefined, variant: "row" }));
  assert.match(row, /class="sig-row-primary" aria-keyshortcuts="1"/);
  assert.match(row, /aria-label="2: Show the diff"/);
  assert.match(markup(card({ onAnswer: () => undefined, variant: "inline" })), /data-primary="true" aria-keyshortcuts="1"/);
  // A permission draws its tool, arguments and risk.
  const perm = markup(card({ onAnswer: () => undefined, variant: "permission", permission: { tool: "proxmox.node.reboot", args: [{ name: "node", value: "pve-2" }], risk: "This restarts a machine on your network." } }));
  assert.match(perm, /Permission<\/strong>/);
  assert.match(perm, /proxmox\.node\.reboot/);
  assert.match(perm, /<dt>node:<\/dt><dd>pve-2<\/dd>/);
  assert.match(perm, /restarts a machine/);
});

test("a static permission needs only a tool: the question and the options default", () => {
  const s = staticDecision({ variant: "permission", tool: "proxmox.node.reboot", source: "home-lab" })!;
  assert.equal(s.decision.question, "home-lab wants to call a tool");
  assert.deepEqual(s.labels, ["Allow once", "Always allow"]);
  assert.equal(s.declineLabel, "Deny");
  assert.equal(s.permission?.tool, "proxmox.node.reboot");
  assert.equal(staticDecision({ tool: "x" }), null); // a tool outside permission doesn't make it static
  assert.equal(staticDecision({}), null);
  const q = staticDecision({ question: "Ship?", options: [{ label: "Ship" }], variant: "row" })!;
  assert.deepEqual(q.decision.options.map((o) => o.label), ["Ship"]);
  assert.equal(q.declineLabel, undefined);
  const dec = SIGNAL_BLOCKS.Decision.props as z.ZodType;
  assert.ok(dec.safeParse({ variant: "permission", tool: "proxmox.node.reboot", args: [{ name: "node", value: "pve-2" }], risk: "Restarts a machine." }).success);
  assert.ok(!dec.safeParse({ variant: "modal" }).success);
});

test("the Decision's parts: slots replace the header, question, body, footer and answered; options keep their keys", () => {
  const v = decisionView(DECISION, { source: "rox-macos manager", now: NOW });
  const rows = decisionOptionRows(v);
  assert.deepEqual(rows.map((r) => [r.key, r.label, r.suggested, r.decline]), [["1", "Trust and ship build 412", true, false], ["2", "Show the diff", false, false], ["0", "Not now", false, true]]);
  assert.equal(rows[0].detail, "Opens a pull request");
  assert.equal(rows[1].detail, "the certificate change");
  const seen: DecisionOptionRow[] = [];
  const tree = card({
    onAnswer: () => undefined, body: "DEFAULT BODY",
    parts: {
      header: "MY HEADER", question: "MY QUESTION", body: "MY BODY", footer: "MY FOOT",
      option: (r) => { seen.push(r); return `OPT ${r.key} ${r.label}`; },
      rowProps: (r) => ({ "data-row": r.key }),
    },
  });
  const html = markup(tree);
  for (const want of ["MY HEADER", "MY QUESTION", "MY BODY", "MY FOOT", "OPT 1 Trust and ship build 412", "OPT 0 Not now"]) assert.ok(html.includes(want), want);
  assert.doesNotMatch(html, /DEFAULT BODY|Decision<\/strong>|Nothing ever merges/);
  assert.match(html, /aria-keyshortcuts="1"/);
  assert.match(html, /aria-keyshortcuts="0"/);
  assert.match(html, /aria-label="1: Trust and ship build 412"/);
  assert.equal(seen.length, 3);
  assert.deepEqual(find(tree, (p) => "data-row" in p).map((p) => p["data-row"]), ["1", "2", "0"]);
  const done = markup(card({ answered: "Opened PR #97", onAnswer: () => undefined, parts: { answered: (r) => `DONE: ${r.text}` } }));
  assert.match(done, /DONE: Opened PR #97/);
  // No parts: the default markup, no wrappers.
  assert.equal(find(card({ onAnswer: () => undefined }), (p) => "data-row" in p).length, 0);
});
