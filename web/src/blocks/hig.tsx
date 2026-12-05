// Catalog wrappers for the HIG components: props from the agent's spec, `value` two-way bound
// to state ($bindState), action bindings run through json-render, and events emitted (press,
// change, submit, back) so specs can wire on.<event>.

import { Children, useMemo, useState, type ReactNode } from "react";
import { useActions, useBoundProp, useStateStore } from "@json-render/react";
import { Button, MenuButton, Slider as DsSlider, TextField as DsTextField } from "../ds/components";
import {
  Alert, Collection, ConfirmationDialog, ContextMenu, DatePicker, DisclosureGroup, Gauge, Label, ListRow, ListSection,
  NavigationStack, PageView, Picker, Progress, SearchField, SegmentedControl, Sheet, Stepper, TabView, Toggle, Toolbar,
  type BarAction,
} from "../ds/hig";

type Binding = { action: string; params?: Record<string, unknown> };
type MenuItemDef = { label: string; icon?: string | null; action: Binding; tone?: "default" | "danger" | null; separatorBefore?: boolean | null; shortcut?: string | null };
type BarDef = { icon: string; label: string; action?: Binding | null; menu?: MenuItemDef[] | null; prominent?: boolean | null; shortcut?: string | null };
type Ctx = { props: Record<string, unknown>; children?: ReactNode; emit: (e: string) => void; bindings?: Record<string, string> };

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

const menuOf = (items: MenuItemDef[] | null | undefined, run: (b?: Binding | null) => void) =>
  (items ?? []).map((m) => ({ label: m.label, icon: u(m.icon), tone: u(m.tone), separatorBefore: u(m.separatorBefore), shortcut: u(m.shortcut), onPress: () => run(m.action) }));
const barOf = (items: BarDef[] | null | undefined, run: (b?: Binding | null) => void): BarAction[] =>
  (items ?? []).map((a) => ({ icon: a.icon, label: a.label, prominent: u(a.prominent), shortcut: u(a.shortcut), onPress: a.action ? () => run(a.action) : undefined, menu: a.menu ? menuOf(a.menu, run) : undefined }));
const triggerOf = (p: Record<string, unknown>) => ({
  children: String(p.triggerLabel ?? "Open"), icon: u(p.triggerIcon as string | null), variant: (u(p.triggerVariant as string | null) ?? "default") as "default",
});

export function TabViewBlock(p: Ctx) {
  const tabs = (p.props.tabs as { label: string; icon: string; badge?: string | number | null }[]) ?? [];
  const k = kids(p.children);
  return <TabView label={String(p.props.label)} style={u(p.props.style as "automatic")}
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
      search={p.props.searchPlaceholder ? { placeholder: String(p.props.searchPlaceholder), value, onChange: (v) => { setQ(v); if (path) store.set(path, v); } } : undefined}>
      {p.children}
    </NavigationStack>
  );
}

export function ToolbarBlock(p: Ctx) {
  const run = useRun();
  return <Toolbar label={String(p.props.label)} items={barOf(p.props.items as BarDef[], run)} placement={u(p.props.placement as "automatic")}>{kids(p.children).length ? p.children : undefined}</Toolbar>;
}

export function SheetBlock(p: Ctx) {
  return (
    <Sheet trigger={triggerOf(p.props)} title={String(p.props.title)} presentation={u(p.props.presentation as "automatic")}
      detents={u(p.props.detents as ("medium" | "large")[])}>{p.children}</Sheet>
  );
}

type AlertDef = { label: string; role?: "default" | "cancel" | "destructive" | null; action?: Binding | null };
const alertActs = (a: AlertDef[] | undefined, run: (b?: Binding | null) => void) => (a ?? []).map((x) => ({ label: x.label, role: u(x.role), onPress: () => run(x.action) }));

export function AlertBlock(p: Ctx) {
  const run = useRun();
  return <Alert trigger={triggerOf(p.props)} title={String(p.props.title)} message={u(p.props.message as string)} actions={alertActs(p.props.actions as AlertDef[], run)} />;
}

export function ConfirmationDialogBlock(p: Ctx) {
  const run = useRun();
  return <ConfirmationDialog trigger={triggerOf(p.props)} title={u(p.props.title as string)} message={u(p.props.message as string)}
    cancelLabel={u(p.props.cancelLabel as string)} actions={alertActs(p.props.actions as AlertDef[], run)} />;
}

export function ContextMenuBlock(p: Ctx) {
  const run = useRun();
  return <ContextMenu label={String(p.props.label)} items={menuOf(p.props.items as MenuItemDef[], run)}>{p.children}</ContextMenu>;
}

export function DisclosureGroupBlock(p: Ctx) {
  return <DisclosureGroup title={String(p.props.title)} defaultExpanded={u(p.props.expanded as boolean)}>{p.children}</DisclosureGroup>;
}

export function PageViewBlock(p: Ctx) {
  return <PageView label={String(p.props.label)} showControl={u(p.props.showControl as boolean) ?? true} pages={kids(p.children)} />;
}

export function ListSectionBlock(p: Ctx) {
  return <ListSection header={u(p.props.header as string)} footer={u(p.props.footer as string)} style={u(p.props.style as "insetGrouped")}>{kids(p.children)}</ListSection>;
}

export function ListRowBlock(p: Ctx) {
  const run = useRun();
  const sw = (p.props.swipeActions as { label: string; icon?: string | null; tone?: "default" | "danger" | null; action: Binding }[] | undefined) ?? [];
  return (
    <ListRow title={String(p.props.title)} subtitle={u(p.props.subtitle as string)} icon={u(p.props.icon as string)} iconTone={u(p.props.iconTone as "accent")}
      value={u(p.props.value as string)} accessory={u(p.props.accessory as "none")} badge={u(p.props.badge as string)} selected={u(p.props.selected as boolean)}
      onPress={() => p.emit("press")} swipeActions={sw.length ? sw.map((s) => ({ label: s.label, icon: u(s.icon), tone: u(s.tone), onPress: () => run(s.action) })) : undefined} />
  );
}

export function CollectionBlock(p: Ctx) {
  const [sel, setSel] = useValue<string[]>(p, []);
  type It = { id: string; title: string; subtitle?: string | null; icon?: string | null; tone?: "accent" | null };
  const items = useMemo(() => ((p.props.items as It[]) ?? []).map((i) => ({ id: i.id, title: i.title, subtitle: u(i.subtitle), icon: u(i.icon), tone: u(i.tone) })), [p.props.items]);
  return <Collection label={String(p.props.label)} items={items} minItemWidth={u(p.props.minItemWidth as number)}
    selectionMode={u(p.props.selectionMode as "none")} selected={sel} onSelectionChange={setSel} onAction={() => p.emit("press")} />;
}

export function SegmentedControlBlock(p: Ctx) {
  const options = (p.props.options as { id: string; label: string }[]) ?? [];
  const [v, set] = useValue<string>(p, options[0]?.id ?? "");
  return <SegmentedControl label={String(p.props.label)} options={options} value={v} onChange={set} fill={u(p.props.fill as boolean)} />;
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
  return <Picker label={String(p.props.label)} options={options} value={v} onChange={set} style={u(p.props.style as "menu")} />;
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
  const items = menuOf(p.props.items as MenuItemDef[], run).map((m, i) => ({ ...m, id: String(i) }));
  return <MenuButton label={String(p.props.label)} title={u(p.props.title as string)} icon={u(p.props.icon as string) ?? "dots"} size="md"
    items={items} onAction={(id) => items.find((m) => m.id === id)?.onPress()} />;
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
