// A small markdown renderer for agent messages: paragraphs, headings, lists, quotes, code fences,
// inline code, bold, italics, links and images. It builds React elements (never HTML strings), so
// nothing an agent writes can inject markup. Images (and the lightbox they open in) live here too,
// shared by the conversation and agent-made interfaces.
import "./threadui.css";
import { Fragment, useState, type ReactNode } from "react";
import { Dialog, Heading as AriaHeading, Modal, ModalOverlay } from "react-aria-components";
import { safeURL } from "../app/api";
import { uiState } from "../app/store";
import { Button } from "../ds/components";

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

function inline(text: string, key = 0): ReactNode[] {
  const out: ReactNode[] = [];
  const re = /(`[^`]+`)|!\[([^\]]*)\]\(([^)\s]+)(?:\s+"[^"]*")?\)|(\*\*[^*]+\*\*)|(\*[^*\s][^*]*\*)|(\[[^\]]+\]\(((?:https?:\/\/|rux:thread\/)[^)\s]+)\))|(https?:\/\/[^\s<>()]+[^\s<>().,;:!?'"])/g;
  let last = 0, m: RegExpExecArray | null, i = 0;
  while ((m = re.exec(text))) {
    if (m.index > last) out.push(text.slice(last, m.index));
    const k = `${key}-${i++}`;
    if (m[1]) out.push(<code key={k} className="md-code">{m[1].slice(1, -1)}</code>);
    else if (m[3] !== undefined) out.push(<MdImage key={k} alt={m[2]} url={m[3]} />);
    else if (m[4]) out.push(<strong key={k}>{inline(m[4].slice(2, -2), i)}</strong>);
    else if (m[5]) out.push(<em key={k}>{inline(m[5].slice(1, -1), i)}</em>);
    else if (m[6] && m[7].startsWith("rux:thread/")) {
      const id = m[7].slice("rux:thread/".length);
      out.push(<a key={k} href={`?thread=${encodeURIComponent(id)}`} onClick={(e) => { e.preventDefault(); uiState.set("/selection/thread", id); }}>{m[6].slice(1, m[6].indexOf("]"))}</a>);
    }
    else if (m[6]) out.push(<a key={k} href={m[7]} target="_blank" rel="noreferrer noopener">{m[6].slice(1, m[6].indexOf("]"))}</a>);
    else if (m[8]) out.push(<a key={k} href={m[8]} target="_blank" rel="noreferrer noopener">{m[8]}</a>);
    last = re.lastIndex;
  }
  if (last < text.length) out.push(text.slice(last));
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

export function Markdown({ text }: { text: string }) {
  const lines = text.replace(/\r\n/g, "\n").split("\n");
  const blocks: ReactNode[] = [];
  let i = 0, k = 0;
  while (i < lines.length) {
    const line = lines[i];
    if (/^```/.test(line)) {
      const lang = line.slice(3).trim();
      const body: string[] = [];
      i++;
      while (i < lines.length && !/^```/.test(lines[i])) body.push(lines[i++]);
      i++;
      blocks.push(<CodeFence key={k++} lang={lang} code={body.join("\n")} />);
      continue;
    }
    const h = /^(#{1,4})\s+(.*)/.exec(line);
    if (h) { const L = Math.min(4, h[1].length + 1); const Tag = `h${L}` as "h2"; blocks.push(<Tag key={k++} className="ds-heading md-h" data-level={Math.min(4, L + 1)}>{inline(h[2])}</Tag>); i++; continue; }
    if (/^\s*([-*•]|\d+[.)])\s+/.test(line)) {
      const start = i;
      while (i < lines.length && (/^\s*([-*•]|\d+[.)])\s+/.test(lines[i]) || (/^\s{2,}\S/.test(lines[i]) && i > start))) i++;
      blocks.push(<ListBlock key={k++} lines={lines.slice(start, i)} />);
      continue;
    }
    if (/^>\s?/.test(line)) {
      const q: string[] = [];
      while (i < lines.length && /^>\s?/.test(lines[i])) q.push(lines[i++].replace(/^>\s?/, ""));
      blocks.push(<blockquote key={k++} className="md-quote">{inline(q.join(" "))}</blockquote>);
      continue;
    }
    if (!line.trim()) { i++; continue; }
    const para: string[] = [];
    while (i < lines.length && lines[i].trim() && !/^(```|#{1,4}\s|>\s?|\s*([-*•]|\d+[.)])\s+)/.test(lines[i])) para.push(lines[i++]);
    blocks.push(<p key={k++} className="md-p">{para.map((p, j) => <Fragment key={j}>{j > 0 && <br />}{inline(p, j)}</Fragment>)}</p>);
  }
  return <div className="md">{blocks}</div>;
}

const bullet = /^(\s*)([-*•]|\d+[.)])\s+(.*)$/;

/** A list, with deeper-indented items nested under the item above them. */
function ListBlock({ lines }: { lines: string[] }) {
  const base = (bullet.exec(lines[0])?.[1] ?? "").length;
  const ordered = /^\d/.test(bullet.exec(lines[0])?.[2] ?? "");
  const items: { text: string; sub: string[] }[] = [];
  for (const l of lines) {
    const m = bullet.exec(l);
    const indent = m ? m[1].length : (/^(\s*)/.exec(l)?.[1].length ?? 0);
    if (m && indent <= base) items.push({ text: m[3], sub: [] });
    else if (items.length) items[items.length - 1].sub.push(l);
  }
  const Tag = ordered ? "ol" : "ul";
  return (
    <Tag className="md-list">
      {items.map((it, j) => (
        <li key={j}>{inline(it.text, j)}{it.sub.some((x) => bullet.test(x)) ? <ListBlock lines={it.sub.filter((x) => x.trim())} /> : it.sub.length ? <> {inline(it.sub.join(" ").trim(), j)}</> : null}</li>
      ))}
    </Tag>
  );
}

function CodeFence({ lang, code }: { lang: string; code: string }) {
  const [copied, setCopied] = useState(false);
  return (
    <div className="md-fence">
      <div className="md-fence-bar"><span>{lang || "code"}</span>
        <button type="button" onClick={() => navigator.clipboard?.writeText(code).then(() => { setCopied(true); setTimeout(() => setCopied(false), 1500); })}>{copied ? "Copied" : "Copy"}</button>
      </div>
      <pre className="ds-code md-pre" tabIndex={0} aria-label={lang ? `${lang} code` : "code"}>{code}</pre>
    </div>
  );
}
