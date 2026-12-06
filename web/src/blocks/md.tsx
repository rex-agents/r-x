// A small markdown renderer for agent messages and documents: paragraphs, headings, lists and
// task lists, quotes and callouts, tables, code fences (numbered and coloured from the theme's
// --syn-* in documents), inline code, bold, italics, strikethrough, the agent's ==highlight==,
// links, [[wiki links]], @mentions and images. It builds React elements (never HTML strings), so
// nothing an agent writes can inject markup. Images (and the lightbox they open in) live here too,
// shared by the conversation and agent-made interfaces. Token logic is in docModel.ts.
import "./threadui.css";
import "./md.css";
import { Fragment, useState, type ReactElement, type ReactNode } from "react";
import { Dialog, Heading as AriaHeading, Modal, ModalOverlay } from "react-aria-components";
import { safeURL } from "../app/api";
import { uiState } from "../app/store";
import { Button } from "../ds/components";
import { GlyphTile } from "../ds/atoms";
import { monogram } from "../ds/signalsModel";
import { tokenize } from "./docModel";
export { plainText } from "./mdText";

/**
 * An image that opens full size in an accessible lightbox (Esc or a click outside closes it), with
 * a download link for a shared file. src must already be safe (safeURL with img).
 */
export function ZoomImage({ src, alt, name, className }: { src: string; alt: string; name?: string; className?: string }) {
  const [open, setOpen] = useState(false);
  const [broken, setBroken] = useState(false);
  if (broken) return <span className="md-img-broken" role="img" aria-label={alt || "image"}>Image unavailable{alt ? `: ${alt}` : ""}</span>;
  return (<>
    <button type="button" className={`zoom-img ${className ?? ""}`} onClick={() => setOpen(true)} aria-label={`Open image${alt ? `: ${alt}` : ""} full size`}>
      <img src={src} alt={alt} loading="lazy" decoding="async" onError={() => setBroken(true)} />
    </button>
    <Lightbox src={src} alt={alt} name={name} isOpen={open} onClose={() => setOpen(false)} />
  </>);
}

export function Lightbox({ src, alt, name, isOpen, onClose }: { src: string; alt: string; name?: string; isOpen: boolean; onClose: () => void }) {
  const download = src.startsWith("/") ? src + (src.includes("?") ? "&" : "?") + "download" : null;
  const title = name || alt || "Image";
  return (
    <ModalOverlay className="tui-overlay" isDismissable isOpen={isOpen} onOpenChange={(o) => !o && onClose()}>
      <Modal className="tui-modal lightbox">
        <Dialog className="tui-dialog" aria-label={title}>
          <div className="tui-dialog-bar">
            <AriaHeading slot="title" className="t">{title}</AriaHeading>
            {download && <a className="ds-button" data-variant="ghost" data-size="sm" href={download}>Download</a>}
            <a className="ds-button" data-variant="ghost" data-size="sm" href={src} target="_blank" rel="noopener noreferrer">Open</a>
            <Button size="sm" variant="ghost" icon="close" label="Close" onPress={onClose} />
          </div>
          <div className="lightbox-body" onClick={(e) => { if (e.target === e.currentTarget) onClose(); }}><img src={src} alt={alt} /></div>
        </Dialog>
      </Modal>
    </ModalOverlay>
  );
}

/** Inline markdown: `code`, images, **bold**, *italics*, ~~struck~~, ==the agent's highlight==,
 *  [links](…), [[wiki links]], bare URLs and @agent mentions. `marks` are passages to highlight
 *  as an agent's change wherever they occur in plain text. */
function inline(text: string, key: number | string = 0, marks?: string[]): ReactNode[] {
  const out: ReactNode[] = [];
  const re = /(`[^`]+`)|!\[([^\]]*)\]\(([^)\s]+)(?:\s+"[^"]*")?\)|(\*\*[^*]+\*\*)|(\*[^*\s][^*]*\*)|(\[[^\]]+\]\(((?:https?:\/\/|rux:thread\/)[^)\s]+)\))|(https?:\/\/[^\s<>()]+[^\s<>().,;:!?'"])|(==[^=\s][^=]*==)|(~~[^~]+~~)|(\[\[[^\]]+\]\])|((?:^|(?<=[\s(]))@[a-z][\w-]*)/g;
  let last = 0, m: RegExpExecArray | null, i = 0;
  const plain = (t: string) => { if (t) out.push(...(marks?.length ? markText(t, marks, `${key}-p${i}`) : [t])); };
  while ((m = re.exec(text))) {
    if (m.index > last) plain(text.slice(last, m.index));
    const k = `${key}-${i++}`;
    if (m[1]) out.push(<code key={k} className="md-code">{m[1].slice(1, -1)}</code>);
    else if (m[3] !== undefined) out.push(<MdImage key={k} alt={m[2]} url={m[3]} />);
    else if (m[4]) out.push(<strong key={k}>{inline(m[4].slice(2, -2), k, marks)}</strong>);
    else if (m[5]) out.push(<em key={k}>{inline(m[5].slice(1, -1), k, marks)}</em>);
    else if (m[6] && m[7].startsWith("rux:thread/")) {
      const id = m[7].slice("rux:thread/".length);
      out.push(<a key={k} href={`?thread=${encodeURIComponent(id)}`} onClick={(e) => { e.preventDefault(); uiState.set("/selection/thread", id); }}>{m[6].slice(1, m[6].indexOf("]"))}</a>);
    }
    else if (m[6]) out.push(<a key={k} href={m[7]} target="_blank" rel="noreferrer noopener">{m[6].slice(1, m[6].indexOf("]"))}</a>);
    else if (m[8]) out.push(<a key={k} href={m[8]} target="_blank" rel="noreferrer noopener">{m[8]}</a>);
    else if (m[9]) out.push(<mark key={k} className="md-mark" title="Changed by an agent">{inline(m[9].slice(2, -2), k)}</mark>);
    else if (m[10]) out.push(<s key={k}>{inline(m[10].slice(2, -2), k, marks)}</s>);
    else if (m[11]) out.push(<span key={k} className="md-wikilink">{m[11].slice(2, -2).split("|").pop()}</span>);
    else if (m[12]) out.push(<span key={k} className="md-mention"><span className="md-mention-dot" aria-hidden="true" />{m[12]}</span>);
    last = re.lastIndex;
  }
  if (last < text.length) plain(text.slice(last));
  return out;
}

/** Plain text with each passage in marks wrapped as the agent's highlight. */
function markText(t: string, marks: string[], key: string): ReactNode[] {
  const hits = marks.filter(Boolean).map((x) => ({ x, at: t.indexOf(x) })).filter((h) => h.at >= 0).sort((a, b) => a.at - b.at);
  if (!hits.length) return [t];
  const out: ReactNode[] = [];
  let pos = 0;
  hits.forEach((h, j) => {
    if (h.at < pos) return;
    out.push(t.slice(pos, h.at), <mark key={`${key}-${j}`} className="md-mark" title="Changed by an agent">{h.x}</mark>);
    pos = h.at + h.x.length;
  });
  out.push(t.slice(pos));
  return out;
}

/**
 * A markdown image. Shared files and other same-origin paths (and data: images) show inline; an
 * image on another site isn't loaded by itself (it would see who's reading), so it's a link.
 */
function MdImage({ alt, url }: { alt: string; url: string }) {
  const src = safeURL(url, true);
  if (!src || /^#/.test(src) || /^blob:/i.test(src)) return <span>{alt ? `[${alt}]` : ""}</span>;
  if (/^https?:/i.test(src)) {
    let host = "another site";
    try { host = new URL(src).host; } catch { /* keep */ }
    return <a href={src} target="_blank" rel="noreferrer noopener" className="md-extimg">{alt || "image"} ({host}) ↗</a>;
  }
  return <ZoomImage src={src} alt={alt} className="md-img" />;
}

export type MarkdownProps = {
  text: string;
  /** Code fences get line numbers and the theme's syntax colours (documents). */
  numbered?: boolean;
  /** Task list items become checkboxes that call this with their line (lineOffset + the line in text). */
  onTask?: (line: number) => void;
  /** Where text starts in its file, for onTask's lines. */
  lineOffset?: number;
  /** Passages to highlight as an agent's change. */
  marks?: string[];
  /** Appended to the last paragraph (a ghost-text completion). */
  tail?: ReactNode;
};

const TABLE_SEP = /^\s*\|?\s*:?-{2,}:?\s*(\|\s*:?-{2,}:?\s*)*\|?\s*$/;
const BLOCK_START = /^(```|#{1,6}\s|>\s?|\s*([-*+•]|\d+[.)])\s+)/;

export function Markdown({ text, numbered, onTask, lineOffset = 0, marks, tail }: MarkdownProps) {
  const lines = text.replace(/\r\n/g, "\n").split("\n");
  const blocks: ReactNode[] = [];
  const ctx: Ctx = { onTask, lineOffset, marks };
  let i = 0, k = 0, lastPara = -1;
  while (i < lines.length) {
    const line = lines[i];
    if (/^```/.test(line)) {
      const lang = line.slice(3).trim();
      const body: string[] = [];
      i++;
      while (i < lines.length && !/^```/.test(lines[i])) body.push(lines[i++]);
      i++;
      blocks.push(<CodeFence key={k++} lang={lang} code={body.join("\n")} numbered={numbered} />);
      continue;
    }
    const h = /^(#{1,6})\s+(.*?)\s*#*\s*$/.exec(line);
    if (h) {
      const depth = Math.min(4, h[1].length);
      const Tag = `h${Math.min(4, depth + 1)}` as "h2";
      blocks.push(<Tag key={k++} className="ds-heading md-h" data-level={Math.min(4, depth + 2)} data-depth={depth}>{inline(h[2], k, marks)}</Tag>);
      i++; continue;
    }
    if (/\|/.test(line) && TABLE_SEP.test(lines[i + 1] ?? "")) {
      const start = i;
      i += 2;
      while (i < lines.length && lines[i].trim() && /\|/.test(lines[i])) i++;
      blocks.push(<Table key={k++} lines={lines.slice(start, i)} ctx={ctx} />);
      continue;
    }
    if (/^\s*([-*+•]|\d+[.)])\s+/.test(line)) {
      const start = i;
      while (i < lines.length && (/^\s*([-*+•]|\d+[.)])\s+/.test(lines[i]) || (/^\s{2,}\S/.test(lines[i]) && i > start))) i++;
      blocks.push(<ListBlock key={k++} lines={lines.slice(start, i)} start={start} ctx={ctx} />);
      continue;
    }
    if (/^>\s?/.test(line)) {
      const q: string[] = [];
      while (i < lines.length && /^>\s?/.test(lines[i])) q.push(lines[i++].replace(/^>\s?/, ""));
      const call = /^\[!(\w+)\]\s*(.*)$/.exec(q[0] ?? "");
      if (call) blocks.push(<Callout key={k++} kind={call[1].toLowerCase()} title={call[2]} body={q.slice(1)} ctx={ctx} />);
      else blocks.push(<blockquote key={k++} className="md-quote">{inline(q.join(" "), k, marks)}</blockquote>);
      continue;
    }
    if (!line.trim()) { i++; continue; }
    const para: string[] = [];
    while (i < lines.length && lines[i].trim() && !BLOCK_START.test(lines[i]) && !(/\|/.test(lines[i]) && TABLE_SEP.test(lines[i + 1] ?? ""))) para.push(lines[i++]);
    lastPara = blocks.length;
    blocks.push(<p key={k++} className="md-p">{para.map((p, j) => <Fragment key={j}>{j > 0 && <br />}{inline(p, `${k}-${j}`, marks)}</Fragment>)}</p>);
  }
  if (tail) {
    if (lastPara === blocks.length - 1 && lastPara >= 0) {
      const p = blocks[lastPara] as ReactElement<{ children: ReactNode }>;
      blocks[lastPara] = <p key="last" className="md-p">{p.props.children}{tail}</p>;
    } else blocks.push(<p key="tail" className="md-p">{tail}</p>);
  }
  return <div className="md">{blocks}</div>;
}

type Ctx = { onTask?: (line: number) => void; lineOffset: number; marks?: string[] };

const bullet = /^(\s*)([-*+•]|\d+[.)])\s+(.*)$/;
const task = /^\[([ xX])\]\s+(.*)$/;

/** A list, with deeper-indented items nested under the item above them; `- [ ]` items are tasks. */
function ListBlock({ lines, start, ctx }: { lines: string[]; start: number; ctx: Ctx }) {
  const base = (bullet.exec(lines[0])?.[1] ?? "").length;
  const ordered = /^\d/.test(bullet.exec(lines[0])?.[2] ?? "");
  const items: { text: string; sub: string[]; subStart: number; line: number }[] = [];
  lines.forEach((l, j) => {
    const m = bullet.exec(l);
    const indent = m ? m[1].length : (/^(\s*)/.exec(l)?.[1].length ?? 0);
    if (m && indent <= base) items.push({ text: m[3], sub: [], subStart: start + j + 1, line: start + j });
    else if (items.length) items[items.length - 1].sub.push(l);
  });
  const tasks = items.some((it) => task.test(it.text));
  const Tag = ordered ? "ol" : "ul";
  return (
    <Tag className={`md-list${tasks ? " md-tasks" : ""}`}>
      {items.map((it, j) => {
        const t = task.exec(it.text);
        const sub = it.sub.some((x) => bullet.test(x))
          ? <ListBlock lines={it.sub.filter((x) => x.trim())} start={it.subStart} ctx={ctx} />
          : it.sub.length ? <> {inline(it.sub.join(" ").trim(), j, ctx.marks)}</> : null;
        if (!t) return <li key={j}>{inline(it.text, j, ctx.marks)}{sub}</li>;
        const done = t[1] !== " ";
        const line = ctx.lineOffset + it.line;
        return (
          <li key={j} className="md-task" data-done={done || undefined}>
            <label>
              <input type="checkbox" checked={done} disabled={!ctx.onTask} onChange={() => ctx.onTask?.(line)} />
              <span className="md-task-text">{inline(t[2], j, ctx.marks)}</span>
            </label>
            {sub}
          </li>
        );
      })}
    </Tag>
  );
}

function cells(row: string): string[] {
  const t = row.trim().replace(/^\|/, "").replace(/\|$/, "");
  return t.split(/(?<!\\)\|/).map((c) => c.trim().replace(/\\\|/g, "|"));
}

/** A pipe table: header, the |---| line (its colons align columns), rows. */
function Table({ lines, ctx }: { lines: string[]; ctx: Ctx }) {
  const head = cells(lines[0]);
  const align = cells(lines[1]).map((c) => (/^:-+:$/.test(c) ? "center" : /-:$/.test(c) ? "right" : undefined));
  const rows = lines.slice(2).map(cells);
  return (
    <div className="md-table-wrap ds-scroll" tabIndex={0} role="region" aria-label="Table">
      <table className="md-table">
        <thead><tr>{head.map((c, j) => <th key={j} style={{ textAlign: align[j] }}>{inline(c, j, ctx.marks)}</th>)}</tr></thead>
        <tbody>
          {rows.map((r, ri) => (
            <tr key={ri}>{head.map((_, j) => <td key={j} style={{ textAlign: align[j] }}>{inline(r[j] ?? "", `${ri}-${j}`, ctx.marks)}</td>)}</tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}

/** `> [!agent] r-x · project agent note` and the lines after it: an agent's note on the page (or
 *  [!note], [!warning]). An agent note shows its project's tile. */
function Callout({ kind, title, body, ctx }: { kind: string; title: string; body: string[]; ctx: Ctx }) {
  const agent = kind === "agent";
  return (
    <aside className="md-callout" data-kind={kind} aria-label={title || kind}>
      {(title || agent) && (
        <div className="md-callout-head">
          {agent && <GlyphTile glyph={monogram(title.split(/[\s·]/)[0])} size={18} variant="manager" />}
          <span>{inline(title || "Agent note", "t", ctx.marks)}</span>
        </div>
      )}
      {body.length > 0 && <div className="md-callout-body">{body.join("\n").split(/\n\s*\n/).map((p, j) => <p key={j}>{inline(p.replace(/\n/g, " "), j, ctx.marks)}</p>)}</div>}
    </aside>
  );
}

function CodeFence({ lang, code, numbered }: { lang: string; code: string; numbered?: boolean }) {
  const [copied, setCopied] = useState(false);
  const copy = () => navigator.clipboard?.writeText(code).then(() => { setCopied(true); setTimeout(() => setCopied(false), 1500); });
  if (numbered) {
    const rows = code.split("\n");
    return (
      <div className="md-codeblock">
        <button type="button" className="md-codeblock-copy" onClick={copy}>{copied ? "Copied" : "Copy"}</button>
        <pre className="md-codeblock-pre" tabIndex={0} aria-label={lang ? `${lang} code` : "code"}>
          <code>
            {rows.map((r, j) => (
              <span key={j} className="md-cl">
                <span className="md-ln" aria-hidden="true">{j + 1}</span>
                <span className="md-lc">{tokenize(r, lang).map((t, x) => (t.role ? <span key={x} className={`syn-${t.role}`}>{t.t}</span> : t.t))}{"\n"}</span>
              </span>
            ))}
          </code>
        </pre>
      </div>
    );
  }
  return (
    <div className="md-fence">
      <div className="md-fence-bar"><span>{lang || "code"}</span>
        <button type="button" onClick={copy}>{copied ? "Copied" : "Copy"}</button>
      </div>
      <pre className="ds-code md-pre" tabIndex={0} aria-label={lang ? `${lang} code` : "code"}>{code}</pre>
    </div>
  );
}
