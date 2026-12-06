// CodeMirror 6, loaded on demand by the CodeEditor block (a separate chunk). The theme is built
// from the design system's CSS variables, so the editor follows every theme without rebuilding:
// code is coloured from the theme's syntax palette (--syn-*, colors.syntax in a theme), and an
// agent's presence (INVENTORY.md D6) is drawn from the agents' tokens: a 3px mint marker and a
// faint wash on the lines it changed, its blinking caret and a "splitview · editing" pointer.

import { EditorState, Compartment, RangeSetBuilder, StateEffect, StateField, type Extension } from "@codemirror/state";
import {
  Decoration, EditorView, GutterMarker, WidgetType, gutter, keymap, lineNumbers, highlightActiveLineGutter, drawSelection,
  dropCursor, rectangularSelection, crosshairCursor, highlightSpecialChars, type DecorationSet,
} from "@codemirror/view";
import { defaultKeymap, history, historyKeymap, indentWithTab } from "@codemirror/commands";
import {
  bracketMatching, foldGutter, foldKeymap, indentOnInput, syntaxHighlighting, HighlightStyle, LanguageDescription,
} from "@codemirror/language";
import { languages } from "@codemirror/language-data";
import { searchKeymap, highlightSelectionMatches } from "@codemirror/search";
import { closeBrackets, closeBracketsKeymap, autocompletion, completionKeymap } from "@codemirror/autocomplete";
import { tags as t } from "@lezer/highlight";

const theme = EditorView.theme({
  "&": { height: "100%", color: "var(--text)", backgroundColor: "var(--bg)", fontSize: "var(--editor-size, 13.5px)" },
  ".cm-scroller": { fontFamily: "var(--font-mono)", lineHeight: "22px" },
  ".cm-content": { caretColor: "var(--accent)", padding: "14px 0 20px" },
  ".cm-line": { padding: "0 16px 0 2px" },
  ".cm-cursor, .cm-dropCursor": { borderLeftColor: "var(--accent)", borderLeftWidth: "2px" },
  "&.cm-focused > .cm-scroller > .cm-selectionLayer .cm-selectionBackground, .cm-selectionBackground, .cm-content ::selection": { backgroundColor: "var(--accent-soft)" },
  ".cm-gutters": { backgroundColor: "var(--bg)", color: "color-mix(in oklab, var(--muted), transparent 35%)", border: "none" },
  ".cm-lineNumbers .cm-gutterElement": { minWidth: "28px", padding: "0 14px 0 6px" },
  ".cm-activeLineGutter": { backgroundColor: "transparent", color: "var(--text)" },
  ".cm-foldGutter .cm-gutterElement": { width: "12px", opacity: ".6" },
  ".cm-selectionMatch": { backgroundColor: "var(--accent-softer)" },
  "&.cm-focused .cm-matchingBracket": { backgroundColor: "var(--accent-soft)", outline: "1px solid var(--accent)" },
  ".cm-foldPlaceholder": { backgroundColor: "var(--surface-2)", border: "1px solid var(--border)", color: "var(--muted)" },
  ".cm-tooltip": { backgroundColor: "var(--surface)", border: "1px solid var(--border-strong)", color: "var(--text)", borderRadius: "var(--radius-sm, 6px)" },
  ".cm-tooltip-autocomplete > ul > li[aria-selected]": { backgroundColor: "var(--accent-soft)", color: "var(--text)" },
  ".cm-panels": { backgroundColor: "var(--surface)", color: "var(--text)", borderColor: "var(--border)" },
  ".cm-panels input, .cm-panels button": { font: "inherit", color: "var(--text)", background: "var(--surface-2)", border: "1px solid var(--border-strong)", borderRadius: "4px" },
  ".cm-searchMatch": { backgroundColor: "color-mix(in oklab, var(--warning), transparent 70%)" },
  ".cm-searchMatch.cm-searchMatch-selected": { backgroundColor: "color-mix(in oklab, var(--warning), transparent 45%)" },
  // agent presence
  ".cm-agent-gutter .cm-gutterElement": { width: "3px", padding: "0" },
  ".cm-agent-mark": { display: "block", width: "3px", height: "100%", background: "var(--agent)" },
  ".cm-agent-line": { backgroundColor: "var(--agent-line)" },
  ".cm-agent-caret": { position: "relative", display: "inline-block", width: "0", height: "0", verticalAlign: "top" },
  ".cm-agent-caret-bar": { position: "absolute", left: "1px", top: "2px", width: "2px", height: "18px", background: "var(--agent)" },
  ".cm-agent-caret-pointer": { position: "absolute", left: "4px", top: "12px", filter: "drop-shadow(0 2px 6px rgba(0,0,0,.45))", pointerEvents: "none" },
  ".cm-agent-caret-label": {
    position: "absolute", left: "18px", top: "28px", zIndex: "3", whiteSpace: "nowrap", fontFamily: "var(--font-sans)", fontSize: "12px", fontWeight: "500",
    lineHeight: "1.4", padding: "2px 10px", borderRadius: "var(--radius-pill, 999px)", background: "var(--agent)", color: "var(--agent-ink)",
    boxShadow: "var(--agent-glow-shadow, 0 0 10px color-mix(in oklab, var(--agent), transparent 45%))", pointerEvents: "none",
  },
});

/** The theme's syntax palette (--syn-*): keywords, strings, numbers, functions, types, properties,
 *  tags and comments, each falling back to the old accent-and-series mapping. */
const syn = (role: string, fallback: string) => `var(--syn-${role}, ${fallback})`;
const highlight = HighlightStyle.define([
  { tag: [t.keyword, t.controlKeyword, t.moduleKeyword, t.operatorKeyword, t.definitionKeyword, t.modifier], color: syn("keyword", "var(--accent)") },
  { tag: [t.string, t.special(t.string), t.regexp, t.character], color: syn("string", "var(--success)") },
  { tag: [t.number, t.bool, t.null, t.atom], color: syn("number", "var(--warning)") },
  { tag: [t.function(t.variableName), t.function(t.propertyName), t.function(t.definition(t.variableName))], color: syn("function", "var(--info)") },
  { tag: [t.typeName, t.className, t.namespace, t.definition(t.typeName)], color: syn("type", "var(--info)") },
  { tag: [t.propertyName, t.attributeName, t.labelName], color: syn("property", "var(--text)") },
  { tag: [t.comment, t.lineComment, t.blockComment, t.docComment], color: syn("comment", "var(--muted)"), fontStyle: "italic" },
  { tag: [t.tagName, t.angleBracket], color: syn("tag", "var(--accent)") },
  { tag: [t.heading], color: syn("keyword", "var(--accent)"), fontWeight: "bold" },
  { tag: t.emphasis, fontStyle: "italic" },
  { tag: t.strong, fontWeight: "bold" },
  { tag: t.link, color: "var(--link, var(--accent))", textDecoration: "underline" },
  { tag: t.invalid, color: "var(--danger)" },
  { tag: [t.meta, t.processingInstruction], color: syn("comment", "var(--muted)") },
]);

// ---------- Agent presence ----------

/** An agent in the file: the lines it changed (1-based) and where its caret is. */
export type Presence = { lines: number[]; cursor?: { line: number; col?: number }; label?: string };

const setPresence = StateEffect.define<Presence | null>();
const presenceField = StateField.define<Presence | null>({
  create: () => null,
  update: (v, tr) => { for (const e of tr.effects) if (e.is(setPresence)) return e.value; return v; },
});

class AgentMark extends GutterMarker {
  elementClass = "";
  toDOM() { const s = document.createElement("span"); s.className = "cm-agent-mark"; return s; }
}
const agentMark = new AgentMark();

class AgentCaret extends WidgetType {
  constructor(readonly label: string) { super(); }
  eq(o: AgentCaret) { return o.label === this.label; }
  toDOM() {
    const w = document.createElement("span");
    w.className = "cm-agent-caret";
    w.setAttribute("aria-label", this.label);
    w.setAttribute("role", "img");
    const bar = document.createElement("span");
    bar.className = "cm-agent-caret-bar m-blink";
    const ns = "http://www.w3.org/2000/svg";
    const svg = document.createElementNS(ns, "svg");
    svg.setAttribute("class", "cm-agent-caret-pointer m-drift");
    svg.setAttribute("width", "18"); svg.setAttribute("height", "20"); svg.setAttribute("viewBox", "0 0 20 22"); svg.setAttribute("aria-hidden", "true");
    const p = document.createElementNS(ns, "path");
    p.setAttribute("d", "M2.5 1.5 L2.5 17.5 L7 13.3 L10.2 20 L12.9 18.8 L9.8 12.2 L16 12.2 Z");
    p.setAttribute("fill", "var(--agent)"); p.setAttribute("stroke", "var(--agent-ink)"); p.setAttribute("stroke-width", "1.3"); p.setAttribute("stroke-linejoin", "round");
    svg.appendChild(p);
    const tag = document.createElement("span");
    tag.className = "cm-agent-caret-label";
    tag.textContent = this.label;
    w.append(bar, svg, tag);
    return w;
  }
  ignoreEvent() { return true; }
}

const lineWash = Decoration.line({ class: "cm-agent-line" });
const presenceDecos = EditorView.decorations.compute([presenceField, "doc"], (s): DecorationSet => {
  const p = s.field(presenceField);
  if (!p) return Decoration.none;
  const doc = s.doc;
  const marks = new Set(p.lines.filter((n) => n >= 1 && n <= doc.lines));
  if (p.cursor && p.cursor.line >= 1 && p.cursor.line <= doc.lines) marks.add(p.cursor.line);
  const b = new RangeSetBuilder<Decoration>();
  for (const n of [...marks].sort((x, y) => x - y)) {
    const line = doc.line(n);
    b.add(line.from, line.from, lineWash);
    if (p.cursor?.line === n) {
      const at = Math.min(line.from + (p.cursor.col ?? line.length), line.to);
      b.add(at, at, Decoration.widget({ widget: new AgentCaret(p.label ?? "an agent · editing"), side: 1 }));
    }
  }
  return b.finish();
});
const presenceGutter = gutter({
  class: "cm-agent-gutter",
  lineMarker: (view, line) => {
    const p = view.state.field(presenceField);
    if (!p) return null;
    const n = view.state.doc.lineAt(line.from).number;
    return p.lines.includes(n) || p.cursor?.line === n ? agentMark : null;
  },
  lineMarkerChange: (u) => u.startState.field(presenceField) !== u.state.field(presenceField),
});

export type EditorHandle = {
  /** Show a file: its saved state if it was open before, else a fresh one. */
  show(key: string, filename: string, doc: string, readOnly: boolean): void;
  /** Replace the shown file's text (it changed on disk), keeping the view. */
  replace(key: string, doc: string): void;
  /** Forget a closed file's state. */
  drop(key: string): void;
  /** The current document's text. */
  content(): string;
  /** Draw an agent's presence in the current file (null clears it). */
  presence(p: Presence | null): void;
  focus(): void;
  destroy(): void;
};

export function createEditor(parent: HTMLElement, opts: {
  onChange: (key: string, doc: string) => void; onSave: (key: string, doc: string) => void;
}): EditorHandle {
  const states = new Map<string, EditorState>();
  let current = "";
  let quiet = false; // a replace isn't the person typing
  const lang = new Compartment();
  const ro = new Compartment();

  const base = (readOnly: boolean): Extension[] => [
    presenceGutter, lineNumbers(), highlightActiveLineGutter(), highlightSpecialChars(), history(), foldGutter(), drawSelection(), dropCursor(),
    EditorState.allowMultipleSelections.of(true), indentOnInput(), syntaxHighlighting(highlight), bracketMatching(),
    closeBrackets(), autocompletion({ activateOnTyping: false }), rectangularSelection(), crosshairCursor(),
    highlightSelectionMatches(), theme, presenceField, presenceDecos,
    keymap.of([
      { key: "Mod-s", preventDefault: true, run: (v) => { opts.onSave(current, v.state.doc.toString()); return true; } },
      ...closeBracketsKeymap, ...defaultKeymap, ...searchKeymap, ...historyKeymap, ...foldKeymap, ...completionKeymap, indentWithTab,
    ]),
    ro.of([EditorState.readOnly.of(readOnly), EditorView.editable.of(!readOnly)]),
    lang.of([]),
    EditorView.updateListener.of((u) => { if (u.docChanged && !quiet) opts.onChange(current, u.state.doc.toString()); }),
    EditorView.contentAttributes.of({ "aria-label": "Code editor" }),
  ];

  const view = new EditorView({ parent, state: EditorState.create({ doc: "", extensions: base(true) }) });

  const loadLanguage = (key: string, filename: string) => {
    const desc = LanguageDescription.matchFilename(languages, filename);
    if (!desc) return;
    desc.load().then((support) => {
      if (current !== key) { // it loaded after a tab switch: put it in the saved state
        const s = states.get(key);
        if (s) states.set(key, s.update({ effects: lang.reconfigure(support) }).state);
        return;
      }
      view.dispatch({ effects: lang.reconfigure(support) });
    }).catch(() => { /* plain text */ });
  };

  return {
    show(key, filename, doc, readOnly) {
      if (current && current !== key) states.set(current, view.state);
      current = key;
      const saved = states.get(key);
      if (saved) { view.setState(saved); return; }
      view.setState(EditorState.create({ doc, extensions: base(readOnly) }));
      loadLanguage(key, filename);
    },
    replace(key, doc) {
      if (key !== current) { states.delete(key); return; }
      quiet = true;
      view.dispatch({ changes: { from: 0, to: view.state.doc.length, insert: doc } });
      quiet = false;
    },
    drop(key) { states.delete(key); },
    content: () => view.state.doc.toString(),
    presence: (p) => view.dispatch({ effects: setPresence.of(p) }),
    focus: () => view.focus(),
    destroy: () => view.destroy(),
  };
}
