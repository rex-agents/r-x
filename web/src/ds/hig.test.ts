import { test } from "node:test";
import assert from "node:assert/strict";
import { z } from "zod";
import { formatShortcut, matchesShortcut, parseShortcut, sizeClassFor, sizeClassOfDevice } from "./sizeModel";
import { orderAlertActions, parseISO, resolvePresentation, snapDetent } from "./higModel";
import { resolveTheme, TEXT_STYLES } from "./theme";
import { BLOCKS, blockSchemas, describeCatalog } from "../render/catalog";
import { HIG_BLOCKS } from "../render/catalogHig";

test("size classes come from the device detector, and narrow containers are compact", () => {
  assert.equal(sizeClassOfDevice("phone"), "compact");
  assert.equal(sizeClassOfDevice("tablet"), "regular");
  assert.equal(sizeClassOfDevice("desktop"), "desktop");
  assert.equal(sizeClassOfDevice("tv"), "tv");
  assert.equal(sizeClassFor(400, "desktop"), "compact"); // a narrow panel on a Mac
  assert.equal(sizeClassFor(900, "desktop"), "desktop");
  assert.equal(sizeClassFor(900, "tablet"), "regular");
  assert.equal(sizeClassFor(0, "tablet"), "regular"); // not measured yet: the device's class
  assert.equal(sizeClassFor(1920, "tv"), "tv");
});

test("presentation adapts: sheet on compact, form sheet on regular and TV, popover on desktop", () => {
  assert.equal(resolvePresentation("automatic", "compact"), "sheet");
  assert.equal(resolvePresentation("automatic", "regular"), "formSheet");
  assert.equal(resolvePresentation("automatic", "desktop"), "popover");
  assert.equal(resolvePresentation("automatic", "tv"), "formSheet");
  assert.equal(resolvePresentation("popover", "compact"), "sheet"); // no popovers on phones
  assert.equal(resolvePresentation("fullScreen", "desktop"), "fullScreen");
});

test("sheet drags snap to the nearest detent, or dismiss below the lowest", () => {
  assert.equal(snapDetent(0.55, ["medium", "large"]), "medium");
  assert.equal(snapDetent(0.85, ["medium", "large"]), "large");
  assert.equal(snapDetent(0.2, ["medium", "large"]), "dismiss");
  assert.equal(snapDetent(0.6, ["large"]), "large");
  assert.equal(snapDetent(0.4, ["large"]), "dismiss");
});

test("alert buttons: cancel leads two-button alerts; stacks put cancel last; desktop leads with cancel", () => {
  const acts = [{ label: "Delete", role: "destructive" as const }, { label: "Cancel", role: "cancel" as const }];
  assert.deepEqual(orderAlertActions(acts, "compact").map((a) => a.label), ["Cancel", "Delete"]);
  const three = [{ label: "Cancel", role: "cancel" as const }, { label: "Save" }, { label: "Don't save", role: "destructive" as const }];
  assert.deepEqual(orderAlertActions(three, "compact").map((a) => a.label), ["Save", "Don't save", "Cancel"]);
  assert.deepEqual(orderAlertActions(three, "desktop").map((a) => a.label), ["Cancel", "Save", "Don't save"]);
});

test("shortcuts parse, format per platform and match key events", () => {
  assert.deepEqual(parseShortcut("mod+shift+n"), { mod: true, shift: true, alt: false, key: "n" });
  assert.equal(parseShortcut("hyper+x"), null);
  assert.equal(formatShortcut("mod+shift+n", true), "⇧⌘N");
  assert.equal(formatShortcut("mod+shift+n", false), "Ctrl+Shift+N");
  const p = parseShortcut("mod+s")!;
  assert.ok(matchesShortcut(p, { key: "s", metaKey: true, ctrlKey: false, shiftKey: false, altKey: false }, true));
  assert.ok(!matchesShortcut(p, { key: "s", metaKey: true, ctrlKey: false, shiftKey: false, altKey: false }, false));
  assert.ok(matchesShortcut(p, { key: "S", metaKey: false, ctrlKey: true, shiftKey: false, altKey: false }, false));
});

test("ISO dates parse; bad ones are null", () => {
  assert.equal(parseISO("2026-12-05", false)?.toString(), "2026-12-05");
  assert.equal(parseISO("2026-12-05T09:30", true)?.toString(), "2026-12-05T09:30:00");
  assert.equal(parseISO("2026-12-05", true)?.toString(), "2026-12-05T00:00:00");
  assert.equal(parseISO("nope", false), null);
  assert.equal(parseISO(undefined, false), null);
});

test("the theme emits semantic roles, rem text styles, materials and elevated backgrounds", () => {
  const t = resolveTheme({ mode: "light" });
  for (const k of ["--label", "--label-secondary", "--label-tertiary", "--fill", "--separator", "--bg-grouped", "--bg-grouped-cell", "--bg-elevated", "--tint", "--destructive", "--material-thick", "--material-chrome-blur"]) assert.ok(t.vars[k], k);
  for (const [name] of TEXT_STYLES) assert.match(t.vars[`--ts-${name}`], /rem$/, name);
  assert.match(t.vars["--text-size"], /rem$/);
  // Large title is twice the body size (34/17), at the default 15px body: 30px = 1.875rem.
  assert.equal(t.vars["--ts-large-title"], "1.8750rem");
  // Increased contrast strengthens separators to an opaque color.
  assert.match(resolveTheme({ mode: "dark" }, { moreContrast: true }).vars["--separator"], /^#/);
});

test("system appearance follows the device and sets aside seeds that pin the other look", () => {
  assert.equal(resolveTheme({ mode: "system" }, { prefersDark: true }).mode, "dark");
  assert.equal(resolveTheme({ mode: "system" }, { prefersDark: false }).mode, "light");
  const r = resolveTheme({ mode: "system", colors: { background: "#000000", accent: "#ff8800" } }, { prefersDark: false });
  assert.equal(r.mode, "light");
  assert.ok(r.fixes.some((f) => f.token === "mode"));
});

test("every HIG block is in the catalog, the server's schemas and the agent's guide", () => {
  const schemas = blockSchemas() as Record<string, { additionalProperties?: boolean }>;
  const guide = describeCatalog();
  for (const name of Object.keys(HIG_BLOCKS)) {
    assert.ok(name in BLOCKS, name);
    assert.equal(schemas[name]?.additionalProperties, false, name);
    assert.match(guide, new RegExp(`- ${name} \\{`), name);
  }
  assert.match(guide, /CONTROLS \(bind value/);
});

test("HIG block props validate, and bad ones are refused", () => {
  const ok = (b: keyof typeof HIG_BLOCKS, v: unknown) => assert.ok((HIG_BLOCKS[b].props as z.ZodType).safeParse(v).success, `${b} ${JSON.stringify(v)}`);
  const bad = (b: keyof typeof HIG_BLOCKS, v: unknown) => assert.ok(!(HIG_BLOCKS[b].props as z.ZodType).safeParse(v).success, `${b} ${JSON.stringify(v)}`);
  ok("TabView", { label: "Sections", tabs: [{ label: "Home", icon: "house" }, { label: "Inbox", icon: "tray", badge: 3 }] });
  bad("TabView", { label: "x", tabs: [{ label: "Only", icon: "house" }] });
  bad("TabView", { label: "x", tabs: [{ label: "A", icon: "nope" }, { label: "B", icon: "house" }] });
  ok("NavigationStack", { title: "Home", backLabel: "Threads", searchPlaceholder: "Search", searchState: "/search/q", actions: [{ icon: "plus", label: "New", shortcut: "mod+n", action: { action: "openBlock", params: { block: "NewThread" } } }] });
  bad("NavigationStack", { title: "x", searchState: "no-slash" });
  bad("NavigationStack", { title: "x", actions: [{ icon: "plus", label: "New", shortcut: "hyper+n" }] });
  ok("Sheet", { triggerLabel: "New", title: "New thread", detents: ["medium", "large"], presentation: "automatic" });
  bad("Sheet", { triggerLabel: "New", title: "x", detents: ["tiny"] });
  ok("Alert", { triggerLabel: "Delete", title: "Delete?", actions: [{ label: "Cancel", role: "cancel" }, { label: "Delete", role: "destructive", action: { action: "askAgent", params: { prompt: "x" } } }] });
  bad("Alert", { triggerLabel: "x", title: "x", actions: [] });
  bad("Alert", { triggerLabel: "x", title: "x", actions: [{ label: "a" }, { label: "b" }, { label: "c" }, { label: "d" }] });
  ok("ListRow", { title: "Wi-Fi", value: "Home", accessory: "disclosure", swipeActions: [{ label: "Delete", tone: "danger", action: { action: "removeState", params: { path: "/x" } } }] });
  bad("ListRow", { title: "x", accessory: "arrow" });
  ok("SegmentedControl", { label: "View", options: [{ id: "a", label: "A" }, { id: "b", label: "B" }] });
  bad("SegmentedControl", { label: "View", options: [{ id: "a", label: "A" }] });
  ok("Picker", { label: "Engine", style: "wheel", options: [{ id: "a", label: "A" }, { id: "b", label: "B" }] });
  ok("DatePicker", { label: "Due", value: "2026-12-05", granularity: "day", style: "graphical" });
  ok("Progress", { label: "Loading" });
  bad("Progress", { label: "x", value: -1 });
  ok("Gauge", { label: "CPU", value: 40, unit: "%", style: "circular" });
  ok("Collection", { label: "Library", items: [{ id: "a", title: "A" }], selectionMode: "multiple" });
  ok("MenuButton", { label: "Sort", title: "Sort by", items: [{ label: "Name", action: { action: "setState", params: { path: "/sort", value: "name" } }, shortcut: "mod+1" }] });
  const btn = BLOCKS.Button.props as z.ZodType;
  assert.ok(btn.safeParse({ label: "Save", variant: "tinted", size: "lg", role: "destructive", shortcut: "mod+s" }).success);
  assert.ok(!btn.safeParse({ label: "Save", size: "xl" }).success);
});
