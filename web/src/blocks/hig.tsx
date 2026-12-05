// Catalog wrappers for the HIG components: props from the agent's spec, `value` two-way bound
// to state ($bindState), action bindings run through json-render, and events emitted (press,
// change, submit, back) so specs can wire on.<event>.
//
// Slots (render/slots.tsx): each block draws a workspace's own elements in place of a part of it
// (a ListRow's title, a Sheet's footer) and per-row templates (a TabView's tab, a Collection's
// item, a Picker's option) inside the row element that keeps the keys, selection and roles. Rows
// fire the per-row events (render/itemEvents.ts) with /event/item the row the template sees.

import { Children, useMemo, useState, type MouseEvent as ReactMouseEvent, type ReactNode } from "react";
import { useActions, useBoundProp, useStateStore } from "@json-render/react";
import { useSlot, useTemplate } from "../render/slots";
import { anyItemEvent, itemProps, useItemEvents, type BlockEvents, type FireItem } from "../render/itemEvents";
import type { RowSlots } from "../ds/components";
import { optionRow, tabRow } from "./higRows";
import { Button, MenuButton, Slider as DsSlider, TextField as DsTextField } from "../ds/components";
import {
  Alert, Collection, ConfirmationDialog, ContextMenu, DatePicker, DisclosureGroup, Gauge, Label, ListRow, ListSection,
  NavigationStack, PageView, Picker, Progress, SearchField, SegmentedControl, Sheet, Stepper, TabView, Toggle, Toolbar,
  type BarAction,
} from "../ds/hig";

type Binding = { action: string; params?: Record<string, unknown> };
type MenuItemDef = { label: string; icon?: string | null; action: Binding; tone?: "default" | "danger" | null; separatorBefore?: boolean | null; shortcut?: string | null };
type BarDef = { icon: string; label: string; action?: Binding | null; menu?: MenuItemDef[] | null; prominent?: boolean | null; shortcut?: string | null };
type Ctx = { props: Record<string, unknown>; children?: ReactNode; emit: (e: string) => void; on?: BlockEvents["on"]; bindings?: Record<string, string> };

const u = <T,>(v: T | null | undefined): T | undefined => (v === null ? undefined : v);
const kids = (c: ReactNode) => Children.toArray(c);

function useRun() {
  const { execute } = useActions();
  return (b?: Binding | null) => { if (b) void execute(b as Parameters<typeof execute>[0]); };
}

/** A bound value: reads the prop (or its bound state), writes back to state and keeps a local copy when unbound. */
function useValue<T>(p: Ctx, fallback: T): [T, (v: T) => void] {
  const [bound, setBound] = useBoundProp<T>(p.props.value as T | undefined, p.bindings?.value);
  const [local, setLocal] = useState<T | undefined>(undefined);
  const v = (p.bindings?.value ? bound : local ?? bound) ?? fallback;
  return [v, (x: T) => { setLocal(x); if (p.bindings?.value) setBound(x); p.emit("change"); }];
}

/** The element's per-row events, when the registry passed them. */
const eventsOf = (p: Ctx): BlockEvents | undefined => (p.on ? { emit: p.emit, on: p.on } : undefined);

/**
 * A row-drawing component's slots: the template slot `name` drawn with rowOf(row) as $item, and,
 * when the element binds any per-row event, each row element's event props (a click is itemPress
 * unless the component presses rows itself). Undefined parts leave the component's default.
 */
function useRows<T>(p: Ctx, name: string, rowOf: (r: T, i: number, selected: boolean) => unknown, fire: FireItem, opts: { press?: boolean; selected?: (r: T, i: number) => boolean } = {}): RowSlots<T> {
  const tpl = useTemplate(name);
  const ev = eventsOf(p);
  const bound = anyItemEvent(ev);
  const sel = opts.selected ?? (() => false);
  return {
    render: tpl ? (r, i, selected) => tpl(rowOf(r, i, selected), i) : undefined,
    props: bound ? (r, i) => {
      const row = rowOf(r, i, sel(r, i));
      return { ...itemProps(fire, row), ...(opts.press !== false ? { onClick: (e: ReactMouseEvent) => fire("itemPress", row, e) } : {}) };
    } : undefined,
  };
}

const menuOf = (items: MenuItemDef[] | null | undefined, run: (b?: Binding | null) => void) =>
  (items ?? []).map((m) => ({ label: m.label, icon: u(m.icon), tone: u(m.tone), separatorBefore: u(m.separatorBefore), shortcut: u(m.shortcut), onPress: () => run(m.action) }));
const barOf = (items: BarDef[] | null | undefined, run: (b?: Binding | null) => void): BarAction[] =>
  (items ?? []).map((a) => ({ icon: a.icon, label: a.label, prominent: u(a.prominent), shortcut: u(a.shortcut), onPress: a.action ? () => run(a.action) : undefined, menu: a.menu ? menuOf(a.menu, run) : undefined }));
const triggerOf = (p: Record<string, unknown>) => ({
  children: String(p.triggerLabel ?? "Open"), icon: u(p.triggerIcon as string | null), variant: (u(p.triggerVariant as string | null) ?? "default") as "default",
});

type TabDef = { label: string; icon: string; badge?: string | number | null };
export function TabViewBlock(p: Ctx) {
  const tabs = (p.props.tabs as TabDef[]) ?? [];
  const k = kids(p.children);
  const fire = useItemEvents(eventsOf(p));
  const [cur, setCur] = useState("0");
  const tab = useRows<{ id: string; label: string; icon?: string; badge?: string | number }>(p, "tab", (t, i, s) => tabRow(t, i, s), fire, { selected: (t) => t.id === cur });
  // React Aria reports the first tab on mount too: only a change is a select.
  const change = (id: string) => { if (id === cur) return; setCur(id); const i = Number(id); if (tabs[i]) fire("select", tabRow(tabs[i], i, true)); };
  return <TabView label={String(p.props.label)} style={u(p.props.style as "automatic")} tab={tab} onChange={change}
    header={useSlot("header")} footer={useSlot("footer")}
    tabs={tabs.map((t, i) => ({ id: String(i), label: t.label, icon: t.icon, badge: u(t.badge), content: k[i] ?? null }))} />;
}

export function NavigationStackBlock(p: Ctx) {
  const run = useRun();
  const store = useStateStore();
  const path = u(p.props.searchState as string | null);
  const [q, setQ] = useState("");
  const value = path ? String(store.get(path) ?? "") : q;
  return (
    <NavigationStack title={String(p.props.title)} subtitle={u(p.props.subtitle as string)} titleDisplay={u(p.props.titleDisplay as "automatic")}
      readable={u(p.props.readable as boolean)} actions={barOf(p.props.actions as BarDef[], run)}
      back={p.props.backLabel ? { label: String(p.props.backLabel), onPress: () => p.emit("back") } : undefined}
      search={p.props.searchPlaceholder ? { placeholder: String(p.props.searchPlaceholder), value, onChange: (v) => { setQ(v); if (path) store.set(path, v); } } : undefined}
      slots={{ leading: useSlot("leading"), title: useSlot("title"), actions: useSlot("actions"), search: useSlot("search"), header: useSlot("header") }}>
      {p.children}
    </NavigationStack>
  );
}

export function ToolbarBlock(p: Ctx) {
  const run = useRun();
  return <Toolbar label={String(p.props.label)} items={barOf(p.props.items as BarDef[], run)} placement={u(p.props.placement as "automatic")}
    leading={useSlot("leading")} actions={useSlot("actions")} trailing={useSlot("trailing")}>{kids(p.children).length ? p.children : undefined}</Toolbar>;
}

/** A modal's slots, as the workspace gave them. */
function useModalSlots() {
  return { trigger: useSlot("trigger"), header: useSlot("header"), body: useSlot("body"), actions: useSlot("actions"), footer: useSlot("footer") };
}

export function SheetBlock(p: Ctx) {
  return (
    <Sheet trigger={triggerOf(p.props)} title={String(p.props.title)} presentation={u(p.props.presentation as "automatic")}
      detents={u(p.props.detents as ("medium" | "large")[])} slots={useModalSlots()}>{p.children}</Sheet>
  );
}

type AlertDef = { label: string; role?: "default" | "cancel" | "destructive" | null; action?: Binding | null };
const alertActs = (a: AlertDef[] | undefined, run: (b?: Binding | null) => void) => (a ?? []).map((x) => ({ label: x.label, role: u(x.role), onPress: () => run(x.action) }));

export function AlertBlock(p: Ctx) {
  const run = useRun();
  return <Alert trigger={triggerOf(p.props)} title={String(p.props.title)} message={u(p.props.message as string)} actions={alertActs(p.props.actions as AlertDef[], run)} slots={useModalSlots()} />;
}

export function ConfirmationDialogBlock(p: Ctx) {
  const run = useRun();
  return <ConfirmationDialog trigger={triggerOf(p.props)} title={u(p.props.title as string)} message={u(p.props.message as string)}
    cancelLabel={u(p.props.cancelLabel as string)} actions={alertActs(p.props.actions as AlertDef[], run)} slots={useModalSlots()} />;
}

export function ContextMenuBlock(p: Ctx) {
  const run = useRun();
  return <ContextMenu label={String(p.props.label)} items={menuOf(p.props.items as MenuItemDef[], run)} menu={useSlot("menu")}>{p.children}</ContextMenu>;
}

export function DisclosureGroupBlock(p: Ctx) {
  return <DisclosureGroup title={String(p.props.title)} defaultExpanded={u(p.props.expanded as boolean)}
    slots={{ title: useSlot("title"), leading: useSlot("leading"), trailing: useSlot("trailing") }}>{p.children}</DisclosureGroup>;
}

export function PageViewBlock(p: Ctx) {
  return <PageView label={String(p.props.label)} showControl={u(p.props.showControl as boolean) ?? true} pages={kids(p.children)} />;
}

export function ListSectionBlock(p: Ctx) {
  return <ListSection header={u(p.props.header as string)} footer={u(p.props.footer as string)} style={u(p.props.style as "insetGrouped")}
    slots={{ header: useSlot("header"), footer: useSlot("footer") }}>{kids(p.children)}</ListSection>;
}

export function ListRowBlock(p: Ctx) {
  const run = useRun();
  const sw = (p.props.swipeActions as { label: string; icon?: string | null; tone?: "default" | "danger" | null; action: Binding }[] | undefined) ?? [];
  return (
    <ListRow title={String(p.props.title)} subtitle={u(p.props.subtitle as string)} icon={u(p.props.icon as string)} iconTone={u(p.props.iconTone as "accent")}
      value={u(p.props.value as string)} accessory={u(p.props.accessory as "none")} badge={u(p.props.badge as string)} selected={u(p.props.selected as boolean)}
      onPress={() => p.emit("press")} swipeActions={sw.length ? sw.map((s) => ({ label: s.label, icon: u(s.icon), tone: u(s.tone), onPress: () => run(s.action) })) : undefined}
      slots={{ leading: useSlot("leading"), title: useSlot("title"), subtitle: useSlot("subtitle"), trailing: useSlot("trailing"), accessory: useSlot("accessory"), actions: useSlot("actions") }} />
  );
}

export function CollectionBlock(p: Ctx) {
  const [sel, setSel] = useValue<string[]>(p, []);
  type It = { id: string; title: string; subtitle?: string | null; icon?: string | null; tone?: "accent" | null };
  const src = (p.props.items as It[]) ?? [];
  const items = useMemo(() => src.map((i) => ({ id: i.id, title: i.title, subtitle: u(i.subtitle), icon: u(i.icon), tone: u(i.tone) })), [p.props.items]); // eslint-disable-line react-hooks/exhaustive-deps
  const fire = useItemEvents(eventsOf(p));
  // $item is the item as given, and whether it's selected.
  const rowOf = (id: string, selected: boolean) => { const i = src.find((x) => x.id === id); return i ? { ...i, selected } : undefined; };
  const item = useRows<{ id: string }>(p, "item", (it, _i, s) => rowOf(it.id, s), fire, { press: false, selected: (it) => sel.includes(it.id) });
  const change = (ids: string[]) => {
    setSel(ids);
    for (const id of ids) if (!sel.includes(id)) fire("select", rowOf(id, true));
  };
  return <Collection label={String(p.props.label)} items={items} minItemWidth={u(p.props.minItemWidth as number)}
    selectionMode={u(p.props.selectionMode as "none")} selected={sel} onSelectionChange={change}
    onAction={(id) => { fire("itemPress", rowOf(id, sel.includes(id))); p.emit("press"); }} item={item} empty={useSlot("empty")} />;
}

/** A choice's options: the option template and events, and a change that also fires select. */
function useOptions(p: Ctx, options: { id: string; label: string }[], v: string, set: (id: string) => void) {
  const fire = useItemEvents(eventsOf(p));
  const option = useRows<{ id: string; label: string }>(p, "option", (o, _i, s) => optionRow(o, s), fire, { selected: (o) => o.id === v });
  const change = (id: string) => { set(id); const o = options.find((x) => x.id === id); if (o) fire("select", optionRow(o, true)); };
  return { option, change };
}

export function SegmentedControlBlock(p: Ctx) {
  const options = (p.props.options as { id: string; label: string }[]) ?? [];
  const [v, set] = useValue<string>(p, options[0]?.id ?? "");
  const { option, change } = useOptions(p, options, v, set);
  return <SegmentedControl label={String(p.props.label)} options={options} value={v} onChange={change} fill={u(p.props.fill as boolean)} option={option} />;
}

export function ToggleBlock(p: Ctx) {
  const [v, set] = useValue<boolean>(p, false);
  return <Toggle label={String(p.props.label)} description={u(p.props.description as string)} value={!!v} onChange={set} style={u(p.props.style as "automatic")} />;
}

export function SliderBlock(p: Ctx) {
  const min = Number(p.props.min ?? 0), max = Number(p.props.max ?? 100);
  const [v, set] = useValue<number>(p, min);
  const unit = u(p.props.unit as string);
  return <DsSlider label={String(p.props.label)} min={min} max={max} step={u(p.props.step as number) ?? 1} value={Number(v)} onChange={set} format={unit ? (x) => `${x}${unit}` : undefined} />;
}

export function StepperBlock(p: Ctx) {
  const [v, set] = useValue<number>(p, Number(p.props.min ?? 0));
  return <Stepper label={String(p.props.label)} value={Number(v)} onChange={set} min={u(p.props.min as number)} max={u(p.props.max as number)} step={u(p.props.step as number)} />;
}

export function PickerBlock(p: Ctx) {
  const options = (p.props.options as { id: string; label: string }[]) ?? [];
  const [v, set] = useValue<string>(p, options[0]?.id ?? "");
  const { option, change } = useOptions(p, options, v, set);
  return <Picker label={String(p.props.label)} options={options} value={v} onChange={change} style={u(p.props.style as "menu")} option={option} />;
}

export function DatePickerBlock(p: Ctx) {
  const [v, set] = useValue<string>(p, "");
  return <DatePicker label={String(p.props.label)} value={v || undefined} onChange={set} granularity={u(p.props.granularity as "day")} style={u(p.props.style as "compact")} />;
}

export function TextFieldBlock(p: Ctx) {
  const [v, set] = useValue<string>(p, "");
  return <DsTextField label={String(p.props.label)} value={v} onChange={set} placeholder={u(p.props.placeholder as string)} description={u(p.props.description as string)}
    multiline={u(p.props.multiline as boolean)} secure={u(p.props.secure as boolean)} onSubmit={() => p.emit("submit")} />;
}

export function SearchFieldBlock(p: Ctx) {
  const [v, set] = useValue<string>(p, "");
  return <SearchField label={String(p.props.label)} placeholder={u(p.props.placeholder as string)} value={v} onChange={set} onSubmit={() => p.emit("submit")} />;
}

export function MenuButtonBlock(p: Ctx) {
  const run = useRun();
  const src = (p.props.items as MenuItemDef[]) ?? [];
  const items = menuOf(src, run).map((m, i) => ({ ...m, id: String(i) }));
  const fire = useItemEvents(eventsOf(p));
  // $item is the menu item as given (label, icon, tone, shortcut, action).
  const item = useRows<{ id: string }>(p, "item", (m) => src[Number(m.id)], fire, { press: false });
  return <MenuButton label={String(p.props.label)} title={u(p.props.title as string)} icon={u(p.props.icon as string) ?? "dots"} size="md"
    items={items} trigger={useSlot("trigger")} item={item}
    onAction={(id) => { fire("itemPress", src[Number(id)]); items.find((m) => m.id === id)?.onPress(); }} />;
}

export function ProgressBlock(p: Ctx) {
  return <Progress label={String(p.props.label)} value={u(p.props.value as number)} total={u(p.props.total as number)} style={u(p.props.style as "linear")} />;
}

export function GaugeBlock(p: Ctx) {
  return <Gauge label={String(p.props.label)} value={Number(p.props.value ?? 0)} min={u(p.props.min as number)} max={u(p.props.max as number)} unit={u(p.props.unit as string)}
    style={u(p.props.style as "circular")} tone={u(p.props.tone as "accent")} minLabel={u(p.props.minLabel as string)} maxLabel={u(p.props.maxLabel as string)} />;
}

export function LabelBlock(p: Ctx) {
  return <Label title={String(p.props.title)} icon={u(p.props.icon as string)} tone={u(p.props.tone as "accent")} style={u(p.props.style as "titleAndIcon")} />;
}

export { Button };
