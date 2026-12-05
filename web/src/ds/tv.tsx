// TV components (tvOS HIG, docs/research/tvos-hig.md): a 10-foot UI driven by a remote. TVScreen
// is the focus engine's root: arrow keys (and TV remotes' direction keys) move focus spatially
// between focusables, Enter/Select activates, Escape/Backspace/Back is Menu/Back. Everything is
// sized in canvas units (--u = 1/1920 of the screen's width), so a design in tvOS points renders
// the same on any TV browser and in a small preview. Focused cards lift, cast a shadow and tilt
// (parallax); under reduce motion they highlight instead. Original art: the project's icons on
// theme-tone gradients, the theme's fonts.

import {
  createContext, useCallback, useContext, useEffect, useId, useLayoutEffect, useMemo, useRef, useState,
  type CSSProperties, type KeyboardEvent as ReactKeyboardEvent, type ReactNode,
} from "react";
import { createPortal } from "react-dom";
import { Icon } from "./icons";
import { useReducedMotion } from "./sizeClass";
import {
  arrivalPointer, backTarget, focusEffect, FocusMemory, initialFocus, isBackKey, keyToDir, move, orderTvAlertActions,
  type Dir, type FocusNode, type TvAlertAction,
} from "./tvModel";
import "./tv.css";

export type TvTone = "default" | "accent" | "success" | "warning" | "danger" | "info";

// ---------------------------------------------------------------------------------------------
// The focus engine (DOM side). The geometry and policy are in tvModel.ts.

const FOCUSABLE = 'button:not([disabled]), a[href], [tabindex]:not([tabindex="-1"]), input:not([disabled]), select:not([disabled]), textarea:not([disabled])';

type ScreenCtx = { overlay: HTMLElement | null; reduced: boolean; root: HTMLElement | null };
const TvScreenContext = createContext<ScreenCtx | null>(null);
export const useTvScreen = () => useContext(TvScreenContext);

const ids = new WeakMap<Element, string>();
let seq = 0;
const idOf = (el: Element) => { let v = ids.get(el); if (!v) { v = `f${++seq}`; ids.set(el, v); } return v; };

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
    const pref = s.querySelector<HTMLElement>("[data-tv-autofocus]");
    const tabbar = s.querySelector<HTMLElement>("[data-tv-tabbar]")?.dataset.tvGroup;
    const content = nodes.filter((n) => !tabbar || n.group !== tabbar);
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
// Layout

/**
 * The TV screen: a 1920×1080-unit canvas with overscan-safe insets (60 top and bottom, 80 at the
 * sides) and the focus engine. `fullScreen` fills the viewport (a TV); otherwise it's a 16:9
 * preview that scales with its container (the gallery).
 */
export function TVScreen({ label, title, eyebrow, fullScreen = false, autoFocus = fullScreen, children }: {
  label: string; title?: string; eyebrow?: string; fullScreen?: boolean; autoFocus?: boolean; children?: ReactNode;
}) {
  const root = useRef<HTMLDivElement>(null);
  const reduced = useReducedMotion();
  const [overlay, setOverlay] = useState<HTMLElement | null>(null);
  const [rootEl, setRootEl] = useState<HTMLElement | null>(null);
  useLayoutEffect(() => setRootEl(root.current), []);
  const { onKeyDown } = useFocusEngine(root, reduced, autoFocus);
  const ctx = useMemo(() => ({ overlay, reduced, root: rootEl }), [overlay, reduced, rootEl]);
  return (
    <TvScreenContext.Provider value={ctx}>
      <div ref={root} className="tv-screen" data-full={fullScreen || undefined} data-reduced={reduced || undefined} onKeyDown={onKeyDown}
        role="region" aria-label={label} aria-roledescription="TV screen">
        <div className="tv-canvas">
          {(title || eyebrow) && (
            <header className="tv-screen-head" data-tv-row>
              {eyebrow && <div className="tv-eyebrow">{eyebrow}</div>}
              {title && <h2 className="tv-title-2">{title}</h2>}
            </header>
          )}
          {children}
        </div>
        <div ref={setOverlay} className="tv-overlay-host" />
      </div>
    </TvScreenContext.Provider>
  );
}

/**
 * The tvOS tab bar: at the top (68 units tall, 46 from the top), translucent with an opaque
 * selected tab. Moving focus along it switches tabs (selection follows focus); Down or Select
 * enters the content; Back from the content returns here.
 */
export function TVTabBar({ label, tabs, selected: selectedProp, onChange }: {
  label: string; tabs: { id: string; label: string; icon?: string; badge?: string | number; content: ReactNode }[];
  selected?: string; onChange?: (id: string) => void;
}) {
  const group = useId();
  const [own, setOwn] = useState(tabs[0]?.id);
  const selected = selectedProp && tabs.some((t) => t.id === selectedProp) ? selectedProp : own && tabs.some((t) => t.id === own) ? own : tabs[0]?.id;
  const select = (id: string) => { setOwn(id); onChange?.(id); };
  const panelId = (id: string) => `${group}-panel-${id}`;
  const tabId = (id: string) => `${group}-tab-${id}`;
  return (
    <div className="tv-tabview">
      <div className="tv-tabbar-row" data-tv-row>
        <div className="tv-tabbar" role="tablist" aria-label={label} data-tv-group={group} data-tv-tabbar>
          {tabs.map((t) => (
            <button key={t.id} type="button" role="tab" id={tabId(t.id)} className="tv-tab" aria-selected={t.id === selected} aria-controls={panelId(t.id)}
              tabIndex={t.id === selected ? 0 : -1}
              onFocus={() => { if (t.id !== selected) select(t.id); }}
              onClick={() => select(t.id)}>
              {t.icon && <Icon name={t.icon} className="tv-tab-icon" aria-hidden="true" />}
              <span>{t.label}</span>
              {t.badge !== undefined && t.badge !== "" && <span className="tv-count" aria-label={`${t.badge} new`}>{t.badge}</span>}
            </button>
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

/** A titled row of content laid out on the tvOS grid: 1-6 equal columns, 40-unit gutters. */
export function TVSection({ title, columns = 1, children }: { title?: string; columns?: number; children?: ReactNode }) {
  return (
    <section className="tv-section" data-tv-row aria-label={title}>
      {title && <h3 className="tv-section-title">{title}</h3>}
      <div className="tv-section-grid" style={{ ["--cols" as string]: Math.max(1, Math.min(6, columns)) }}>{children}</div>
    </section>
  );
}

/**
 * A horizontal shelf (a Top Shelf-style row): a title and a row of cards that scrolls sideways as
 * focus moves along it, past the side insets to the screen's edge. It remembers its last focused
 * card, so coming back to the row returns there.
 */
export function TVShelf({ title, children, empty }: { title?: string; children?: ReactNode; empty?: string }) {
  const group = useId();
  const has = Array.isArray(children) ? children.some(Boolean) : !!children;
  return (
    <section className="tv-shelf" data-tv-row aria-label={title}>
      {title && <h3 className="tv-section-title">{title}</h3>}
      <div className="tv-shelf-scroller" data-tv-scroller data-tv-group={group} role="list">
        {has ? children : <div className="tv-shelf-empty" role="listitem">{empty ?? "Nothing here yet"}</div>}
      </div>
    </section>
  );
}

// ---------------------------------------------------------------------------------------------
// Focusable items

/** Tracks focus and the parallax input for an item: the arrival direction, then a pointer or touch surface if there is one. */
function useFocusLift(size?: "small" | "medium" | "large") {
  const reduced = useReducedMotion();
  const [focused, setFocused] = useState(false);
  const [pointer, setPointer] = useState<{ x: number; y: number } | undefined>();
  const settle = useRef<number | undefined>(undefined);
  const fx = focusEffect({ focused, reducedMotion: reduced, pointer, size });
  const style = { "--lift": fx.scale, "--tilt-x": `${fx.tiltX}deg`, "--tilt-y": `${fx.tiltY}deg`, "--tx": fx.tiltX, "--ty": fx.tiltY } as CSSProperties;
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

export type TVCardProps = {
  title: string; subtitle?: string; icon?: string; tone?: TvTone; badge?: string; status?: string;
  progress?: number; size?: "small" | "medium" | "large"; style?: "lockup" | "tile"; autoFocus?: boolean; onPress?: () => void;
};

/**
 * A focusable card: a lockup (art with the title under it, moving as one piece) or a tile (the
 * title on the art). Art is an icon on a tone gradient. On focus it lifts, casts a shadow and
 * tilts with a sheen; under reduce motion it highlights instead.
 */
export function TVCard({ title, subtitle, icon = "sparkle", tone = "default", badge, status, progress, size = "medium", style = "lockup", autoFocus, onPress }: TVCardProps) {
  const { fx, style: vars, handlers } = useFocusLift(size);
  const pct = progress === undefined ? undefined : Math.max(0, Math.min(1, progress));
  const name = [title, subtitle, status, badge, pct !== undefined ? `${Math.round(pct * 100)}% done` : ""].filter(Boolean).join(", ");
  return (
    <div className="tv-card-cell" role="listitem">
      <button type="button" className="tv-card" data-size={size} data-style={style} data-tone={tone} data-shine={fx.shine || undefined}
        data-lifted={fx.shadow === "lifted" || undefined} data-tv-autofocus={autoFocus || undefined} style={vars} aria-label={name}
        onClick={onPress} {...handlers}>
        <span className="tv-card-art" aria-hidden="true">
          <Icon name={icon} className="tv-card-icon" />
          {badge && <span className="tv-card-badge">{badge}</span>}
          {style === "tile" && <span className="tv-card-overlay"><span className="tv-card-title">{title}</span>{subtitle && <span className="tv-card-sub">{subtitle}</span>}</span>}
          {pct !== undefined && <span className="tv-card-progress"><span style={{ width: `${pct * 100}%` }} /></span>}
          <span className="tv-card-sheen" />
        </span>
        {style === "lockup" && (
          <span className="tv-card-caption" aria-hidden="true">
            <span className="tv-card-title">{title}</span>
            {(subtitle || status) && <span className="tv-card-sub">{status && <span className="tv-card-status" data-tone={tone}>{status}</span>}{subtitle}</span>}
          </span>
        )}
      </button>
    </div>
  );
}

/** A big, glanceable number: label, value, a delta and an optional sparkline. Focusable only when it does something. */
export function TVStatTile({ label, value, unit, delta, tone = "default", icon, trend, onPress }: {
  label: string; value: string | number; unit?: string; delta?: string; tone?: TvTone; icon?: string; trend?: number[]; onPress?: () => void;
}) {
  const { fx, style, handlers } = useFocusLift("large");
  const body = (
    <>
      <span className="tv-stat-label">{icon && <Icon name={icon} aria-hidden="true" />}{label}</span>
      <span className="tv-stat-value">{value}{unit && <small>{unit}</small>}</span>
      {delta && <span className="tv-stat-delta">{delta}</span>}
      {trend && trend.length > 1 && <Spark data={trend} />}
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
export function TVChart({ title, labels, data, unit, kind = "bar", tone = "accent", summary }: {
  title: string; labels: string[]; data: number[]; unit?: string; kind?: "bar" | "line" | "area"; tone?: TvTone; summary?: string;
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
      <figcaption className="tv-chart-head">
        <span className="tv-chart-title">{title}</span>
        <span className="tv-chart-value">{fmtv(latest)}</span>
        {summary && <span className="tv-chart-summary">{summary}</span>}
      </figcaption>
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
export function TVList({ title, items, empty }: {
  title?: string; empty?: string;
  items: { id: string; title: string; subtitle?: string; value?: string; icon?: string; tone?: TvTone; onPress?: () => void }[];
}) {
  const group = useId();
  return (
    <section className="tv-list-wrap" aria-label={title}>
      {title && <h3 className="tv-section-title" data-tv-row>{title}</h3>}
      <div className="tv-list" role="list" data-tv-group={group}>
        {items.length ? items.map((it) => <TVListRow key={it.id} {...it} />) : <div className="tv-shelf-empty" role="listitem">{empty ?? "Nothing here yet"}</div>}
      </div>
    </section>
  );
}

function TVListRow({ title, subtitle, value, icon, tone = "default", onPress }: { title: string; subtitle?: string; value?: string; icon?: string; tone?: TvTone; onPress?: () => void }) {
  const { style, handlers, fx } = useFocusLift("large");
  return (
    <div role="listitem" data-tv-row>
      <button type="button" className="tv-row" data-tone={tone} style={style} data-lifted={fx.shadow === "lifted" || undefined} onClick={onPress} {...handlers}>
        {icon && <span className="tv-row-icon" aria-hidden="true"><Icon name={icon} /></span>}
        <span className="tv-row-text"><span className="tv-row-title">{title}</span>{subtitle && <span className="tv-row-sub">{subtitle}</span>}</span>
        {value && <span className="tv-row-value">{value}</span>}
      </button>
    </div>
  );
}

export type TVButtonDef = { label: string; icon?: string; role?: "default" | "primary" | "destructive"; onPress?: () => void };

/** A row of large TV buttons (66 units tall): translucent at rest, bright and lifted when focused. */
export function TVButtonRow({ label, buttons }: { label: string; buttons: TVButtonDef[] }) {
  const group = useId();
  return (
    <div className="tv-buttons" role="group" aria-label={label} data-tv-group={group} data-tv-row>
      {buttons.map((b, i) => <TVButton key={i} {...b} />)}
    </div>
  );
}

export function TVButton({ label, icon, role = "default", onPress, autoFocus }: TVButtonDef & { autoFocus?: boolean }) {
  const { style, handlers, fx } = useFocusLift("small");
  return (
    <button type="button" className="tv-button" data-role={role} style={style} data-lifted={fx.shadow === "lifted" || undefined}
      data-tv-autofocus={autoFocus || undefined} autoFocus={autoFocus} onClick={onPress} {...handlers}>
      {icon && <Icon name={icon} aria-hidden="true" />}<span>{label}</span>
    </button>
  );
}

export type TVAlertAction = TvAlertAction;

/**
 * A TV alert: a centred modal card over a dimmed screen, title, message and up to three stacked
 * buttons. Focus starts on the default button and stays inside; Menu/Back cancels. Presented by
 * its own trigger button, or controlled with `open`.
 */
export function TVAlert({ title, message, actions, triggerLabel, triggerIcon, triggerRole = "default", open: openProp, onOpenChange }: {
  title: string; message?: string; actions: TVAlertAction[]; triggerLabel?: string; triggerIcon?: string; triggerRole?: TVButtonDef["role"];
  open?: boolean; onOpenChange?: (open: boolean) => void;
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
      <div ref={box} className="tv-alert" role="alertdialog" aria-modal="true" aria-labelledby={titleId} aria-describedby={message ? msgId : undefined} data-tv-modal>
        <h2 id={titleId} className="tv-alert-title">{title}</h2>
        {message && <p id={msgId} className="tv-alert-message">{message}</p>}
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
      {triggerLabel && <div ref={trigger} className="tv-alert-trigger" data-tv-row><TVButton label={triggerLabel} icon={triggerIcon} role={triggerRole} onPress={() => setOpen(true)} /></div>}
      {modal && (screen?.overlay ? createPortal(modal, screen.overlay) : modal)}
    </>
  );
}

/** A full-width hero: eyebrow, a big title, a short summary on a tone gradient, with its children (usually a TVButtonRow) below. */
export function TVHero({ eyebrow, title, summary, icon, tone = "accent", children }: {
  eyebrow?: string; title: string; summary?: string; icon?: string; tone?: TvTone; children?: ReactNode;
}) {
  return (
    <section className="tv-hero" data-tone={tone} data-tv-row aria-label={title}>
      {icon && <Icon name={icon} className="tv-hero-art" aria-hidden="true" />}
      <div className="tv-hero-text">
        {eyebrow && <div className="tv-eyebrow">{eyebrow}</div>}
        <h2 className="tv-hero-title">{title}</h2>
        {summary && <p className="tv-hero-summary">{summary}</p>}
      </div>
      {children && <div className="tv-hero-actions">{children}</div>}
    </section>
  );
}
