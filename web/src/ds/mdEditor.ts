// mdEditor: the composer's field, a ProseMirror editor that formats Markdown as it's typed and gives
// back Markdown text (mdEditorModel.ts says what's sent).
//   **bold** __bold__ *italic* _italic_ `code` [text](url) as they close; ⌘/ctrl+B, I, E
//   at the start of a line: # … ###### heading, - + * bullet, 1. or 1) numbered, > quote, ``` code
//   backspace right after one undoes it; tab and shift+tab nest and lift list items
//   pasting Markdown text formats it, rich HTML keeps its structure, an editor's code (a <pre>-ish
//   HTML with no structure) becomes a code block; shift+⌘/ctrl+V pastes plain text
// Enter sends (o.newlineSends) unless it's in a code fence; shift+enter is a new line, and
// ⌘/ctrl+enter always sends. Files pasted or dropped go to o.onFiles, never into the text.

import { baseKeymap, chainCommands, lift, setBlockType, toggleMark } from "prosemirror-commands";
import { history, redo, undo } from "prosemirror-history";
import { InputRule, inputRules, undoInputRule } from "prosemirror-inputrules";
import { keymap } from "prosemirror-keymap";
import { Fragment, Slice, type MarkType, type NodeType, type ResolvedPos, type Node as PMNode } from "prosemirror-model";
import { liftListItem, sinkListItem, splitListItem } from "prosemirror-schema-list";
import { EditorState, Selection, TextSelection, type Command, type Transaction } from "prosemirror-state";
import { canJoin, findWrapping, liftTarget } from "prosemirror-transform";
import { Decoration, DecorationSet, EditorView } from "prosemirror-view";
import "prosemirror-view/style/prosemirror.css";
import { docFor, emptyDoc, formatted, md, mdSchema as S, parseMarkdown, textLines, toMarkdown } from "./mdEditorModel";

export type MdEditorOptions = {
  /** The field's class. */
  cls: string;
  /** Its accessible name. */
  label: () => string;
  /** What it says when empty (read on each update). */
  placeholder: () => string;
  editable: () => boolean;
  /** Enter sends (else it's a new line, as on a phone). */
  newlineSends: () => boolean;
  onChange: () => void;
  onSubmit: () => void;
  /** Files pasted or dropped; true when they were taken (else they're ignored). */
  onFiles: (files: File[]) => boolean;
  /** Extra attributes for the field (aria-describedby, aria-invalid). */
  attrs?: () => Record<string, string>;
};

export type MdEditor = {
  view: EditorView;
  /** The text as Markdown. */
  text: () => string;
  /** Replaces the text (read as Markdown) with a fresh history, the cursor at the end. */
  set: (text: string) => void;
  /** Types text at the cursor. */
  insert: (text: string) => void;
  focus: () => void;
  /** Redraws what's read from the options (placeholder, editable, attrs). */
  refresh: () => void;
  destroy: () => void;
};

const N = S.nodes, M = S.marks;
const BR = "￼"; // a hard break, in the text the input rules match

/** The files in a paste or drop. */
export function filesIn(dt: DataTransfer | null | undefined): File[] {
  if (!dt) return [];
  if (dt.files?.length) return [...dt.files];
  return [...(dt.items ?? [])].filter((it) => it.kind === "file").map((it) => it.getAsFile()).filter((f): f is File => !!f);
}

// ---------- input rules ----------

type Apply = (tr: Transaction, pos: number, m: RegExpMatchArray) => false | void;

// Block shortcuts work at the start of any line: after a line break, the paragraph splits there.
const blockRule = (re: string, apply: Apply) => new InputRule(new RegExp("(?:^|" + BR + ")" + re), (state, m, start, end) => {
  const $s = state.doc.resolve(start);
  if ($s.parent.type !== N.paragraph) return null;
  const tr = state.tr.delete(start, end);
  let pos = start;
  if (m[0][0] === BR) { tr.split(start); pos = start + 2; }
  return apply(tr, pos, m) === false ? null : tr;
});
const wrapIn = (type: NodeType, attrs: (m: RegExpMatchArray) => Record<string, unknown> | null = () => null,
  join: (m: RegExpMatchArray, before: PMNode) => boolean = () => true): Apply => (tr, pos, m) => {
  const range = tr.doc.resolve(pos).blockRange(), w = range && findWrapping(range, type, attrs(m));
  if (!range || !w) return false;
  tr.wrap(range, w);
  const before = tr.doc.resolve(pos - 1).nodeBefore;
  if (before && before.type === type && canJoin(tr.doc, pos - 1) && join(m, before)) tr.join(pos - 1);
};
const setBlock = (type: NodeType, attrs: (m: RegExpMatchArray) => Record<string, unknown>): Apply => (tr, pos, m) => {
  const $p = tr.doc.resolve(pos);
  if (!$p.node(-1).canReplaceWith($p.index(-1), $p.indexAfter(-1), type)) return false;
  tr.setBlockType(pos, pos, type, attrs(m));
};
// A mark as its closing delimiter is typed: m[1] is the whole span, m[2] the text inside.
const inner = (c: string) => `([^${c}\\s${BR}](?:[^${c}${BR}]*[^${c}\\s${BR}])?)`;
const markRule = (re: RegExp, type: MarkType, open: number, close = open) => new InputRule(re, (state, m, start, end) => {
  const s = start + m[0].length - m[1].length, e = end - (close - 1); // the last delimiter isn't in the doc yet
  if (type !== M.code && state.doc.rangeHasMark(s, end, M.code)) return null;
  const tr = state.tr.delete(e, end).delete(s, s + open);
  tr.addMark(s, e - open, type.create()).removeStoredMark(type);
  return tr;
});
const rules = [
  blockRule("(#{1,6})\\s$", setBlock(N.heading, (m) => ({ level: m[1].length }))),
  blockRule("```([\\w+#.-]*)\\s$", setBlock(N.code_block, (m) => ({ params: m[1] || "" }))),
  blockRule("\\s*([-+*])\\s$", wrapIn(N.bullet_list)),
  blockRule("(\\d+)[.)]\\s$", wrapIn(N.ordered_list, (m) => ({ order: +m[1] }), (m, before) => before.childCount + before.attrs.order === +m[1])),
  blockRule("\\s*>\\s$", wrapIn(N.blockquote)),
  markRule(new RegExp(`(?:^|[^*\\\\])(\\*\\*${inner("*")}\\*\\*)$`), M.strong, 2),
  markRule(new RegExp(`(?:^|[^_\\w\\\\])(__${inner("_")}__)$`), M.strong, 2),
  markRule(new RegExp(`(?:^|[^*\\\\])(\\*${inner("*")}\\*)$`), M.em, 1),
  markRule(new RegExp(`(?:^|[^_\\w\\\\])(_${inner("_")}_)$`), M.em, 1),
  markRule(new RegExp(`(?:^|[^\`\\\\])(\`([^\`${BR}]+)\`)$`), M.code, 1),
  // [text](url): open is "[", close is "](url)"; the replacement keeps only the text
  new InputRule(new RegExp(`(?:^|[^!\\\\])(\\[([^\\]${BR}]+)\\]\\(([^)\\s${BR}]+)\\))$`), (state, m, start, end) => {
    const s = start + m[0].length - m[1].length, e = s + 1 + m[2].length;
    if (state.doc.rangeHasMark(s, end, M.code)) return null;
    return state.tr.delete(e, end).delete(s, s + 1).addMark(s, e - 1, M.link.create({ href: m[3] })).removeStoredMark(M.link);
  }),
];

// ---------- keys ----------

// newline: a new item in a list, a "\n" in code (twice at the end leaves the block), a new
// paragraph after a heading, out of a quote on an empty line, else a line break.
const inCode = (state: EditorState) => !!state.selection.$from.parent.type.spec.code;
const atEnd = ($p: ResolvedPos) => $p.parentOffset === $p.parent.content.size;
const codeNewline: Command = (state, dispatch) => {
  if (!inCode(state)) return false;
  const { $from, $to } = state.selection, text = $from.parent.textContent;
  if (atEnd($to) && $from.pos === $to.pos && text.endsWith("\n")) { // an empty last line: leave the block
    const after = $from.after(), tr = state.tr.delete($from.pos - 1, $from.pos);
    tr.insert(after - 1, N.paragraph.create()).setSelection(TextSelection.create(tr.doc, after));
    dispatch?.(tr.scrollIntoView()); return true;
  }
  dispatch?.(state.tr.insertText("\n").scrollIntoView()); return true;
};
const quoteExit: Command = (state, dispatch) => {
  const { $from, empty } = state.selection;
  if (!empty || $from.parent.type !== N.paragraph || $from.depth < 1 || $from.node(-1).type !== N.blockquote || !atEnd($from)) return false;
  if ($from.parent.content.size === 0) return lift(state, dispatch);
  if ($from.nodeBefore?.type !== N.hard_break) return false;
  if (dispatch) {
    const tr = state.tr.delete($from.pos - 1, $from.pos).split($from.pos - 1);
    const range = tr.doc.resolve($from.pos + 1).blockRange(), target = range && liftTarget(range);
    if (range && target != null) tr.lift(range, target);
    dispatch(tr.scrollIntoView());
  }
  return true;
};
const headingNewline: Command = (state, dispatch) => state.selection.$from.parent.type === N.heading && baseKeymap.Enter(state, dispatch);
const hardBreak: Command = (state, dispatch) => {
  if (inCode(state)) return false;
  dispatch?.(state.tr.replaceSelectionWith(N.hard_break.create()).scrollIntoView()); return true;
};
const emptyItem: Command = (state, dispatch) => { // a newline in an empty list item leaves the list
  const { $from } = state.selection;
  if ($from.parent.content.size > 0 || $from.depth < 1 || $from.node(-1).type !== N.list_item) return false;
  return liftListItem(N.list_item)(state, dispatch);
};
const newline = chainCommands(codeNewline, splitListItem(N.list_item), emptyItem, quoteExit, headingNewline, hardBreak);
// enter on a line that is just ``` (or ```go) opens a code block, rather than sending
const fenceEnter: Command = (state, dispatch) => {
  const { $from, empty } = state.selection;
  if (!empty || $from.parent.type !== N.paragraph || !atEnd($from)) return false;
  const m = $from.parent.textBetween(0, $from.parentOffset, undefined, BR).match(new RegExp("(?:^|" + BR + ")```([\\w+#.-]*)$"));
  if (!m) return false;
  const start = $from.pos - m[0].length;
  const tr = state.tr.delete(start, $from.pos);
  let pos = start;
  if (m[0][0] === BR) { tr.split(start); pos = start + 2; }
  tr.setBlockType(pos, pos, N.code_block, { params: m[1] || "" });
  dispatch?.(tr.scrollIntoView()); return true;
};
// backspace at the start of a heading, code block, list item or quote turns it back into text
const unformat: Command = (state, dispatch) => {
  const { $from, empty } = state.selection;
  if (!empty || $from.parentOffset > 0) return false;
  if ($from.parent.type === N.heading || $from.parent.type === N.code_block) return setBlockType(N.paragraph)(state, dispatch);
  if ($from.depth < 1) return false;
  if ($from.index(-1) === 0 && $from.node(-1).type === N.list_item) return liftListItem(N.list_item)(state, dispatch);
  if ($from.index(-1) === 0 && $from.node(-1).type === N.blockquote) return lift(state, dispatch);
  return false;
};
// down or right at the very end of a list, quote, code block or heading opens a paragraph after it
const escapeEnd: Command = (state, dispatch) => {
  const { $head, empty } = state.selection, last = state.doc.lastChild;
  if (!empty || !last || last.type === N.paragraph || !atEnd($head) || $head.pos + $head.depth !== state.doc.content.size) return false;
  const tr = state.tr.insert(state.doc.content.size, N.paragraph.create());
  dispatch?.(tr.setSelection(TextSelection.create(tr.doc, tr.doc.content.size - 1)).scrollIntoView()); return true;
};

// ---------- paste ----------

// code from an editor (HTML that's only styled divs and spans) is a code block; Markdown text is
// parsed, unless it has indented code (likely a log or source: kept plain).
const textSlice = (text: string) => new Slice(Fragment.from(N.paragraph.create(null, textLines(text))), 1, 1);
const docSlice = (doc: PMNode) => doc.childCount === 1 && doc.firstChild!.type === N.paragraph ? new Slice(doc.content, 1, 1) : new Slice(doc.content, 0, 0);
function clipboardText(text: string, $at: ResolvedPos, plain: boolean): Slice {
  if (plain || $at.parent.type.spec.code) return textSlice(text);
  if (md.parse(text, {}).some((t) => t.type === "code_block")) return textSlice(text);
  const doc = parseMarkdown(text);
  return formatted(doc) ? docSlice(doc) : textSlice(text); // no Markdown in it: as it is, line by line
}

// ---------- the editor ----------

export function mdEditor(mount: HTMLElement, o: MdEditorOptions, initial = ""): MdEditor {
  const submit = () => { o.onSubmit(); return true; };
  const keys: Record<string, Command> = {
    "Enter": (state, dispatch) => o.newlineSends() ? fenceEnter(state, dispatch) || inCode(state) && newline(state, dispatch) || submit() : newline(state, dispatch),
    "Shift-Enter": newline, "Mod-Enter": submit,
    "Backspace": chainCommands(undoInputRule, unformat),
    "Mod-b": toggleMark(M.strong), "Mod-i": toggleMark(M.em), "Mod-e": toggleMark(M.code),
    "Mod-z": undo, "Shift-Mod-z": redo, "Mod-y": redo,
    "Tab": sinkListItem(N.list_item), "Shift-Tab": liftListItem(N.list_item),
    "ArrowDown": escapeEnd, "ArrowRight": escapeEnd,
  };
  const fresh = (doc?: PMNode) => EditorState.create({ schema: S, doc, plugins: [inputRules({ rules }), keymap(keys), keymap(baseKeymap), history()] });

  function handlePaste(view: EditorView, e: ClipboardEvent) {
    const files = filesIn(e.clipboardData);
    const dt = e.clipboardData, html = dt?.getData("text/html") || "", text = dt?.getData("text/plain") || "";
    // files (a screenshot, a copied file) attach; with text alongside (an app's rich copy), the text wins
    if (files.length && !text) { o.onFiles(files); return true; }
    if (!text && !html) return false;
    if (html && text && !inCode(view.state) && !/<(p|h[1-6]|ul|ol|li|blockquote|pre|code|strong|b|em|i|a|br|table|img)\b/i.test(html.replace(/<meta[^>]*>/gi, ""))) {
      const code = /white-space:\s*pre/i.test(html) && text.includes("\n");
      const slice = code
        ? new Slice(Fragment.from(N.code_block.create({ params: "" }, S.text(text.replace(/\r\n?/g, "\n").replace(/\n+$/, "")))), 0, 0)
        : clipboardText(text, view.state.selection.$from, false);
      view.dispatch(view.state.tr.replaceSelection(slice).scrollIntoView());
      return true;
    }
    return false;
  }

  const view = new EditorView(mount, {
    state: fresh(initial ? docFor(initial) : undefined),
    editable: () => o.editable(),
    attributes: (state) => ({
      class: o.cls + (emptyDoc(state.doc) ? " empty" : ""), role: "textbox", "aria-multiline": "true", "aria-label": o.label(),
      "aria-placeholder": o.placeholder(), "aria-disabled": String(!o.editable()), autocapitalize: "sentences", autocorrect: "on", spellcheck: "true",
      ...(o.attrs?.() ?? {}),
    }),
    // the placeholder: a decoration on the empty first paragraph (CSS draws its data-placeholder)
    decorations: (state) => emptyDoc(state.doc) && o.placeholder()
      ? DecorationSet.create(state.doc, [Decoration.node(0, state.doc.firstChild!.nodeSize, { class: "md-ph", "data-placeholder": o.placeholder() })])
      : null,
    handlePaste,
    clipboardTextParser: (text, $at, plain) => clipboardText(text, $at, plain),
    handleDrop: (_view, e) => {
      const files = filesIn((e as DragEvent).dataTransfer);
      if (!files.length) return false;
      e.preventDefault(); // a drop on the field attaches here, not on the page's own drop target
      o.onFiles(files);
      return true;
    },
    // esc is the app's (blur, close a panel): ProseMirror would take it
    handleDOMEvents: { keydown: (_view, e) => e.key === "Escape" },
    dispatchTransaction(tr) {
      view.updateState(view.state.apply(tr));
      if (tr.docChanged) o.onChange();
    },
  });

  return {
    view,
    text: () => toMarkdown(view.state.doc),
    set(text) {
      view.updateState(fresh(text ? docFor(text) : undefined));
      view.dispatch(view.state.tr.setSelection(Selection.atEnd(view.state.doc)));
      o.onChange();
    },
    insert(text) { view.dispatch(view.state.tr.insertText(text).scrollIntoView()); },
    focus: () => view.focus(),
    refresh: () => view.setProps({}),
    destroy: () => view.destroy(),
  };
}
