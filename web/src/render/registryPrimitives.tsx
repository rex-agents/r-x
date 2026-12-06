// The primitives (catalogPrimitives.ts) as React: thin wrappers over the design system's atoms, plus
// the few containers that had no catalog form (Box, Pressable, Popover, List, ScrollArea, Spacer).

import { useEffect, useMemo, useRef, useState, type CSSProperties, type ReactNode } from "react";
import { useBoundProp, useRepeatScope, useStateStore } from "@json-render/react";
import { ListBox, ListBoxItem, Popover as AriaPopover, type Selection } from "react-aria-components";
import { Icon } from "../ds/icons";
import { CountBadge, Chip, GlyphTile, Region, SectionHeader } from "../ds/atoms";
import { HelperDot, LeadDot, type PresenceState } from "../ds/presence";
import { StatusShape } from "../ds/signals";
import { STATUS_LOOK, SIGNAL_STATUSES, threadStatus, type SignalStatus } from "../ds/signalsModel";
import { Kbd, Spinner } from "../ds/components";
import { Sparkline } from "../ds/charts";
import { Markdown, ZoomImage } from "../blocks/md";
import { matchParts } from "../blocks/navModel";
import { Slot, useSlot, useTemplate } from "./slots";
import type { HostCtx } from "./gestures";
import "./primitives.css";

type P = Record<string, unknown>;
type C = HostCtx;
const s = (v: unknown) => (typeof v === "string" ? v : v === undefined || v === null ? undefined : String(v));
const num = (v: unknown) => (typeof v === "number" && Number.isFinite(v) ? v : undefined);
const space = (v: unknown) => (num(v) === undefined ? undefined : `calc(var(--u) * ${num(v)})`);

/** Any status word as one of the six signal statuses. */
export function toSignal(v: unknown): SignalStatus {
  const st = String(v ?? "").toLowerCase();
  return (SIGNAL_STATUSES as readonly string[]).includes(st) ? (st as SignalStatus) : threadStatus({ status: st } as never);
}

function IconP({ props: p }: C) {
  const px = num(p.size) ?? 16;
  const label = s(p.label);
  return <span className="prim-icon" data-tone={s(p.tone)} role={label ? "img" : undefined} aria-label={label} aria-hidden={label ? undefined : true}>
    <Icon name={String(p.name)} width={px} height={px} />
  </span>;
}

function StatusShapeP({ props: p }: C) {
  const st = toSignal(p.status);
  return <span className="prim-status" data-status={st}>
    <StatusShape status={st} size={num(p.size) ?? 12} />
    {p.label ? <span className="prim-status-word">{STATUS_LOOK[st].label}</span> : <span className="sr-only">{STATUS_LOOK[st].label}</span>}
  </span>;
}

function AvatarP({ props: p }: C) {
  const px = num(p.size) ?? 28;
  const name = s(p.name) ?? "";
  const initials = name.split(/[\s._-]+/).filter(Boolean).slice(0, 2).map((w) => w[0]!.toUpperCase()).join("") || "?";
  const [broken, setBroken] = useState(false);
  return <span className="prim-avatar" data-tone={s(p.tone)} data-shape={s(p.shape) ?? "circle"} style={{ "--av": `${px}px` } as CSSProperties} role="img" aria-label={name || "Avatar"}>
    {p.src && !broken ? <img src={String(p.src)} alt="" onError={() => setBroken(true)} /> : <span aria-hidden="true">{initials}</span>}
  </span>;
}

function HighlightP({ props: p }: C) {
  const text = s(p.text) ?? "";
  const m = s(p.query) ? matchParts(text, String(p.query)) : null;
  return <span className={`prim-hl${p.mono ? " mono" : ""}`}>{m ? <>{m[0]}<mark>{m[1]}</mark>{m[2]}</> : text}</span>;
}

function EmptyP({ props: p }: C) {
  return <div className="prim-empty">
    {p.icon ? <Icon name={String(p.icon)} width={28} height={28} aria-hidden="true" /> : null}
    {p.title ? <div className="prim-empty-title">{String(p.title)}</div> : null}
    {p.text ? <div className="prim-empty-text">{String(p.text)}</div> : null}
    <Slot name="actions" />
  </div>;
}

function BoxP({ props: p, children }: C) {
  const style: CSSProperties = {
    padding: space(p.padding), paddingInline: space(p.paddingX), paddingBlock: space(p.paddingY), gap: space(p.gap),
    flexDirection: p.direction === "row" ? "row" : "column", alignItems: alignOf(p.align), justifyContent: justifyOf(p.justify),
    flexWrap: p.wrap ? "wrap" : undefined, flexGrow: p.grow ? 1 : undefined, minWidth: num(p.minWidth) ?? (p.grow || p.truncate ? 0 : undefined),
    maxWidth: num(p.maxWidth), width: num(p.width), height: num(p.height),
  };
  return <div className="prim-box" data-material={s(p.material) ?? "none"} data-radius={s(p.radius)} data-border={p.border || undefined} data-tone={s(p.tone)} data-truncate={p.truncate || undefined} style={style}>{children}</div>;
}
const alignOf = (v: unknown) => ({ start: "flex-start", center: "center", end: "flex-end", stretch: "stretch", baseline: "baseline" } as Record<string, string>)[String(v)] ?? undefined;
const justifyOf = (v: unknown) => ({ start: "flex-start", center: "center", end: "flex-end", between: "space-between" } as Record<string, string>)[String(v)] ?? undefined;

function ScrollAreaP({ props: p, children }: C) {
  const dir = s(p.direction) ?? "vertical";
  return <div className="prim-scroll" data-dir={dir} tabIndex={0} aria-label={s(p.label)} role={p.label ? "region" : undefined}
    style={{ maxHeight: num(p.maxHeight), flex: num(p.maxHeight) ? undefined : "1 1 auto" }}>{children}</div>;
}

function PressableP({ props: p, children, emit, on }: C) {
  const cls = `prim-press`;
  const data = { "data-variant": s(p.variant) ?? "plain", "data-selected": p.selected || undefined };
  if (p.href && !p.disabled) {
    return <a className={cls} {...data} href={String(p.href)} aria-label={s(p.label)} aria-current={p.current ? "page" : undefined}
      onClick={() => { if (on("press").bound) emit("press"); }}>{children}</a>;
  }
  return <button type="button" className={cls} {...data} aria-label={s(p.label)} aria-pressed={p.selected === undefined ? undefined : !!p.selected}
    aria-current={p.current ? "true" : undefined} disabled={!!p.disabled} onClick={(e) => { if (e.detail > 1) return; emit("press"); }}>{children}</button>;
}

/** Hover cards, tooltips with blocks, press popovers and context popovers. Its children are the
 *  anchor (the first element child is what it's placed against); the content slot floats. */
function PopoverP({ props: p, children, bindings }: C) {
  const openOn = s(p.openOn) ?? "hover";
  const [bound, setBound] = useBoundProp<boolean>(p.open as boolean | undefined, bindings?.open);
  const [own, setOwn] = useState(false);
  const open = openOn === "state" ? !!bound : (bindings?.open ? !!bound : own);
  const set = (v: boolean) => { if (bindings?.open) setBound(v); else setOwn(v); };
  const wrap = useRef<HTMLDivElement>(null);
  const anchor = useRef<Element | null>(null);
  const timer = useRef<ReturnType<typeof setTimeout>>(undefined);
  const content = useSlot("content");
  useEffect(() => () => clearTimeout(timer.current), []);
  useEffect(() => { anchor.current = wrap.current?.firstElementChild ?? null; });
  const later = (v: boolean, ms: number) => { clearTimeout(timer.current); timer.current = setTimeout(() => set(v), ms); };
  const delay = num(p.delay) ?? 400;
  const hover = openOn === "hover";
  const handlers = {
    onPointerEnter: hover ? (e: React.PointerEvent) => { if (e.pointerType !== "touch") later(true, delay); } : undefined,
    onPointerLeave: hover ? () => later(false, 150) : undefined,
    onFocus: hover || openOn === "focus" ? (e: React.FocusEvent) => { if ((e.target as Element).matches?.(":focus-visible") || openOn === "focus") later(true, 0); } : undefined,
    onBlur: hover || openOn === "focus" ? () => later(false, 0) : undefined,
    onClick: openOn === "press" ? () => set(!open) : undefined,
    onContextMenu: openOn === "contextMenu" ? (e: React.MouseEvent) => { e.preventDefault(); set(true); } : undefined,
    onPointerDown: openOn === "longPress" ? () => later(true, 500) : undefined,
    onPointerUp: openOn === "longPress" ? () => clearTimeout(timer.current) : undefined,
    onKeyDown: (e: React.KeyboardEvent) => {
      if (e.key === "Escape" && open) { set(false); return; }
      if (openOn === "contextMenu" && ((e.key === "F10" && e.shiftKey) || e.key === "ContextMenu")) { e.preventDefault(); set(true); }
      if (openOn === "longPress" && e.key === "F10" && e.shiftKey) { e.preventDefault(); set(true); }
    },
  };
  return <div ref={wrap} className="prim-anchor" {...handlers}>
    {children}
    {content !== undefined && anchor.current && (
      <AriaPopover triggerRef={anchor as React.RefObject<Element>} isOpen={open} onOpenChange={set} isNonModal={hover || openOn === "focus"}
        placement={(s(p.placement) ?? "bottom start") as "bottom start"} className="prim-popover" style={{ width: num(p.width) ?? 280 }}
        aria-label={s(p.label)} {...(hover ? { onPointerEnter: () => clearTimeout(timer.current), onPointerLeave: () => later(false, 150) } as object : {})}>
        <div className="prim-popover-body">{content}</div>
      </AriaPopover>
    )}
  </div>;
}

/** A keyboard list whose rows are the item slot, drawn per row. */
function ListP({ props: p, bindings, emit }: C) {
  const rows = useMemo(() => (Array.isArray(p.rows) ? (p.rows as unknown[]) : []), [p.rows]);
  const idf = s(p.id) ?? "id", textf = s(p.text) ?? "title";
  const mode = (s(p.selectionMode) ?? "single") as "none" | "single" | "multiple";
  const [value, setValue] = useBoundProp<unknown>(p.value, bindings?.value);
  const store = useStateStore();
  const scope = useRepeatScope();
  const item = useTemplate("item", "");
  const empty = useSlot("empty");
  const idOf = (r: unknown, i: number) => String((r && typeof r === "object" ? (r as P)[idf] : undefined) ?? i);
  const byId = new Map(rows.map((r, i) => [idOf(r, i), { r, i }]));
  const selected: Selection = mode === "multiple" ? new Set(Array.isArray(value) ? (value as unknown[]).map(String) : []) : new Set(value === undefined || value === null || value === "" ? [] : [String(value)]);
  const fire = (name: string, id: string) => {
    const hit = byId.get(id);
    store.set("/event", { type: name, pointer: "keyboard", item: hit?.r, index: hit?.i, ...(scope ? { parent: scope.item } : {}) });
    emit(name);
  };
  if (rows.length === 0) return <>{empty ?? <div className="prim-empty"><div className="prim-empty-text">Nothing here.</div></div>}</>;
  return <ListBox aria-label={s(p.label) ?? "List"} className="prim-list" data-layout={s(p.layout) ?? "stack"} layout={p.layout === "grid" ? "grid" : "stack"}
    style={{ gap: space(p.gap), "--min-item": `${num(p.minItemWidth) ?? 180}px` } as CSSProperties}
    selectionMode={mode} selectionBehavior={mode === "multiple" ? "toggle" : "replace"} selectedKeys={selected} disallowEmptySelection={false}
    onSelectionChange={(sel) => {
      const ids = sel === "all" ? rows.map(idOf) : [...sel].map(String);
      if (mode === "multiple") setValue(ids); else setValue(ids[0] ?? null);
      if (ids[0]) fire("select", ids[ids.length - 1]!);
    }}
    onAction={(k) => fire("action", String(k))}>
    {rows.map((r, i) => {
      const id = idOf(r, i);
      const text = String((r && typeof r === "object" ? (r as P)[textf] : r) ?? id);
      return <ListBoxItem key={id} id={id} textValue={text} className="prim-list-item">
        {item ? item(r, i, id) : <span className="prim-list-text">{text}</span>}
      </ListBoxItem>;
    })}
  </ListBox>;
}

export const PRIMITIVE_COMPONENTS = {
  Icon: IconP,
  StatusShape: StatusShapeP,
  GlyphTile: ({ props: p }: C) => <GlyphTile glyph={s(p.glyph) ?? ""} size={num(p.size)} variant={s(p.variant) as "workspace"} active={!!p.active}
    status={p.status ? toSignal(p.status) : undefined} badge={num(p.badge)} label={s(p.label)} />,
  CountBadge: ({ props: p }: C) => <CountBadge count={num(p.count)} tone={s(p.tone) as "needs"} ping={!!p.ping} label={s(p.label)} />,
  PresenceDot: ({ props: p }: C) => p.kind === "helper" ? <HelperDot size={num(p.size)} label={s(p.label)} />
    : <LeadDot state={(s(p.state) ?? "ready") as PresenceState} size={num(p.size)} label={s(p.label)} />,
  Avatar: AvatarP,
  Chip: ({ props: p }: C) => <Chip kind={p.kind as "tag"} label={s(p.label) ?? ""} status={p.status ? toSignal(p.status) : undefined}
    source={s(p.source) as "folder"} health={s(p.health) as "ok"} href={s(p.href)} />,
  Kbd: ({ props: p }: C) => <Kbd>{s(p.keys)}</Kbd>,
  Spinner: ({ props: p }: C) => <Spinner label={s(p.label)} />,
  Sparkline: ({ props: p }: C) => <Sparkline data={Array.isArray(p.data) ? (p.data as unknown[]).map(Number).filter(Number.isFinite) : []} height={num(p.height)} width={num(p.width)} />,
  Markdown: ({ props: p }: C) => <div className="ds-text prim-md" data-size={s(p.size) ?? "md"} style={num(p.clamp) ? ({ "--clamp": num(p.clamp) } as CSSProperties) : undefined} data-clamp={num(p.clamp) ? true : undefined}><Markdown text={s(p.text) ?? ""} /></div>,
  Image: ({ props: p }: C) => p.zoom ? <ZoomImage src={String(p.src)} alt={s(p.alt) ?? ""} className="prim-img" />
    : <img className="prim-img" src={String(p.src)} alt={s(p.alt) ?? ""} data-fit={s(p.fit)} data-radius={s(p.radius)} width={num(p.width)} height={num(p.height)} loading="lazy" />,
  HighlightText: HighlightP,
  SectionHeader: ({ props: p }: C) => <SectionHeaderWithSlot text={s(p.text) ?? ""} count={num(p.count)} />,
  Empty: EmptyP,
  Spacer: ({ props: p }: C) => <span className="prim-spacer" aria-hidden="true" style={num(p.size) === undefined ? { flex: "1 1 auto" } : { flex: "none", width: space(p.size), height: space(p.size) }} />,
  Box: BoxP,
  Region: ({ props: p, children }: C) => <Region region={p.region as "sidebar"} aria-label={s(p.label)} className="prim-region">{children}</Region>,
  ScrollArea: ScrollAreaP,
  Pressable: PressableP,
  Popover: PopoverP,
  List: ListP,
} as Record<string, (c: C) => ReactNode>;

function SectionHeaderWithSlot({ text, count }: { text: string; count?: number }) {
  const actions = useSlot("actions");
  return <SectionHeader text={text} count={count} action={actions} />;
}
