// CodeMirror 6, loaded on demand by the CodeEditor block (a separate chunk). The theme is built
// from the design system's CSS variables, so the editor follows every theme without rebuilding.

import { EditorState, Compartment, type Extension } from "@codemirror/state";
import {
  EditorView, keymap, lineNumbers, highlightActiveLine, highlightActiveLineGutter, drawSelection,
  dropCursor, rectangularSelection, crosshairCursor, highlightSpecialChars,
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
  "&": { height: "100%", color: "var(--text)", backgroundColor: "var(--bg)", fontSize: "var(--editor-size, 13px)" },
  ".cm-scroller": { fontFamily: "var(--font-mono)", lineHeight: "1.55" },
  ".cm-content": { caretColor: "var(--accent)", padding: "8px 0" },
  ".cm-cursor, .cm-dropCursor": { borderLeftColor: "var(--accent)", borderLeftWidth: "2px" },
  "&.cm-focused > .cm-scroller > .cm-selectionLayer .cm-selectionBackground, .cm-selectionBackground, .cm-content ::selection": { backgroundColor: "var(--accent-soft)" },
  ".cm-gutters": { backgroundColor: "var(--bg)", color: "color-mix(in oklab, var(--muted), transparent 30%)", border: "none", borderRight: "var(--bw, 1px) solid var(--border)" },
  ".cm-activeLineGutter": { backgroundColor: "var(--hover)", color: "var(--text)" },
  ".cm-activeLine": { backgroundColor: "color-mix(in oklab, var(--hover), transparent 40%)" },
  ".cm-selectionMatch": { backgroundColor: "var(--accent-softer)" },
  "&.cm-focused .cm-matchingBracket": { backgroundColor: "var(--accent-soft)", outline: "1px solid var(--accent)" },
  ".cm-foldPlaceholder": { backgroundColor: "var(--surface-2)", border: "1px solid var(--border)", color: "var(--muted)" },
  ".cm-tooltip": { backgroundColor: "var(--surface)", border: "1px solid var(--border-strong)", color: "var(--text)", borderRadius: "var(--radius-sm, 6px)" },
  ".cm-tooltip-autocomplete > ul > li[aria-selected]": { backgroundColor: "var(--accent-soft)", color: "var(--text)" },
  ".cm-panels": { backgroundColor: "var(--surface)", color: "var(--text)", borderColor: "var(--border)" },
  ".cm-panels input, .cm-panels button": { font: "inherit", color: "var(--text)", background: "var(--surface-2)", border: "1px solid var(--border-strong)", borderRadius: "4px" },
  ".cm-searchMatch": { backgroundColor: "color-mix(in oklab, var(--warning), transparent 70%)" },
  ".cm-searchMatch.cm-searchMatch-selected": { backgroundColor: "color-mix(in oklab, var(--warning), transparent 45%)" },
});

const c = (i: number, fallback: string) => `var(--series-${i}, ${fallback})`;
const highlight = HighlightStyle.define([
  { tag: [t.keyword, t.controlKeyword, t.moduleKeyword, t.operatorKeyword], color: "var(--accent)" },
  { tag: [t.string, t.special(t.string), t.regexp], color: c(3, "var(--success)") },
  { tag: [t.number, t.bool, t.null, t.atom], color: c(5, "var(--warning)") },
  { tag: [t.function(t.variableName), t.function(t.propertyName)], color: c(2, "var(--info)") },
  { tag: [t.typeName, t.className, t.namespace], color: c(4, "var(--info)") },
  { tag: [t.propertyName, t.attributeName], color: c(6, "var(--text)") },
  { tag: [t.comment, t.lineComment, t.blockComment], color: "var(--muted)", fontStyle: "italic" },
  { tag: [t.tagName], color: c(1, "var(--accent)") },
  { tag: [t.heading], color: "var(--accent)", fontWeight: "bold" },
  { tag: t.emphasis, fontStyle: "italic" },
  { tag: t.strong, fontWeight: "bold" },
  { tag: t.link, color: "var(--accent)", textDecoration: "underline" },
  { tag: t.invalid, color: "var(--danger)" },
  { tag: [t.meta, t.processingInstruction], color: "var(--muted)" },
]);

export type EditorHandle = {
  /** Show a file: its saved state if it was open before, else a fresh one. */
  show(key: string, filename: string, doc: string, readOnly: boolean): void;
  /** Forget a closed file's state. */
  drop(key: string): void;
  /** Mark the current document as saved (its text is the new baseline). */
  content(): string;
  focus(): void;
  destroy(): void;
};

export function createEditor(parent: HTMLElement, opts: {
  onChange: (key: string, doc: string) => void; onSave: (key: string, doc: string) => void;
}): EditorHandle {
  const states = new Map<string, EditorState>();
  let current = "";
  const lang = new Compartment();
  const ro = new Compartment();

  const base = (readOnly: boolean): Extension[] => [
    lineNumbers(), highlightActiveLineGutter(), highlightSpecialChars(), history(), foldGutter(), drawSelection(), dropCursor(),
    EditorState.allowMultipleSelections.of(true), indentOnInput(), syntaxHighlighting(highlight), bracketMatching(),
    closeBrackets(), autocompletion({ activateOnTyping: false }), rectangularSelection(), crosshairCursor(), highlightActiveLine(),
    highlightSelectionMatches(), theme, EditorView.lineWrapping,
    keymap.of([
      { key: "Mod-s", preventDefault: true, run: (v) => { opts.onSave(current, v.state.doc.toString()); return true; } },
      ...closeBracketsKeymap, ...defaultKeymap, ...searchKeymap, ...historyKeymap, ...foldKeymap, ...completionKeymap, indentWithTab,
    ]),
    ro.of([EditorState.readOnly.of(readOnly), EditorView.editable.of(!readOnly)]),
    lang.of([]),
    EditorView.updateListener.of((u) => { if (u.docChanged) opts.onChange(current, u.state.doc.toString()); }),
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
    drop(key) { states.delete(key); },
    content: () => view.state.doc.toString(),
    focus: () => view.focus(),
    destroy: () => view.destroy(),
  };
}
