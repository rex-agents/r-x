// DiffView: a unified or split diff of one file, and DiffPanel, the whole diff viewer (a file
// list, unified/split, full screen) for a patch or a thread's diff URL. Pulled out of threadui.tsx
// (agents' `rux ui` Diff block uses it) so other blocks can wrap it: the data group's DiffView
// block (stream F) imports DiffPanel or DiffView from here. Styles: threadui.css (.tui-diff*,
// .tui-lines, the tk-* syntax classes).

import "./threadui.css";
import { useEffect, useMemo, useState, type ReactNode } from "react";
import { Dialog, Heading as AriaHeading, Modal, ModalOverlay } from "react-aria-components";
import { Button } from "../ds/components";
import { Icon } from "../ds/icons";

const KW = new Set(("break case catch class const continue default defer delete do else enum export extends false finally for from func function go goto if import in instanceof interface let map new nil null package private protected public range return select static struct super switch this throw true try type typeof undefined var void while with yield async await def elif except lambda pass raise None True False self fn impl mut pub use mod match trait where loop crate as not and or is end then local require module begin rescue unless until echo fi esac done").split(" "));
const HASH_COMMENT = /^(py|python|rb|ruby|sh|bash|zsh|shell|yaml|yml|toml|make|makefile|dockerfile|r|pl|perl|conf|ini|nix|cmake)$/i;
export const langOf = (name: string) => { const m = /\.([a-z0-9]+)$/i.exec(name || ""); return m ? m[1].toLowerCase() : /(^|\/)(Makefile|Dockerfile)$/.test(name || "") ? "make" : ""; };
/** A small, generic tokenizer (as ui.js's): comments, strings, numbers, keywords, calls. */
export function highlight(line: string, lang: string, st: { block?: boolean }): ReactNode[] {
  if (/^(md|markdown|txt|text|diff|patch|csv|log)$/i.test(lang)) return [line];
  const out: ReactNode[] = [];
  let i = 0, buf = "", k = 0;
  const flush = () => { if (buf) { out.push(buf); buf = ""; } };
  const push = (cls: string, text: string) => { flush(); out.push(<span key={k++} className={cls}>{text}</span>); };
  const hash = HASH_COMMENT.test(lang);
  while (i < line.length) {
    if (st.block) { const e = line.indexOf("*/", i); const end = e < 0 ? line.length : e + 2; push("tk-c", line.slice(i, end)); i = end; if (e >= 0) st.block = false; continue; }
    const rest = line.slice(i), c = line[i];
    if (rest.startsWith("/*") && !hash) { st.block = true; continue; }
    if ((rest.startsWith("//") && !hash) || (c === "#" && hash) || (rest.startsWith("--") && /^(sql|lua|hs|haskell)$/.test(lang))) { push("tk-c", rest); break; }
    if (c === '"' || c === "'" || c === "`") { let j = i + 1; while (j < line.length && line[j] !== c) { if (line[j] === "\\") j++; j++; } push("tk-s", line.slice(i, j + 1)); i = j + 1; continue; }
    const m = /^[A-Za-z_$][\w$]*/.exec(rest);
    if (m) { const w = m[0]; if (KW.has(w)) push("tk-k", w); else if (line[i + w.length] === "(") push("tk-f", w); else buf += w; i += w.length; continue; }
    const nm = /^\d[\d_.xXa-fA-F]*/.exec(rest);
    if (nm && !/[\w$]/.test(line[i - 1] || "")) { push("tk-n", nm[0]); i += nm[0].length; continue; }
    buf += c; i++;
  }
  flush();
  return out;
}


export function FullScreen({ open, onClose, title, children }: { open: boolean; onClose: () => void; title: string; children: ReactNode }) {
  return (
    <ModalOverlay className="tui-overlay" isDismissable isOpen={open} onOpenChange={(o) => !o && onClose()}>
      <Modal className="tui-modal tui-full">
        <Dialog className="tui-dialog" aria-label={title}>
          <div className="tui-dialog-bar"><AriaHeading slot="title" className="t">{title}</AriaHeading><Button size="sm" variant="ghost" icon="close" label="Close" onPress={onClose} /></div>
          <div className="tui-dialog-body">{children}</div>
        </Dialog>
      </Modal>
    </ModalOverlay>
  );
}


export type DiffLine = { t: "add" | "del" | "ctx"; o?: number; n?: number; text: string };
export type DiffFile = { from: string; to: string; hunks: { head: string; lines: DiffLine[] }[]; add: number; del: number; status: string; binary: boolean };
export function parseDiff(text: string): DiffFile[] {
  const files: DiffFile[] = [];
  let f: DiffFile | null = null, hunk: DiffFile["hunks"][number] | null = null, oldN = 0, newN = 0;
  for (const line of text.split("\n")) {
    if (line.startsWith("diff --git ")) {
      const m = /^diff --git a\/(.*?) b\/(.*)$/.exec(line);
      f = { from: m ? m[1] : "", to: m ? m[2] : line.slice(11), hunks: [], add: 0, del: 0, status: "modified", binary: false };
      files.push(f); hunk = null; continue;
    }
    if (!f) continue;
    if (line.startsWith("new file mode")) { f.status = "added"; continue; }
    if (line.startsWith("deleted file mode")) { f.status = "deleted"; continue; }
    if (line.startsWith("rename from ")) { f.status = "renamed"; f.from = line.slice(12); continue; }
    if (line.startsWith("rename to ")) { f.to = line.slice(10); continue; }
    if (line.startsWith("Binary files")) { f.binary = true; continue; }
    if ((line.startsWith("--- ") || line.startsWith("+++ ")) && !hunk) {
      const p = line.slice(4).replace(/^[ab]\//, "");
      if (line.startsWith("+++ ") && p !== "/dev/null") f.to = p;
      if (line.startsWith("--- ") && p !== "/dev/null") f.from = p;
      continue;
    }
    const hm = /^@@ -(\d+)(?:,\d+)? \+(\d+)(?:,\d+)? @@(.*)$/.exec(line);
    if (hm) { oldN = +hm[1]; newN = +hm[2]; hunk = { head: line, lines: [] }; f.hunks.push(hunk); continue; }
    if (!hunk) continue;
    const c = line[0];
    if (c === "+") { hunk.lines.push({ t: "add", n: newN++, text: line.slice(1) }); f.add++; }
    else if (c === "-") { hunk.lines.push({ t: "del", o: oldN++, text: line.slice(1) }); f.del++; }
    else if (c === " ") hunk.lines.push({ t: "ctx", o: oldN++, n: newN++, text: line.slice(1) });
  }
  return files;
}

export function DiffView({ file, split }: { file: DiffFile; split: boolean }) {
  const name = file.status === "deleted" ? file.from : file.to;
  const lang = langOf(name);
  const LIMIT = 4000;
  if (file.binary) return <div className="tui-faint" style={{ padding: 10 }}>Binary file</div>;
  const sOld = {}, sNew = {};
  const rows: ReactNode[] = [];
  let count = 0, k = 0;
  for (const hk of file.hunks) {
    if (count > LIMIT) break;
    rows.push(<tr key={k++} className="hunk"><td className="ln" /><td className="c" colSpan={split ? 3 : 3}>{hk.head}</td></tr>);
    if (split) {
      const L = hk.lines;
      for (let i = 0; i < L.length;) {
        if (L[i].t === "ctx") { const l = L[i++]; rows.push(<tr key={k++}><td className="ln">{l.o}</td><td className="c">{highlight(l.text, lang, sOld)}</td><td className="ln">{l.n}</td><td className="c">{highlight(l.text, lang, sNew)}</td></tr>); count++; continue; }
        const dels: DiffLine[] = [], adds: DiffLine[] = [];
        while (i < L.length && L[i].t === "del") dels.push(L[i++]);
        while (i < L.length && L[i].t === "add") adds.push(L[i++]);
        for (let j = 0; j < Math.max(dels.length, adds.length); j++) {
          const d = dels[j], a = adds[j];
          rows.push(<tr key={k++}><td className="ln">{d?.o ?? ""}</td><td className="c" data-t={d ? "del" : "empty"}>{d ? highlight(d.text, lang, sOld) : ""}</td><td className="ln">{a?.n ?? ""}</td><td className="c" data-t={a ? "add" : "empty"}>{a ? highlight(a.text, lang, sNew) : ""}</td></tr>);
          count++;
        }
      }
    } else {
      for (const l of hk.lines) {
        rows.push(<tr key={k++} data-t={l.t}><td className="ln">{l.t === "add" ? "" : l.o}</td><td className="ln">{l.t === "del" ? "" : l.n}</td><td className="sg" aria-label={l.t === "add" ? "added" : l.t === "del" ? "removed" : undefined}>{l.t === "add" ? "+" : l.t === "del" ? "−" : " "}</td><td className="c">{highlight(l.text, lang, l.t === "del" ? sOld : sNew)}</td></tr>);
        count++;
      }
    }
  }
  return (<>
    <table className="tui-lines" data-split={split || undefined}><tbody>{rows}</tbody></table>
    {count > LIMIT && <div className="tui-faint" style={{ padding: "8px 10px" }}>Diff truncated; open the raw file for the rest.</div>}
  </>);
}

export type DiffPanelProps = {
  /** A unified diff (git diff output). Give patch or src. */
  patch?: string;
  /** A same-origin /api/threads/... URL that serves the diff. */
  src?: string;
  title?: string;
  /** unified (default) or split. */
  view?: "unified" | "split";
};

/** The diff viewer: a header with totals, a file list when there are several, unified or split, full screen. */
export function DiffPanel(p: DiffPanelProps) {
  const [text, setText] = useState<string | null>(typeof p.patch === "string" ? p.patch : null);
  const [err, setErr] = useState<string>();
  const [sel, setSel] = useState(0);
  const [split, setSplit] = useState(p.view === "split");
  const [full, setFull] = useState(false);
  useEffect(() => {
    if (typeof p.patch === "string") { setText(p.patch); return; }
    if (typeof p.src !== "string" || !/^\/api\/threads\//.test(p.src)) { setErr("Diff needs patch or src"); return; }
    let live = true;
    fetch(p.src).then((r) => (r.ok ? r.text() : Promise.reject(new Error(r.statusText || String(r.status))))).then((t) => live && setText(t)).catch((e) => live && setErr(`Couldn't load: ${e.message}`));
    return () => { live = false; };
  }, [p.patch, p.src]);
  const files = useMemo(() => (text ? parseDiff(text) : []), [text]);
  const title = p.title || "Diff";
  const add = files.reduce((a, f) => a + f.add, 0), del = files.reduce((a, f) => a + f.del, 0);
  const name = (f: DiffFile) => (f.status === "deleted" ? f.from : f.to);
  const f = files[Math.min(sel, files.length - 1)];
  const order = files.map((ff, i) => ({ ff, i, n: name(ff) })).sort((a, b) => a.n.localeCompare(b.n));
  const body = (isFull: boolean) => f && (
    <div className="tui-diff-body" data-full={isFull || undefined}>
      {files.length > 1 && (
        <div className="tui-diff-files ds-scroll" role="listbox" aria-label="Changed files">
          {order.map(({ ff, i, n }) => (
            <button key={i} type="button" role="option" aria-selected={i === sel} className="file" onClick={() => setSel(i)} title={n}>
              <span className="fn">{n}</span>
              <span className="st">{ff.status === "added" ? "new " : ff.status === "deleted" ? "del " : ff.status === "renamed" ? "mv " : ""}<span className="a">+{ff.add}</span> <span className="d">−{ff.del}</span></span>
            </button>
          ))}
        </div>
      )}
      <div className="tui-diff-view ds-scroll" tabIndex={0} role="region" aria-label={`Changes in ${name(f)}`}>
        <div className="fh">{name(f)}{f.status !== "modified" && <span className="tag">{f.status === "renamed" ? `renamed from ${f.from}` : f.status}</span>}</div>
        <DiffView file={f} split={split} />
      </div>
    </div>
  );
  return (
    <div className="tui-diff">
      <div className="tui-diff-h">
        <b title={title}>{title}</b>
        {err ? <span className="tui-err-text">{err}</span> : !text ? <span className="tui-faint">Loading…</span> : !files.length ? <span className="tui-faint">No changes</span> : (<>
          <span>{files.length} file{files.length === 1 ? "" : "s"} <span className="add">+{add}</span> <span className="del">−{del}</span></span>
          <button type="button" className="tui-mini" aria-pressed={split} onClick={() => setSplit((s) => !s)}>{split ? "Unified" : "Split"}</button>
          <button type="button" className="tui-mini" onClick={() => setFull(true)} aria-label="Open full screen"><Icon name="window" /></button>
        </>)}
      </div>
      {body(false)}
      <FullScreen open={full} onClose={() => setFull(false)} title={title}>{body(true)}</FullScreen>
    </div>
  );
}
