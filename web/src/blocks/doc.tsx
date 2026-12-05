// The Document block: a markdown (or text) file in a thread's workspace. Read mode is a wiki page
// (the Wiki workspace of the homescreen canvas): the rendered markdown on a reading measure, with
// an "On this page" outline beside it when there's room. Write mode is a calm writing editor (the
// Notebook): a plain textarea in the theme's fonts, a word count, Save (Cmd-S) and a Preview.
//
// With no path it shows the file last opened in a FileExplorer; it registers as an editor, so the
// explorer opens files here instead of popping a CodeEditor. Logic in docModel.ts.

import "./doc.css";
import { useEffect, useMemo, useRef, useState } from "react";
import { Badge, Button, Empty, Row, Spinner } from "../ds/components";
import { Icon } from "../ds/icons";
import { readFile, registerEditor, setActiveFile, useActiveFile, useOpenRequests, writeFile } from "../app/ide-api";
import { blockActions } from "../render/actions";
import { docPathOK } from "../render/catalogDocs";
import { Markdown } from "./md";
import { useSelectedThread } from "./threads";
import { docTakes, isMarkdown, outline, titleFromPath, wordCount } from "./docModel";

type Doc = { thread: string; path: string; original: string; text: string; loading: boolean; error?: string; note?: string };

export function DocumentBlock({ thread, path, mode = "read", outline: showOutline = true }: {
  thread?: string; path?: string; mode?: "read" | "write"; outline?: boolean;
}) {
  const [sel] = useSelectedThread(thread);
  const req = useOpenRequests();
  const active = useActiveFile();
  const [doc, setDoc] = useState<Doc | null>(null);
  const [status, setStatus] = useState<string>();
  const [preview, setPreview] = useState(false);
  const docRef = useRef(doc); docRef.current = doc;
  const article = useRef<HTMLDivElement>(null);
  const seen = useRef(0);

  useEffect(() => registerEditor(), []);

  const open = async (th: string, p: string, force = false) => {
    if (!docPathOK(p)) { setDoc({ thread: th, path: p, original: "", text: "", loading: false, error: "That path is outside the workspace." }); return; }
    const cur = docRef.current;
    if (!force && cur && cur.thread === th && cur.path === p) return;
    if (!force && cur && cur.text !== cur.original && !confirm(`${cur.path} has unsaved changes. Open ${p} anyway?`)) return;
    setDoc({ thread: th, path: p, original: "", text: "", loading: true });
    setPreview(false);
    try {
      const f = await readFile(th, p);
      const note = f.too_large ? "This file is too large to show here." : f.binary ? "This is a binary file, so it can't be shown as text." : undefined;
      setDoc({ thread: th, path: p, original: f.content ?? "", text: f.content ?? "", loading: false, note });
    } catch (e) {
      setDoc({ thread: th, path: p, original: "", text: "", loading: false, error: (e as Error).message });
    }
  };

  // A fixed file, else whatever the explorer opens (and a fresh block picks up the file on screen).
  useEffect(() => { if (path && sel) void open(sel, path); }, [path, sel]); // eslint-disable-line react-hooks/exhaustive-deps
  useEffect(() => {
    if (path || !req || req.n <= seen.current) return;
    seen.current = req.n;
    if ((thread && req.thread !== thread) || !docTakes(req.path)) return;
    void open(req.thread, req.path);
  }, [req]); // eslint-disable-line react-hooks/exhaustive-deps
  useEffect(() => { if (!path && !docRef.current && active && docTakes(active.path)) void open(active.thread, active.path); }, [active?.path]); // eslint-disable-line react-hooks/exhaustive-deps
  useEffect(() => { if (doc && !doc.loading && !doc.error) setActiveFile({ thread: doc.thread, path: doc.path }); }, [doc?.thread, doc?.path, doc?.loading]); // eslint-disable-line react-hooks/exhaustive-deps

  const dirty = !!doc && doc.text !== doc.original;
  const save = async () => {
    const d = docRef.current;
    if (!d || d.text === d.original) return;
    setStatus("Saving…");
    try {
      await writeFile(d.thread, d.path, d.text);
      setDoc((x) => (x && x.path === d.path ? { ...x, original: d.text } : x));
      setStatus("Saved");
      setTimeout(() => setStatus((s) => (s === "Saved" ? undefined : s)), 2500);
    } catch (e) { setStatus(`Couldn't save: ${(e as Error).message}`); }
  };

  const heads = useMemo(() => (doc && isMarkdown(doc.path) ? outline(doc.text) : []), [doc?.text, doc?.path]); // eslint-disable-line react-hooks/exhaustive-deps
  const words = useMemo(() => (doc ? wordCount(doc.text) : 0), [doc?.text]); // eslint-disable-line react-hooks/exhaustive-deps

  if (!sel && !doc) return <Empty>Select a thread to read the documents in its workspace.</Empty>;
  if (!doc) {
    return (
      <div className="doc doc-empty">
        <Icon name="file" width={28} height={28} />
        <p>{mode === "write" ? "Open a note from the Files panel to write in it here." : "Open a page from the Files panel to read it here."}</p>
        <Button size="sm" icon="folder" onPress={() => blockActions.openBlock({ block: "FileExplorer", title: "Files", props: {} })}>Open Files</Button>
      </div>
    );
  }

  const jump = (i: number) => {
    const h = article.current?.querySelectorAll<HTMLElement>(".md-h")[i];
    if (!h) return;
    h.scrollIntoView({ block: "start", behavior: matchMedia("(prefers-reduced-motion: reduce)").matches ? "auto" : "smooth" });
    h.setAttribute("tabindex", "-1");
    h.focus({ preventScroll: true });
  };
  const reload = () => {
    if (dirty && !confirm("Discard your unsaved changes and reload from disk?")) return;
    void open(doc.thread, doc.path, true);
  };
  const writing = mode === "write" && !preview;
  const md = isMarkdown(doc.path);
  const hasTitle = heads[0]?.level === 1 && heads[0].index === 0;

  return (
    <div className="doc" data-mode={mode}>
      <div className="doc-bar">
        <span className="doc-path" title={doc.path}><Icon name="file" width={14} height={14} />{doc.path}</span>
        <span className="doc-status" role="status" aria-live="polite">{status}</span>
        {mode === "write" && <span className="doc-words">{words} {words === 1 ? "word" : "words"}</span>}
        {dirty && <Badge tone="accent" dot>Unsaved</Badge>}
        {mode === "write" && md && <Button size="sm" variant="ghost" icon={preview ? "pencil" : "file"} onPress={() => setPreview((p) => !p)}>{preview ? "Write" : "Preview"}</Button>}
        <Button size="sm" variant="ghost" icon="refresh" label="Reload from disk" onPress={reload} />
        {mode === "write" && <Button size="sm" variant={dirty ? "primary" : "ghost"} icon="save" isDisabled={!dirty} onPress={() => void save()} tooltip="Save (⌘S)">Save</Button>}
      </div>
      {doc.loading && <Row justify="center" style={{ padding: 32 }}><Spinner label={`Opening ${doc.path}`} /></Row>}
      {doc.error && <div className="doc-error" role="alert">Couldn't open {doc.path}: {doc.error}</div>}
      {doc.note && <div className="doc doc-empty"><Icon name="file" width={28} height={28} /><p>{doc.note}</p></div>}
      {!doc.loading && !doc.error && !doc.note && (writing
        ? (
          <div className="doc-scroll ds-scroll">
            <textarea className="doc-editor" aria-label={`Write ${doc.path}`} value={doc.text} spellCheck
              onChange={(e) => { const text = e.target.value; setDoc((x) => (x ? { ...x, text } : x)); }}
              onKeyDown={(e) => { if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === "s") { e.preventDefault(); void save(); } }} />
          </div>
        )
        : (
          <div className="doc-scroll ds-scroll">
            <div className="doc-page" data-outline={showOutline && heads.length > 1 ? "" : undefined}>
              <article className="doc-article" ref={article} aria-label={heads[0]?.text ?? titleFromPath(doc.path)}>
                {!hasTitle && md && <h1 className="doc-title">{titleFromPath(doc.path)}</h1>}
                {md ? <Markdown text={doc.text} /> : <pre className="doc-plain">{doc.text}</pre>}
              </article>
              {showOutline && heads.length > 1 && (
                <nav className="doc-outline" aria-label="On this page">
                  <h2>On this page</h2>
                  {heads.map((h) => (
                    <button key={h.index} type="button" data-level={h.level} onClick={() => jump(h.index)}>{h.text}</button>
                  ))}
                </nav>
              )}
            </div>
          </div>
        ))}
    </div>
  );
}
