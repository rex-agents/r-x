// The parts of prosemirror the composer uses (internal/rux/web/index.html, mdEditor()), as the
// global PM. build.sh bundles this into ../web/vendor/prosemirror.js.
export { EditorState, Plugin, TextSelection, Selection } from "prosemirror-state";
export { EditorView, Decoration, DecorationSet } from "prosemirror-view";
export { Schema, Slice, Fragment } from "prosemirror-model";
export { findWrapping, canJoin, liftTarget } from "prosemirror-transform";
export { keymap } from "prosemirror-keymap";
export { baseKeymap, toggleMark, chainCommands, setBlockType, lift } from "prosemirror-commands";
export { history, undo, redo } from "prosemirror-history";
export { inputRules, InputRule, undoInputRule } from "prosemirror-inputrules";
export { splitListItem, liftListItem, sinkListItem } from "prosemirror-schema-list";
export { schema as markdownSchema, MarkdownParser, MarkdownSerializer, MarkdownSerializerState, defaultMarkdownParser, defaultMarkdownSerializer } from "prosemirror-markdown";
export { default as MarkdownIt } from "markdown-it";
