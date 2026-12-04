// A small markdown renderer for agent messages: paragraphs, headings, lists, quotes, code fences,
// inline code, bold, italics and links. It builds React elements (never HTML strings), so
// nothing an agent writes can inject markup.
import { Fragment, useState, type ReactNode } from "react";
import { uiState } from "../app/store";

function inline(text: string, key = 0): ReactNode[] {
  const out: ReactNode[] = [];
  const re = /(`[^`]+`)|(\*\*[^*]+\*\*)|(\*[^*\s][^*]*\*)|(\[[^\]]+\]\(((?:https?:\/\/|rux:thread\/)[^)\s]+)\))|(https?:\/\/[^\s<>()]+[^\s<>().,;:!?'"])/g;
  let last = 0, m: RegExpExecArray | null, i = 0;
  while ((m = re.exec(text))) {
    if (m.index > last) out.push(text.slice(last, m.index));
    const k = `${key}-${i++}`;
    if (m[1]) out.push(<code key={k} className="md-code">{m[1].slice(1, -1)}</code>);
    else if (m[2]) out.push(<strong key={k}>{inline(m[2].slice(2, -2), i)}</strong>);
    else if (m[3]) out.push(<em key={k}>{inline(m[3].slice(1, -1), i)}</em>);
    else if (m[4] && m[5].startsWith("rux:thread/")) {
      const id = m[5].slice("rux:thread/".length);
      out.push(<a key={k} href={`?thread=${encodeURIComponent(id)}`} onClick={(e) => { e.preventDefault(); uiState.set("/selection/thread", id); }}>{m[4].slice(1, m[4].indexOf("]"))}</a>);
    }
    else if (m[4]) out.push(<a key={k} href={m[5]} target="_blank" rel="noreferrer noopener">{m[4].slice(1, m[4].indexOf("]"))}</a>);
    else if (m[6]) out.push(<a key={k} href={m[6]} target="_blank" rel="noreferrer noopener">{m[6]}</a>);
    last = re.lastIndex;
  }
  if (last < text.length) out.push(text.slice(last));
  return out;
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
