import "../testing/browserGlobals";
import { test } from "node:test";
import assert from "node:assert/strict";
import { createElement as h, isValidElement, type ReactNode } from "react";
import { BLOCKS, TEMPLATE_SLOTS, type BlockDef } from "../render/catalog";
import { NotificationCard, KeysHelp } from "../ds/system";
import { Card, Metric } from "../ds/components";
import { optionRow, tabRow, tabsRow } from "./higRows";

// The slots the HIG, content and system blocks take (catalog.ts, catalogHig.ts, catalogSystem.ts);
// the terminal draws the same ones (internal/rux/termui/hig_slots_test.go).
const SLOTS: Record<string, string[]> = {
  TabView: ["tab", "header", "footer"], NavigationStack: ["leading", "title", "actions", "search", "header"],
  Toolbar: ["leading", "actions", "trailing"], Sheet: ["trigger", "header", "actions", "footer"],
  Alert: ["trigger", "header", "body", "actions", "footer"], ConfirmationDialog: ["trigger", "header", "body", "actions", "footer"],
  ContextMenu: ["menu"], DisclosureGroup: ["title", "leading", "trailing"], ListSection: ["header", "footer"],
  ListRow: ["leading", "title", "subtitle", "trailing", "accessory", "actions"], Collection: ["item", "empty"],
  SegmentedControl: ["option"], Picker: ["option"], MenuButton: ["trigger", "item"],
  Card: ["header", "actions", "footer"], Tabs: ["tab", "trailing"], Metric: ["leading", "title", "footer", "accessory"],
  Callout: ["leading", "title", "body", "actions"], KeyValue: ["item"],
  Notification: ["header", "title", "body", "actions", "accessory"], Help: ["header", "group"], Form: ["header", "item", "actions", "footer"],
  ThreadInfo: ["header", "item", "footer", "empty"], NewThread: ["header", "actions", "footer"], AskUI: ["header", "footer", "actions"],
  ThemeStudio: ["header", "actions"],
};

test("the HIG, content and system blocks declare their slots; per-row ones are template slots", () => {
  for (const [block, want] of Object.entries(SLOTS)) {
    const def = (BLOCKS as Record<string, BlockDef>)[block];
    assert.deepEqual(Object.keys(def.slots ?? {}).sort(), [...want].sort(), block);
  }
  for (const b of ["TabView", "Tabs", "Collection", "SegmentedControl", "Picker", "MenuButton", "KeyValue", "Help", "Form"]) {
    const perRow = Object.keys((BLOCKS as Record<string, BlockDef>)[b].slots ?? {}).filter((s) => (TEMPLATE_SLOTS as readonly string[]).includes(s));
    assert.equal(perRow.length, 1, `${b} has one per-row slot`);
  }
});

test("rows as $item: tabs and options have the shapes the terminal gives them", () => {
  assert.deepEqual(tabRow({ label: "Inbox", icon: "tray", badge: 2 }, 1, true), { label: "Inbox", icon: "tray", badge: 2, index: 1, selected: true });
  assert.deepEqual(tabRow({ label: "Home" }, 0, false), { label: "Home", icon: null, badge: null, index: 0, selected: false });
  assert.deepEqual(tabsRow("Logs", 2, false), { label: "Logs", index: 2, selected: false });
  assert.deepEqual(optionRow({ id: "opus", label: "Opus" }, true), { id: "opus", label: "Opus", selected: true });
});

type Props = Record<string, unknown> & { children?: ReactNode };
/** A tree as markup, calling the (hookless) function components (as ds/system.test.ts does). */
function renderToStaticMarkup(node: ReactNode): string {
  if (node === null || node === undefined || typeof node === "boolean") return "";
  if (typeof node === "string" || typeof node === "number") return String(node);
  if (Array.isArray(node)) return node.map(renderToStaticMarkup).join("");
  if (!isValidElement<Props>(node)) return "";
  if (typeof node.type === "function") return renderToStaticMarkup((node.type as (p: Props) => ReactNode)(node.props));
  const tag = typeof node.type === "string" ? node.type : "component";
  const attrs = Object.entries(node.props).filter(([k, v]) => k !== "children" && (typeof v === "string" || typeof v === "number" || v === true))
    .map(([k, v]) => ` ${k === "className" ? "class" : k}="${v}"`).join("");
  return `<${tag}${attrs}>${renderToStaticMarkup(node.props.children)}</${tag}>`;
}

test("no slots draw the defaults unchanged; given ones replace their part", () => {
  const note = { title: "Draft ready.", body: "Two files.", from: "Docs", when: "now", onDismiss: () => undefined };
  assert.equal(renderToStaticMarkup(h(NotificationCard, note)), renderToStaticMarkup(h(NotificationCard, { ...note, slots: {} })));
  const own = renderToStaticMarkup(h(NotificationCard, { ...note, slots: { header: h("i", null, "BYLINE"), accessory: h("i", null, "ACC") } }));
  assert.match(own, /BYLINE/);
  assert.match(own, /ACC/);
  assert.doesNotMatch(own, /Docs/); // the byline's default is gone
  assert.doesNotMatch(own, /Dismiss/); // and so is the dismiss button

  assert.equal(renderToStaticMarkup(h(Card, { title: "T" }, "body")), '<section class="ds-card" data-variant="raised" aria-label="T">body</section>');
  const card = renderToStaticMarkup(h(Card, { title: "T", header: "HEAD", actions: "ACT", footer: "FOOT" }, "body"));
  assert.ok(card.indexOf("HEAD") < card.indexOf("ACT") && card.indexOf("ACT") < card.indexOf("body") && card.indexOf("body") < card.indexOf("FOOT"), card);

  const metric = renderToStaticMarkup(h(Metric, { label: "Spend", value: "$4", delta: "+1", slots: { title: "OWN", footer: "TREND" } }));
  assert.match(metric, /OWN/);
  assert.match(metric, /TREND/);
  assert.doesNotMatch(metric, />Spend</);
  assert.doesNotMatch(metric, /\+1/);

  const help = renderToStaticMarkup(h(KeysHelp, { groups: [{ title: "Lists", keys: [{ keys: "↑↓", label: "move" }] }], header: "HDR", group: (g) => `G:${g.title}` }));
  assert.match(help, /HDR/);
  assert.match(help, /G:Lists/);
  assert.doesNotMatch(help, /move/);
});
