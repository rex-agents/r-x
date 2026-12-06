import "../testing/browserGlobals";
import { test } from "node:test";
import assert from "node:assert/strict";
import { createElement, isValidElement, type ReactNode } from "react";
import { z } from "zod";
import { Backdrop, ORBIT_TILES } from "./backdrop";
import { DEFAULT_KEY_GROUPS, FormRow, KeysHelp, NotificationCard as Notification } from "./system";
import { frameLayout as OverlayFrame, routeTag } from "./overlay";
import { BLOCKS, blockSchemas, describeCatalog } from "../render/catalog";
import { SYSTEM_BLOCKS, SYSTEM_BLOCK_NAMES } from "../render/catalogSystem";
import { branchFor } from "../blocks/newThread";

type Props = Record<string, unknown> & { children?: ReactNode };
/** A tree as markup, calling the (hookless) function components; others show as <component>. */
function html(node: ReactNode): string {
  if (node === null || node === undefined || typeof node === "boolean") return "";
  if (typeof node === "string" || typeof node === "number") return String(node);
  if (Array.isArray(node)) return node.map(html).join("");
  if (!isValidElement<Props>(node)) return "";
  if (typeof node.type === "function") return html((node.type as (p: Props) => ReactNode)(node.props));
  const tag = typeof node.type === "string" ? node.type : "component";
  const attrs = Object.entries(node.props).filter(([k, v]) => k !== "children" && (typeof v === "string" || typeof v === "number" || v === true))
    .map(([k, v]) => ` ${k === "className" ? "class" : k}="${v}"`).join("");
  return `<${tag}${attrs}>${html(node.props.children)}</${tag}>`;
}

test("Notification: a byline (lead dot or status shape), the headline, letter-key actions, a live region", () => {
  const n = html(createElement(Notification, { variant: "toast", title: "SplitView passed at all four breakpoints.", status: "done", from: "splitview", when: "Just now",
    actions: [{ label: "merge…", key: "m", onPress: () => undefined }, { label: "open", key: "o", onPress: () => undefined }], onDismiss: () => undefined }));
  assert.match(n, /role="status"/);
  assert.match(n, /data-variant="toast"/);
  assert.match(n, /data-status="done"/);
  assert.match(n, /<b>splitview<\/b>/);
  assert.match(n, /aria-keyshortcuts="m"/);
  assert.match(n, /aria-label="Dismiss"/);
  const big = html(createElement(Notification, { title: "Changelog draft is ready for review." }));
  assert.match(big, /data-variant="notification"/);
  assert.match(big, /lead-dot/);
  assert.match(big, /<b>Your agent<\/b>/);
});

test("Help: key caps and labels by group, the shell's by default", () => {
  const h = html(createElement(KeysHelp, {}));
  for (const g of DEFAULT_KEY_GROUPS) assert.ok(h.includes(`>${g.title}<`), g.title);
  assert.match(h, /<kbd>⌘K<\/kbd><\/dt><dd>palette<\/dd>/);
  assert.match(html(createElement(KeysHelp, { groups: [{ title: "Threads", keys: [{ keys: "x", label: "stop" }] }] })), /<kbd>x<\/kbd>/);
});

test("Backdrop: decorative, a kind and tone, glyph tiles on the orbits; none draws nothing", () => {
  const b = html(createElement(Backdrop, { kind: "orbit", tone: "needs", glyphs: ["MS", "TM", "CDX"] }));
  assert.match(b, /aria-hidden="true"/);
  assert.match(b, /data-kind="orbit"/);
  assert.match(b, /data-tone="needs"/);
  assert.match(b, />MS</);
  assert.match(b, />CD</); // two letters at most
  assert.equal((b.match(/class="bd-tile"/g) ?? []).length, 3);
  assert.equal(ORBIT_TILES, 6);
  assert.equal(html(createElement(Backdrop, { kind: "none" })), "");
  assert.doesNotMatch(html(createElement(Backdrop, { kind: "halo" })), /bd-orbit/);
});

test("overlay frames: route tag, title, close, footer hint and an actions slot", () => {
  const f = html(createElement(OverlayFrame, { title: "New thread", routeTag: routeTag("Messages", "/new", "sheet"), hint: "/new · linkable", onClose: () => undefined }, "body"));
  assert.match(f, /Messages \/new · sheet/);
  assert.equal(routeTag("Routes", "/", "dialog"), "Routes · dialog");
  assert.match(f, /New thread/);
  assert.match(f, /aria-label="Close"/);
  assert.match(f, /\/new · linkable/);
  assert.match(f, /class="ov-actions"/);
  assert.doesNotMatch(html(createElement(OverlayFrame, { title: "x", footer: false, onClose: () => undefined }, "b")), /ov-foot/);
  assert.match(html(createElement(FormRow, { label: "Model" }, "c")), /class="sys-row-label">Model/);
});

test("NewThread's branch preview", () => {
  assert.equal(branchFor("Make the sidebar rows 66pt on tvOS and add a focus lift."), "feat/sidebar-rows-66pt");
  assert.equal(branchFor(""), "feat/new-thread");
});

test("the system blocks are in the catalog, the server's schemas and the agent's guide", () => {
  const schemas = blockSchemas() as Record<string, { additionalProperties?: boolean }>;
  const guide = describeCatalog();
  for (const name of SYSTEM_BLOCK_NAMES) {
    assert.ok(name in BLOCKS, name);
    assert.equal(schemas[name]?.additionalProperties, false, name);
    assert.match(guide, new RegExp(`- ${name} \\{`), name);
  }
  assert.deepEqual(Object.keys(SYSTEM_BLOCKS).sort(), [...SYSTEM_BLOCK_NAMES].sort());
  const p = (n: keyof typeof SYSTEM_BLOCKS) => SYSTEM_BLOCKS[n].props as z.ZodType;
  assert.ok(p("Backdrop").safeParse({}).success);
  assert.ok(p("Backdrop").safeParse({ kind: "halo", tone: "needs", glyphs: ["MS"] }).success);
  assert.ok(!p("Backdrop").safeParse({ glyphs: ["ABC"] }).success);
  assert.ok(p("Notification").safeParse({ title: "Done.", status: "done", actions: [{ label: "open", key: "o", action: { action: "navigate", params: { to: "/t/97" } } }] }).success);
  assert.ok(!p("Notification").safeParse({}).success);
  assert.ok(!p("Notification").safeParse({ title: "x", actions: [{ label: "a", key: "1" }] }).success);
  assert.ok(p("Help").safeParse({ groups: [{ title: "Threads", keys: [{ keys: "x", label: "stop" }] }] }).success);
  assert.ok(p("Form").safeParse({ fields: [{ label: "Model", kind: "segmented", bind: "/form/model", options: [{ value: "opus" }, { value: "sonnet" }] }], submit: { label: "Start" }, cancel: "Cancel" }).success);
  assert.ok(!p("Form").safeParse({ fields: [{ label: "x", kind: "slider" }] }).success);
  assert.ok(!p("Form").safeParse({ fields: [{ label: "x", kind: "text", bind: "form" }] }).success);
  assert.ok(p("PresenceStack").safeParse({ state: "working", helpers: ["impl-claude"], you: "C" }).success);
  assert.ok(p("SourceChip").safeParse({ kind: "service", label: "github", health: "needs" }).success);
  assert.ok(!p("SourceChip").safeParse({ kind: "db", label: "x" }).success);
  assert.ok(p("AgentCursor").safeParse({ label: "your agent · writing" }).success);
});
