// What an agent sees of this screen (app/drive.ts): the interactive elements that are visible now,
// in reading order, each with a ref the agent acts on, plus the visible text so it can read the
// screen. Refs stay the same for the same element across snapshots (an element keeps its ref while
// it lives), but only the latest snapshot's refs resolve: the broker's contract is "valid until
// this client's next Screen".

import { budgetText, clip, MAX_ELEMENTS, nameOf, readingOrder, roleOf, staleRef, VALUE_MAX, type Screen, type ScreenElement } from "./driveModel";

const INTERACTIVE = [
  "button", "a[href]", "input:not([type=hidden])", "textarea", "select", "summary",
  ...["button", "link", "tab", "option", "menuitem", "menuitemcheckbox", "menuitemradio", "checkbox", "radio", "switch", "treeitem", "gridcell", "row", "slider", "combobox", "textbox", "searchbox", "spinbutton"].map((r) => `[role=${r}]`),
  "[tabindex]:not([tabindex='-1'])", "[contenteditable=''], [contenteditable=true], [contenteditable=plaintext-only]",
].join(",");
/** Never part of the screen an agent sees: the cursors and their pill, and what's hidden from people. */
const SKIP = ".agent-cursors, [aria-hidden=true], [inert]";
const TEXT_BLOCKS = "h1,h2,h3,h4,h5,h6,[role=heading],p,li,blockquote,pre,td,th,dt,dd,figcaption,caption,label,legend,[role=status],[role=alert],[role=log] > *,.bubble,[data-drive-text]";
/** Controls name their own text; it isn't repeated as screen text. */
const CONTROL = "button,a[href],input,textarea,select,[role=button],[role=link],[role=tab],[role=option],[role=menuitem],[role=checkbox],[role=switch],[role=treeitem],[role=row],[role=gridcell],[role=textbox],[contenteditable=true]";
const PANEL = "[role=dialog][aria-label], [role=alertdialog][aria-label], section[aria-label], aside[aria-label], [role=region][aria-label], nav[aria-label], main[aria-label], [data-panel-title]";

let nextRef = 1;
const refOf = new WeakMap<Element, string>();
let latest = new Map<string, WeakRef<Element>>();

/** The element a ref of the latest snapshot names, or a "stale ref" error. */
export function resolveRef(ref: string): Element {
  const el = latest.get(ref)?.deref();
  if (!el || !el.isConnected) throw new Error(staleRef(ref));
  return el;
}

/** The ref of an element in the latest snapshot, if it's there. */
export const refFor = (el: Element | null | undefined) => (el && refOf.get(el) && latest.has(refOf.get(el)!) ? refOf.get(el) : undefined);

function visible(el: Element, r: DOMRect): boolean {
  if (r.width < 1 || r.height < 1) return false;
  if (r.bottom <= 0 || r.right <= 0 || r.top >= innerHeight || r.left >= innerWidth) return false;
  const cv = (el as HTMLElement).checkVisibility;
  if (cv && !cv.call(el, { checkOpacity: true, checkVisibilityCSS: true } as never)) return false;
  return !el.closest(SKIP);
}

/** Whether a person could point at it: something of it is on top at its centre or either side
 *  (a pane slid under another, or a list behind a sheet, is on screen but covered). */
function uncovered(el: Element, r: DOMRect): boolean {
  const y = Math.min(Math.max(r.top + r.height / 2, 0), innerHeight - 1);
  for (const fx of [0.5, 0.2, 0.8]) {
    const x = Math.min(Math.max(r.left + r.width * fx, 0), innerWidth - 1);
    const hit = document.elementFromPoint(x, y);
    if (!hit || hit === el || el.contains(hit) || hit.contains(el)) return true;
  }
  return false;
}

const textOf = (el: Element) => ((el as HTMLElement).innerText ?? el.textContent ?? "");

function labelledBy(el: Element): string | null {
  const ids = el.getAttribute("aria-labelledby");
  if (!ids) return null;
  return ids.split(/\s+/).map((id) => document.getElementById(id)).filter(Boolean).map((x) => textOf(x!)).join(" ") || null;
}

function labelFor(el: Element): string | null {
  const id = el.id;
  const l = (id && document.querySelector(`label[for="${CSS.escape(id)}"]`)) || el.closest("label");
  if (!l) return null;
  // A wrapping label's text without the control's own value.
  return [...l.childNodes].filter((n) => n !== el && !(n instanceof HTMLElement && n.matches("input,textarea,select"))).map((n) => n.textContent ?? "").join(" ") || null;
}

const isEditable = (el: Element) => (el as HTMLElement).isContentEditable === true;
const isField = (el: Element) => el instanceof HTMLInputElement || el instanceof HTMLTextAreaElement || el instanceof HTMLSelectElement;

/** One element as the Screen describes it. */
export function describe(el: Element): Omit<ScreenElement, "ref"> {
  const h = el as HTMLElement;
  const role = roleOf({ tag: el.tagName, role: el.getAttribute("role"), type: el.getAttribute("type"), href: el.hasAttribute("href"), editable: isEditable(el), multiple: (el as HTMLSelectElement).multiple });
  const fieldish = isField(el) || isEditable(el);
  // A field's name never comes from its own contents.
  const text = fieldish ? null : textOf(el) || el.querySelector("img[alt]")?.getAttribute("alt") || el.querySelector("svg title")?.textContent || null;
  const name = nameOf({
    ariaLabel: el.getAttribute("aria-label"), labelledBy: labelledBy(el), label: isField(el) ? labelFor(el) : null, text,
    title: el.getAttribute("title"), placeholder: el.getAttribute("placeholder") ?? el.getAttribute("aria-placeholder") ?? (el as HTMLElement).dataset?.placeholder, alt: el.getAttribute("alt"),
  });
  const out: Omit<ScreenElement, "ref"> = { role, name };
  let value: string | undefined;
  if (el instanceof HTMLSelectElement) value = [...el.selectedOptions].map((o) => o.label).join(", ");
  else if (el instanceof HTMLInputElement) { if (!["checkbox", "radio", "button", "submit", "reset", "password"].includes(el.type)) value = el.value; }
  else if (el instanceof HTMLTextAreaElement) value = el.value;
  else if (isEditable(el)) value = textOf(el);
  else if (el.hasAttribute("aria-valuetext") || el.hasAttribute("aria-valuenow")) value = el.getAttribute("aria-valuetext") ?? el.getAttribute("aria-valuenow") ?? undefined;
  if (value) out.value = clip(value, VALUE_MAX);
  const ac = el.getAttribute("aria-checked") ?? el.getAttribute("aria-pressed");
  if (ac === "true" || ac === "false" || ac === "mixed") out.checked = ac === "true";
  else if (el instanceof HTMLInputElement && (el.type === "checkbox" || el.type === "radio")) out.checked = el.checked;
  const sel = el.getAttribute("aria-selected"), cur = el.getAttribute("aria-current");
  if (sel === "true" || (cur && cur !== "false")) out.selected = true;
  else if (sel === "false") out.selected = false;
  const exp = el.getAttribute("aria-expanded");
  if (exp === "true" || exp === "false") out.expanded = exp === "true";
  if ((h as HTMLButtonElement).disabled || el.getAttribute("aria-disabled") === "true" || el.closest("fieldset:disabled")) out.disabled = true;
  const panel = panelOf(el);
  if (panel) out.panel = panel;
  return out;
}

/** The panel, pane or dialog an element sits in: its label, or a dockview group's active tab. */
function panelOf(el: Element): string | undefined {
  const p = el.parentElement?.closest(PANEL);
  if (p) return clip(p.getAttribute("data-panel-title") ?? p.getAttribute("aria-label"), 40) || undefined;
  const g = el.closest(".dv-groupview");
  const tab = g?.parentElement?.querySelector(".dv-tab.dv-active-tab, .dv-tabs-container .dv-active-tab");
  return tab ? clip(textOf(tab), 40) || undefined : undefined;
}

/** A block's text without what its controls already say (a list item holding a button). */
function ownText(el: Element): string {
  const w = document.createTreeWalker(el, NodeFilter.SHOW_TEXT, { acceptNode: (n) => (n.parentElement?.closest(CONTROL) && el.contains(n.parentElement.closest(CONTROL)) ? NodeFilter.FILTER_REJECT : NodeFilter.FILTER_ACCEPT) });
  let out = "", block: Element | null = null;
  for (let n = w.nextNode(); n; n = w.nextNode()) {
    // A new paragraph, message or heading starts a new line.
    const b = n.parentElement?.closest("p,div,li,pre,blockquote,h1,h2,h3,h4,h5,h6,header,footer,section,article,td,th,dt,dd,figcaption") ?? null;
    out += (b !== block && out ? "\n" : " ") + n.textContent;
    block = b;
  }
  return out;
}

/** Visible, readable text that isn't part of a control: headings, messages, paragraphs. */
function visibleText(): { text: string; truncated: boolean } {
  const picked: { el: Element; top: number; left: number }[] = [];
  for (const el of document.querySelectorAll(TEXT_BLOCKS)) {
    if (el.closest(CONTROL) && !el.matches("[role=log] > *")) continue;
    const r = el.getBoundingClientRect();
    if (!visible(el, r)) continue;
    // The outermost block wins: a message's paragraphs are read once, as the message.
    if (picked.some((p) => p.el.contains(el))) continue;
    for (let i = picked.length - 1; i >= 0; i--) if (el.contains(picked[i].el)) picked.splice(i, 1);
    picked.push({ el, top: r.top, left: r.left });
  }
  return budgetText(readingOrder(picked).map(({ el }) => {
    const t = el.querySelector(CONTROL) ? ownText(el) : textOf(el);
    return /^H[1-6]$/.test(el.tagName) || el.getAttribute("role") === "heading" ? "# " + t : t;
  }));
}

/** Snapshot the screen; its refs become the ones actions resolve. */
export function snapshot(meta: Pick<Screen, "client" | "device" | "workspace" | "route" | "title">): Screen {
  const found: { el: Element; top: number; left: number }[] = [];
  const seen = new Set<Element>();
  for (const el of document.querySelectorAll(INTERACTIVE)) {
    if (seen.has(el)) continue;
    seen.add(el);
    const r = el.getBoundingClientRect();
    if (!visible(el, r) || !uncovered(el, r)) continue;
    // A bare focusable container (a scroll area with tabindex) is noise when it holds controls.
    if (!el.getAttribute("role") && el.hasAttribute("tabindex") && !isField(el) && !el.matches("button,a[href],summary") && !isEditable(el) && el.querySelector(INTERACTIVE)) continue;
    // A text field inside a contenteditable editor counts once, as the editor.
    if (isEditable(el) && el.parentElement?.closest("[contenteditable=''],[contenteditable=true]")) continue;
    found.push({ el, top: r.top, left: r.left });
  }
  const ordered = readingOrder(found);
  const elements: ScreenElement[] = [];
  const map = new Map<string, WeakRef<Element>>();
  for (const { el } of ordered.slice(0, MAX_ELEMENTS)) {
    let ref = refOf.get(el);
    if (!ref) { ref = `e${nextRef++}`; refOf.set(el, ref); }
    map.set(ref, new WeakRef(el));
    elements.push({ ref, ...describe(el) });
  }
  latest = map;
  const { text, truncated } = visibleText();
  const focusedEl = document.activeElement && document.activeElement !== document.body ? document.activeElement : null;
  const screen: Screen = { ...meta, size: { w: innerWidth, h: innerHeight }, elements };
  const focused = refFor(focusedEl);
  if (focused) screen.focused = focused;
  if (text) screen.text = text;
  if (truncated || ordered.length > MAX_ELEMENTS) screen.truncated = true;
  return screen;
}
