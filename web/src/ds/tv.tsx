// TV components (tvOS HIG, docs/research/tvos-hig.md): a 10-foot UI driven by a remote. TVScreen
// is the focus engine's root: arrow keys (and TV remotes' direction keys) move focus spatially
// between focusables, Enter/Select activates, Escape/Backspace/Back is Menu/Back. Everything is
// sized in canvas units (--u = 1/1920 of the screen's width), so a design in tvOS points renders
// the same on any TV browser and in a small preview. Focus has two looks (the theme's tvFocus, or
// TVScreen's focusStyle): the tvOS lift (cards rise, cast a shadow and tilt with a sheen) and the
// Fire TV ring (a solid ring and a small grow); under reduce motion they highlight instead.
// Agents show as the canvas draws them everywhere: mint glyph tiles, the six status shapes with
// their words, amber only for what needs you.

import {
  createContext, useCallback, useContext, useEffect, useId, useLayoutEffect, useMemo, useRef, useState, useSyncExternalStore,
  type CSSProperties, type KeyboardEvent as ReactKeyboardEvent, type ReactNode,
} from "react";
import { createPortal } from "react-dom";
import { Icon } from "./icons";
import { StatusShape } from "./signals";
import { useReducedMotion } from "./sizeClass";
import {
  arrivalPointer, backTarget, FeatureStore, focusEffect, FocusMemory, focusStyleFromTokens, initialFocus, isBackKey, keyToDir, leadBarNote, move,
  orderTvAlertActions, resolveFocusStyle, TV_STATUS_WORD, TV_STATUSES,
  type Dir, type FocusNode, type TvAlertAction, type TvFeature, type TvFocusStyle, type TvStatus,
} from "./tvModel";
import "./tv.css";

export type { TvFeature, TvFocusStyle, TvStatus } from "./tvModel";

export type TvTone = "default" | "accent" | "success" | "warning" | "danger" | "info";

// ---------------------------------------------------------------------------------------------
// The focus engine (DOM side). The geometry and policy are in tvModel.ts.

const FOCUSABLE = 'button:not([disabled]), a[href], [tabindex]:not([tabindex="-1"]), input:not([disabled]), select:not([disabled]), textarea:not([disabled])';

type ScreenCtx = {
  overlay: HTMLElement | null; hud: HTMLElement | null; reduced: boolean; root: HTMLElement | null;
  focusStyle: TvFocusStyle; features: FeatureStore; title?: string; subtitle?: string;
  /** A tab bar announces itself (it then carries the screen's lockup and lead slot); returns its cleanup. */
  addTabBar: () => () => void;
};
const TvScreenContext = createContext<ScreenCtx | null>(null);
export const useTvScreen = () => useContext(TvScreenContext);

const ids = new WeakMap<Element, string>();
let seq = 0;
const idOf = (el: Element) => { let v = ids.get(el); if (!v) { v = `f${++seq}`; ids.set(el, v); } return v; };

/** Extra DOM props for a focusable item (a catalog block's per-row events): a handler the item
 *  already has runs first, then the extra one, so focus, lift and press stay the item's. */
export type TvItemProps = Record<string, unknown>;
function withExtra<T extends Record<string, unknown>>(base: T, extra?: TvItemProps): T {
  if (!extra) return base;
  const out: Record<string, unknown> = { ...extra, ...base };
  for (const [k, v] of Object.entries(extra)) {
    const b = base[k];
    if (typeof v === "function" && typeof b === "function") out[k] = (...a: unknown[]) => { b(...a); v(...a); };
  }
  return out as T;
}

/** The focusables in a scope (the screen, or an open alert), as the engine's nodes. */
function collect(scope: HTMLElement): { nodes: FocusNode[]; els: Map<string, HTMLElement> } {
  const els = new Map<string, HTMLElement>();
  const nodes: FocusNode[] = [];
  const modal = scope.matches("[data-tv-modal]");
  for (const el of scope.querySelectorAll<HTMLElement>(FOCUSABLE)) {
    if (el.closest("[hidden], [inert], [aria-hidden='true']")) continue;
    if (!modal && el.closest("[data-tv-modal]")) continue; // an alert's buttons aren't reachable from behind it
    const r = el.getBoundingClientRect();
    if (r.width <= 0 || r.height <= 0) continue;
    const id = idOf(el);
    const groupEl = el.closest<HTMLElement>("[data-tv-group]");
    const sc = el.closest<HTMLElement>("[data-tv-scroller]");
    let clipped = false;
    if (sc && scope.contains(sc)) {
      const s = sc.getBoundingClientRect();
      const visible = Math.min(r.right, s.right) - Math.max(r.left, s.left);
      clipped = visible < r.width * 0.5;
    }
    els.set(id, el);
    nodes.push({ id, rect: { x: r.left, y: r.top, w: r.width, h: r.height }, group: groupEl?.dataset.tvGroup, clipped });
  }
  return { nodes, els };
}

/** Brings a focused item into view: its row (shelf with its title) vertically, the item within its shelf horizontally. */
function reveal(el: HTMLElement, smooth: boolean) {
  const behavior: ScrollBehavior = smooth ? "smooth" : "auto";
  const row = el.closest<HTMLElement>("[data-tv-row]") ?? el;
  row.scrollIntoView({ block: "nearest", inline: "nearest", behavior });
  const sc = el.closest<HTMLElement>("[data-tv-scroller]");
  if (sc) {
    const pad = parseFloat(getComputedStyle(sc).scrollPaddingLeft) || 0;
    const s = sc.getBoundingClientRect(), r = el.getBoundingClientRect();
    const dx = r.left < s.left + pad ? r.left - s.left - pad : r.right > s.right - pad ? r.right - s.right + pad : 0;
    if (dx) sc.scrollBy({ left: dx, behavior });
  }
}

function focusEl(el: HTMLElement, from: Dir | null, smooth: boolean) {
  if (from) el.dataset.tvFrom = from; else delete el.dataset.tvFrom;
  el.focus({ preventScroll: true });
  reveal(el, smooth);
}

/** The engine: keyboard handling for a screen, focus memory, initial focus, and keeping focus. */
function useFocusEngine(root: React.RefObject<HTMLDivElement | null>, reduced: boolean, autoFocus: boolean) {
  const memory = useMemo(() => new FocusMemory(), []);
  const last = useRef<HTMLElement | null>(null);

  const scope = useCallback((): HTMLElement | null => {
    const r = root.current;
    if (!r) return null;
    const modals = r.querySelectorAll<HTMLElement>("[data-tv-modal]");
    return modals.length ? modals[modals.length - 1] : r;
  }, [root]);

  const focusInitial = useCallback((fromTop = false) => {
    const s = scope();
    if (!s) return false;
    // At launch the screen starts at its top (the tab bar and first row), whatever was focused first.
    if (fromTop) s.querySelector<HTMLElement>(".tv-canvas")?.scrollTo({ top: 0 });
    const { nodes, els } = collect(s);
    // The header (tab bar, lead bar, settings) isn't content: focus starts below it.
    const content = nodes.filter((n) => !els.get(n.id)!.closest("[data-tv-chrome]"));
    // An item marked autofocus; else, on a screen whose hero follows focus, the first card it can feature.
    const marked = s.querySelector<HTMLElement>("[data-tv-autofocus]");
    const featured = s.querySelector("[data-tv-follow]") ? [...s.querySelectorAll<HTMLElement>("[data-tv-feature]")].find((el) => els.has(idOf(el))) : undefined;
    const pref = marked && els.has(idOf(marked)) ? marked : featured;
    const prefId = pref && els.has(idOf(pref)) ? idOf(pref) : undefined;
    const n = initialFocus(content.length ? content : nodes, prefId);
    if (!n) return false;
    focusEl(els.get(n.id)!, null, false);
    return true;
  }, [scope]);

  const moveFocus = useCallback((dir: Dir) => {
    const s = scope();
    if (!s) return;
    const { nodes, els } = collect(s);
    const active = document.activeElement as HTMLElement | null;
    const cur = active && s.contains(active) ? nodes.find((n) => n.id === idOf(active)) : undefined;
    if (!cur) { focusInitial(); return; }
    const next = move(cur, nodes, dir, memory);
    if (next) { focusEl(els.get(next.id)!, dir, !reduced); return; }
    // An edge: focus stays; the item bumps toward the edge (not under reduce motion).
    if (!reduced && active) {
      active.dataset.tvBump = dir;
      window.setTimeout(() => { if (active.dataset.tvBump === dir) delete active.dataset.tvBump; }, 220);
    }
  }, [scope, focusInitial, memory, reduced]);

  const back = useCallback((): boolean => {
    const r = root.current, s = scope();
    if (!r || !s) return false;
    const active = document.activeElement as HTMLElement | null;
    const tabbar = r.querySelector<HTMLElement>("[data-tv-tabbar]");
    const selected = tabbar?.querySelector<HTMLElement>("[aria-selected='true']");
    const res = backTarget({
      inModal: s !== r,
      currentGroup: active?.closest<HTMLElement>("[data-tv-group]")?.dataset.tvGroup,
      tabBarGroup: tabbar?.dataset.tvGroup,
      selectedTabId: selected ? idOf(selected) : undefined,
    });
    if (res.kind === "dismiss") { s.dispatchEvent(new CustomEvent("tv-dismiss")); return true; }
    if (res.kind === "focus" && selected) { focusEl(selected, "up", !reduced); return true; }
    return false;
  }, [root, scope, reduced]);

  const onKeyDown = useCallback((e: ReactKeyboardEvent<HTMLDivElement>) => {
    if (e.defaultPrevented || e.metaKey || e.ctrlKey || e.altKey) return;
    const t = e.target as HTMLElement;
    const typing = t.isContentEditable || /^(INPUT|TEXTAREA|SELECT)$/.test(t.tagName);
    const dir = keyToDir(e.key);
    if (dir) {
      if (typing && (dir === "left" || dir === "right")) return;
      e.preventDefault();
      moveFocus(dir);
      return;
    }
    if (isBackKey({ key: e.key, keyCode: e.keyCode }) && !(typing && e.key === "Backspace")) {
      if (back()) e.preventDefault();
      return;
    }
    if (e.key === "Tab") {
      // Tab stays inside an open alert (focus never leaves a modal).
      const s = scope();
      if (s && s !== root.current) {
        const { nodes, els } = collect(s);
        if (!nodes.length) return;
        e.preventDefault();
        const i = nodes.findIndex((n) => n.id === idOf(t));
        const n = nodes[(i + (e.shiftKey ? nodes.length - 1 : 1)) % nodes.length] ?? nodes[0];
        focusEl(els.get(n.id)!, null, false);
      }
    }
  }, [moveFocus, back, scope, root]);

  // Memory and "never lost": remember what gets focus; if focus falls to the page, bring it back.
  useEffect(() => {
    const r = root.current;
    if (!r) return;
    const onIn = (e: FocusEvent) => {
      const el = e.target as HTMLElement;
      if (!el.matches?.(FOCUSABLE)) return;
      last.current = el;
      const g = el.closest<HTMLElement>("[data-tv-group]")?.dataset.tvGroup;
      memory.remember({ id: idOf(el), rect: { x: 0, y: 0, w: 0, h: 0 }, group: g });
    };
    const onOut = () => {
      window.setTimeout(() => {
        if (!r.isConnected) return;
        const a = document.activeElement;
        if (a && a !== document.body) return;
        const l = last.current;
        if (l && l.isConnected && r.contains(l) && l.getClientRects().length && !l.closest("[hidden]")) focusEl(l, null, false);
        else focusInitial();
      }, 0);
    };
    r.addEventListener("focusin", onIn);
    r.addEventListener("focusout", onOut);
    return () => { r.removeEventListener("focusin", onIn); r.removeEventListener("focusout", onOut); };
  }, [root, memory, focusInitial]);

  // Initial focus once content exists. Live shelves fill in after mount, so until the person
  // presses a key or clicks, initial focus follows the content as it arrives (it settles on the
  // first card rather than whatever existed first); after that, focus only moves on their input.
  // Arrow keys pressed while nothing has focus start focus here.
  useEffect(() => {
    if (!autoFocus) return;
    const r = root.current;
    if (!r) return;
    const idle = () => !document.activeElement || document.activeElement === document.body;
    let interacted = false;
    const settle = () => {
      if (interacted) return;
      const a = document.activeElement;
      if (idle() || (a && r.contains(a))) focusInitial(true);
    };
    settle();
    let t: number | undefined;
    const mo = new MutationObserver(() => { clearTimeout(t); t = window.setTimeout(settle, 60); });
    mo.observe(r, { childList: true, subtree: true });
    const stopAfter = window.setTimeout(() => mo.disconnect(), 8000);
    const onInput = () => { interacted = true; mo.disconnect(); };
    const onKey = (e: KeyboardEvent) => {
      if (idle() && (keyToDir(e.key) || e.key === "Enter")) { e.preventDefault(); focusInitial(); }
      onInput();
    };
    window.addEventListener("keydown", onKey, true);
    window.addEventListener("pointerdown", onInput, true);
    return () => {
      mo.disconnect(); clearTimeout(t); clearTimeout(stopAfter);
      window.removeEventListener("keydown", onKey, true); window.removeEventListener("pointerdown", onInput, true);
    };
  }, [root, autoFocus, focusInitial]);

  return { onKeyDown };
}

// ---------------------------------------------------------------------------------------------
// The lead's slot: where the lead TV bar (LeadTVBar, drawn by the system layer) sits in a TV
// screen's header, so the remote reaches it like any other item. Screens register their slot;
// the bar portals into the newest one, or floats top right when no TV screen is showing.

const leadSlots = new Set<HTMLElement>();
const leadSubs = new Set<() => void>();
let leadSlotVersion = 0;
const leadSlotChanged = () => { leadSlotVersion++; leadSubs.forEach((f) => f()); };
function registerLeadSlot(el: HTMLElement | null, prev: { current: HTMLElement | null }) {
  if (prev.current && prev.current !== el) { leadSlots.delete(prev.current); leadSlotChanged(); }
  prev.current = el;
  if (el && !leadSlots.has(el)) { leadSlots.add(el); leadSlotChanged(); }
}
function useLeadSlot(): HTMLElement | null {
  useSyncExternalStore((f) => { leadSubs.add(f); return () => { leadSubs.delete(f); }; }, () => leadSlotVersion);
  let last: HTMLElement | null = null;
  for (const el of leadSlots) if (el.isConnected) last = el;
  return last;
}

/** The empty slot the lead TV bar fills. */
function LeadSlot() {
  const prev = useRef<HTMLElement | null>(null);
  useEffect(() => () => registerLeadSlot(null, prev), []);
  return <div className="tv-lead-slot" ref={(el) => registerLeadSlot(el, prev)} />;
}

// ---------------------------------------------------------------------------------------------
// Layout

export type TvBackdrop = "glow" | "orbit" | "none";

/** The place lockup at the top left: a ring mark, the screen's name, a mono "· on host". */
function Lockup({ title, subtitle }: { title?: string; subtitle?: string }) {
  if (!title) return null;
  return (
    <div className="tv-lockup">
      <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.5" aria-hidden="true"><circle cx="12" cy="12" r="9" /><circle cx="12" cy="12" r="3.5" /></svg>
      <span>{title}</span>
      {subtitle && <span className="tv-lockup-sub">· {subtitle}</span>}
    </div>
  );
}

/** The halo's tone from the featured item: needs (amber), agent (mint) or calm. */
const haloTone = (f?: TvFeature) => (!f ? "calm" : f.status === "waiting" || f.status === "failed" ? "needs" : f.kind === "thread" ? "agent" : "calm");

/**
 * The TV screen: a 1920×1080-unit canvas with overscan-safe insets (60 top and bottom, 80 at the
 * sides) and the focus engine. `fullScreen` fills the viewport (a TV); otherwise it's a 16:9
 * preview that scales with its container (the gallery). `focusStyle` picks lift (tvOS) or ring
 * (Fire TV); left out, the theme's tvFocus decides. `backdrop` "orbit" draws a halo that takes the
 * focused item's tone, an orbit ring with an agent dot, a dashed ring and a fade.
 */
export function TVScreen({ label, title, subtitle, eyebrow, focusStyle: focusProp, backdrop = "glow", fullScreen = false, autoFocus = fullScreen, header, headerEnd, backdropArt, children }: {
  label: string; title?: string; subtitle?: string; eyebrow?: string; focusStyle?: TvFocusStyle; backdrop?: TvBackdrop;
  fullScreen?: boolean; autoFocus?: boolean; children?: ReactNode;
  /** Replace the header's titles (the lead's slot stays at its right), add to its right end, or draw the backdrop. */
  header?: ReactNode; headerEnd?: ReactNode; backdropArt?: ReactNode;
}) {
  const root = useRef<HTMLDivElement>(null);
  const reduced = useReducedMotion();
  const [overlay, setOverlay] = useState<HTMLElement | null>(null);
  const [hud, setHud] = useState<HTMLElement | null>(null);
  const [rootEl, setRootEl] = useState<HTMLElement | null>(null);
  const [themeFocus, setThemeFocus] = useState<TvFocusStyle | undefined>();
  const [tabBars, setTabBars] = useState(0);
  const features = useMemo(() => new FeatureStore(), []);
  useLayoutEffect(() => {
    setRootEl(root.current);
    if (root.current) setThemeFocus(focusStyleFromTokens(getComputedStyle(root.current).getPropertyValue("--tv-focus-sheen")));
  }, []);
  const focusStyle = resolveFocusStyle(focusProp, themeFocus);
  const { onKeyDown } = useFocusEngine(root, reduced, autoFocus);
  useSyncExternalStore(features.subscribe, features.getVersion);
  const tone = haloTone(features.current());
  const addTabBar = useCallback(() => { setTabBars((n) => n + 1); return () => setTabBars((n) => n - 1); }, []);
  const ctx = useMemo<ScreenCtx>(() => ({ overlay, hud, reduced, root: rootEl, focusStyle, features, title, subtitle, addTabBar }),
    [overlay, hud, reduced, rootEl, focusStyle, features, title, subtitle, addTabBar]);
  return (
    <TvScreenContext.Provider value={ctx}>
      <div ref={root} className="tv-screen" data-full={fullScreen || undefined} data-reduced={reduced || undefined} data-focus={focusStyle}
        data-backdrop={backdrop} data-halo={tone} onKeyDown={onKeyDown} role="region" aria-label={label} aria-roledescription="TV screen">
        {backdropArt !== undefined ? <div className="tv-backdrop" aria-hidden="true">{backdropArt}</div> : backdrop === "orbit" && (
          <div className="tv-backdrop" aria-hidden="true">
            <span className="tv-bd-halo" /><span className="tv-bd-orbit"><span /></span><span className="tv-bd-dashed" /><span className="tv-bd-fade" />
          </div>
        )}
        <div className="tv-canvas">
          {tabBars === 0 && (title || eyebrow || header !== undefined || headerEnd !== undefined) && (
            <header className="tv-screen-head" data-tv-row data-tv-chrome>
              {header !== undefined ? <div className="tv-screen-titles">{header}</div> : (
                <div className="tv-screen-titles">
                  {eyebrow && <div className="tv-eyebrow">{eyebrow}</div>}
                  {title && <h2 className="tv-title-2">{title}{subtitle && <span className="tv-lockup-sub"> · {subtitle}</span>}</h2>}
                </div>
              )}
              {headerEnd !== undefined ? <div className="tv-screen-head-end">{headerEnd}<LeadSlot /></div> : <LeadSlot />}
            </header>
          )}
          {children}
        </div>
        <div ref={setHud} className="tv-hud" />
        <div ref={setOverlay} className="tv-overlay-host" />
      </div>
    </TvScreenContext.Provider>
  );
}

export type TvTabBarVariant = "glass" | "bar";
export type TvBarAction = { icon: string; label: string; onPress?: () => void };

/**
 * The top tab bar. `glass` (tvOS): a translucent pill centred at the top with the screen's lockup
 * on the left. `bar` (Fire TV): your avatar, then text tabs on the left with a dot on the current
 * one, and icon actions (settings) at the far right. The lead's bar sits on the right of either.
 * Moving focus along it switches tabs (selection follows focus); Down or Select enters the
 * content; Back from the content returns here.
 */
export type TvTab = { id: string; label: string; icon?: string; badge?: string | number; content: ReactNode };

export function TVTabBar({ label, tabs, selected: selectedProp, onChange, variant = "glass", avatar, actions, leading, trailing, renderTab, tabProps }: {
  label: string; tabs: TvTab[];
  selected?: string; onChange?: (id: string) => void; variant?: TvTabBarVariant; avatar?: string; actions?: TvBarAction[];
  /** Replace the lockup (glass) or avatar (bar) on the left; the actions on the right (the lead's slot stays). */
  leading?: ReactNode; trailing?: ReactNode;
  /** Draw a tab's inside (the tab button, its focus and selection stay the bar's). */
  renderTab?: (t: TvTab, index: number, selected: boolean) => ReactNode;
  /** Extra DOM props for a tab (per-row events). */
  tabProps?: (t: TvTab, index: number, selected: boolean) => TvItemProps;
}) {
  const group = useId();
  const screen = useTvScreen();
  const add = screen?.addTabBar;
  useLayoutEffect(() => add?.(), [add]);
  const [own, setOwn] = useState(tabs[0]?.id);
  const selected = selectedProp && tabs.some((t) => t.id === selectedProp) ? selectedProp : own && tabs.some((t) => t.id === own) ? own : tabs[0]?.id;
  const select = (id: string) => { setOwn(id); onChange?.(id); };
  const panelId = (id: string) => `${group}-panel-${id}`;
  const tabId = (id: string) => `${group}-tab-${id}`;
  return (
    <div className="tv-tabview">
      <div className="tv-tabbar-row" data-variant={variant} data-tv-row data-tv-chrome>
        {leading !== undefined ? <div className="tv-tabbar-lead">{leading}</div> : variant === "glass" ? <Lockup title={screen?.title} subtitle={screen?.subtitle} />
          : avatar ? <span className="tv-avatar" title="You" aria-label="You">{avatar.slice(0, 2)}</span> : null}
        <div className="tv-tabbar" role="tablist" aria-label={label} data-tv-group={group} data-tv-tabbar data-variant={variant}>
          {tabs.map((t, i) => (
            <button key={t.id} type="button" role="tab" id={tabId(t.id)} className="tv-tab" aria-selected={t.id === selected} aria-controls={panelId(t.id)}
              {...withExtra({
                tabIndex: t.id === selected ? 0 : -1,
                onFocus: () => { if (t.id !== selected) select(t.id); },
                onClick: () => select(t.id),
              }, tabProps?.(t, i, t.id === selected))}
              aria-label={renderTab ? t.label : undefined}>
              {renderTab ? renderTab(t, i, t.id === selected) : (<>
                {t.icon && <Icon name={t.icon} className="tv-tab-icon" aria-hidden="true" />}
                <span>{t.label}</span>
                {variant === "bar" && t.id === selected && <span className="tv-tab-dot" aria-hidden="true" />}
                {t.badge !== undefined && t.badge !== "" && <span className="tv-count" aria-label={`${t.badge} new`}>{t.badge}</span>}
              </>)}
            </button>
          ))}
        </div>
        <div className="tv-tabbar-end">
          <LeadSlot />
          {trailing !== undefined ? trailing : variant === "bar" && actions?.map((a, i) => (
            <button key={i} type="button" className="tv-bar-action" aria-label={a.label} onClick={a.onPress}><Icon name={a.icon} aria-hidden="true" /></button>
          ))}
        </div>
      </div>
      {tabs.map((t) => (
        <div key={t.id} role="tabpanel" id={panelId(t.id)} aria-labelledby={tabId(t.id)} hidden={t.id !== selected} className="tv-tabpanel">
          {t.content}
        </div>
      ))}
    </div>
  );
}

/** A titled row of content laid out on the tvOS grid: 1-6 equal columns, 40-unit gutters. `gap` "tight" packs rows (a home screen that fits one view). */
export function TVSection({ title, caption, columns = 1, gap = "normal", renderHeader, children }: {
  title?: string; caption?: string; columns?: number; gap?: "normal" | "tight"; children?: ReactNode;
  /** Draw the head yourself; it gets the caption that follows focus. */
  renderHeader?: (caption?: string) => ReactNode;
}) {
  const cap = useFollowCaption(caption, !!renderHeader);
  return (
    <section className="tv-section" data-tv-row aria-label={title} data-gap={gap} {...cap.handlers}>
      {renderHeader ? <div className="tv-section-head">{renderHeader(cap.text)}</div> : (title || caption) && <SectionHead title={title} caption={cap.text} />}
      <div className="tv-section-grid" data-stack={columns <= 1 || undefined} style={{ ["--cols" as string]: Math.max(1, Math.min(6, columns)) }}>{children}</div>
    </section>
  );
}

/** A section's title with its caption beside it (T6): the caption says what the focused card is. */
function SectionHead({ title, caption }: { title?: string; caption?: string }) {
  return (
    <div className="tv-section-head">
      {title && <h3 className="tv-section-title">{title}</h3>}
      {caption && <span className="tv-caption" aria-live="polite">{caption}</span>}
    </div>
  );
}

/** A caption that follows focus: the focused card's data-tv-caption inside, else the default. */
function useFollowCaption(fallback?: string, always = false) {
  const [text, setText] = useState<string | undefined>();
  return {
    text: text ?? fallback,
    // A drawn head (a header slot) follows focus even without a default caption.
    handlers: fallback === undefined && !always ? {} : {
      onFocus: (e: React.FocusEvent<HTMLElement>) => setText((e.target as HTMLElement).closest<HTMLElement>("[data-tv-caption]")?.dataset.tvCaption),
      onBlur: (e: React.FocusEvent<HTMLElement>) => { if (!e.currentTarget.contains(e.relatedTarget as Node | null)) setText(undefined); },
    },
  };
}

/**
 * A horizontal shelf (a Top Shelf-style row): a title and a row of cards that scrolls sideways as
 * focus moves along it, past the side insets to the screen's edge. It remembers its last focused
 * card, so coming back to the row returns there. A caption beside the title follows focus.
 */
export function TVShelf({ title, caption, children, empty, cards, renderHeader, emptyContent }: {
  title?: string; caption?: string; children?: ReactNode; empty?: string; cards?: string;
  /** Draw the head yourself; it gets the caption that follows focus. */
  renderHeader?: (caption?: string) => ReactNode;
  /** What an empty shelf shows instead of the empty line. */
  emptyContent?: ReactNode;
}) {
  const group = useId();
  const cap = useFollowCaption(caption, !!renderHeader);
  const has = Array.isArray(children) ? children.some(Boolean) : !!children;
  return (
    <section className="tv-shelf" data-tv-row aria-label={title} data-cards={cards} {...cap.handlers}>
      {renderHeader ? <div className="tv-section-head">{renderHeader(cap.text)}</div> : (title || caption) && <SectionHead title={title} caption={cap.text} />}
      <div className="tv-shelf-scroller" data-tv-scroller data-tv-group={group} role="list">
        {has ? children : <div className="tv-shelf-empty" role="listitem">{emptyContent ?? empty ?? "Nothing here yet"}</div>}
      </div>
    </section>
  );
}

// ---------------------------------------------------------------------------------------------
// Focusable items

/** Tracks focus and the parallax input for an item: the arrival direction, then a pointer or touch surface if there is one. */
function useFocusLift(size?: "small" | "medium" | "large") {
  const reduced = useReducedMotion();
  const screen = useTvScreen();
  const [focused, setFocused] = useState(false);
  const [pointer, setPointer] = useState<{ x: number; y: number } | undefined>();
  const settle = useRef<number | undefined>(undefined);
  const fx = focusEffect({ focused, reducedMotion: reduced, pointer, size, style: screen?.focusStyle });
  const style = { "--lift": fx.scale, "--rise": fx.rise, "--tilt-x": `${fx.tiltX}deg`, "--tilt-y": `${fx.tiltY}deg`, "--tx": fx.tiltX, "--ty": fx.tiltY } as CSSProperties;
  useEffect(() => () => clearTimeout(settle.current), []);
  const handlers = {
    onFocus: (e: React.FocusEvent<HTMLElement>) => {
      setFocused(true);
      const from = (e.currentTarget.dataset.tvFrom as Dir | undefined) ?? null;
      setPointer(arrivalPointer(from));
      clearTimeout(settle.current);
      settle.current = window.setTimeout(() => setPointer({ x: 0, y: 0 }), 260);
    },
    onBlur: () => { setFocused(false); setPointer(undefined); },
    onPointerMove: (e: React.PointerEvent<HTMLElement>) => {
      if (!focused || e.pointerType === "touch") return;
      const r = e.currentTarget.getBoundingClientRect();
      setPointer({ x: ((e.clientX - r.left) / r.width) * 2 - 1, y: ((e.clientY - r.top) / r.height) * 2 - 1 });
    },
    onPointerLeave: () => { if (focused) setPointer({ x: 0, y: 0 }); },
  };
  return { fx, style, handlers, focused, reduced };
}

/** Registers what a card would feature in the screen's focus hero, and tells the hero when it's focused. */
function useFeature(feature: TvFeature | undefined, onPress?: () => void) {
  const id = useId();
  const store = useTvScreen()?.features;
  const press = useRef(onPress);
  press.current = onPress;
  const key = feature ? JSON.stringify(feature) : "";
  useEffect(() => {
    if (!store || !feature) return;
    store.set(id, { ...feature, onPress: () => press.current?.() });
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [store, id, key]);
  useEffect(() => () => store?.remove(id), [store, id]);
  return {
    attrs: feature ? { "data-tv-feature": "" } : {},
    onFocus: () => { if (feature) store?.focus(id); },
  };
}

/** A status as a shape (and, for readers, its word): the signal shapes at TV size. */
function TvStatusShape({ status, size = 24 }: { status: TvStatus; size?: number }) {
  return <span className="tv-status" style={{ "--s": size } as CSSProperties}><StatusShape status={status} size={size} /></span>;
}

/** A glyph tile in the agents' colors: a project's two letters, mono, in a mint-ringed tile. */
function TvGlyph({ glyph, size = 30, cutout }: { glyph?: string; size?: number; cutout?: boolean }) {
  return <span className="tv-glyph" style={{ "--s": size } as CSSProperties} aria-hidden="true">{(glyph ?? "").slice(0, 3)}{cutout && <span className="tv-glyph-needs" />}</span>;
}

export type TvCardStyle = "lockup" | "tile" | "agent" | "project-pill" | "project-tile" | "create";

/** A card's regions a design replaces: each keeps its place (and the card its focus, lift and press). */
export type TvCardParts = {
  /** lockup/tile: the art's inside (icon, badge); agent: the top line (glyph, project); project styles: the glyph. */
  art?: ReactNode;
  /** The text: lockup (and tile): under the art; agent: title and activity line; project and create: the name. */
  body?: ReactNode;
  /** On top: tile: the title on the art (lockup: over the art); agent and project tile: the corner status. */
  overlay?: ReactNode;
  /** The bottom edge (default: the progress bar). */
  footer?: ReactNode;
};

export type TVCardProps = {
  title: string; subtitle?: string; icon?: string; tone?: TvTone; badge?: string; status?: string;
  progress?: number; size?: "small" | "medium" | "large"; style?: TvCardStyle; autoFocus?: boolean; onPress?: () => void;
  /** Agent and project styles: the project's monogram, the project's name, the activity line. */
  glyph?: string; project?: string; line?: string;
  /** Project tiles: which tile tint (1-4). */
  tint?: number;
  /** What the section caption says while this card is focused. */
  caption?: string;
  /** What the screen's focus hero shows while this card is focused. */
  feature?: TvFeature;
  /** Regions to draw instead of the style's own. */
  parts?: TvCardParts;
  /** The whole inside, drawn in the style's focusable shell (a shelf's item template). */
  content?: ReactNode;
  /** Extra DOM props for the shell (per-row events). */
  itemProps?: TvItemProps;
};

const isTvStatus = (s?: string): s is TvStatus => !!s && (TV_STATUSES as readonly string[]).includes(s);
const given = (n: ReactNode) => n !== undefined;

/**
 * A focusable card. `lockup` (art with the title under it) and `tile` (the title on the art) have
 * an icon on a tone gradient. `agent` is a thread: glyph tile and mono project, its status shape,
 * a bold title, an activity line and a progress edge (`size` small drops the line: Fire TV's
 * compact card). `project-pill` is a project as a pill with its glyph and a needs dot;
 * `project-tile` a tinted tile with a big glyph and a corner status; `create` the "New project"
 * tile. On focus it lifts (or rings, per the screen's focus style). The shell (focus, lift, the
 * hero's feature, its name for readers) is the card's; `parts` and `content` only redraw its inside.
 */
export function TVCard({ title, subtitle, icon = "sparkle", tone = "default", badge, status, progress, size = "medium", style = "lockup", autoFocus, onPress,
  glyph, project, line, tint, caption, feature, parts = {}, content, itemProps }: TVCardProps) {
  const { fx, style: vars, handlers } = useFocusLift(style === "project-pill" ? "small" : size);
  const feat = useFeature(feature, onPress);
  const pct = progress === undefined ? undefined : Math.max(0, Math.min(1, progress));
  const sig = isTvStatus(status) ? status : undefined;
  const word = sig ? (style === "project-pill" || style === "project-tile" ? (sig === "waiting" ? "needs you" : TV_STATUS_WORD[sig].toLowerCase()) : TV_STATUS_WORD[sig]) : status;
  const name = [title, project && style === "agent" ? project : subtitle, word, line, badge, pct !== undefined ? `${Math.round(pct * 100)}% done` : ""].filter(Boolean).join(", ");
  const common = withExtra({
    type: "button" as const, "data-size": size, "data-style": style, "data-tone": tone, "data-shine": fx.shine || undefined,
    "data-lifted": fx.shadow === "lifted" || undefined, "data-tv-autofocus": autoFocus || undefined, "data-tv-caption": caption, style: vars, "aria-label": name,
    onClick: onPress, ...feat.attrs, ...handlers,
    onFocus: (e: React.FocusEvent<HTMLElement>) => { handlers.onFocus(e); feat.onFocus(); },
  }, itemProps);
  const { art, body, overlay, footer } = parts;
  const foot = (cls: string) => given(footer) ? <span className="tv-card-footer">{footer}</span> : pct !== undefined && <span className={cls}><span style={{ width: `${pct * 100}%` }} /></span>;
  if (style === "agent") {
    return (
      <div className="tv-card-cell" role="listitem">
        <button className="tv-acard" {...common}>
          <span className="tv-card-sheen" />
          {given(content) ? <span className="tv-card-custom">{content}</span> : (<>
            <span className="tv-acard-top">
              {given(art) ? art : (<>
                {size === "small" && sig && <TvStatusShape status={sig} size={24} />}
                {size !== "small" && <TvGlyph glyph={glyph} size={30} />}
                <span className="tv-acard-project">{project ?? subtitle}</span>
              </>)}
            </span>
            {given(overlay) ? <span className="tv-acard-status">{overlay}</span> : size !== "small" && sig && <span className="tv-acard-status"><TvStatusShape status={sig} size={24} /></span>}
            <span className="tv-acard-text">
              {given(body) ? body : (<>
                <span className="tv-acard-title">{title}</span>
                {size !== "small" && line && <span className="tv-acard-line">{line}</span>}
              </>)}
            </span>
            {foot("tv-acard-progress")}
          </>)}
        </button>
      </div>
    );
  }
  if (style === "project-pill") {
    return (
      <div className="tv-card-cell" role="listitem">
        <button className="tv-ppill" {...common}>
          {given(content) ? content : (<>
            {given(art) ? art : <TvGlyph glyph={glyph} size={44} cutout={sig === "waiting" || sig === "failed"} />}
            {given(body) ? body : <span>{title}</span>}
          </>)}
        </button>
      </div>
    );
  }
  if (style === "project-tile" || style === "create") {
    return (
      <div className="tv-card-cell" role="listitem">
        <button className="tv-ptile" data-tint={style === "create" ? undefined : String(Math.max(1, Math.min(4, tint ?? 1)))} {...common}>
          {given(content) ? <span className="tv-card-custom">{content}</span> : style === "create" ? (
            <span className="tv-ptile-new">{given(body) ? body : <><Icon name={icon === "sparkle" ? "plus" : icon} aria-hidden="true" />{title}</>}</span>
          ) : (<>
            {given(art) ? <span className="tv-ptile-art">{art}</span> : <TvGlyph glyph={glyph} size={72} />}
            <span className="tv-ptile-name">{given(body) ? body : title}</span>
            {given(overlay) ? <span className="tv-ptile-status">{overlay}</span> : sig && sig !== "idle" && <span className="tv-ptile-status"><TvStatusShape status={sig} size={22} /></span>}
            {given(footer) && <span className="tv-card-footer">{footer}</span>}
          </>)}
        </button>
      </div>
    );
  }
  const textOnArt = given(overlay) ? overlay
    : style === "tile" ? <><span className="tv-card-title">{title}</span>{subtitle && <span className="tv-card-sub">{subtitle}</span>}</> : null;
  return (
    <div className="tv-card-cell" role="listitem">
      <button className="tv-card" {...common}>
        <span className="tv-card-art" aria-hidden="true">
          {given(content) ? <span className="tv-card-custom">{content}</span> : (<>
            {given(art) ? art : (<>
              <Icon name={icon} className="tv-card-icon" />
              {badge && <span className="tv-card-badge">{badge}</span>}
            </>)}
            {textOnArt && <span className="tv-card-overlay">{textOnArt}</span>}
            {foot("tv-card-progress")}
          </>)}
          <span className="tv-card-sheen" />
        </span>
        {!given(content) && (given(body) ? <span className="tv-card-caption" aria-hidden="true">{body}</span> : style === "lockup" && (
          <span className="tv-card-caption" aria-hidden="true">
            <span className="tv-card-title">{title}</span>
            {(subtitle || status) && <span className="tv-card-sub">{status && <span className="tv-card-status" data-tone={tone}>{sig ? <TvStatusShape status={sig} size={22} /> : null}{word}</span>}{subtitle}</span>}
          </span>
        ))}
      </button>
    </div>
  );
}

/** A big, glanceable number: label, value, a delta and an optional sparkline. Focusable only when it does something. */
export function TVStatTile({ label, value, unit, delta, tone = "default", icon, trend, onPress, parts = {} }: {
  label: string; value: string | number; unit?: string; delta?: string; tone?: TvTone; icon?: string; trend?: number[]; onPress?: () => void;
  /** Regions to draw instead of the tile's own: the label line, the number, the line under it, the sparkline. */
  parts?: { label?: ReactNode; value?: ReactNode; footer?: ReactNode; trend?: ReactNode };
}) {
  const { fx, style, handlers } = useFocusLift("large");
  const body = (
    <>
      <span className="tv-stat-label">{given(parts.label) ? parts.label : <>{icon && <Icon name={icon} aria-hidden="true" />}{label}</>}</span>
      <span className="tv-stat-value">{given(parts.value) ? parts.value : <>{value}{unit && <small>{unit}</small>}</>}</span>
      {given(parts.footer) ? <span className="tv-stat-delta">{parts.footer}</span> : delta && <span className="tv-stat-delta">{delta}</span>}
      {given(parts.trend) ? <span className="tv-stat-trend">{parts.trend}</span> : trend && trend.length > 1 && <Spark data={trend} />}
    </>
  );
  if (!onPress) return <div className="tv-stat" data-tone={tone} role="group" aria-label={`${label}: ${value}${unit ?? ""}${delta ? `, ${delta}` : ""}`}>{body}</div>;
  return (
    <button type="button" className="tv-stat" data-tone={tone} data-focusable data-shine={fx.shine || undefined} data-lifted={fx.shadow === "lifted" || undefined}
      style={style} onClick={onPress} {...handlers}>{body}</button>
  );
}

function Spark({ data }: { data: number[] }) {
  const max = Math.max(...data, 1), min = Math.min(...data, 0);
  const pts = data.map((v, i) => `${(i / (data.length - 1)) * 100},${30 - ((v - min) / (max - min || 1)) * 28}`).join(" ");
  return <svg className="tv-spark" viewBox="0 0 100 32" preserveAspectRatio="none" aria-hidden="true"><polyline points={pts} /></svg>;
}

/**
 * A glanceable chart: one series, few points, thick marks, the latest value as a big number and
 * only the first and last labels. Readable from across the room; the values are in its label.
 */
export function TVChart({ title, labels, data, unit, kind = "bar", tone = "accent", summary, header }: {
  title: string; labels: string[]; data: number[]; unit?: string; kind?: "bar" | "line" | "area"; tone?: TvTone; summary?: string;
  /** The head drawn instead of title, latest value and summary (the chart's spoken label stays). */
  header?: ReactNode;
}) {
  const pts = data.slice(-24);
  const labs = labels.slice(-pts.length);
  const max = Math.max(...pts, 1);
  const latest = pts[pts.length - 1] ?? 0;
  const fmtv = (v: number) => `${Number.isInteger(v) ? v : v.toFixed(1)}${unit ?? ""}`;
  const W = 100, H = 40;
  const x = (i: number) => (pts.length < 2 ? W / 2 : (i / (pts.length - 1)) * W);
  const y = (v: number) => H - (v / max) * (H - 2);
  const line = pts.map((v, i) => `${x(i)},${y(v)}`).join(" ");
  const aria = `${title}: latest ${fmtv(latest)}. ${pts.map((v, i) => `${labs[i] ?? i + 1} ${fmtv(v)}`).join(", ")}`;
  return (
    <figure className="tv-chart" data-tone={tone} role="img" aria-label={aria}>
      {given(header) ? <figcaption className="tv-chart-head" data-custom>{header}</figcaption> : (
        <figcaption className="tv-chart-head">
          <span className="tv-chart-title">{title}</span>
          <span className="tv-chart-value">{fmtv(latest)}</span>
          {summary && <span className="tv-chart-summary">{summary}</span>}
        </figcaption>
      )}
      <svg className="tv-chart-plot" viewBox={`0 0 ${W} ${H}`} preserveAspectRatio="none" aria-hidden="true">
        {kind === "bar" ? pts.map((v, i) => {
          const bw = W / pts.length;
          return <rect key={i} x={i * bw + bw * 0.14} width={bw * 0.72} y={y(v)} height={H - y(v)} rx={0.8} data-last={i === pts.length - 1 || undefined} />;
        }) : (<>
          {kind === "area" && <polygon points={`0,${H} ${line} ${W},${H}`} className="tv-chart-area" />}
          <polyline points={line} className="tv-chart-line" vectorEffect="non-scaling-stroke" />
        </>)}
      </svg>
      <div className="tv-chart-axis" aria-hidden="true"><span>{labs[0]}</span><span>{labs[labs.length - 1]}</span></div>
    </figure>
  );
}

/** A TV-sized list: rows at least 66 units tall with an icon, title, subtitle and trailing value. */
export type TvListItem = {
  id: string; title: string; subtitle?: string; value?: string; icon?: string; tone?: TvTone; onPress?: () => void;
  /** The row's inside, drawn in its focusable row (an item template). */
  content?: ReactNode;
  /** Extra DOM props for the row (per-row events). */
  itemProps?: TvItemProps;
};

export function TVList({ title, items, empty, header, emptyContent }: {
  title?: string; empty?: string; items: TvListItem[];
  /** The head drawn instead of the title; what an empty list shows instead of the empty line. */
  header?: ReactNode; emptyContent?: ReactNode;
}) {
  const group = useId();
  return (
    <section className="tv-list-wrap" aria-label={title}>
      {given(header) ? <div className="tv-section-title" data-tv-row data-custom>{header}</div> : title && <h3 className="tv-section-title" data-tv-row>{title}</h3>}
      <div className="tv-list" role="list" data-tv-group={group}>
        {items.length ? items.map((it) => <TVListRow key={it.id} {...it} />) : <div className="tv-shelf-empty" role="listitem">{emptyContent ?? empty ?? "Nothing here yet"}</div>}
      </div>
    </section>
  );
}

function TVListRow({ title, subtitle, value, icon, tone = "default", onPress, content, itemProps }: TvListItem) {
  const { style, handlers, fx } = useFocusLift("large");
  return (
    <div role="listitem" data-tv-row>
      <button type="button" className="tv-row" data-tone={tone} style={style} data-lifted={fx.shadow === "lifted" || undefined}
        aria-label={given(content) ? [title, subtitle, value].filter(Boolean).join(", ") : undefined} {...withExtra({ onClick: onPress, ...handlers }, itemProps)}>
        {given(content) ? content : (<>
          {icon && <span className="tv-row-icon" aria-hidden="true"><Icon name={icon} /></span>}
          <span className="tv-row-text"><span className="tv-row-title">{title}</span>{subtitle && <span className="tv-row-sub">{subtitle}</span>}</span>
          {value && <span className="tv-row-value">{value}</span>}
        </>)}
      </button>
    </div>
  );
}

export type TVButtonDef = { label: string; icon?: string; role?: "default" | "primary" | "destructive"; waveform?: boolean; agent?: boolean; onPress?: () => void };

/** A row of large TV buttons (66-76 units tall): translucent at rest, bright and lifted (or ringed) when focused. */
export function TVButtonRow({ label, buttons = [], children }: { label: string; buttons?: TVButtonDef[]; children?: ReactNode }) {
  const group = useId();
  return (
    <div className="tv-buttons" role="group" aria-label={label} data-tv-group={group} data-tv-row>
      {buttons.map((b, i) => <TVButton key={i} {...b} />)}
      {children}
    </div>
  );
}

/** A TV button: pill-shaped under the lift, rounded under the ring. `waveform` draws a moving
 *  audio waveform before the label (Listen); `agent` the lead's mint dot (Ask your agent). */
export function TVButton({ label, icon, role = "default", waveform, agent, onPress, autoFocus, children }: TVButtonDef & { autoFocus?: boolean; children?: ReactNode }) {
  const { style, handlers, fx } = useFocusLift("small");
  // Given content (a slot) draws the inside; the button, its focus and its name stay.
  const custom = children !== undefined && children !== null;
  return (
    <button type="button" className="tv-button" data-role={role} style={style} data-lifted={fx.shadow === "lifted" || undefined}
      data-tv-autofocus={autoFocus || undefined} autoFocus={autoFocus} aria-label={custom ? label : undefined} onClick={onPress} {...handlers}>
      {custom ? children : (<>
        {waveform && <span className="tv-wave" aria-hidden="true"><span /><span /><span /></span>}
        {agent && <span className="tv-agent-dot" aria-hidden="true" />}
        {icon && !waveform && <Icon name={icon} aria-hidden="true" />}<span>{label}</span>
      </>)}
    </button>
  );
}

export type TVAlertAction = TvAlertAction;

/**
 * A TV alert: a centred modal card over a dimmed screen, title, message and up to three stacked
 * buttons. Focus starts on the default button and stays inside; Menu/Back cancels. Presented by
 * its own trigger button, or controlled with `open`.
 */
export function TVAlert({ title, message, actions, triggerLabel, triggerIcon, triggerRole = "default", open: openProp, onOpenChange, body, trigger: triggerContent }: {
  title: string; message?: string; actions: TVAlertAction[]; triggerLabel?: string; triggerIcon?: string; triggerRole?: TVButtonDef["role"];
  open?: boolean; onOpenChange?: (open: boolean) => void;
  /** Drawn instead of the message (the title stays: it names the alert). */
  body?: ReactNode;
  /** The trigger button's inside (it stays the button that presents the alert). */
  trigger?: ReactNode;
}) {
  const screen = useTvScreen();
  const [own, setOwn] = useState(false);
  const open = openProp ?? own;
  const setOpen = (v: boolean) => { setOwn(v); onOpenChange?.(v); };
  const trigger = useRef<HTMLDivElement>(null);
  const acts = orderTvAlertActions(actions);
  const cancel = acts.find((a) => a.role === "cancel");
  const titleId = useId(), msgId = useId();
  const box = useRef<HTMLDivElement>(null);
  const close = (a?: TVAlertAction) => {
    setOpen(false);
    a?.onPress?.();
    // Focus goes back to what presented it.
    window.setTimeout(() => trigger.current?.querySelector<HTMLElement>("button")?.focus({ preventScroll: true }), 0);
  };
  useEffect(() => {
    const el = box.current;
    if (!open || !el) return;
    const f = () => close(cancel);
    el.addEventListener("tv-dismiss", f);
    // Focus the default button (the first one).
    el.querySelector<HTMLElement>("button")?.focus({ preventScroll: true });
    return () => el.removeEventListener("tv-dismiss", f);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [open]);
  const modal = open ? (
    <div className="tv-alert-scrim" data-reduced={screen?.reduced || undefined}>
      <div ref={box} className="tv-alert" role="alertdialog" aria-modal="true" aria-labelledby={titleId} aria-describedby={message || given(body) ? msgId : undefined} data-tv-modal>
        <h2 id={titleId} className="tv-alert-title">{title}</h2>
        {given(body) ? <div id={msgId} className="tv-alert-message">{body}</div> : message && <p id={msgId} className="tv-alert-message">{message}</p>}
        <div className="tv-alert-actions">
          {acts.map((a, i) => (
            <TVButton key={i} label={a.label} role={a.role === "destructive" ? "destructive" : a.role === "cancel" ? "default" : "primary"} onPress={() => close(a)} />
          ))}
        </div>
      </div>
    </div>
  ) : null;
  return (
    <>
      {(triggerLabel || given(triggerContent)) && <div ref={trigger} className="tv-alert-trigger" data-tv-row>
        <TVButton label={triggerLabel ?? title} icon={triggerIcon} role={triggerRole} onPress={() => setOpen(true)}>{triggerContent}</TVButton>
      </div>}
      {modal && (screen?.overlay ? createPortal(modal, screen.overlay) : modal)}
    </>
  );
}

export type TvHeroVariant = "banner" | "focus";

/**
 * A hero at the top of a TV screen.
 *
 * `banner` (Fire TV's featured row, the default): a rounded panel with an accent eyebrow, a big
 * title, a summary and its children (usually a TVButtonRow) under the text; `pages` draws pager
 * dots; on the right, an orbit (the lead's dot with the project glyphs in `glyphs` around it), or
 * the `icon` large.
 *
 * `focus` (tvOS): no panel; it follows focus. It shows the focused agent card (a thread or a
 * project): glyph tile and mono eyebrow, the title at display size, its status shape and word with
 * the activity line, a description, and two buttons: the item's own action ("Open thread",
 * "Decide now" for anything waiting, "Open project") and "Ask your agent". `title` and `summary`
 * stand in until there's a card to follow.
 */
/** A hero's regions a design replaces. Banner: art, body (eyebrow, title, summary), actions, pager.
 *  Focus: feature and actions, drawn from the focused card's feature (undefined until one is). */
export type TvHeroParts = {
  art?: ReactNode; body?: ReactNode; actions?: ReactNode; pager?: ReactNode;
  feature?: (f: TvFeature | undefined) => ReactNode;
  focusActions?: (f: TvFeature) => ReactNode;
};

export function TVHero({ variant = "banner", eyebrow, title, summary, icon, tone = "accent", pages, glyphs, onAsk, parts = {}, children }: {
  variant?: TvHeroVariant; eyebrow?: string; title?: string; summary?: string; icon?: string; tone?: TvTone; pages?: number; glyphs?: string[];
  onAsk?: (f?: TvFeature) => void; parts?: TvHeroParts; children?: ReactNode;
}) {
  if (variant === "focus") return <FocusHero title={title} summary={summary} onAsk={onAsk} feature={parts.feature} actions={parts.focusActions} />;
  const dots = Math.max(0, Math.min(8, pages ?? 0));
  const orbit = !!glyphs?.length || !icon;
  const actions = given(parts.actions) ? parts.actions : children;
  return (
    <section className="tv-hero" data-variant="banner" data-tone={tone} data-tv-row aria-label={title}>
      {given(parts.art) ? <div className="tv-hero-art-slot" aria-hidden="true">{parts.art}</div> : orbit ? (
        <div className="tv-hero-orbit" aria-hidden="true">
          <span className="tv-ho-ring" /><span className="tv-ho-dashed" /><span className="tv-ho-lead" />
          {(glyphs ?? []).slice(0, 3).map((g, i) => <span key={i} className="tv-ho-glyph" data-i={i}>{g.slice(0, 3)}</span>)}
        </div>
      ) : icon && <Icon name={icon} className="tv-hero-art" aria-hidden="true" />}
      <div className="tv-hero-text">
        {given(parts.body) ? parts.body : (<>
          {eyebrow && <div className="tv-hero-eyebrow">{eyebrow}</div>}
          {title && <h2 className="tv-hero-title">{title}</h2>}
          {summary && <p className="tv-hero-summary">{summary}</p>}
        </>)}
      </div>
      {actions && <div className="tv-hero-actions">{actions}</div>}
      {given(parts.pager) ? <div className="tv-hero-pager">{parts.pager}</div>
        : dots > 1 && <div className="tv-hero-pager" aria-hidden="true">{Array.from({ length: dots }, (_, i) => <span key={i} data-on={i === 0 || undefined} />)}</div>}
    </section>
  );
}

function FocusHero({ title, summary, onAsk, feature, actions }: {
  title?: string; summary?: string; onAsk?: (f?: TvFeature) => void;
  feature?: (f: TvFeature | undefined) => ReactNode; actions?: (f: TvFeature) => ReactNode;
}) {
  const store = useTvScreen()?.features;
  useSyncExternalStore(store?.subscribe ?? noopSub, store?.getVersion ?? zero);
  const f = store?.current();
  const status = f?.status;
  return (
    <section className="tv-hero" data-variant="focus" data-tv-row data-tv-follow aria-label={f ? `${f.title}, ${f.statusWord ?? ""}` : title} aria-live="polite">
      {feature ? <div className="tv-hero-text">{feature(f)}</div> : <div className="tv-hero-text">
        {f?.eyebrow && <div className="tv-fhero-eyebrow">{f.glyph && <TvGlyph glyph={f.glyph} size={40} />}<span>{f.eyebrow}</span></div>}
        <h2 className="tv-fhero-title">{f?.title ?? title}</h2>
        {f && (f.statusWord || f.line) && (
          <div className="tv-fhero-status" data-status={status}>
            {status && <TvStatusShape status={status === "idle" && f.kind === "project" ? "idle" : status} size={26} />}
            {f.statusWord && <span className="tv-fhero-word">{f.statusWord}</span>}
            {f.line && <span className="tv-fhero-line">· {f.line}</span>}
          </div>
        )}
        {(f ? f.desc : summary) && <p className="tv-fhero-desc">{f ? f.desc : summary}</p>}
      </div>}
      {f && (
        <div className="tv-buttons tv-hero-actions" role="group" aria-label="Actions" data-tv-group="hero">
          {actions ? actions(f) : (<>
            <TVButton label={f.action} role="primary" onPress={() => f.onPress?.()} />
            {onAsk && <TVButton label="Ask your agent" agent onPress={() => onAsk(f)} />}
          </>)}
        </div>
      )}
    </section>
  );
}
const noopSub = () => () => {};
const zero = () => 0;

/**
 * The voice hint: a microphone in a ring and a short line ("Hold to talk to your agent"), never
 * focusable. `corner` pins it to the bottom right of the screen; `inline` floats it at the right
 * end of the row it sits before (beside the next section's title) without taking space.
 */
export function TVVoiceHint({ label = "Hold to talk to your agent", placement = "corner" }: { label?: string; placement?: "corner" | "inline" }) {
  const hud = useTvScreen()?.hud;
  const el = (
    <p className="tv-voice" data-placement={placement}>
      <span className="tv-voice-mic" aria-hidden="true">
        <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2.4" strokeLinecap="round"><rect x="9" y="3" width="6" height="11" rx="3" /><path d="M5 11a7 7 0 0 0 14 0M12 18v3" /></svg>
      </span>
      {label}
    </p>
  );
  // A corner hint shows only while its place in the layout does (not from a hidden tab's panel).
  const marker = useRef<HTMLSpanElement>(null);
  const [shown, setShown] = useState(true);
  useEffect(() => {
    const m = marker.current;
    if (!m || placement === "inline") return;
    const check = () => setShown(!m.closest("[hidden]"));
    check();
    const panel = m.closest(".tv-tabpanel");
    if (!panel) return;
    const mo = new MutationObserver(check);
    mo.observe(panel, { attributes: true, attributeFilter: ["hidden"] });
    return () => mo.disconnect();
  }, [placement]);
  if (placement === "inline") return <div className="tv-voice-anchor">{el}</div>;
  return <><span ref={marker} style={{ display: "none" }} />{shown && (hud ? createPortal(el, hud) : el)}</>;
}

// ---------------------------------------------------------------------------------------------
// The lead on a TV (Lead.dc.html, mode tv): the system layer has no hot corner on a TV, so the lead
// is a bar in the screen's header: a way back to the void, and "● Your agent · 1 waiting · 1
// failed", which opens the palette. Drawn by shell/LeadCorner.tsx when the device is a TV; it
// sits in the TV screen's lead slot (so the remote reaches it), else floats at the top right.

export function LeadTVBar({ needs, onOpen, onHome, state = "ready" }: {
  /** "1 waiting · 1 failed" (shell/leadModel.ts needsOf().label); empty when nothing needs you. */
  needs?: string;
  onOpen: () => void;
  onHome?: () => void;
  /** The lead's presence (ds/presence.tsx PresenceState): the dot breathes while it works. */
  state?: string;
}) {
  const slot = useLeadSlot();
  const note = leadBarNote(needs);
  const bar = (
    <div className={slot ? "tv-lead" : "tv-lead tv-lead-floating"} role="group" aria-label="Your agent" data-state={state}>
      {onHome && (
        <button type="button" className="tv-lead-home" aria-label="Back to the void" onClick={onHome}>
          <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.6" aria-hidden="true"><circle cx="12" cy="12" r="9" /><circle cx="12" cy="12" r="3.5" fill="currentColor" /></svg>
        </button>
      )}
      <button type="button" className="tv-lead-open" onClick={onOpen} aria-label={`Your agent${needs ? `: ${needs}` : ""}. Opens the palette.`}>
        <span className="tv-agent-dot" aria-hidden="true" />Your agent
        {note && <span className="tv-lead-note">{note}</span>}
      </button>
    </div>
  );
  return slot ? createPortal(bar, slot) : bar;
}
