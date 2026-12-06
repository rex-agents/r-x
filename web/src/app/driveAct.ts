// How an agent acts on this screen (app/drive.ts): like a person would. Its cursor glides to the
// element along a curve, presses (a ripple), and real pointer and mouse events fire at that point,
// so react-aria (usePress, useHover, the collections' keyboard handling), the gesture host
// (render/gestures.tsx) and plain DOM handlers all respond as to a mouse. Typing goes through the
// native value setter plus input events, a character at a time, so React-controlled fields keep
// their state; contenteditable editors get execCommand("insertText"). Keys fire keydown, keypress
// and keyup on the focused element, and the browser's own default (Tab moving focus, Enter
// activating a button, Space toggling, PageDown scrolling) is done here when nobody prevented it,
// since synthetic key events have no default action.

import { announce, isPrintable, parseKey, type DriveAgent, type DriveArgs, type DriveCommand, type KeyChord, type Point } from "./driveModel";
import { describe, resolveRef } from "./driveSnapshot";
import { cursorFor, moveCursor, pressDown, pressUp, say, setTyping } from "./driveCursors";
import { getApp, setApp } from "./store";
import { showHome } from "../shell/homeState";
import { navigate as routeTo } from "../shell/router";

const sleep = (ms: number) => new Promise<void>((r) => setTimeout(r, ms));
const frame = () => new Promise<void>((r) => requestAnimationFrame(() => r()));
const reduced = () => matchMedia("(prefers-reduced-motion: reduce)").matches || document.documentElement.dataset.motion === "none";
const isMac = () => /Mac|iPhone|iPad|iPod/.test(navigator.platform || navigator.userAgent);
/** Each agent is its own pointer (ids well clear of the person's mouse, which is 1). */
const pointerIds = new Map<string, number>();
const pointerId = (a: DriveAgent) => { if (!pointerIds.has(a.id)) pointerIds.set(a.id, 100 + pointerIds.size); return pointerIds.get(a.id)!; };
const hovered = new Map<string, Element>();

type Ctx = { agent: DriveAgent; signal: AbortSignal };
const check = (c: Ctx) => { if (c.signal.aborted) throw new Error(String(c.signal.reason ?? "cancelled")); };

// ---------- Events ----------

function mouseInit(p: Point, extra: MouseEventInit = {}): MouseEventInit {
  return { bubbles: true, cancelable: true, composed: true, view: window, clientX: p.x, clientY: p.y, screenX: p.x + (window.screenX || 0), screenY: p.y + (window.screenY || 0), ...extra };
}
function fire(target: Element, type: string, p: Point, extra: MouseEventInit = {}): boolean {
  return target.dispatchEvent(new MouseEvent(type, mouseInit(p, extra)));
}
function firePointer(c: Ctx, target: Element, type: string, p: Point, extra: PointerEventInit = {}): boolean {
  if (typeof PointerEvent === "undefined") return true;
  // pressure > 0 while down so react-aria sees a real mouse, not a "virtual" (screen reader) click.
  return target.dispatchEvent(new PointerEvent(type, { ...mouseInit(p), pointerId: pointerId(c.agent), pointerType: "mouse", isPrimary: true, width: 1, height: 1, pressure: 0, ...extra }));
}
const noBubble = { bubbles: false, cancelable: false };

/** Move this agent's pointer onto an element: out/leave on the last one, over/enter/move on this. */
function hoverTo(c: Ctx, target: Element, p: Point) {
  const prev = hovered.get(c.agent.id);
  if (prev && prev !== target && prev.isConnected) {
    firePointer(c, prev, "pointerout", p, { relatedTarget: target });
    fire(prev, "mouseout", p, { relatedTarget: target });
    for (let e: Element | null = prev; e && !e.contains(target); e = e.parentElement) {
      firePointer(c, e, "pointerleave", p, { ...noBubble, relatedTarget: target });
      fire(e, "mouseleave", p, { ...noBubble, relatedTarget: target });
    }
  }
  if (prev !== target) {
    firePointer(c, target, "pointerover", p, { relatedTarget: prev?.isConnected ? prev : null });
    fire(target, "mouseover", p, { relatedTarget: prev?.isConnected ? prev : null });
    const chain: Element[] = [];
    for (let e: Element | null = target; e && !(prev?.isConnected && e.contains(prev)); e = e.parentElement) chain.unshift(e);
    for (const e of chain) { firePointer(c, e, "pointerenter", p, noBubble); fire(e, "mouseenter", p, noBubble); }
    hovered.set(c.agent.id, target);
  }
  firePointer(c, target, "pointermove", p);
  fire(target, "mousemove", p);
}

const FOCUSABLE = "a[href],button,input,select,textarea,summary,[tabindex],[contenteditable=''],[contenteditable=true],[contenteditable=plaintext-only]";

/** The press itself: down, (focus, as a browser does on mousedown), up, click. */
async function press(c: Ctx, target: Element, p: Point, opts: { button?: number; detail?: number } = {}) {
  const button = opts.button ?? 0, buttons = button === 2 ? 2 : 1, detail = opts.detail ?? 1;
  pressDown(c.agent, button === 2 ? "right" : "click");
  // A pointerdown whose default is prevented (react-aria does) suppresses the compat mouse events, as in a browser.
  const compat = firePointer(c, target, "pointerdown", p, { button, buttons, pressure: 0.5, detail });
  if (compat) {
    if (fire(target, "mousedown", p, { button, buttons, detail })) {
      const f = target.closest(FOCUSABLE) as HTMLElement | null;
      if (f && !(f as HTMLButtonElement).disabled) { if (document.activeElement !== f) f.focus({ preventScroll: true }); }
      else if (document.activeElement instanceof HTMLElement && document.activeElement !== document.body && !document.activeElement.contains(target)) document.activeElement.blur();
    }
  }
  await pressUp(c.agent);
  // Up and click go where down went (a re-render may have replaced it: then to what's there now).
  const upTarget = target.isConnected ? target : document.elementFromPoint(p.x, p.y) ?? target;
  firePointer(c, upTarget, "pointerup", p, { button, buttons: 0, detail });
  if (compat) fire(upTarget, "mouseup", p, { button, buttons: 0, detail });
  if (button === 0) fire(upTarget, "click", p, { button, buttons: 0, detail });
  else if (button === 2) fire(upTarget, "contextmenu", p, { button, buttons: 0, detail });
}

// ---------- Getting there ----------

function inView(r: DOMRect) { return r.top >= 0 && r.left >= 0 && r.bottom <= innerHeight && r.right <= innerWidth; }

/** Where to point at an element: its centre (of the part on screen), the deepest element there. */
function aimAt(el: Element): { p: Point; target: Element } {
  const r = el.getBoundingClientRect();
  const l = Math.max(0, r.left), t = Math.max(0, r.top), rr = Math.min(innerWidth, r.right), b = Math.min(innerHeight, r.bottom);
  // The centre first, then a few other spots, in case a badge or overlay covers the middle.
  const spots = [[0.5, 0.5], [0.3, 0.5], [0.7, 0.5], [0.5, 0.3], [0.5, 0.7], [0.15, 0.5]];
  for (const [fx, fy] of spots) {
    const p = { x: l + (rr - l) * fx, y: t + (b - t) * fy };
    const hit = document.elementFromPoint(p.x, p.y);
    if (hit && (el === hit || el.contains(hit))) return { p, target: hit };
  }
  return { p: { x: (l + rr) / 2, y: (t + b) / 2 }, target: el };
}

/** Bring an element on screen if it isn't, glide the cursor to it and hover it. */
async function approach(c: Ctx, el: Element): Promise<{ p: Point; target: Element }> {
  if (!inView(el.getBoundingClientRect())) {
    el.scrollIntoView({ block: "nearest", inline: "nearest", behavior: reduced() ? "auto" : "smooth" });
    await sleep(reduced() ? 30 : 380);
  }
  check(c);
  let aim = aimAt(el);
  await moveCursor(c.agent, aim.p, c.signal);
  check(c);
  aim = aimAt(el); // it may have moved while the cursor travelled
  hoverTo(c, aim.target, aim.p);
  return aim;
}

// ---------- Typing ----------

const isTextField = (el: Element | null): el is HTMLInputElement | HTMLTextAreaElement =>
  el instanceof HTMLTextAreaElement || (el instanceof HTMLInputElement && !["checkbox", "radio", "button", "submit", "reset", "range", "color", "file", "image", "hidden"].includes(el.type));
const isEditable = (el: Element | null): boolean => el instanceof HTMLElement && el.isContentEditable;

/** The field to type into: the element itself, or the text field inside it (a Composer, a SearchField). */
function fieldIn(el: Element): HTMLElement | null {
  if (isTextField(el) || isEditable(el)) return el as HTMLElement;
  return el.querySelector("textarea, input:not([type=hidden]):not([type=checkbox]):not([type=radio]), [contenteditable=''], [contenteditable=true]") as HTMLElement | null;
}

function setNativeValue(el: HTMLInputElement | HTMLTextAreaElement, v: string) {
  // The prototype's setter, not the instance's: React tracks the instance's to tell its own writes from the user's.
  const proto = el instanceof HTMLTextAreaElement ? HTMLTextAreaElement.prototype : HTMLInputElement.prototype;
  Object.getOwnPropertyDescriptor(proto, "value")!.set!.call(el, v);
}

/** Insert text at the caret as a person typing would; false when a handler stopped it. */
function insertText(el: HTMLElement, text: string, inputType = "insertText"): boolean {
  if (isEditable(el)) return document.execCommand(inputType === "insertLineBreak" ? "insertLineBreak" : "insertText", false, text);
  if (!isTextField(el)) return false;
  if (!el.dispatchEvent(new InputEvent("beforeinput", { bubbles: true, cancelable: true, inputType, data: text }))) return false;
  const v = el.value;
  let s = v.length, e = v.length;
  try { s = el.selectionStart ?? v.length; e = el.selectionEnd ?? v.length; } catch { /* email/number inputs have no selection */ }
  setNativeValue(el, v.slice(0, s) + text + v.slice(e));
  try { el.setSelectionRange(s + text.length, s + text.length); } catch { /* no selection API */ }
  el.dispatchEvent(new InputEvent("input", { bubbles: true, inputType, data: text }));
  return true;
}

function deleteText(el: HTMLElement, back: boolean) {
  if (isEditable(el)) { document.execCommand(back ? "delete" : "forwardDelete"); return; }
  if (!isTextField(el)) return;
  const v = el.value;
  let s = v.length, e = v.length;
  try { s = el.selectionStart ?? v.length; e = el.selectionEnd ?? v.length; } catch { /* no selection */ }
  if (s === e) { if (back && s > 0) s--; else if (!back && e < v.length) e++; else return; }
  setNativeValue(el, v.slice(0, s) + v.slice(e));
  try { el.setSelectionRange(s, s); } catch { /* no selection */ }
  el.dispatchEvent(new InputEvent("input", { bubbles: true, inputType: back ? "deleteContentBackward" : "deleteContentForward" }));
}

function clearField(el: HTMLElement) {
  if (isEditable(el)) { el.focus(); document.execCommand("selectAll"); document.execCommand("delete"); return; }
  if (!isTextField(el) || !el.value) return;
  setNativeValue(el, "");
  el.dispatchEvent(new InputEvent("input", { bubbles: true, inputType: "deleteContentBackward" }));
}

function keyEvent(target: Element, type: string, k: KeyChord, repeat = false) {
  return target.dispatchEvent(new KeyboardEvent(type, {
    key: k.key, code: k.code, bubbles: true, cancelable: true, composed: true, view: window, repeat,
    metaKey: k.meta, ctrlKey: k.ctrl, shiftKey: k.shift, altKey: k.alt,
    ...(type === "keypress" ? { charCode: k.key.charCodeAt(0), keyCode: k.key.charCodeAt(0) } : { keyCode: legacyCode(k.key) }),
  }));
}
function legacyCode(key: string): number {
  const m: Record<string, number> = { Enter: 13, Escape: 27, Tab: 9, Backspace: 8, Delete: 46, " ": 32, ArrowLeft: 37, ArrowUp: 38, ArrowRight: 39, ArrowDown: 40, PageUp: 33, PageDown: 34, Home: 36, End: 35 };
  return m[key] ?? (key.length === 1 ? key.toUpperCase().charCodeAt(0) : 0);
}

const activeEl = () => (document.activeElement && document.activeElement !== document.documentElement ? document.activeElement : document.body);

// ---------- Keys' defaults ----------

function tabbables(): HTMLElement[] {
  const modal = [...document.querySelectorAll("[aria-modal=true]")].pop();
  const root = modal ?? document.body;
  return [...root.querySelectorAll<HTMLElement>(FOCUSABLE)].filter((e) => {
    // A native radio group is one tab stop: its checked radio (or its first, when none is).
    if (e instanceof HTMLInputElement && e.type === "radio" && e.name) {
      const group = radioGroup(e);
      if (e !== (group.find((r) => r.checked) ?? group[0])) return false;
    }
    if (e.tabIndex < 0 || (e as HTMLButtonElement).disabled || e.closest("[inert], .agent-cursors, [aria-hidden=true]")) return false;
    const r = e.getBoundingClientRect();
    return r.width > 0 && r.height > 0 && (e.checkVisibility?.({ checkVisibilityCSS: true } as never) ?? true);
  });
}

function radioGroup(r: HTMLInputElement): HTMLInputElement[] {
  const scope = r.form ?? r.ownerDocument;
  return [...scope.querySelectorAll<HTMLInputElement>(`input[type=radio][name="${CSS.escape(r.name)}"]`)].filter((x) => !x.disabled);
}

function scrollerOf(el: Element | null): Element {
  for (let e = el; e && e !== document.body; e = e.parentElement) {
    const s = getComputedStyle(e);
    if (/(auto|scroll|overlay)/.test(s.overflowY) && e.scrollHeight > e.clientHeight + 1) return e;
  }
  // Nothing scrolls around it: the biggest scroll area on screen, else the page.
  let best: Element | null = null, area = 0;
  for (const e of document.querySelectorAll("*")) {
    if (e.scrollHeight <= e.clientHeight + 1 || e.closest(".agent-cursors")) continue;
    const s = getComputedStyle(e);
    if (!/(auto|scroll|overlay)/.test(s.overflowY)) continue;
    const r = e.getBoundingClientRect(), a = r.width * r.height;
    if (a > area) { area = a; best = e; }
  }
  return best ?? document.scrollingElement ?? document.documentElement;
}

/** What the browser would do for an unprevented key (synthetic events don't do it themselves). */
function keyDefault(t: Element, k: KeyChord) {
  if (k.ctrl || k.meta || k.alt) return;
  const native = t.matches("button, summary, input[type=button], input[type=submit], input[type=reset], a[href]");
  if (k.key === "Enter") {
    if (native || t.matches("[role=button], [role=link], [role=menuitem]")) (t as HTMLElement).click();
    else if (t instanceof HTMLInputElement && t.form) t.form.requestSubmit();
    else if (t instanceof HTMLTextAreaElement || isEditable(t)) insertText(t as HTMLElement, "\n", isEditable(t) ? "insertLineBreak" : "insertLineBreak");
    return;
  }
  if (k.key === "Tab") {
    const all = tabbables();
    if (!all.length) return;
    const i = all.indexOf(t as HTMLElement);
    const next = all[(i < 0 ? (k.shift ? all.length - 1 : 0) : (i + (k.shift ? -1 : 1) + all.length) % all.length)];
    next.focus();
    return;
  }
  // Arrows move through a native radio group, checking as they go.
  if (t instanceof HTMLInputElement && t.type === "radio" && t.name && /^Arrow/.test(k.key)) {
    const g = radioGroup(t), i = g.indexOf(t), d = k.key === "ArrowRight" || k.key === "ArrowDown" ? 1 : -1;
    const next = g[(i + d + g.length) % g.length];
    next.focus();
    next.click();
    return;
  }
  if (k.key === "Backspace" || k.key === "Delete") { deleteText(t as HTMLElement, k.key === "Backspace"); return; }
  if (isTextField(t) || isEditable(t)) { if (isPrintable(k)) insertText(t as HTMLElement, k.key); return; }
  if (k.key === " " && (native || t.matches("input[type=checkbox], input[type=radio]"))) { (t as HTMLElement).click(); return; }
  const page = scrollerOf(t);
  const dy = { ArrowDown: 40, ArrowUp: -40, PageDown: page.clientHeight * 0.85, PageUp: -page.clientHeight * 0.85, " ": page.clientHeight * 0.85, Home: -page.scrollHeight, End: page.scrollHeight }[k.key];
  if (dy) page.scrollBy({ top: dy, behavior: reduced() ? "auto" : "smooth" });
}

/** Press one key chord on the focused element. */
function pressKey(spec: string) {
  const k = parseKey(spec, isMac());
  const t = activeEl();
  const go = keyEvent(t, "keydown", k);
  let def = go;
  if (go && isPrintable(k)) def = keyEvent(t, "keypress", k);
  if (def && k.key !== " ") keyDefault(t, k);
  // Space activates on keyup, as browsers do.
  const up = keyEvent(activeEl(), "keyup", k);
  if (def && up && k.key === " ") keyDefault(t, k);
}

// ---------- Actions ----------

async function typeInto(c: Ctx, a: DriveArgs): Promise<string> {
  let field: HTMLElement | null;
  if (a.ref) {
    const el = resolveRef(a.ref);
    field = fieldIn(el);
    if (!field) throw new Error(`${a.ref} isn't a text field: type needs a textbox (or nothing, to type where the focus is)`);
    const { p, target } = await approach(c, field);
    if (document.activeElement !== field) await press(c, target, p);
    if (document.activeElement !== field) field.focus();
  } else {
    const f = activeEl();
    field = fieldIn(f) && (f === fieldIn(f)) ? (f as HTMLElement) : null;
    if (!field) throw new Error("nothing to type into: give the ref of a text field, or click one first");
    const r = field.getBoundingClientRect();
    await moveCursor(c.agent, { x: r.left + Math.min(r.width / 2, 40), y: r.top + r.height / 2 }, c.signal);
  }
  const name = describe(field).name;
  if (a.clear) clearField(field);
  const text = a.text ?? "";
  let typed = "";
  const fast = reduced();
  for (const ch of text) {
    check(c);
    typed += ch;
    setTyping(c.agent, typed);
    if (ch === "\n") { pressKey("Enter"); }
    else {
      const k = parseKey(ch === "+" ? "+" : ch, isMac());
      const t = activeEl();
      if (keyEvent(t, "keydown", k) && keyEvent(t, "keypress", k)) insertText(field, ch);
      keyEvent(activeEl(), "keyup", k);
    }
    await sleep(fast ? 4 : 25 + Math.random() * 35);
  }
  if (a.submit) { await sleep(fast ? 0 : 200); pressKey("Enter"); }
  setTimeout(() => setTyping(c.agent, undefined), fast ? 0 : 500);
  return name;
}

async function scroll(c: Ctx, a: DriveArgs): Promise<string> {
  const base = a.ref ? resolveRef(a.ref) : document.elementFromPoint(innerWidth / 2, innerHeight / 2);
  const sc = scrollerOf(base);
  const host = a.ref ? base! : sc;
  const r = (host === document.scrollingElement ? document.body : host).getBoundingClientRect();
  const p = { x: Math.max(8, Math.min(innerWidth - 8, r.left + r.width / 2)), y: Math.max(8, Math.min(innerHeight - 8, r.top + Math.min(r.height / 2, innerHeight / 2))) };
  await moveCursor(c.agent, p, c.signal);
  const target = document.elementFromPoint(p.x, p.y) ?? sc;
  hoverTo(c, target, p);
  const dy = Number(a.dy) || 0;
  if (target.dispatchEvent(new WheelEvent("wheel", { ...mouseInit(p), deltaY: dy, deltaMode: 0 }))) sc.scrollBy({ top: dy, behavior: reduced() ? "auto" : "smooth" });
  await sleep(reduced() ? 30 : 420);
  return a.ref ? describe(base!).name : "";
}

const norm = (s: string) => s.replace(/\s+/g, " ").trim().toLowerCase();

/** The option, tab, radio or button within (or opened by) el whose name or value matches. */
function findChoice(scope: ParentNode, value: string): Element | null {
  const want = norm(value);
  const opts = [...scope.querySelectorAll("[role=option], [role=tab], [role=radio], [role=menuitem], [role=menuitemradio], [role=treeitem], option, button, input[type=radio]")]
    .filter((e) => !e.closest(".agent-cursors"));
  const nameOrValue = (e: Element) => [describe(e).name, e.getAttribute("data-key") ?? "", (e as HTMLInputElement).value ?? "", e.getAttribute("data-value") ?? ""].map(norm);
  return opts.find((e) => nameOrValue(e).includes(want)) ?? opts.find((e) => nameOrValue(e).some((n) => n && n.startsWith(want))) ?? null;
}

async function select(c: Ctx, a: DriveArgs): Promise<string> {
  if (!a.ref) throw new Error("select needs the ref of a picker, tab list or segmented control");
  const el = resolveRef(a.ref);
  const value = String(a.value ?? "");
  const name = describe(el).name;
  if (el instanceof HTMLSelectElement) {
    const o = [...el.options].find((x) => norm(x.label) === norm(value) || x.value === value) ?? [...el.options].find((x) => norm(x.label).startsWith(norm(value)));
    if (!o) throw new Error(`no option "${value}" in ${a.ref}: its options are ${[...el.options].map((x) => x.label).join(", ")}`);
    await approach(c, el);
    Object.getOwnPropertyDescriptor(HTMLSelectElement.prototype, "value")!.set!.call(el, o.value);
    el.dispatchEvent(new Event("input", { bubbles: true }));
    el.dispatchEvent(new Event("change", { bubbles: true }));
    return name;
  }
  // A segmented control, tab list or radio group: the choice is inside it.
  // Given one of its choices, the group it belongs to.
  const group = el.matches("[role=option], [role=tab], [role=radio]") ? el.closest("[role=radiogroup], [role=tablist], [role=listbox], [role=group]") ?? el.parentElement! : el;
  const inside = findChoice(group, value);
  if (inside) { const { p, target } = await approach(c, inside); await press(c, target, p); return name; }
  // A picker (a button that opens a listbox or menu): open it, then pick from what opened.
  const before = new Set(document.querySelectorAll("[role=listbox], [role=menu], [role=dialog]"));
  const { p, target } = await approach(c, el);
  await press(c, target, p);
  for (let i = 0; i < 20; i++) {
    await sleep(60);
    const pops = [...document.querySelectorAll("[role=listbox], [role=menu], [role=dialog]")].filter((x) => !before.has(x) || x.id === el.getAttribute("aria-controls"));
    for (const pop of pops) {
      const ch = findChoice(pop, value);
      if (ch) { await sleep(reduced() ? 0 : 150); const aim = await approach(c, ch); await press(c, aim.target, aim.p); return name; }
    }
  }
  throw new Error(`couldn't find "${value}" in ${a.ref} (${name}): look at its options and pick one by name`);
}

function navigateTo(a: DriveArgs): string {
  const name = a.workspace?.trim();
  if (name) {
    if (/^(home|the void)$/i.test(name)) { showHome(true); return "Home"; }
    const app = getApp();
    const w = app.workspaces.find((x) => x.name.toLowerCase() === name.toLowerCase()) ?? app.workspaces.find((x) => x.name.toLowerCase().startsWith(name.toLowerCase()));
    if (!w) throw new Error(`no workspace "${name}": the workspaces are ${app.workspaces.map((x) => x.name).join(", ")}`);
    if (app.active !== w.id) setApp({ active: w.id });
    showHome(false);
  }
  if (a.route) routeTo(a.route.startsWith("/") ? a.route : "/" + a.route);
  return [name, a.route].filter(Boolean).join(" ");
}

/** Run one command's action on this screen, then announce it. */
export async function act(cmd: DriveCommand, signal: AbortSignal): Promise<void> {
  const c: Ctx = { agent: cmd.agent, signal };
  const a = cmd.args ?? {};
  cursorFor(cmd.agent);
  let target = "";
  switch (cmd.action) {
    case "look": case "release": return;
    case "click": case "double_click": case "right_click": case "hover": {
      if (!a.ref) throw new Error(`${cmd.action} needs a ref (from the latest screen)`);
      const el = resolveRef(a.ref);
      target = describe(el).name;
      const { p, target: hit } = await approach(c, el);
      if (cmd.action === "hover") break;
      check(c);
      if (cmd.action === "right_click") { await press(c, hit, p, { button: 2 }); break; }
      await press(c, hit, p, { detail: 1 });
      if (cmd.action === "double_click") {
        await sleep(reduced() ? 0 : 70);
        await press(c, hit, p, { detail: 2 });
        fire(hit, "dblclick", p, { detail: 2 });
      }
      break;
    }
    case "type": target = await typeInto(c, a); break;
    case "press": {
      if (!a.key) throw new Error("press needs a key, e.g. Enter, Escape, Tab, ArrowDown, mod+k");
      const t = activeEl();
      if (t !== document.body) { const r = t.getBoundingClientRect(); if (r.width) await moveCursor(c.agent, { x: r.left + Math.min(r.width / 2, 60), y: r.top + r.height / 2 }, signal); }
      pressKey(a.key);
      break;
    }
    case "scroll": target = await scroll(c, a); break;
    case "select": target = await select(c, a); break;
    case "navigate": target = navigateTo(a); break;
    default: throw new Error(`unknown action ${String(cmd.action)}`);
  }
  say(announce(cmd.agent.name, cmd.action, target, a));
}

/** Let the app react (React renders, popovers open, routes change) before the next snapshot. */
export async function settle() {
  await frame();
  await sleep(140);
  await frame();
}
