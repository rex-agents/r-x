// Components and patterns from Apple's Human Interface Guidelines, built originally on React Aria
// with the theme's tokens: adaptive navigation (TabView, NavigationStack, Toolbar), modality
// (Sheet, Alert, ConfirmationDialog, ContextMenu), lists and collections, and controls. Each one
// adapts by size class (src/ds/sizeClass.tsx): compact (phone), regular (tablet) and desktop.
// No Apple assets: the project's own icons and the system font stack.

import {
  Children, useCallback, useEffect, useId, useMemo, useRef, useState,
  type CSSProperties, type KeyboardEvent as ReactKeyboardEvent, type MouseEvent as ReactMouseEvent, type PointerEvent as ReactPointerEvent, type ReactNode,
} from "react";
import {
  Button as AriaButton, Calendar, CalendarCell, CalendarGrid, Checkbox, DateInput, DatePicker as AriaDatePicker, DateSegment,
  Dialog, DialogTrigger, Disclosure, DisclosurePanel, GridList, GridListItem, Group, Heading as AriaHeading, Input, Label as AriaLabel,
  ListBox, ListBoxItem, Meter, Modal, ModalOverlay, NumberField, Popover, ProgressBar, Radio, RadioGroup, SearchField as AriaSearchField,
  Switch, Tab, TabList, TabPanel, Tabs, ToggleButton, ToggleButtonGroup, Toolbar as AriaToolbar,
  type Key, type Selection,
} from "react-aria-components";
import { parseDate } from "@internationalized/date";
import { Badge, Button, MenuButton, MenuItems, Select, type ButtonProps, type MenuEntry, type RowSlots } from "./components";
export type { RowSlots } from "./components";
import { Icon } from "./icons";
import { useSizeClass, useViewportSizeClass } from "./sizeClass";
import { orderAlertActions, parseISO, resolvePresentation, snapDetent, type AlertAction, type Detent, type Presentation } from "./higModel";
import "./hig.css";

export * from "./higModel";

type Tone = "default" | "accent" | "success" | "warning" | "danger" | "info";
export type ActionItem = { id?: string; label: string; icon?: string; tone?: "default" | "danger"; shortcut?: string; separatorBefore?: boolean; onPress?: () => void };

const toEntries = (items: ActionItem[]): (MenuEntry & { run?: () => void })[] =>
  items.map((it, i) => ({ id: it.id ?? String(i), label: it.label, icon: it.icon, tone: it.tone, shortcut: it.shortcut, separatorBefore: it.separatorBefore, run: it.onPress }));

// =============================================================================================
// Navigation
// =============================================================================================

export type TabItem = { id: string; label: string; icon?: string; badge?: string | number; content: ReactNode };

/**
 * TabView: top-level sections. Compact: a bottom tab bar (icon over label) in the safe area.
 * Regular: a floating tab bar at the top. Desktop: a sidebar (source list). `style` pins one.
 */
export function TabView({ label, tabs, selected, onChange, style = "automatic", tab, header, footer }: {
  label: string; tabs: TabItem[]; selected?: string; onChange?: (id: string) => void; style?: "automatic" | "tabBar" | "sidebar";
  /** Each tab's look (the tab keeps its selection and keys), and its events. */
  tab?: RowSlots<TabItem>;
  /** Above and below the tab list, in the sidebar layout only. */
  header?: ReactNode; footer?: ReactNode;
}) {
  const [ref, sc] = useSizeClass<HTMLDivElement>();
  const [own, setOwn] = useState(tabs[0]?.id);
  const cur = selected ?? own;
  const layout = style === "sidebar" ? (sc === "compact" ? "bottom" : "sidebar")
    : style === "tabBar" ? (sc === "compact" ? "bottom" : "top")
    : sc === "compact" ? "bottom" : sc === "regular" || sc === "tv" ? "top" : "sidebar"; // tvOS: tab bar at the top
  return (
    <div ref={ref} className="hig-tabview" data-layout={layout} data-size-class={sc}>
      <Tabs className="hig-tabs" selectedKey={cur} orientation={layout === "sidebar" ? "vertical" : "horizontal"}
        onSelectionChange={(k: Key) => { setOwn(String(k)); onChange?.(String(k)); }}>
        {wrapTabList(layout === "sidebar" ? header : undefined, layout === "sidebar" ? footer : undefined,
          <TabList aria-label={label} className="hig-tabbar material-chrome">
            {tabs.map((t, i) => (
              <Tab key={t.id} id={t.id} className="hig-tabbar-item" {...tab?.props?.(t, i)}>
                {tab?.render ? tab.render(t, i, t.id === cur) : (<>
                  {t.icon && <Icon name={t.icon} />}
                  <span className="hig-tabbar-label">{t.label}</span>
                  {t.badge !== undefined && t.badge !== "" && <span className="hig-count" aria-label={`${t.badge} new`}>{t.badge}</span>}
                </>)}
              </Tab>
            ))}
          </TabList>)}
        {tabs.map((t) => <TabPanel key={t.id} id={t.id} className="hig-tabpanel">{t.content}</TabPanel>)}
      </Tabs>
    </div>
  );
}

/** The sidebar's tab list between a header and a footer; just the list when there are neither. */
function wrapTabList(header: ReactNode, footer: ReactNode, list: ReactNode) {
  if (header == null && footer == null) return list;
  return <div className="hig-tabbar-host material-chrome">{header != null && <div className="hig-tabbar-header">{header}</div>}{list}{footer != null && <div className="hig-tabbar-footer">{footer}</div>}</div>;
}

export type BarAction = { icon: string; label: string; onPress?: () => void; menu?: ActionItem[]; shortcut?: string; prominent?: boolean };

function BarButton({ a }: { a: BarAction }) {
  if (a.menu?.length) {
    const entries = toEntries(a.menu);
    return <MenuButton label={a.label} icon={a.icon} items={entries} onAction={(id) => entries.find((e) => e.id === id)?.run?.()} />;
  }
  return a.prominent
    ? <Button size="sm" variant="primary" icon={a.icon} onPress={a.onPress} shortcut={a.shortcut}>{a.label}</Button>
    : <Button size="sm" variant="ghost" icon={a.icon} label={a.label} onPress={a.onPress} shortcut={a.shortcut} />;
}

/**
 * NavigationStack: a navigation bar over scrolling content. Compact and regular show a large
 * title that collapses into the inline title as you scroll; desktop uses an inline title in a
 * 52px toolbar. Optional back button (labelled with where it goes), actions and a search field.
 */
export function NavigationStack({ title, subtitle, titleDisplay = "automatic", back, actions, search, readable, slots, children }: {
  title: string; subtitle?: string; titleDisplay?: "automatic" | "large" | "inline";
  back?: { label: string; onPress: () => void }; actions?: BarAction[];
  search?: { placeholder?: string; value: string; onChange: (v: string) => void; onSubmit?: () => void };
  readable?: boolean; children?: ReactNode;
  /** A workspace's own parts: leading (the back button's place), title (inside the heading, so it
   *  still names the region), actions (the trailing bar buttons), search, header (under the title). */
  slots?: { leading?: ReactNode; title?: ReactNode; actions?: ReactNode; search?: ReactNode; header?: ReactNode };
}) {
  const [ref, sc] = useSizeClass<HTMLDivElement>();
  const large = titleDisplay === "large" || (titleDisplay === "automatic" && sc !== "desktop");
  const sentinel = useRef<HTMLDivElement>(null);
  const scroller = useRef<HTMLDivElement>(null);
  const [scrolled, setScrolled] = useState(false);
  useEffect(() => {
    const s = sentinel.current, root = scroller.current;
    if (!s || !root || typeof IntersectionObserver === "undefined") return;
    const io = new IntersectionObserver(([e]) => setScrolled(!e.isIntersecting), { root, threshold: 0 });
    io.observe(s);
    return () => io.disconnect();
  }, [large]);
  const headingId = useId();
  const showInline = !large || scrolled;
  return (
    <div ref={ref} className="hig-navstack" data-size-class={sc} data-large={large || undefined} data-scrolled={scrolled || undefined}>
      <header className="hig-navbar material-chrome">
        <div className="hig-navbar-lead">
          {slots?.leading !== undefined ? slots.leading : back && (
            <AriaButton className="hig-back" onPress={back.onPress} aria-label={`Back to ${back.label}`}>
              <Icon name="chevronLeft" /><span>{back.label}</span>
            </AriaButton>
          )}
        </div>
        <div className="hig-navbar-title" aria-hidden={large && !showInline ? true : undefined} data-shown={showInline || undefined}>
          {!large ? <AriaHeading level={2} id={headingId} className="hig-inline-title" aria-label={slots?.title !== undefined ? title : undefined}>{slots?.title ?? title}</AriaHeading> : <span className="hig-inline-title">{slots?.title ?? title}</span>}
          {!large && subtitle && <span className="hig-navbar-subtitle">{subtitle}</span>}
        </div>
        <div className="hig-navbar-trail">{slots?.actions !== undefined ? slots.actions : actions?.map((a, i) => <BarButton key={i} a={a} />)}</div>
      </header>
      <div ref={scroller} className="hig-navstack-scroll" role="region" aria-labelledby={headingId} tabIndex={-1}>
        {large && (
          <div className="hig-large-title-wrap">
            <AriaHeading level={2} id={headingId} className="hig-large-title" aria-label={slots?.title !== undefined ? title : undefined}>{slots?.title ?? title}</AriaHeading>
            {subtitle && <p className="hig-large-subtitle">{subtitle}</p>}
          </div>
        )}
        <div ref={sentinel} className="hig-sentinel" aria-hidden="true" />
        {slots?.header !== undefined && <div className="hig-navstack-header">{slots.header}</div>}
        {slots?.search !== undefined ? <div className="hig-navstack-search">{slots.search}</div> : search && <div className="hig-navstack-search"><SearchField label={`Search ${title}`} {...search} /></div>}
        <div className="hig-navstack-body" data-readable={readable || undefined}>{children}</div>
      </div>
    </div>
  );
}

/**
 * Toolbar: grouped actions with roving arrow-key focus. Top: a bar above content (a Mac window
 * toolbar on desktop). Compact and `placement: "bottom"`: a bottom bar; past 4 items the rest go
 * into a More menu.
 */
export function Toolbar({ label, items, placement = "automatic", leading, actions, trailing, children }: {
  label: string; items: BarAction[]; placement?: "automatic" | "top" | "bottom"; children?: ReactNode;
  /** A workspace's own bar: leading and trailing ends, and actions in place of the items' buttons
   *  (the items then all go in the More menu). They join the bar's arrow-key focus. */
  leading?: ReactNode; actions?: ReactNode; trailing?: ReactNode;
}) {
  const [ref, sc] = useSizeClass<HTMLDivElement>();
  const bottom = placement === "bottom" || (placement === "automatic" && sc === "compact");
  const max = bottom ? 4 : 8;
  // The prominent action always stays on the bar; the rest overflow into More, in order.
  const ordered = [...items.filter((a) => a.prominent), ...items.filter((a) => !a.prominent)];
  const own = actions !== undefined;
  const shown = own ? [] : items.length > max ? ordered.slice(0, max - 1) : items;
  const rest = own ? ordered : items.length > max ? ordered.slice(max - 1) : [];
  const bar = (
    <AriaToolbar aria-label={label} className="hig-toolbar material-chrome" data-placement={bottom ? "bottom" : "top"}>
      {leading}
      {own ? actions : shown.map((a, i) => <BarButton key={i} a={a} />)}
      {rest.length > 0 && <BarButton a={{ icon: "ellipsisCircle", label: "More", menu: rest.map((r) => ({ label: r.label, icon: r.icon, onPress: r.onPress })) }} />}
      {trailing}
    </AriaToolbar>
  );
  return (
    <div ref={ref} className="hig-toolbar-host" data-size-class={sc} data-placement={bottom ? "bottom" : "top"}>
      {!bottom && bar}
      {children !== undefined && <div className="hig-toolbar-content">{children}</div>}
      {bottom && bar}
    </div>
  );
}

/** A search field: magnifier, placeholder, a clear button, Escape clears. */
export function SearchField({ label, placeholder, value, onChange, onSubmit }: {
  label: string; placeholder?: string; value: string; onChange: (v: string) => void; onSubmit?: () => void;
}) {
  return (
    <AriaSearchField className="hig-search" aria-label={label} value={value} onChange={onChange} onSubmit={onSubmit}>
      <Icon name="search" className="hig-search-glass" />
      <Input className="hig-search-input" placeholder={placeholder ?? "Search"} />
      {value && <AriaButton className="hig-search-clear" aria-label="Clear search"><Icon name="close" /></AriaButton>}
    </AriaSearchField>
  );
}

// =============================================================================================
// Modality
// =============================================================================================

/** A workspace's own parts of a modal: what presents it, its header, its buttons and a footer. */
export type ModalSlots = { trigger?: ReactNode; header?: ReactNode; body?: ReactNode; actions?: ReactNode; footer?: ReactNode };

/** The trigger a workspace drew: its elements inside a plain pressable, so the dialog still opens
 *  from it (and returns focus to it). Put no buttons in it. */
function SlotTrigger({ children }: { children: ReactNode }) {
  return <AriaButton className="hig-slot-trigger">{children}</AriaButton>;
}

/** Closes the dialog after any button in it is pressed: a workspace's own action buttons keep
 *  an alert's behaviour (the action runs, then it goes away). */
const closeOnButton = (close: () => void) => (e: ReactMouseEvent) => { if ((e.target as HTMLElement).closest("button,[role=button]")) close(); };

function SheetBody({ title, close, detents, slots, children }: { title: string; close: () => void; detents: Detent[]; slots?: ModalSlots; children?: ReactNode }) {
  const [detent, setDetent] = useState<Detent>(detents[0] ?? "large");
  const [drag, setDrag] = useState<number | null>(null);
  const start = useRef<{ y: number; h: number } | null>(null);
  const frac = { medium: 0.5, large: 0.92 }[detent];
  const onDown = (e: ReactPointerEvent<HTMLElement>) => {
    e.currentTarget.setPointerCapture(e.pointerId);
    start.current = { y: e.clientY, h: frac * window.innerHeight };
  };
  const onMove = (e: ReactPointerEvent<HTMLElement>) => {
    if (!start.current) return;
    setDrag(Math.max(0, Math.min(window.innerHeight * 0.96, start.current.h - (e.clientY - start.current.y))));
  };
  const onUp = () => {
    if (start.current && drag !== null) {
      const to = snapDetent(drag / window.innerHeight, detents);
      if (to === "dismiss") close(); else setDetent(to);
    }
    start.current = null;
    setDrag(null);
  };
  const canGrow = detents.includes("large") && detent === "medium";
  const style: CSSProperties = { height: drag !== null ? drag : `${frac * 100}dvh` };
  return (
    <div className="hig-sheet-body" style={style} data-dragging={drag !== null || undefined}>
      {detents.length > 1 ? (
        <button type="button" className="hig-grabber" aria-label={canGrow ? "Expand sheet" : "Shrink sheet"}
          onClick={() => setDetent(canGrow ? "large" : "medium")}
          onPointerDown={onDown} onPointerMove={onMove} onPointerUp={onUp} onPointerCancel={onUp}><span /></button>
      ) : <div className="hig-grabber" aria-hidden="true" onPointerDown={onDown} onPointerMove={onMove} onPointerUp={onUp} onPointerCancel={onUp}><span /></div>}
      <SheetHeader title={title} close={close} slots={slots} />
      <SheetContent slots={slots}>{children}</SheetContent>
    </div>
  );
}

function SheetHeader({ title, close, slots }: { title: string; close: () => void; slots?: ModalSlots }) {
  return (
    <div className="hig-sheet-header">
      <AriaHeading slot="title" level={2} className="hig-sheet-title">{slots?.header ?? title}</AriaHeading>
      {slots?.actions !== undefined && <div className="hig-sheet-actions">{slots.actions}</div>}
      <Button size="sm" variant="ghost" icon="close" label="Close" onPress={close} />
    </div>
  );
}

function SheetContent({ slots, children }: { slots?: ModalSlots; children?: ReactNode }) {
  return (<>
    <div className="hig-sheet-content">{children}</div>
    {slots?.footer !== undefined && <div className="hig-sheet-footer">{slots.footer}</div>}
  </>);
}

/**
 * Sheet: a trigger button that presents content modally. `automatic` adapts: a bottom sheet with
 * detents on compact (drag the grabber, or press it), a centered form sheet on regular, a popover
 * anchored to the trigger on desktop. `fullScreen` covers everything.
 */
export function Sheet({ trigger, title, presentation = "automatic", detents = ["medium", "large"], isOpen, onOpenChange, slots, children }: {
  trigger: ButtonProps & { children?: ReactNode }; title: string; presentation?: Presentation; detents?: Detent[];
  isOpen?: boolean; onOpenChange?: (open: boolean) => void; children?: ReactNode;
  /** trigger, header (the title's place), actions (beside Close), footer (under the content). */
  slots?: ModalSlots;
}) {
  const sc = useViewportSizeClass();
  const kind = resolvePresentation(presentation, sc);
  const [own, setOwn] = useState(false);
  const open = isOpen ?? own;
  const set = (o: boolean) => { setOwn(o); onOpenChange?.(o); };
  return (
    <DialogTrigger isOpen={open} onOpenChange={set}>
      {slots?.trigger !== undefined ? <SlotTrigger>{slots.trigger}</SlotTrigger> : <Button {...trigger} />}
      {kind === "popover" ? (
        <Popover className="hig-popover material-thick" offset={8} placement="bottom">
          <Dialog className="hig-popover-dialog" aria-label={title}>
            <SheetHeader title={title} close={() => set(false)} slots={slots} />
            <SheetContent slots={slots}>{children}</SheetContent>
          </Dialog>
        </Popover>
      ) : (
        <ModalOverlay className="hig-modal-overlay" data-kind={kind} isDismissable={kind !== "fullScreen"}>
          <Modal className="hig-modal" data-kind={kind}>
            <Dialog className="hig-modal-dialog" aria-label={title}>
              {kind === "sheet"
                ? <SheetBody title={title} close={() => set(false)} detents={detents} slots={slots}>{children}</SheetBody>
                : (<><SheetHeader title={title} close={() => set(false)} slots={slots} /><SheetContent slots={slots}>{children}</SheetContent></>)}
            </Dialog>
          </Modal>
        </ModalOverlay>
      )}
    </DialogTrigger>
  );
}

/**
 * Alert: a short, important message with 1-3 buttons. Escape or the cancel button dismisses.
 * Two buttons sit side by side; three stack (compact). Desktop: right-aligned, default trailing.
 */
export function Alert({ trigger, title, message, actions, slots }: {
  trigger: ButtonProps & { children?: ReactNode }; title: string; message?: string; actions: AlertAction[];
  /** trigger; header (title and message); body (under them); actions (the buttons: pressing one
   *  closes the alert); footer (under the buttons). */
  slots?: ModalSlots;
}) {
  const sc = useViewportSizeClass();
  const [open, setOpen] = useState(false);
  const acts = orderAlertActions(actions.length ? actions : [{ label: "OK" }], sc);
  const stacked = sc === "tv" || (sc !== "desktop" && acts.length > 2); // tvOS stacks alert buttons
  return (
    <DialogTrigger isOpen={open} onOpenChange={setOpen}>
      {slots?.trigger !== undefined ? <SlotTrigger>{slots.trigger}</SlotTrigger> : <Button {...trigger} />}
      <ModalOverlay className="hig-modal-overlay" data-kind="alert" isKeyboardDismissDisabled={false}>
        <Modal className="hig-alert material-thick" data-size-class={sc}>
          <Dialog role="alertdialog" className="hig-alert-dialog" aria-label={slots?.header !== undefined ? title : undefined}>
            <div className="hig-alert-text">
              {slots?.header !== undefined ? slots.header : (<>
                <AriaHeading slot="title" level={2} className="hig-alert-title">{title}</AriaHeading>
                {message && <p className="hig-alert-message">{message}</p>}
              </>)}
              {slots?.body}
            </div>
            {slots?.actions !== undefined ? <div className="hig-alert-actions" data-own onClick={closeOnButton(() => setOpen(false))}>{slots.actions}</div>
            : <div className="hig-alert-actions" data-stacked={stacked || undefined} data-count={acts.length}>
              {acts.map((a, i) => (
                <AriaButton key={i} className="hig-alert-button" data-role={a.role ?? "default"}
                  autoFocus={a.role !== "cancel" && a.role !== "destructive" && i === acts.length - 1 ? true : undefined}
                  onPress={() => { setOpen(false); a.onPress?.(); }}>{a.label}</AriaButton>
              ))}
            </div>}
            {slots?.footer !== undefined && <div className="hig-alert-footer" onClick={closeOnButton(() => setOpen(false))}>{slots.footer}</div>}
          </Dialog>
        </Modal>
      </ModalOverlay>
    </DialogTrigger>
  );
}

/**
 * ConfirmationDialog (action sheet): choices about an action the person started. Compact: a
 * sheet of buttons from the bottom with a separate Cancel. Regular and desktop: a popover from
 * the trigger (Escape or a click outside cancels).
 */
export function ConfirmationDialog({ trigger, title, message, actions, cancelLabel = "Cancel", slots }: {
  trigger: ButtonProps & { children?: ReactNode }; title?: string; message?: string; actions: AlertAction[]; cancelLabel?: string;
  /** trigger; header (title and message); body (under them); actions (the choices: pressing a
   *  button closes it); footer (the Cancel button's place on phones, under the choices elsewhere). */
  slots?: ModalSlots;
}) {
  const sc = useViewportSizeClass();
  const [open, setOpen] = useState(false);
  const choices = actions.filter((a) => a.role !== "cancel");
  const close = closeOnButton(() => setOpen(false));
  const head = slots?.header !== undefined || slots?.body !== undefined ? (
    <div className="hig-action-head">{slots.header !== undefined ? slots.header : (<>
      {title && <AriaHeading slot="title" level={2} className="hig-action-title">{title}</AriaHeading>}
      {message && <p className="hig-action-message">{message}</p>}
    </>)}{slots.body}</div>
  ) : (title || message) && (
    <div className="hig-action-head">
      {title && <AriaHeading slot="title" level={2} className="hig-action-title">{title}</AriaHeading>}
      {message && <p className="hig-action-message">{message}</p>}
    </div>
  );
  const buttons = slots?.actions !== undefined ? <div className="hig-action-own" onClick={close}>{slots.actions}</div> : choices.map((a, i) => (
    <AriaButton key={i} className="hig-action-button" data-role={a.role ?? "default"} onPress={() => { setOpen(false); a.onPress?.(); }}>{a.label}</AriaButton>
  ));
  const footer = slots?.footer !== undefined && <div className="hig-action-footer" onClick={close}>{slots.footer}</div>;
  return (
    <DialogTrigger isOpen={open} onOpenChange={setOpen}>
      {slots?.trigger !== undefined ? <SlotTrigger>{slots.trigger}</SlotTrigger> : <Button {...trigger} />}
      {sc === "compact" || sc === "tv" ? (
        <ModalOverlay className="hig-modal-overlay" data-kind="actionSheet" data-size-class={sc} isDismissable>
          <Modal className="hig-action-sheet">
            <Dialog className="hig-action-dialog" aria-label={title ?? "Choose an action"}>
              <div className="hig-action-group material-thick">{head}{buttons}</div>
              {footer || <AriaButton className="hig-action-button hig-action-cancel material-thick" data-role="cancel" onPress={() => setOpen(false)}>{cancelLabel}</AriaButton>}
            </Dialog>
          </Modal>
        </ModalOverlay>
      ) : (
        <Popover className="hig-popover material-thick" offset={8}>
          <Dialog className="hig-action-dialog" aria-label={title ?? "Choose an action"}>
            <div className="hig-action-group">{head}{buttons}</div>
            {footer}
          </Dialog>
        </Popover>
      )}
    </DialogTrigger>
  );
}

/**
 * ContextMenu: right-click, long-press (touch), Shift+F10 or the Menu key on the wrapped content
 * opens a menu at that point. Put the same actions somewhere visible too; menus are a shortcut.
 */
export function ContextMenu({ label, items, menu, children }: {
  label: string; items: ActionItem[]; children?: ReactNode;
  /** A workspace's own menu content in place of the items' menu (pressing a button in it closes it). */
  menu?: ReactNode;
}) {
  const [at, setAt] = useState<{ x: number; y: number } | null>(null);
  const anchor = useRef<HTMLSpanElement>(null);
  const host = useRef<HTMLDivElement>(null);
  const press = useRef<number | null>(null);
  const entries = useMemo(() => toEntries(items), [items]);
  const openAt = (x: number, y: number) => {
    const r = host.current!.getBoundingClientRect();
    setAt({ x: x - r.left, y: y - r.top });
  };
  const cancelPress = () => { if (press.current) { clearTimeout(press.current); press.current = null; } };
  return (
    <div ref={host} className="hig-context" aria-haspopup="menu" aria-description={`${label}: right-click, long-press or Shift+F10 for actions`}
      onContextMenu={(e) => { e.preventDefault(); openAt(e.clientX, e.clientY); }}
      onPointerDown={(e) => { if (e.pointerType === "touch") { const { clientX: x, clientY: y } = e; press.current = window.setTimeout(() => openAt(x, y), 500); } }}
      onPointerUp={cancelPress} onPointerCancel={cancelPress} onPointerMove={(e) => { if (e.pointerType === "touch" && Math.abs(e.movementX) + Math.abs(e.movementY) > 4) cancelPress(); }}
      onKeyDown={(e: ReactKeyboardEvent<HTMLDivElement>) => {
        if (e.key === "ContextMenu" || (e.key === "F10" && e.shiftKey)) {
          e.preventDefault();
          const r = (document.activeElement as HTMLElement | null)?.getBoundingClientRect() ?? host.current!.getBoundingClientRect();
          openAt(r.left + 12, r.bottom);
        }
      }}>
      {children}
      <span ref={anchor} className="hig-context-anchor" style={{ left: at?.x ?? 0, top: at?.y ?? 0 }} aria-hidden="true" />
      <Popover className="ds-popover ds-menu-popover" triggerRef={anchor} isOpen={!!at} onOpenChange={(o) => { if (!o) setAt(null); }} placement="bottom start" offset={2}>
        {menu !== undefined
          ? <Dialog className="ds-menu hig-context-own" aria-label={label} onClick={closeOnButton(() => setAt(null))}>{menu}</Dialog>
          : <MenuItems label={label} items={entries} onAction={(id) => { setAt(null); entries.find((x) => x.id === id)?.run?.(); }} />}
      </Popover>
    </div>
  );
}

// =============================================================================================
// Lists and collections
// =============================================================================================

/** ListSection: a group of rows with a header and footer. insetGrouped = rounded cards on a grouped background. */
export function ListSection({ header, footer, style = "insetGrouped", slots, children }: {
  header?: string; footer?: string; style?: "insetGrouped" | "plain" | "sidebar"; children?: ReactNode;
  /** A workspace's own header and footer (the header still names the section). */
  slots?: { header?: ReactNode; footer?: ReactNode };
}) {
  const [ref, sc] = useSizeClass<HTMLElement>();
  const id = useId();
  const head = slots?.header !== undefined;
  return (
    <section ref={ref} className="hig-section" data-style={style} data-size-class={sc} aria-labelledby={header || head ? id : undefined}>
      {head ? <div id={id} className="hig-section-header" data-own>{slots.header}</div> : header && <h3 id={id} className="hig-section-header">{header}</h3>}
      <ul className="hig-rows" role="list">{Children.map(children, (c) => (c == null || c === false ? null : <li className="hig-row-li">{c}</li>))}</ul>
      {slots?.footer !== undefined ? <div className="hig-section-footer" data-own>{slots.footer}</div> : footer && <p className="hig-section-footer">{footer}</p>}
    </section>
  );
}

export type SwipeAction = { label: string; icon?: string; tone?: "default" | "danger" | "accent" | "warning"; onPress?: () => void };

/**
 * ListRow: icon, title and subtitle, a trailing value, and an accessory (disclosure chevron,
 * checkmark, badge). Swipe actions: drag left on touch; hover or focus shows them on desktop; the
 * same actions are in the row's context menu, so every input reaches them.
 */
export type RowParts = { leading?: ReactNode; title?: ReactNode; subtitle?: ReactNode; trailing?: ReactNode; accessory?: ReactNode; actions?: ReactNode };

export function ListRow({ title, subtitle, icon, iconTone, value, accessory = "none", badge, selected, onPress, swipeActions, slots }: {
  title: string; subtitle?: string; icon?: string; iconTone?: Tone; value?: string;
  accessory?: "none" | "disclosure" | "checkmark" | "badge"; badge?: string | number; selected?: boolean;
  onPress?: () => void; swipeActions?: SwipeAction[];
  /** A workspace's own parts: leading (the icon's place), title, subtitle, trailing (the value's),
   *  accessory, actions (the swipe actions' buttons). The row keeps its press and swipe. */
  slots?: RowParts;
}) {
  const [dx, setDx] = useState(0);
  const start = useRef<{ x: number; y: number; dx: number; horizontal?: boolean } | null>(null);
  const acts = swipeActions ?? [];
  const ownActs = slots?.actions !== undefined;
  // A workspace's own actions are as wide as two of ours.
  const reveal = ownActs ? 152 : acts.length * 76;
  const sub = slots?.subtitle !== undefined ? slots.subtitle : subtitle;
  const body = (
    <>
      {slots?.leading !== undefined ? <span className="hig-row-lead" aria-hidden="true">{slots.leading}</span>
        : icon && <span className="hig-row-icon" data-tone={iconTone ?? "accent"} aria-hidden="true"><Icon name={icon} /></span>}
      <span className="hig-row-text">
        <span className="hig-row-title">{slots?.title ?? title}</span>
        {sub && <span className="hig-row-subtitle">{sub}</span>}
      </span>
      {slots?.trailing !== undefined ? <span className="hig-row-value">{slots.trailing}</span> : value && <span className="hig-row-value">{value}</span>}
      {slots?.accessory !== undefined ? slots.accessory : (<>
        {accessory === "badge" && badge !== undefined && <span className="hig-count">{badge}</span>}
        {accessory === "checkmark" && selected && <Icon name="check" className="hig-row-check" aria-hidden="true" />}
        {accessory === "disclosure" && <Icon name="chevronRight" className="hig-row-chevron" aria-hidden="true" />}
      </>)}
    </>
  );
  const row = onPress
    ? <AriaButton className="hig-row" onPress={() => { if (dx) { setDx(0); return; } onPress(); }} aria-current={selected ? "true" : undefined}
        aria-label={accessory === "checkmark" || slots?.title !== undefined ? `${title}${accessory === "checkmark" && selected ? ", selected" : ""}` : undefined}>{body}</AriaButton>
    : <div className="hig-row" data-static>{body}</div>;
  if (!acts.length && !ownActs) return row;
  const onDown = (e: ReactPointerEvent<HTMLDivElement>) => { if (e.pointerType === "touch") start.current = { x: e.clientX, y: e.clientY, dx }; };
  const onMove = (e: ReactPointerEvent<HTMLDivElement>) => {
    const s = start.current;
    if (!s) return;
    const mx = e.clientX - s.x, my = e.clientY - s.y;
    if (s.horizontal === undefined && Math.abs(mx) + Math.abs(my) > 8) s.horizontal = Math.abs(mx) > Math.abs(my);
    if (s.horizontal) setDx(Math.max(-reveal - 24, Math.min(0, s.dx + mx)));
  };
  const onUp = () => { if (start.current?.horizontal) setDx((d) => (d < -reveal / 2 ? -reveal : 0)); start.current = null; };
  const swipe = (
    <div className="hig-swipe" onPointerDown={onDown} onPointerMove={onMove} onPointerUp={onUp} onPointerCancel={onUp} data-open={dx < 0 || undefined}>
      {ownActs
        ? <div className="hig-swipe-actions" role="group" aria-label={`${title} actions`} onClick={() => setDx(0)}>{slots.actions}</div>
        : <div className="hig-swipe-actions" role="group" aria-label={`${title} actions`}>
          {acts.map((a, i) => (
            <AriaButton key={i} className="hig-swipe-action" data-tone={a.tone ?? "default"} onPress={() => { setDx(0); a.onPress?.(); }}>
              {a.icon && <Icon name={a.icon} />}<span>{a.label}</span>
            </AriaButton>
          ))}
        </div>}
      <div className="hig-swipe-row" style={{ transform: dx ? `translateX(${dx}px)` : undefined }} data-dragging={start.current?.horizontal || undefined}>{row}</div>
    </div>
  );
  // The context menu has the same actions, when they are ours to list.
  if (!acts.length) return swipe;
  return <ContextMenu label={`${title} actions`} items={acts.map((a) => ({ label: a.label, icon: a.icon, tone: a.tone === "danger" ? "danger" : "default", onPress: a.onPress }))}>{swipe}</ContextMenu>;
}

export type CollectionItem = { id: string; title: string; subtitle?: string; icon?: string; tone?: Tone };

/** Collection: a grid of tiles with arrow-key navigation in two dimensions and optional selection. */
export function Collection({ label, items, minItemWidth = 150, selectionMode = "none", selected, onSelectionChange, onAction, item, empty }: {
  label: string; items: CollectionItem[]; minItemWidth?: number; selectionMode?: "none" | "single" | "multiple";
  selected?: string[]; onSelectionChange?: (ids: string[]) => void; onAction?: (id: string) => void;
  /** Each tile's look (inside the tile, which keeps its keys and selection) and its events. */
  item?: RowSlots<CollectionItem>;
  /** What shows when there are no items. */
  empty?: ReactNode;
}) {
  const [ref, sc] = useSizeClass<HTMLDivElement>();
  const min = sc === "compact" ? Math.min(minItemWidth, 140) : minItemWidth;
  return (
    <div ref={ref} data-size-class={sc}>
      <GridList aria-label={label} layout="grid" items={items} className="hig-collection" style={{ gridTemplateColumns: `repeat(auto-fill, minmax(${min}px, 1fr))` }}
        selectionMode={selectionMode} selectedKeys={selected} onSelectionChange={(k: Selection) => onSelectionChange?.(k === "all" ? items.map((i) => i.id) : [...k].map(String))}
        onAction={onAction ? (k) => onAction(String(k)) : undefined}
        renderEmptyState={empty !== undefined ? () => <div className="hig-collection-empty">{empty}</div> : undefined}>
        {(it) => {
          const i = items.indexOf(it);
          return (
            <GridListItem id={it.id} textValue={it.title} className="hig-tile" data-own={item?.render ? true : undefined} {...item?.props?.(it, i)}>
              {item?.render ? item.render(it, i, !!selected?.includes(it.id)) : (<>
                <span className="hig-tile-art" data-tone={it.tone ?? "accent"} aria-hidden="true"><Icon name={it.icon ?? "grid"} /></span>
                <span className="hig-tile-title">{it.title}</span>
                {it.subtitle && <span className="hig-tile-subtitle">{it.subtitle}</span>}
              </>)}
              {selectionMode !== "none" && <span className="hig-tile-check" aria-hidden="true"><Icon name="check" /></span>}
            </GridListItem>
          );
        }}
      </GridList>
    </div>
  );
}

// =============================================================================================
// Controls
// =============================================================================================

export type Option = { id: string; label: string };

/** SegmentedControl: 2-5 mutually exclusive choices. */
export function SegmentedControl({ label, options, value, onChange, fill, option }: {
  label: string; options: Option[]; value?: string; onChange: (id: string) => void; fill?: boolean;
  /** Each segment's content and its events. */
  option?: RowSlots<Option>;
}) {
  return (
    <ToggleButtonGroup aria-label={label} className="ds-segmented hig-segmented" data-fill={fill || undefined} selectionMode="single" disallowEmptySelection
      selectedKeys={value ? [value] : []} onSelectionChange={(k) => { const v = [...k][0]; if (v != null) onChange(String(v)); }}>
      {options.map((o, i) => <ToggleButton key={o.id} id={o.id} className="ds-segment" aria-label={option?.render ? o.label : undefined} {...option?.props?.(o, i)}>{option?.render ? option.render(o, i, o.id === value) : o.label}</ToggleButton>)}
    </ToggleButtonGroup>
  );
}

/** Toggle: a switch, or a checkbox (automatic: checkbox on desktop, switch elsewhere, as on the Mac). */
export function Toggle({ label, description, value, onChange, style = "automatic" }: {
  label: string; description?: string; value: boolean; onChange: (v: boolean) => void; style?: "automatic" | "switch" | "checkbox";
}) {
  // A platform convention, so it follows the window (Mac vs iPhone/iPad), not the column it sits in.
  const sc = useViewportSizeClass();
  const kind = style === "automatic" ? (sc === "desktop" ? "checkbox" : "switch") : style;
  const text = <span className="hig-toggle-text"><span>{label}</span>{description && <span className="hig-toggle-desc">{description}</span>}</span>;
  return (
    <div className="hig-toggle-host">
      {kind === "switch"
        ? <Switch className="hig-switch" isSelected={value} onChange={onChange}>{text}<span className="hig-switch-track" aria-hidden="true" /></Switch>
        : <Checkbox className="hig-checkbox" isSelected={value} onChange={onChange}><span className="hig-checkbox-box" aria-hidden="true"><Icon name="check" /></span>{text}</Checkbox>}
    </div>
  );
}

/** Stepper: − and + around a value; arrow keys, Page Up/Down and typing work too. */
export function Stepper({ label, value, onChange, min, max, step = 1, format }: {
  label: string; value: number; onChange: (v: number) => void; min?: number; max?: number; step?: number; format?: Intl.NumberFormatOptions;
}) {
  return (
    <NumberField className="hig-stepper" value={value} onChange={(v) => Number.isFinite(v) && onChange(v)} minValue={min} maxValue={max} step={step} formatOptions={format}>
      <AriaLabel className="hig-stepper-label">{label}</AriaLabel>
      <Group className="hig-stepper-group">
        <Input className="hig-stepper-input" />
        <span className="hig-stepper-buttons">
          <AriaButton slot="decrement" className="hig-stepper-button"><Icon name="minus" /></AriaButton>
          <span className="hig-stepper-sep" aria-hidden="true" />
          <AriaButton slot="increment" className="hig-stepper-button"><Icon name="plus" /></AriaButton>
        </span>
      </Group>
    </NumberField>
  );
}

/** Picker: menu (pop-up button), inline (a checked list), or wheel (a scroll-snapping drum). */
export function Picker({ label, options, value, onChange, style = "menu", option }: {
  label: string; options: Option[]; value?: string; onChange: (id: string) => void; style?: "menu" | "inline" | "wheel";
  /** Each option's content (in the list, the wheel or the pop-up's menu) and its events. */
  option?: RowSlots<Option>;
}) {
  if (style === "inline") {
    return (
      <RadioGroup className="hig-inline-picker" value={value ?? null} onChange={onChange} aria-label={label}>
        <AriaLabel className="hig-section-header">{label}</AriaLabel>
        <div className="hig-rows hig-inline-rows">
          {options.map((o, i) => (
            <Radio key={o.id} value={o.id} className="hig-row hig-radio-row" aria-label={option?.render ? o.label : undefined} {...option?.props?.(o, i)}>
              <span className="hig-row-text">{option?.render ? option.render(o, i, o.id === value) : <span className="hig-row-title">{o.label}</span>}</span>
              <Icon name="check" className="hig-row-check" aria-hidden="true" />
            </Radio>
          ))}
        </div>
      </RadioGroup>
    );
  }
  if (style === "wheel") return <WheelPicker label={label} options={options} value={value} onChange={onChange} option={option} />;
  return <Select label={label} value={value ?? ""} onChange={onChange} options={options} option={option} />;
}

function WheelPicker({ label, options, value, onChange, option }: { label: string; options: Option[]; value?: string; onChange: (id: string) => void; option?: RowSlots<Option> }) {
  const ref = useRef<HTMLDivElement>(null);
  const settle = useRef<number | null>(null);
  // Center the selected option when the value changes from outside.
  useEffect(() => {
    // Scroll only the wheel itself (scrollIntoView would scroll every ancestor too).
    const box = ref.current, el = box?.querySelector<HTMLElement>(`[data-key="${CSS.escape(value ?? "")}"]`);
    if (box && el) box.scrollTop = el.offsetTop - box.clientHeight / 2 + el.offsetHeight / 2;
  }, [value]);
  const onScroll = useCallback(() => {
    if (settle.current) clearTimeout(settle.current);
    settle.current = window.setTimeout(() => {
      const box = ref.current;
      if (!box) return;
      const mid = box.getBoundingClientRect().top + box.clientHeight / 2;
      let best: HTMLElement | null = null, d = Infinity;
      box.querySelectorAll<HTMLElement>("[data-key]").forEach((el) => { const r = el.getBoundingClientRect(); const dd = Math.abs(r.top + r.height / 2 - mid); if (dd < d) { d = dd; best = el; } });
      const k = (best as HTMLElement | null)?.dataset.key;
      if (k && k !== value) onChange(k);
    }, 120);
  }, [onChange, value]);
  return (
    <div className="hig-wheel">
      <span className="ds-label">{label}</span>
      <div className="hig-wheel-frame">
        <div className="hig-wheel-band" aria-hidden="true" />
        <div ref={ref} className="hig-wheel-scroll" onScroll={onScroll}>
          <ListBox aria-label={label} className="hig-wheel-list" selectionMode="single" disallowEmptySelection selectedKeys={value ? [value] : []}
            onSelectionChange={(k) => { const v = [...(k as Set<Key>)][0]; if (v != null) onChange(String(v)); }}>
            {options.map((o, i) => <ListBoxItem key={o.id} id={o.id} data-key={o.id} className="hig-wheel-item" textValue={o.label} {...option?.props?.(o, i)}>{option?.render ? option.render(o, i, o.id === value) : o.label}</ListBoxItem>)}
          </ListBox>
        </div>
      </div>
    </div>
  );
}

/** DatePicker: compact = a field with a calendar popover; graphical = an inline calendar. Value is ISO. */
export function DatePicker({ label, value, onChange, granularity = "day", style = "compact" }: {
  label: string; value?: string; onChange: (iso: string) => void; granularity?: "day" | "minute"; style?: "compact" | "graphical";
}) {
  const withTime = granularity === "minute";
  const v = parseISO(value, withTime);
  const cal = (
    <Calendar className="hig-calendar" aria-label={label} value={v ? (("hour" in v) ? parseDate(v.toString().slice(0, 10)) : v) : null}
      onChange={(d) => onChange(withTime && v && "hour" in v ? `${d.toString()}T${v.toString().slice(11, 16)}` : withTime ? `${d.toString()}T09:00` : d.toString())}>
      <header className="hig-calendar-head">
        <AriaButton slot="previous" className="hig-calendar-nav" aria-label="Previous month"><Icon name="chevronLeft" /></AriaButton>
        <AriaHeading className="hig-calendar-title" />
        <AriaButton slot="next" className="hig-calendar-nav" aria-label="Next month"><Icon name="chevronRight" /></AriaButton>
      </header>
      <CalendarGrid className="hig-calendar-grid">{(date) => <CalendarCell date={date} className="hig-calendar-cell" />}</CalendarGrid>
    </Calendar>
  );
  if (style === "graphical") return <div className="hig-date-graphical"><span className="ds-label">{label}</span>{cal}</div>;
  return (
    <AriaDatePicker className="hig-datepicker" value={v} granularity={granularity} onChange={(d) => d && onChange(d.toString().slice(0, withTime ? 16 : 10))}>
      <AriaLabel className="ds-label">{label}</AriaLabel>
      <Group className="hig-date-group">
        <DateInput className="hig-date-input">{(seg) => <DateSegment segment={seg} className="hig-date-seg" />}</DateInput>
        <AriaButton className="hig-date-button" aria-label="Show calendar"><Icon name="calendar" /></AriaButton>
      </Group>
      <Popover className="hig-popover material-thick" offset={6}><Dialog className="hig-popover-dialog" aria-label={label}>{cal}</Dialog></Popover>
    </AriaDatePicker>
  );
}

/** Progress: linear or circular, determinate (value of total) or indeterminate (no value); activity is a spinner. */
export function Progress({ label, value, total = 1, style = "linear", showLabel = true }: {
  label: string; value?: number; total?: number; style?: "linear" | "circular" | "activity"; showLabel?: boolean;
}) {
  const indeterminate = value === undefined || style === "activity";
  return (
    <ProgressBar className="hig-progress" data-style={style} aria-label={showLabel ? undefined : label}
      value={indeterminate ? undefined : value} maxValue={total} isIndeterminate={indeterminate}>
      {({ percentage, valueText }) => (<>
        {showLabel && <span className="hig-progress-label"><span>{label}</span>{!indeterminate && style === "linear" && <span className="hig-progress-value">{valueText}</span>}</span>}
        {style === "linear" && <span className="hig-progress-track"><span className="hig-progress-fill" style={indeterminate ? undefined : { width: `${percentage}%` }} data-indeterminate={indeterminate || undefined} /></span>}
        {style !== "linear" && (
          <svg className="hig-ring" viewBox="0 0 36 36" aria-hidden="true" data-indeterminate={indeterminate || undefined} data-style={style}>
            <circle cx="18" cy="18" r="15" className="hig-ring-track" />
            <circle cx="18" cy="18" r="15" className="hig-ring-fill" pathLength={100} strokeDasharray={`${indeterminate ? 28 : percentage ?? 0} 100`} />
          </svg>
        )}
      </>)}
    </ProgressBar>
  );
}

/** Gauge: a value within a range, circular (with the value in the middle) or linear, with min/max labels. */
export function Gauge({ label, value, min = 0, max = 100, style = "circular", tone, unit, minLabel, maxLabel }: {
  label: string; value: number; min?: number; max?: number; style?: "circular" | "linear"; tone?: Tone; unit?: string; minLabel?: string; maxLabel?: string;
}) {
  return (
    <Meter className="hig-gauge" data-style={style} data-tone={tone} value={value} minValue={min} maxValue={max}
      valueLabel={`${value}${unit ?? ""}`}>
      {({ percentage }) => (<>
        {style === "circular" ? (
          <span className="hig-gauge-dial">
            <svg viewBox="0 0 36 36" aria-hidden="true">
              <circle cx="18" cy="18" r="15" className="hig-ring-track" pathLength={100} strokeDasharray="75 100" transform="rotate(135 18 18)" />
              <circle cx="18" cy="18" r="15" className="hig-ring-fill" pathLength={100} strokeDasharray={`${percentage * 0.75} 100`} transform="rotate(135 18 18)" />
            </svg>
            <span className="hig-gauge-value" aria-hidden="true">{value}<small>{unit}</small></span>
            <span className="hig-gauge-ends" aria-hidden="true"><span>{minLabel ?? min}</span><span>{maxLabel ?? max}</span></span>
          </span>
        ) : (
          <span className="hig-gauge-linear" aria-hidden="true">
            <span className="hig-gauge-bar"><span style={{ left: `${percentage}%` }} /></span>
            <span className="hig-gauge-ends"><span>{minLabel ?? min}</span><span>{value}{unit}</span><span>{maxLabel ?? max}</span></span>
          </span>
        )}
        <AriaLabel className="hig-gauge-label">{label}</AriaLabel>
      </>)}
    </Meter>
  );
}

/** Label: an icon and a title, the standard pairing. */
export function Label({ title, icon, tone, style = "titleAndIcon" }: { title: string; icon?: string; tone?: Tone; style?: "titleAndIcon" | "titleOnly" | "iconOnly" }) {
  return (
    <span className="hig-label" data-tone={tone}>
      {icon && style !== "titleOnly" && <Icon name={icon} aria-hidden="true" />}
      <span className={style === "iconOnly" ? "sr-only" : undefined}>{title}</span>
    </span>
  );
}

/** DisclosureGroup: a titled section that expands and collapses. */
export function DisclosureGroup({ title, defaultExpanded, slots, children }: {
  title: string; defaultExpanded?: boolean; children?: ReactNode;
  /** A workspace's own title and leading (inside the trigger: put no buttons there), and trailing
   *  (beside it, where buttons may go). */
  slots?: { title?: ReactNode; leading?: ReactNode; trailing?: ReactNode };
}) {
  return (
    <Disclosure className="hig-disclosure" defaultExpanded={defaultExpanded}>
      <AriaHeading level={3} className="hig-disclosure-heading" data-trailing={slots?.trailing !== undefined || undefined}>
        <AriaButton slot="trigger" className="hig-disclosure-trigger" aria-label={slots?.title !== undefined ? title : undefined}>
          <Icon name="chevronRight" className="hig-disclosure-chevron" />{slots?.leading}<span>{slots?.title ?? title}</span>
        </AriaButton>
        {slots?.trailing !== undefined && <span className="hig-disclosure-trailing">{slots.trailing}</span>}
      </AriaHeading>
      <DisclosurePanel className="hig-disclosure-panel">{children}</DisclosurePanel>
    </Disclosure>
  );
}

/** PageView: swipeable pages with a page control (dots). Arrow keys on the dots change pages. */
export function PageView({ label, pages, showControl = true }: { label: string; pages: ReactNode[]; showControl?: boolean }) {
  const ref = useRef<HTMLDivElement>(null);
  const [cur, setCur] = useState(0);
  useEffect(() => {
    const box = ref.current;
    if (!box || typeof IntersectionObserver === "undefined") return;
    const io = new IntersectionObserver((es) => es.forEach((e) => { if (e.isIntersecting && e.intersectionRatio > 0.6) setCur(Number((e.target as HTMLElement).dataset.page)); }), { root: box, threshold: [0.6] });
    box.querySelectorAll("[data-page]").forEach((el) => io.observe(el));
    return () => io.disconnect();
  }, [pages.length]);
  const go = (i: number) => {
    const n = Math.max(0, Math.min(pages.length - 1, i));
    const box = ref.current, el = box?.querySelector<HTMLElement>(`[data-page="${n}"]`);
    if (box && el) box.scrollTo({ left: el.offsetLeft - box.offsetLeft, behavior: "smooth" });
    setCur(n);
  };
  return (
    <div className="hig-pageview" role="region" aria-roledescription="carousel" aria-label={label}>
      <div ref={ref} className="hig-pages">
        {pages.map((p, i) => <div key={i} className="hig-page" data-page={i} role="group" aria-roledescription="page" aria-label={`${i + 1} of ${pages.length}`} inert={i !== cur || undefined}>{p}</div>)}
      </div>
      {showControl && pages.length > 1 && (
        <div className="hig-page-control" role="group" aria-label={`${label} pages`}
          onKeyDown={(e) => { if (e.key === "ArrowRight") { e.preventDefault(); go(cur + 1); } if (e.key === "ArrowLeft") { e.preventDefault(); go(cur - 1); } }}>
          {pages.map((_, i) => (
            <button key={i} type="button" className="hig-page-dot" aria-label={`Page ${i + 1} of ${pages.length}`} aria-current={i === cur ? "page" : undefined}
              tabIndex={i === cur ? 0 : -1} onClick={() => go(i)}><span /></button>
          ))}
        </div>
      )}
    </div>
  );
}

export { Badge };
