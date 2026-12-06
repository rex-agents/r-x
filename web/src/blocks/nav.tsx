// Navigation blocks (INVENTORY.md §2.2 and L4), catalog group nav (render/catalogNav.ts):
//
//   WorkspaceHeader  the top bar: a glyph or wordmark, a project switcher and branch, a centred
//                    search-or-ask pill, presence and actions
//   Rail             the far-left strip of workspace or project tiles (Team), or tool icons with
//                    the lead's button at the foot (Notebook's ribbon), in the theme's rail region
//   Sidebar          a sidebar column in the theme's sidebar region: a large or compact title,
//                    actions, a search field (it filters the lists in it) and an optional rail
//   SidebarSection   an eyebrow and rows (glyph or status, label, count or amber dot), static or
//                    live (projects with their waiting counts; the lead's row)
//   PinnedStrip      the pinned avatars under the search: the lead and the projects, with pinging
//                    counts of what waits on you
//   TabStrip         document tabs (editor: mono with a 2px accent bar; document: sans)
//   StatusBar        the 28px mono footer with left and right groups
//   AgentPath        the breadcrumb ● lead › ▢ r-x › ⟳ thread
//   OptionList       a popover list: an eyebrow, rows with match highlights, a "new …" row, key hints
//
// Presentational components take plain values; the *Block wrappers in registryNav.tsx bind them
// to json-render (state, actions). Styles: nav.css, from theme tokens only.
//
// Every region is a named slot (render/slots.tsx): a workspace replaces a header, a title, a
// search field or one row's insides with its own elements, and what it leaves out draws as
// before. Per-row slots (item, tab, crumb, option) draw inside the row that keeps the block's
// behavior (selection, focus, keys), with the row as $item (navModel.ts navRowItem, tabItem …).
// Rows fire the per-row events (render/itemEvents.ts) when the element binds them.

import { useMemo, useState, type CSSProperties, type KeyboardEvent, type ReactNode } from "react";
import { Slot, useHasSlot, useSlot, useTemplate } from "../render/slots";
import { anyItemEvent, itemProps, useItemEvents, type BlockEvents } from "../render/itemEvents";
import { pressRow } from "./navEvents";
import { ListBox, ListBoxItem } from "react-aria-components";
import { useProjects, useThreads } from "../app/api";
import { useProjectRollup } from "../app/rollup";
import { getApp, setApp, useApp } from "../app/store";
import { Button, Kbd, MenuButton } from "../ds/components";
import { CountBadge, GlyphTile, KeyHints, Region, SectionHeader, type KeyHint } from "../ds/atoms";
import { Icon } from "../ds/icons";
import { LeadDot, PresenceStack } from "../ds/presence";
import { StatusShape } from "../ds/signals";
import { SkeletonChips, SkeletonLine, SkeletonRows, SkeletonTiles } from "../ds/skeleton";
import { monogram, STATUS_LOOK, threadLevel, threadStatus, type SignalStatus } from "../ds/signalsModel";
import { openLead } from "../shell/LeadCorner";
import {
  agentPath, crumbItem, filterOptions, matchParts, navRowItem, optionItem, tabItem, workspaceGlyph, type Crumb, type ListThread, type OptionItem,
} from "./navModel";
import { useProjectNames, useSelectedThread } from "./threadList";
import "./nav.css";

/** A row or tile of a nav block. */
export type NavItem = {
  id: string; label: string;
  glyph?: string; icon?: string; status?: SignalStatus;
  /** A count of what waits on you (amber); 0 or unset shows nothing. */
  badge?: number;
  /** Right-aligned mono detail ("all context"). */
  detail?: string;
  active?: boolean;
  onPress?: () => void;
};

// ---------- WorkspaceHeader ----------

export type HeaderAction = { label: string; icon?: string; variant?: "default" | "primary" | "tinted" | "ghost" | "inverted"; onPress?: () => void };

export type WorkspaceHeaderProps = {
  variant?: "bar" | "wordmark";
  title?: string;
  glyph?: string;
  /** Mono text after the title or switcher: a branch, a path. */
  subtitle?: string;
  /** A project switcher: the title opens a menu of these. */
  switcher?: { items: { id: string; label: string; glyph?: string }[]; onSelect: (id: string) => void };
  search?: { placeholder: string; shortcut?: string; onSubmit?: (text: string) => void };
  presence?: { helpers: string[]; you?: string; state?: "ready" | "working" | "needs" };
  actions?: HeaderAction[];
  /** Parts whose data is on its way: they draw as skeletons. */
  loading?: { title?: boolean; subtitle?: boolean; presence?: boolean };
};

export function WorkspaceHeader({ variant = "bar", title, glyph, subtitle, switcher, search, presence, actions, loading }: WorkspaceHeaderProps) {
  const [text, setText] = useState("");
  const hasTitle = useHasSlot("title"), hasSearch = useHasSlot("search");
  const lead = loading?.title && !title
    ? <span className="nav-header-title"><SkeletonTiles count={1} size={22} /><SkeletonLine width={110} label="Loading projects" /></span>
    : variant === "wordmark"
    ? <span className="nav-wordmark">{title}</span>
    : switcher
      ? (
        <span className="nav-switcher">
          <MenuButton label={`Switch project (now ${title ?? "none"})`} title={title ?? "Project"} variant="ghost" size="sm"
            items={switcher.items.map((i) => ({ id: i.id, label: i.label }))} onAction={switcher.onSelect} />
          {glyph && <span className="nav-switcher-tile"><GlyphTile glyph={glyph} size={18} variant="manager" /></span>}
        </span>
      )
      : (title || glyph) && <span className="nav-header-title">{glyph && <GlyphTile glyph={glyph} size={22} variant="manager" />}{title && <span>{title}</span>}</span>;
  return (
    <Region region="chrome" as="header" className="nav-header" data-variant={variant}>
      <div className="nav-header-lead">
        <Slot name="leading">
          {hasTitle ? <Slot name="title" /> : lead}
          {subtitle ? <span className="nav-header-sub">{subtitle}</span> : loading?.subtitle && <span className="nav-header-sub"><SkeletonLine width={90} height={10} /></span>}
        </Slot>
      </div>
      {hasSearch ? <div className="nav-ask-slot"><Slot name="search" /></div> : search && (
        <form className="nav-ask" role="search" onSubmit={(e) => { e.preventDefault(); if (text.trim()) { search.onSubmit?.(text.trim()); setText(""); } }}>
          <LeadDot state="ready" size={8} />
          <input aria-label={search.placeholder} placeholder={search.placeholder} value={text} onChange={(e) => setText(e.target.value)} />
          {search.shortcut && <Kbd>{search.shortcut}</Kbd>}
        </form>
      )}
      <div className="nav-header-trail">
        <Slot name="trailing">
          {presence && loading?.presence ? <SkeletonTiles count={3} size={22} round direction="row" label="Loading who's working" /> : presence && <PresenceStack state={presence.state === "needs" ? "needs" : presence.state === "working" ? "working" : "ready"} helpers={presence.helpers} you={presence.you} />}
          <Slot name="actions">{actions?.map((a, i) => <Button key={i} size="sm" variant={a.variant ?? "default"} icon={a.icon} onPress={a.onPress}>{a.label}</Button>)}</Slot>
        </Slot>
      </div>
    </Region>
  );
}

// ---------- Rail ----------

export function Rail({ items, variant = "tiles", onAdd, lead, label = "Workspaces", events, loading }: {
  items: NavItem[]; variant?: "tiles" | "icons"; onAdd?: () => void; lead?: boolean; label?: string; events?: BlockEvents;
  /** The tiles' source is loading: skeleton tiles stand in for them. */
  loading?: boolean;
}) {
  const tile = useTemplate("item");
  const fire = useItemEvents(events);
  const hasTrailing = useHasSlot("trailing");
  return (
    <Region region="rail" as="nav" className="nav-rail" data-variant={variant} aria-label={label}>
      <ul className="nav-rail-items">
        {loading && !items.length && <li><SkeletonTiles count={4} size={variant === "icons" ? 32 : 42} label={`Loading ${label.toLowerCase()}`} /></li>}
        {items.map((it, i) => {
          const row = navRowItem(it);
          return (
            <li key={it.id}>
              <button type="button" className="nav-rail-btn" aria-current={it.active ? "page" : undefined} title={it.label} aria-label={it.badge ? `${it.label}, ${it.badge} waiting` : it.label}
                data-template={tile ? true : undefined} {...itemProps(fire, row)} onClick={(e) => { it.onPress?.(); pressRow(fire, row, e); }}>
                {tile ? tile(row, i, it.id)
                  : variant === "icons" && it.icon
                    ? <span className="nav-rail-icon"><Icon name={it.icon} width={18} height={18} /></span>
                    : <GlyphTile glyph={it.glyph ?? workspaceGlyph(it.label)} size={variant === "icons" ? 32 : 42} active={it.active}
                        badge={it.badge ? <CountBadge count={it.badge} ping /> : undefined} />}
              </button>
            </li>
          );
        })}
        {hasTrailing ? <li className="nav-rail-trailing"><Slot name="trailing" /></li> : onAdd && (
          <li><button type="button" className="nav-rail-btn" aria-label="New workspace" title="New workspace" onClick={onAdd}><GlyphTile variant="new" size={variant === "icons" ? 32 : 42} /></button></li>
        )}
      </ul>
      <Slot name="footer">
        {lead && <button type="button" className="nav-rail-lead" aria-label="Your agent: open the conversation" title="Your agent" onClick={() => openLead("pointer")}><LeadDot state="ready" size={12} /></button>}
      </Slot>
    </Region>
  );
}

// ---------- Sidebar ----------

export type SidebarAction = { icon: string; label: string; onPress?: () => void };

export function Sidebar({ title, subtitle, variant = "large", actions, search, rail, children }: {
  title?: string; subtitle?: string; variant?: "large" | "compact";
  actions?: SidebarAction[];
  search?: { placeholder: string; value: string; onChange: (v: string) => void };
  rail?: ReactNode; children?: ReactNode;
}) {
  const hasHeader = useHasSlot("header"), hasTitle = useHasSlot("title"), hasSearch = useHasSlot("search"), hasFooter = useHasSlot("footer");
  const actsSlot = useSlot("actions"), railSlot = useSlot("rail");
  const acts = actsSlot !== undefined ? [<Slot key="slot" name="actions" />] : actions?.map((a, i) => <Button key={i} size="sm" variant="ghost" icon={a.icon} label={a.label} onPress={a.onPress} />);
  const side = railSlot ?? rail;
  const searchField = search && (
    <label className="nav-sb-search">
      <Icon name="search" width={16} height={16} aria-hidden="true" />
      <input type="search" placeholder={search.placeholder} aria-label={search.placeholder} value={search.value} onChange={(e) => search.onChange(e.target.value)} />
    </label>
  );
  return (
    <Region region="sidebar" className="nav-sidebar" data-variant={variant} data-rail={side ? true : undefined}>
      {side}
      <div className="nav-sidebar-col">
        {hasHeader ? <>
          <div className="nav-sb-custom"><Slot name="header" /></div>
          {hasSearch ? <Slot name="search" /> : search && <div className="nav-sb-searchrow">{searchField}</div>}
        </> : (title || hasTitle || acts?.length || search || hasSearch) && (
          <div className="nav-sb-head">
            {variant === "large" && acts?.length ? <div className="nav-sb-actions">{acts}</div> : null}
            {(title || hasTitle || (variant === "compact" && acts?.length)) && (
              <div className="nav-sb-titlerow">
                <div className="nav-sb-titles">
                  {hasTitle ? <Slot name="title" /> : <>
                    {title && <h2 className="nav-sb-title">{title}</h2>}
                    {subtitle && <span className="nav-sb-sub">{subtitle}</span>}
                  </>}
                </div>
                {variant === "compact" && <div className="nav-sb-actions" data-boxed>{acts}</div>}
              </div>
            )}
            {hasSearch ? <Slot name="search" /> : searchField}
          </div>
        )}
        <div className="nav-sb-body">{children}</div>
        {hasFooter && <div className="nav-sb-foot"><Slot name="footer" /></div>}
      </div>
    </Region>
  );
}

// ---------- SidebarSection ----------

export function SidebarSection({ title, count, items, badge = "dot", selected, onSelect, children, label, events, loading, loadingRows = 3 }: {
  title?: string; count?: number; items: NavItem[]; badge?: "dot" | "count";
  selected?: string | null; onSelect?: (id: string) => void; children?: ReactNode; label?: string; events?: BlockEvents;
  /** The rows' source is loading: skeleton rows (loadingRows of them) stand in for them. */
  loading?: boolean; loadingRows?: number;
}) {
  const tpl = useTemplate("item");
  const fire = useItemEvents(events);
  const hasHeader = useHasSlot("header"), hasTitle = useHasSlot("title"), hasEmpty = useHasSlot("empty");
  const keys = selected ? [selected] : items.filter((i) => i.active).map((i) => i.id);
  const rowOf = (it: NavItem) => navRowItem(it, keys.includes(it.id));
  return (
    <section className="nav-section" aria-label={title ?? label}>
      {hasHeader ? <Slot name="header" /> : (title || hasTitle) && <div className="nav-section-head">{hasTitle ? <Slot name="title" /> : <SectionHeader text={title!} count={count} />}</div>}
      {items.length === 0 && loading && <SkeletonRows count={loadingRows} height={30} label={`Loading ${(title ?? label ?? "items").toLowerCase()}`} />}
      {items.length === 0 && !loading && hasEmpty && <Slot name="empty" />}
      {items.length > 0 && (
        <ListBox aria-label={title ?? label ?? "Items"} className="nav-rows" selectionMode="single"
          selectedKeys={keys}
          onAction={(k) => { const it = items.find((i) => i.id === String(k)); it?.onPress?.(); onSelect?.(String(k)); if (it) pressRow(fire, rowOf(it)); }}>
          {items.map((it, i) => (
            <ListBoxItem key={it.id} id={it.id} textValue={it.label} className="nav-row" data-template={tpl ? true : undefined} {...itemProps(fire, rowOf(it))}>
              {tpl ? tpl(rowOf(it), i, it.id) : <>
              <span className="nav-row-lead">
                {it.glyph !== undefined ? <GlyphTile glyph={it.glyph} size={20} variant="manager" />
                  : it.status ? <StatusShape status={it.status} size={10} />
                  : it.icon === "lead" ? <LeadDot state="ready" size={10} />
                  : it.icon ? <Icon name={it.icon} width={16} height={16} /> : null}
              </span>
              <span className="nav-row-label">{it.label}</span>
              {it.detail && <span className="nav-row-detail">{it.detail}</span>}
              {it.badge ? (badge === "count" ? <CountBadge count={it.badge} /> : <CountBadge label={`${it.badge} waiting`} />) : null}
              {it.status && <span className="sr-only">, {STATUS_LOOK[it.status].label}</span>}
              </>}
            </ListBoxItem>
          ))}
        </ListBox>
      )}
      {children}
      <Slot name="footer" />
    </section>
  );
}

// ---------- PinnedStrip ----------

export type PinnedItem = { id: string; kind: "lead" | "project" | "thread"; name: string; glyph?: string; badge?: number; status?: SignalStatus; active?: boolean; onPress?: () => void };

/** A pin as $item: the pin's data without its handler. */
export function pinItem(it: PinnedItem) {
  return { id: it.id, kind: it.kind, name: it.name, glyph: it.glyph, badge: it.badge ?? 0, status: it.status, active: !!it.active };
}

export function PinnedStrip({ items, size = 58, label = "Pinned", events, loading }: { items: PinnedItem[]; size?: number; label?: string; events?: BlockEvents; loading?: boolean }) {
  const tpl = useTemplate("item");
  const fire = useItemEvents(events);
  if (loading) return <SkeletonTiles count={4} size={size} direction="row" names label={`Loading ${label.toLowerCase()}`} />;
  return (
    <ul className="nav-pins" aria-label={label} style={{ "--pin": `${size}px` } as CSSProperties}>
      {items.map((it, i) => {
        const row = pinItem(it);
        return (
          <li key={it.id}>
            <button type="button" className="nav-pin" data-kind={it.kind} aria-current={it.active ? "true" : undefined} data-template={tpl ? true : undefined}
              aria-label={[it.name, it.badge ? `${it.badge} waiting` : ""].filter(Boolean).join(", ")} {...itemProps(fire, row)} onClick={(e) => { it.onPress?.(); pressRow(fire, row, e); }}>
              {tpl ? tpl(row, i, it.id) : <>
                {it.kind === "lead"
                  ? <span className="nav-pin-lead"><LeadDot state={it.badge ? "needs" : "ready"} size={Math.round(size * 0.28)} /></span>
                  : <GlyphTile glyph={it.glyph ?? monogram(it.name)} size={size} variant="manager" active={it.active} status={it.kind === "thread" ? it.status : undefined}
                      badge={it.badge ? <CountBadge count={it.badge} ping /> : undefined} />}
                <span className="nav-pin-name" aria-hidden="true">{it.name}</span>
              </>}
            </button>
          </li>
        );
      })}
    </ul>
  );
}

// ---------- TabStrip ----------

export type StripTab = { id: string; label: string; dirty?: boolean; agent?: boolean };

export function TabStrip({ tabs, active, onSelect, onClose, variant = "editor", label = "Open documents", events }: {
  tabs: StripTab[]; active?: string; onSelect: (id: string) => void; onClose?: (id: string) => void; variant?: "editor" | "document"; label?: string; events?: BlockEvents;
}) {
  const tpl = useTemplate("tab");
  const fire = useItemEvents(events);
  const hasLeading = useHasSlot("leading"), hasTrailing = useHasSlot("trailing");
  // select fires when the open tab changes (a click on another tab, or an arrow key).
  const pick = (t: StripTab, i: number, e?: { pageX?: number; pageY?: number; detail?: number }) => {
    const changed = t.id !== active;
    onSelect(t.id);
    pressRow(fire, tabItem(t, i, true), e, changed);
  };
  const onKey = (e: KeyboardEvent<HTMLDivElement>) => {
    if (e.key !== "ArrowRight" && e.key !== "ArrowLeft") return;
    const i = tabs.findIndex((t) => t.id === active);
    const j = (i + (e.key === "ArrowRight" ? 1 : -1) + tabs.length) % tabs.length;
    const n = tabs[j];
    if (n) {
      onSelect(n.id);
      if (n.id !== active) fire("select", tabItem(n, j, true));
      (e.currentTarget.querySelector(`[data-tab="${CSS.escape(n.id)}"]`) as HTMLElement | null)?.focus();
    }
  };
  const list = (
    <div data-region={hasLeading || hasTrailing ? undefined : "chrome"} className={hasLeading || hasTrailing ? "nav-tabs-list" : "nav-tabs"} data-variant={variant} role="tablist" aria-label={label} onKeyDown={onKey}>
      {tabs.map((t, i) => {
        const on = t.id === active, row = tabItem(t, i, on);
        return (
          <div key={t.id} className="nav-tab" data-active={on || undefined}>
            <button type="button" role="tab" data-tab={t.id} aria-selected={on} tabIndex={on ? 0 : -1} className="nav-tab-btn" data-template={tpl ? true : undefined}
              {...itemProps(fire, row)} onClick={(e) => pick(t, i, e)}>
              {tpl ? tpl(row, i, t.id) : <>
                <span className="nav-tab-label">{t.label}</span>
                {t.agent && <span className="nav-tab-agent" role="img" aria-label="an agent is editing" />}
                {t.dirty && !t.agent && <span className="nav-tab-dirty" role="img" aria-label="unsaved changes" />}
              </>}
            </button>
            {onClose && <button type="button" className="nav-tab-x" aria-label={`Close ${t.label}`} onClick={() => onClose(t.id)}><Icon name="close" width={12} height={12} /></button>}
          </div>
        );
      })}
    </div>
  );
  if (!hasLeading && !hasTrailing) return list;
  // With leading or trailing parts, the strip is the chrome and the tabs scroll between them.
  return (
    <div data-region="chrome" className="nav-tabs" data-variant={variant} data-slotted>
      {hasLeading && <div className="nav-tabs-side"><Slot name="leading" /></div>}
      {list}
      {hasTrailing && <div className="nav-tabs-side" data-end><Slot name="trailing" /></div>}
    </div>
  );
}

// ---------- StatusBar ----------

export type StatusItem = { kind: "agent" | "branch" | "path" | "text" | "count" | "needs"; label: string; status?: SignalStatus };

function StatusItemView({ it }: { it: StatusItem }) {
  switch (it.kind) {
    case "agent": return <span className="nav-status-item" data-kind="agent"><StatusShape status={it.status ?? "working"} size={8} />{it.label}</span>;
    case "branch": return <span className="nav-status-item" data-kind="branch"><Icon name="pr" width={12} height={12} />{it.label}</span>;
    case "path": return <span className="nav-status-item" data-kind="path"><Icon name="folder" width={12} height={12} />{it.label}</span>;
    case "needs": return <span className="nav-status-item" data-kind="needs"><CountBadge label={it.label} />{it.label}</span>;
    case "count": return <span className="nav-status-item" data-kind="count">{it.label}</span>;
  }
  return <span className="nav-status-item">{it.label}</span>;
}

export function StatusBar({ left, right, label = "Status", loading }: { left: StatusItem[]; right: StatusItem[]; label?: string; loading?: boolean }) {
  const tpl = useTemplate("item");
  const view = (it: StatusItem, i: number, at: number) => (tpl ? tpl(it, at, i) : <StatusItemView key={i} it={it} />);
  return (
    <Region region="chrome" as="footer" className="nav-status" aria-label={label}>
      <div className="nav-status-group"><Slot name="leading">{loading && !left.length ? <SkeletonChips count={3} label="Loading status" /> : left.map((it, i) => view(it, i, i))}</Slot></div>
      <div className="nav-status-group" data-end><Slot name="trailing">{right.map((it, i) => view(it, i, left.length + i))}</Slot></div>
    </Region>
  );
}

// ---------- AgentPath ----------

export function AgentPathView({ path, onPress, align = "start", events, loading }: { path: Crumb[]; onPress?: (c: Crumb) => void; align?: "start" | "center"; events?: BlockEvents; loading?: boolean }) {
  const tpl = useTemplate("crumb");
  const sep = useSlot("separator");
  const fire = useItemEvents(events);
  const bound = anyItemEvent(events);
  if (loading && !path.length) return <nav className="nav-path" data-align={align} aria-label="Agent path"><SkeletonChips count={3} width={70} label="Loading the agent path" /></nav>;
  return (
    <nav className="nav-path" data-align={align} aria-label="Agent path">
      <ol>
        {path.map((c, i) => {
          const last = i === path.length - 1;
          const row = crumbItem(c, i, last);
          const mark = c.level === "lead" ? <LeadDot state="ready" size={8} />
            : c.level === "manager" ? <GlyphTile glyph={c.glyph ?? monogram(c.label)} size={16} variant="manager" />
            : <StatusShape status={c.status ?? "working"} size={10} />;
          const body = tpl ? tpl(row, i) : <>{mark}<span>{c.label}</span>{c.status && <span className="sr-only"> ({STATUS_LOOK[c.status].label})</span>}</>;
          // A crumb is a button when pressing it does something: selects that agent, or an item event.
          const pressable = (onPress && c.id) || bound;
          return (
            <li key={i} data-level={c.level}>
              {pressable && !last
                ? <button type="button" className="nav-crumb" {...itemProps(fire, row)} onClick={(e) => { if (onPress && c.id) onPress(c); pressRow(fire, row, e); }}>{body}</button>
                : <span className="nav-crumb" aria-current={last ? "location" : undefined} {...(bound ? itemProps(fire, row) : {})}>{body}</span>}
              {!last && (sep !== undefined
                ? <span className="nav-path-sep" aria-hidden="true">{sep}</span>
                : <Icon name="chevronRight" width={12} height={12} className="nav-path-sep" aria-hidden="true" />)}
            </li>
          );
        })}
      </ol>
    </nav>
  );
}

// ---------- OptionList ----------

export function OptionList({ items, title, query = "", selected = [], multi, create, hints, onSelect, onCreate, label, empty = "Nothing matches", events, loading }: {
  items: OptionItem[]; title?: string; query?: string; selected?: string[]; multi?: boolean;
  /** The options' source is loading: skeleton rows stand in for the list. */
  loading?: boolean;
  create?: string; hints?: KeyHint[]; onSelect: (id: string) => void; onCreate?: () => void; label?: string; empty?: string;
  /** The element's events: the item events; select fires with the pick (after onSelect). */
  events?: BlockEvents;
}) {
  const shown = useMemo(() => filterOptions(items, query), [items, query]);
  const CREATE = "__create__";
  const tpl = useTemplate("option");
  const fire = useItemEvents(events);
  const hasHeader = useHasSlot("header"), hasTitle = useHasSlot("title"), hasAccessory = useHasSlot("accessory");
  const emptySlot = useSlot("empty"), footer = useSlot("footer");
  const rowOf = (it: OptionItem) => optionItem(it, query, selected.includes(it.id));
  return (
    <div className="nav-options">
      {hasHeader ? <Slot name="header" /> : (title || hints || hasTitle || hasAccessory) && (
        <div className="nav-options-head">
          {hasTitle ? <Slot name="title" /> : title && <SectionHeader text={title} />}
          {hasAccessory ? <Slot name="accessory" /> : hints && <KeyHints hints={hints} />}
        </div>
      )}
      {loading && !items.length ? <SkeletonRows count={4} height={34} label={`Loading ${(title ?? label ?? "options").toLowerCase()}`} /> :
      <ListBox aria-label={title ?? label ?? "Options"} className="nav-option-list" selectionMode={multi ? "multiple" : "single"}
        selectedKeys={selected} autoFocus="first"
        onAction={(k) => {
          if (String(k) === CREATE) { onCreate?.(); return; }
          onSelect(String(k));
          const it = shown.find((o) => o.id === String(k));
          if (it) { const r = optionItem(it, query, !selected.includes(it.id) || !multi); fire("itemPress", r); fire("select", r); }
        }}
        renderEmptyState={() => <div className="nav-option-empty">{emptySlot !== undefined ? emptySlot : empty}</div>}>
        {[
          ...shown.map((it, i) => {
            const parts = matchParts(it.label, query) ?? [it.label, "", ""];
            return (
              <ListBoxItem key={it.id} id={it.id} textValue={it.label} className="nav-option" data-template={tpl ? true : undefined} {...itemProps(fire, rowOf(it))}>
                {({ isSelected }) => tpl ? tpl(optionItem(it, query, isSelected), i, it.id) : (
                  <>
                    <span className="nav-option-lead">
                      {multi ? <span className="nav-option-check" data-on={isSelected || undefined}>{isSelected && <Icon name="check" width={12} height={12} />}</span> : null}
                      {it.glyph ? <GlyphTile glyph={it.glyph} size={28} variant="manager" /> : it.status ? <StatusShape status={it.status} size={12} /> : null}
                    </span>
                    <span className="nav-option-label">{parts[0]}{parts[1] && <mark>{parts[1]}</mark>}{parts[2]}</span>
                    {it.detail && <span className="nav-option-detail">{it.detail}</span>}
                    <span className="nav-option-enter" aria-hidden="true">↵</span>
                  </>
                )}
              </ListBoxItem>
            );
          }),
          // The footer slot is the create row's insides: it stays an option, so ↵ on it creates.
          ...(footer !== undefined ? [
            <ListBoxItem key={CREATE} id={CREATE} textValue={create ?? "Create"} className="nav-option" data-create data-template>{footer}</ListBoxItem>,
          ] : create ? [
            <ListBoxItem key={CREATE} id={CREATE} textValue={create} className="nav-option" data-create>
              <span className="nav-option-lead"><GlyphTile variant="new" size={28} /></span>
              <span className="nav-option-label">{create}</span>
            </ListBoxItem>,
          ] : []),
        ]}
      </ListBox>}
    </div>
  );
}

// ---------- Live data for the blocks ----------

/** The workspaces as rail items: their glyphs, the active one, switching on press. */
export function useWorkspaceItems(): NavItem[] {
  const ws = useApp((s) => s.workspaces);
  const active = useApp((s) => s.active);
  return ws.map((w) => ({ id: w.id, label: w.name, glyph: workspaceGlyph(w.name), active: w.id === (active ?? ws[0]?.id), onPress: () => setApp({ active: w.id }) }));
}

/** The projects as rows: monogram tiles and their waiting counts (useProjectRollup). */
export function useProjectItems(selected: string | null | undefined, select: (id: string) => void): NavItem[] {
  const { rollups } = useProjectRollup();
  return rollups.map((r) => ({ id: r.id, label: r.name, glyph: monogram(r.name), badge: r.waiting, active: r.id === selected, onPress: () => select(r.id) }));
}

/** The lead's thread (today's), when there is one. */
export function useLeadThread(): ListThread | undefined {
  const ts = useThreads().data as ListThread[] | undefined;
  return useMemo(() => (ts ?? []).filter((t) => threadLevel(t) === "lead").sort((a, b) => Date.parse(b.updated ?? "") - Date.parse(a.updated ?? ""))[0], [ts]);
}

/** A crumb path: the given one, or the thread's (selected by default). */
export function useAgentPath(thread: string | null | undefined): Crumb[] {
  const ts = useThreads().data as ListThread[] | undefined;
  const names = useProjectNames();
  const [sel] = useSelectedThread(thread && thread !== "selected" ? thread : null);
  return useMemo(() => agentPath((ts ?? []).find((t) => t.id === sel), ts ?? [], names), [ts, sel, names]);
}

/** The status bar's live items for the selected thread: its project's agents, branch and folder. */
export function useLiveStatus(): StatusItem[] {
  const ts = useThreads().data as ListThread[] | undefined;
  const projects = useProjects().data;
  const { byId } = useProjectRollup();
  const [sel] = useSelectedThread();
  const t = (ts ?? []).find((x) => x.id === sel);
  const out: StatusItem[] = [];
  const r = t?.project ? byId[t.project] : undefined;
  if (r) out.push({ kind: "agent", label: `${r.name} · ${r.working} thread${r.working === 1 ? "" : "s"} working`, status: r.working ? "working" : "idle" });
  if (t?.branch) out.push({ kind: "branch", label: t.branch });
  const dir = (projects?.find((p) => p.id === t?.project) as { dir?: string } | undefined)?.dir;
  if (dir) out.push({ kind: "path", label: `watching ${dir}` });
  if (r?.waiting) out.push({ kind: "needs", label: `${r.waiting} waiting` });
  return out;
}

/** Re-exported for the registry: the threads' statuses as option rows. */
export function useThreadOptions(): OptionItem[] {
  const ts = useThreads().data as ListThread[] | undefined;
  const names = useProjectNames();
  return useMemo(() => (ts ?? []).filter((t) => !t.archived && threadLevel(t) !== "lead").map((t) => ({ id: t.id, label: t.title || t.id, detail: names[t.project ?? ""] ?? t.project, status: threadStatus(t) })), [ts, names]);
}

export function useWorkspaceOptions(): OptionItem[] {
  const ws = useApp((s) => s.workspaces);
  return ws.map((w) => ({ id: w.id, label: w.name, glyph: workspaceGlyph(w.name) }));
}

export function useProjectOptions(): OptionItem[] {
  const { rollups } = useProjectRollup();
  return rollups.map((r) => ({ id: r.id, label: r.name, glyph: monogram(r.name), detail: r.waiting ? `${r.waiting} waiting` : r.working ? `${r.working} working` : undefined }));
}

export const switchWorkspace = (id: string) => { if (getApp().workspaces.some((w) => w.id === id)) setApp({ active: id }); };
