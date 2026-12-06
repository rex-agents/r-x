// The composer's Markdown, without a DOM: the ProseMirror schema the editor (mdEditor.ts) edits,
// and the parser and serializer between it and the Markdown text a message is sent as.
//
// What's sent is what a plain textarea would have sent: no escaping (a_b, 2*3, [x] go out as
// typed), a newline in a paragraph is a "\n", and lists are tight unless their Markdown has blank
// lines. Only the formatting the editor shows is written out as Markdown.

import MarkdownIt from "markdown-it";
import { Schema, type Node as PMNode, type NodeSpec } from "prosemirror-model";
import { schema as base, defaultMarkdownParser, defaultMarkdownSerializer, MarkdownParser, MarkdownSerializer } from "prosemirror-markdown";

// Lists are tight unless their Markdown says otherwise: no blank lines between typed items.
const tight = (spec: NodeSpec): NodeSpec => ({
  ...spec,
  attrs: { ...spec.attrs, tight: { default: true } },
  parseDOM: spec.parseDOM?.map((r) => ({ ...r, getAttrs: (d: HTMLElement) => ({ ...(typeof r.getAttrs === "function" ? r.getAttrs(d as never) : {}), tight: true }) })),
});
const nodes = base.spec.nodes
  .update("bullet_list", tight(base.spec.nodes.get("bullet_list")!))
  .update("ordered_list", tight(base.spec.nodes.get("ordered_list")!));

export const mdSchema = new Schema({ nodes, marks: base.spec.marks });
export const md = MarkdownIt("commonmark", { html: false });

// A single newline in Markdown (a softbreak) is a line break here, both ways.
const parser = new MarkdownParser(mdSchema, md, { ...defaultMarkdownParser.tokens, softbreak: { node: "hard_break" } });

const d = defaultMarkdownSerializer;
const serializer = new MarkdownSerializer({
  ...d.nodes,
  // no escaping: text that wasn't formatted goes out as it was typed
  text(state, node) { state.text(node.text ?? "", false); },
  bullet_list(state, node) { state.renderList(node, "  ", () => "- "); },
  // a line break is a plain "\n" (not the serializer's "\\\n"); trailing ones are dropped
  hard_break(state, node, parent, index) {
    for (let i = index + 1; i < parent.childCount; i++) if (parent.child(i).type !== node.type) { state.write("\n"); return; }
  },
}, d.marks);

const N = mdSchema.nodes;

/** A paragraph's content for plain text: its lines with line breaks between them. */
export function textLines(text: string): PMNode[] {
  return text.replace(/\r\n?/g, "\n").split("\n").flatMap((l, i) => [...(i ? [N.hard_break.create()] : []), ...(l ? [mdSchema.text(l)] : [])]);
}

/** Plain text as one paragraph, exactly as it is (no Markdown read into it). */
export const plainDoc = (text: string): PMNode => N.doc.create(null, N.paragraph.create(null, textLines(text)));

/** Markdown text as a document (plain, when it won't parse). */
export function parseMarkdown(text: string): PMNode {
  try { return parser.parse(text || "") ?? plainDoc(text); } catch { return plainDoc(text); }
}

/** The document as the Markdown text a message sends. */
export const toMarkdown = (doc: PMNode): string => serializer.serialize(doc).trim();

/** Whether a document has any formatting: a block other than a paragraph, a mark, an image. */
export function formatted(doc: PMNode): boolean {
  let any = false;
  doc.descendants((n) => {
    if (any) return false;
    any = (n.isBlock && n.type !== N.paragraph) || (n.isInline && n.type !== N.hard_break && n.marks.length > 0) || (n.isLeaf && n.isInline && n.type !== N.hard_break && !n.isText);
    return !any;
  });
  return any;
}

/** Text to put in the editor: Markdown when it has any (formatted), else kept as it is ("in X: "). */
export function docFor(text: string): PMNode {
  const doc = parseMarkdown(text);
  return formatted(doc) ? doc : plainDoc(text);
}

/** Whether a document has nothing in it but an empty paragraph (the placeholder shows). */
export const emptyDoc = (doc: PMNode): boolean =>
  doc.childCount === 1 && doc.firstChild!.type === N.paragraph && doc.firstChild!.content.size === 0;
