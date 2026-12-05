// Documents (INVENTORY.md D1-D5): a markdown (or text) file in a thread's workspace, and the
// blocks that go beside it.
//
// - DocumentBlock: mode read is a wiki page (the Wiki artboard): a PageHeader (crumb, display
//   title, "Maintained by" byline, file and branch chips), the page in the theme's reading font on
//   its measure, tables, numbered code, the agent's highlight, and an On this page outline beside
//   it when there's room (and no Outline block). Mode write is the writing editor (Notebook): the
//   page rendered as you'd read it, each block turning into its markdown when you click it; a
//   PropertiesCard from the frontmatter; ticking tasks; a ghost-text completion (Tab accepts, Esc
//   dismisses); Cmd-S saves; Source shows the whole file as text.
// - OutlineBlock: the page's headings, following the reader (scroll-spy); jumps on click.
// - PropertiesCardBlock: the page's frontmatter (or given items) as a key/value card with chips.
// - SuggestedEdit: an agent's proposed change to a page, as a Decision with the diff in its body;
//   1 writes it to the file, 0 dismisses.
//
// The Document on screen publishes its headings, frontmatter and reading position (useDocInfo),
// so the Outline and PropertiesCard blocks follow it wherever they're placed. With no path a
// Document shows the file last opened in a FileExplorer. Logic in docModel.ts.

import "./doc.css";
import { Fragment, useEffect, useMemo, useRef, useState, useSyncExternalStore, type KeyboardEvent, type ReactNode } from "react";
import { Button, Empty, Row, Spinner } from "../ds/components";
import { Icon } from "../ds/icons";
import { Chip, GlyphTile } from "../ds/atoms";
import { Decision, decisionOptionRows, type DecisionOptionRow, type DecisionParts } from "../ds/signals";
import { decisionView, monogram } from "../ds/signalsModel";
import { useProjects, useThreads } from "../app/api";
import { readFile, registerEditor, setActiveFile, useActiveFile, useOpenRequests, writeFile } from "../app/ide-api";
import { blockActions } from "../render/actions";
import { docPathOK } from "../render/catalogDocs";
import { useSlot, useTemplate, type Template } from "../render/slots";
import { anyItemEvent, itemProps, useItemEvents, type BlockEvents, type FireItem } from "../render/itemEvents";
import { Markdown } from "./md";
import { useSelectedThread } from "./threadList";
import {
  acceptGhost, activeHeading, agentGrant, applyEdit, crumbs, docTakes, editDiff, frontField, frontmatter, isMarkdown, outline,
  propKind, replaceLines, splitBlocks, titleFromPath, toggleTask, wordCount,
  type Front, type FrontValue, type Heading, type PropKind,
} from "./docModel";

// ---------- The page on screen ----------

export type DocInfo = {
  thread: string; path: string; title: string;
  heads: Heading[]; active: number; front: Front;
  jump: (i: number) => void;
};

let docInfo: DocInfo | null = null;
const infoSubs = new Set<() => void>();
const changeSubs = new Set<(thread: string, path: string) => void>();
let companions = 0; // Outline blocks on screen: a Document leaves its own outline to them
const companionSubs = new Set<() => void>();

function publish(x: DocInfo | null) { docInfo = x; infoSubs.forEach((f) => f()); }
/** The Document on screen: its headings, where the reader is, its frontmatter. */
export const useDocInfo = () => useSyncExternalStore((f) => { infoSubs.add(f); return () => infoSubs.delete(f); }, () => docInfo);
const useCompanions = () => useSyncExternalStore((f) => { companionSubs.add(f); return () => companionSubs.delete(f); }, () => companions);
function useCompanion() {
  useEffect(() => { companions++; companionSubs.forEach((f) => f()); return () => { companions--; companionSubs.forEach((f) => f()); }; }, []);
}
/** Tell Documents showing this file that it changed on disk (a SuggestedEdit wrote it). */
function fileChanged(thread: string, path: string) { changeSubs.forEach((f) => f(thread, path)); }

// ---------- Document ----------

type Doc = { thread: string; path: string; original: string; text: string; loading: boolean; error?: string; note?: string };
export type Byline = { maintainer?: string; edited?: string; reviewed?: boolean | string };

export type DocumentProps = {
  thread?: string; path?: string; mode?: "read" | "write"; outline?: boolean;
  header?: "auto" | "none"; byline?: Byline; properties?: boolean; ghost?: string; highlight?: string[];
};

const reduced = () => matchMedia("(prefers-reduced-motion: reduce)").matches;

export function DocumentBlock({ thread, path, mode = "read", outline: showOutline = true, header = "auto", byline, properties, ghost, highlight }: DocumentProps) {
  const [sel] = useSelectedThread(thread);
  const req = useOpenRequests();
  const active = useActiveFile();
  const threads = useThreads().data;
  const projects = useProjects().data;
  const outlineBlocks = useCompanions();
  const [doc, setDoc] = useState<Doc | null>(null);
  const [status, setStatus] = useState<string>();
  const [source, setSource] = useState(false);
  const [editing, setEditing] = useState<Editing>(null); // the lines of the block being edited
  const [ghostOff, setGhostOff] = useState(false);
  const [spy, setSpy] = useState(0);
  const docRef = useRef(doc); docRef.current = doc;
  const article = useRef<HTMLElement>(null);
  const scroller = useRef<HTMLDivElement>(null);
  const seen = useRef(0);
  // The workspace's slots (catalog Document): header and footer see the page as $item.
  const headerTpl = useTemplate("header"), footerTpl = useTemplate("footer");
  const propsSlot = useSlot("properties"), outlineSlot = useSlot("outline"), emptySlot = useSlot("empty"), ghostSlot = useSlot("ghostHint");

  useEffect(() => registerEditor(), []);
  useEffect(() => setGhostOff(false), [ghost]);

  const open = async (th: string, p: string, force = false) => {
    if (!docPathOK(p)) { setDoc({ thread: th, path: p, original: "", text: "", loading: false, error: "That path is outside the workspace." }); return; }
    const cur = docRef.current;
    if (!force && cur && cur.thread === th && cur.path === p) return;
    if (!force && cur && cur.text !== cur.original && !confirm(`${cur.path} has unsaved changes. Open ${p} anyway?`)) return;
    if (!force) setDoc({ thread: th, path: p, original: "", text: "", loading: true });
    setSource(false); setEditing(null);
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
  useEffect(() => {
    const f = (th: string, p: string) => { const d = docRef.current; if (d && d.thread === th && d.path === p && d.text === d.original) void open(th, p, true); };
    changeSubs.add(f);
    return () => { changeSubs.delete(f); };
  }, []); // eslint-disable-line react-hooks/exhaustive-deps

  const dirty = !!doc && doc.text !== doc.original;
  const save = async (text?: string) => {
    const d = docRef.current;
    const body = text ?? d?.text;
    if (!d || body === undefined || body === d.original) return;
    setStatus("Saving…");
    try {
      await writeFile(d.thread, d.path, body);
      setDoc((x) => (x && x.path === d.path ? { ...x, text: text ?? x.text, original: body } : x));
      setStatus("Saved");
      setTimeout(() => setStatus((s) => (s === "Saved" ? undefined : s)), 2500);
    } catch (e) { setStatus(`Couldn't save: ${(e as Error).message}`); }
  };
  const setText = (text: string) => setDoc((x) => (x ? { ...x, text } : x));

  const md = !!doc && isMarkdown(doc.path);
  const front = useMemo(() => (doc && md ? frontmatter(doc.text) : { fields: [], bodyStart: 0, body: doc?.text ?? "" }), [doc?.text, md]); // eslint-disable-line react-hooks/exhaustive-deps
  // Read mode shows the first "# Title" in the header, so the body starts after it.
  const page = useMemo(() => {
    const lines = front.body.split("\n");
    const h1 = md && /^#\s+(.+?)\s*#*\s*$/.exec(lines[0] ?? "");
    let rest = 0;
    if (h1) { rest = 1; while (rest < lines.length && !lines[rest].trim()) rest++; }
    return { title: frontField(front, "title") ?? (h1 ? h1[1] : doc ? titleFromPath(doc.path) : ""), body: lines.slice(rest).join("\n"), offset: front.bodyStart + rest };
  }, [front, md, doc?.path]); // eslint-disable-line react-hooks/exhaustive-deps
  const heads = useMemo(() => (md ? outline(page.body) : []), [page.body, md]);
  const words = useMemo(() => (doc ? wordCount(doc.text) : 0), [doc?.text]); // eslint-disable-line react-hooks/exhaustive-deps
  const writing = mode === "write";
  const reading = !writing || !md;

  const jump = (i: number) => {
    const h = article.current?.querySelectorAll<HTMLElement>(".doc-body .md-h")[i];
    if (!h) return;
    h.scrollIntoView({ block: "start", behavior: reduced() ? "auto" : "smooth" });
    h.setAttribute("tabindex", "-1");
    h.focus({ preventScroll: true });
  };
  const onScroll = () => {
    const sc = scroller.current, hs = article.current?.querySelectorAll<HTMLElement>(".doc-body .md-h");
    if (!sc || !hs?.length) return;
    const top = sc.getBoundingClientRect().top;
    setSpy(activeHeading([...hs].map((h) => h.getBoundingClientRect().top - top), 96));
  };
  const jumpRef = useRef(jump); jumpRef.current = jump;
  useEffect(() => {
    if (!doc || doc.loading || doc.error) return;
    publish({ thread: doc.thread, path: doc.path, title: page.title, heads, active: Math.max(spy, 0), front, jump: (i) => jumpRef.current(i) });
  }, [doc?.thread, doc?.path, doc?.loading, page.title, heads, spy, front]); // eslint-disable-line react-hooks/exhaustive-deps
  useEffect(() => () => publish(null), []);

  if (!sel && !doc) return emptySlot !== undefined ? <div className="doc doc-empty">{emptySlot}</div> : <Empty>Select a thread to read the documents in its workspace.</Empty>;
  if (!doc) {
    if (emptySlot !== undefined) return <div className="doc doc-empty">{emptySlot}</div>;
    return (
      <div className="doc doc-empty">
        <Icon name="file" width={28} height={28} />
        <p>{writing ? "Open a note from the Files panel to write in it here." : "Open a page from the Files panel to read it here."}</p>
        <Button size="sm" icon="folder" onPress={() => blockActions.openBlock({ block: "FileExplorer", title: "Files", props: {} })}>Open Files</Button>
      </div>
    );
  }

  const reload = () => {
    if (dirty && !confirm("Discard your unsaved changes and reload from disk?")) return;
    void open(doc.thread, doc.path, true);
  };
  const tick = (line: number) => {
    const next = toggleTask(doc.text, line);
    if (writing) setText(next); else void save(next);
  };

  // The byline: given, from the frontmatter, else the workspace's thread and its project.
  const owner = threads?.find((t) => t.id === doc.thread);
  const projectName = owner?.project ? projects?.find((p) => p.id === owner.project)?.name ?? owner.project : undefined;
  const maintainer = byline?.maintainer ?? frontField(front, "maintainer", "project") ?? projectName;
  const editedGiven = byline?.edited ?? frontField(front, "edited", "edited_by", "thread");
  const reviewed = byline?.reviewed ?? frontField(front, "reviewed", "reviewed_by");
  const fromThread = !editedGiven && owner && owner.kind !== "manager" && owner.kind !== "lead" ? owner.title : undefined;

  const showGhost = !!ghost && !ghostOff && writing && md && !source;
  const acceptG = () => { if (ghost) { setText(acceptGhost(doc.text, ghost)); setGhostOff(true); } };
  const onKey = (e: KeyboardEvent) => {
    if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === "s") { e.preventDefault(); void save(); return; }
    const inField = e.target instanceof HTMLElement && /^(TEXTAREA|INPUT)$/.test(e.target.tagName);
    if (showGhost && !inField && e.key === "Tab" && !e.shiftKey) { e.preventDefault(); acceptG(); }
    if (showGhost && !inField && e.key === "Escape") { e.preventDefault(); setGhostOff(true); }
  };
  const inlineOutline = showOutline && !writing && outlineBlocks === 0 && heads.length > 1;
  const propItems = frontItems(front, writing ? undefined : ["title", "maintainer", "project", "edited", "edited_by", "thread", "reviewed", "reviewed_by"], doc.path);
  const showProps = md && (properties ?? (writing && front.fields.length > 0)) && propItems.length > 0;
  const ghostTail = showGhost ? <><span className="doc-ghost" aria-label={`Suggested: ${ghost}`}>{/^[\s,.;:!?)]/.test(ghost!) ? "" : " "}{ghost}</span><span className="doc-caret m-blink" aria-hidden="true" /></> : null;

  return (
    <div className="doc" data-mode={mode} onKeyDown={onKey}>
      {doc.loading && <Row justify="center" style={{ padding: 32 }}><Spinner label={`Opening ${doc.path}`} /></Row>}
      {doc.error && <div className="doc-error" role="alert">Couldn't open {doc.path}: {doc.error}</div>}
      {doc.note && <div className="doc doc-empty"><Icon name="file" width={28} height={28} /><p>{doc.note}</p></div>}
      {!doc.loading && !doc.error && !doc.note && (
        <div className="doc-scroll ds-scroll" ref={scroller} onScroll={onScroll}>
          <div className="doc-page" data-outline={inlineOutline ? "" : undefined}>
            <article className="doc-article" ref={article} aria-label={page.title}>
              {!writing && header !== "none" && md && headerTpl && (
                <header className="doc-head">{headerTpl({ title: page.title, path: doc.path, crumb: [projectName, ...crumbs(doc.path)].filter(Boolean), maintainer: maintainer ?? "", edited: editedGiven ?? fromThread ?? "", branch: owner?.branch ?? "" }, 0, "header")}</header>
              )}
              {!writing && header !== "none" && md && !headerTpl && (
                <PageHeader crumb={[projectName, ...crumbs(doc.path)].filter(Boolean) as string[]} title={page.title}
                  maintainer={maintainer} edited={editedGiven ?? fromThread} editedGiven={!!editedGiven} reviewed={reviewed}
                  path={doc.path} branch={owner?.branch} onReload={reload} />
              )}
              {showProps && (propsSlot !== undefined ? propsSlot : <PropertiesCard items={propItems} />)}
              {writing && source && (
                <textarea className="doc-editor" aria-label={`Write ${doc.path}`} value={doc.text} spellCheck autoFocus
                  onChange={(e) => setText(e.target.value)} />
              )}
              {reading && (md
                ? <div className="doc-body"><Markdown text={page.body} numbered lineOffset={page.offset} onTask={tick} marks={highlight} /></div>
                : <pre className="doc-plain">{doc.text}</pre>)}
              {writing && md && !source && (
                <LiveEditor text={doc.text} editing={editing} setEditing={setEditing} setText={setText} onTask={tick}
                  marks={highlight} tail={ghostTail} onSave={() => void save()} onAcceptGhost={showGhost ? acceptG : undefined} />
              )}
              {showGhost && ghostSlot !== undefined && <div className="doc-ghost-hint" role="note">{ghostSlot}</div>}
              {showGhost && ghostSlot === undefined && (
                <div className="doc-ghost-hint" role="note">
                  <span className="doc-agent-dot m-glow" aria-hidden="true" />
                  <span><b>Your agent</b> suggests the rest</span>
                  <button type="button" className="doc-key" data-agent onClick={acceptG}>Tab</button> accept
                  <button type="button" className="doc-key" onClick={() => setGhostOff(true)}>Esc</button> dismiss
                </div>
              )}
            </article>
            {inlineOutline && (outlineSlot !== undefined ? <div className="doc-outline">{outlineSlot}</div> : <OutlineNav heads={heads} active={spy} onJump={jump} />)}
          </div>
        </div>
      )}
      {(writing || dirty || status) && !doc.loading && !doc.error && (
        <div className="doc-foot" role="status" aria-live="polite">
          {footerTpl ? footerTpl({ status: status ?? (dirty ? "Unsaved" : "Saved"), words, dirty }, 0, "footer") : <>{status ?? (dirty ? "Unsaved" : "Saved")}<span aria-hidden="true">·</span>{words} {words === 1 ? "word" : "words"}</>}
          {writing && md && <button type="button" onClick={() => { setSource((s) => !s); setEditing(null); }}>{source ? "Page" : "Source"}</button>}
          {dirty && <button type="button" data-primary onClick={() => void save()} title="Save (⌘S)">Save</button>}
        </div>
      )}
    </div>
  );
}

/** The frontmatter as PropertiesCard rows (skipping keys the header shows), with the file last. */
function frontItems(front: Front, skip: string[] | undefined, path: string, fields?: string[]): PropItem[] {
  let rows = front.fields.filter(([k]) => !skip?.includes(k.toLowerCase()));
  if (fields?.length) rows = fields.flatMap((f) => rows.filter(([k]) => k.toLowerCase() === f.toLowerCase()));
  const items: PropItem[] = rows.map(([label, value]) => ({ label, value, kind: propKind(label, value) }));
  if (items.length && !items.some((i) => i.kind === "file") && (!fields?.length || fields.includes("file"))) items.push({ label: "file", value: path, kind: "file" });
  return items;
}

// ---------- The writing editor ----------

type Editing = { start: number; n: number } | null;

/** The page as you'd read it; clicking a block turns it into its markdown, in place. */
function LiveEditor({ text, editing, setEditing, setText, onTask, marks, tail, onSave, onAcceptGhost }: {
  text: string; editing: Editing; setEditing: (e: Editing) => void; setText: (t: string) => void;
  onTask: (line: number) => void; marks?: string[]; tail: ReactNode; onSave: () => void; onAcceptGhost?: () => void;
}) {
  // While a block is being edited its lines are a fixed range (so a blank line typed into it
  // doesn't split it away from the editor); the page is re-read into blocks when it's done.
  const blocks = useMemo(() => splitBlocks(text), [text]);
  const lines = text.split("\n");
  const last = blocks[blocks.length - 1];
  const edit = (b: { start: number; end: number } | null) => setEditing(b ? { start: b.start, n: Math.max(b.end - b.start, 1) } : null);
  const append = () => {
    const next = `${text.replace(/\s+$/, "")}\n\n`;
    setText(next);
    setEditing({ start: next.split("\n").length - 1, n: 1 });
  };
  const before = editing ? blocks.filter((b) => b.end <= editing.start) : blocks;
  const after = editing ? blocks.filter((b) => b.start >= editing.start + editing.n) : [];
  const view = (b: (typeof blocks)[number]) => (
    <div key={b.start} className="doc-blk" data-kind={b.kind}
      onClick={(e) => { if (!(e.target as HTMLElement).closest("a,input,button,label")) edit(b); }}>
      <Markdown text={b.src} numbered lineOffset={b.start} onTask={onTask} marks={marks} tail={b === last ? tail : undefined} />
      <button type="button" className="doc-blk-edit sr-only" onClick={() => edit(b)}>Edit this {b.kind === "heading" ? "heading" : "block"}</button>
    </div>
  );
  return (
    <div className="doc-live">
      {before.map(view)}
      {editing && (
        <BlockEditor key={`e${editing.start}`} src={lines.slice(editing.start, editing.start + editing.n).join("\n")}
          kind={blocks.find((b) => b.start === editing.start)?.kind ?? "para"}
          onChange={(src) => { setText(replaceLines(text, editing.start, editing.start + editing.n, src)); setEditing({ start: editing.start, n: src.split("\n").length }); }}
          onDone={() => edit(null)} onSave={onSave}
          onPrev={before.length ? () => edit(before[before.length - 1]) : undefined}
          onNext={after.length ? () => edit(after[0]) : undefined}
          onTab={!after.length ? onAcceptGhost : undefined} />
      )}
      {after.map(view)}
      <button type="button" className="doc-continue" onClick={append} aria-label="Continue writing at the end">
        {blocks.length ? "" : "Start writing…"}
      </button>
    </div>
  );
}

function BlockEditor({ src, kind, onChange, onDone, onSave, onPrev, onNext, onTab }: {
  src: string; kind: string; onChange: (s: string) => void; onDone: () => void; onSave: () => void;
  onPrev?: () => void; onNext?: () => void; onTab?: () => void;
}) {
  const ref = useRef<HTMLTextAreaElement>(null);
  const fit = () => { const t = ref.current; if (t) { t.style.height = "auto"; t.style.height = `${t.scrollHeight}px`; } };
  useEffect(() => { fit(); const t = ref.current; if (t) { t.focus(); t.setSelectionRange(t.value.length, t.value.length); } }, []);
  useEffect(fit, [src]);
  return (
    <textarea ref={ref} className="doc-blk-input" data-kind={kind} value={src} spellCheck rows={1} aria-label="Edit block (Esc when done)"
      onChange={(e) => onChange(e.target.value)} onBlur={onDone}
      onKeyDown={(e) => {
        const t = e.currentTarget;
        if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === "s") { e.preventDefault(); onSave(); return; }
        if (e.key === "Escape") { e.preventDefault(); e.stopPropagation(); t.blur(); return; }
        if (e.key === "ArrowUp" && onPrev && t.selectionStart === 0 && t.selectionEnd === 0) { e.preventDefault(); onPrev(); return; }
        if (e.key === "ArrowDown" && onNext && t.selectionStart === t.value.length) { e.preventDefault(); onNext(); return; }
        if (e.key === "Tab" && onTab && t.selectionStart === t.value.length && !e.shiftKey) { e.preventDefault(); onTab(); }
      }} />
  );
}

// ---------- PageHeader ----------

export function PageHeader({ crumb, title, maintainer, edited, editedGiven, reviewed, path, branch, onReload }: {
  crumb: string[]; title: string; maintainer?: string; edited?: string; editedGiven?: boolean; reviewed?: boolean | string;
  path: string; branch?: string; onReload?: () => void;
}) {
  const rev = reviewed === true || reviewed === "true" || reviewed === "you" ? "you" : typeof reviewed === "string" && reviewed !== "false" ? reviewed : undefined;
  return (
    <header className="doc-head">
      {crumb.length > 0 && <p className="doc-crumb">{crumb.join(" / ")}</p>}
      <h1 className="doc-title">{title}</h1>
      {(maintainer || edited) && (
        <p className="doc-byline">
          {maintainer && <>Maintained by <span className="doc-maint"><GlyphTile glyph={monogram(maintainer)} size={16} variant="manager" />{maintainer}</span></>}
          {edited && <>{maintainer && " · "}{editedGiven ? "last edit by the " : "from the "}<span className="doc-thread">{edited}</span> thread</>}
          {rev && <>, reviewed by {rev}</>}
        </p>
      )}
      <div className="doc-chips">
        <Chip kind="source" source="file" label={path} />
        {branch && <Chip kind="source" source="folder" label={`git · ${branch}`} />}
        {onReload && <button type="button" className="doc-reload" onClick={onReload} aria-label="Reload from disk" title="Reload from disk"><Icon name="refresh" width={13} height={13} /></button>}
      </div>
    </header>
  );
}

// ---------- Outline ----------

/** One heading as the Outline's item slot and item events see it ($item). */
export type OutlineRow = { text: string; level: number; active: boolean; index: number };

function OutlineNav({ heads, active, onJump, title = "On this page", titleSlot, item, fire }: {
  heads: Heading[]; active: number; onJump: (i: number) => void; title?: string;
  /** The Outline block's slots and item events (none for a Document's own outline). */
  titleSlot?: ReactNode; item?: Template; fire?: FireItem;
}) {
  const rowOf = (h: Heading): OutlineRow => ({ text: h.text, level: h.level, active: h.index === active, index: h.index });
  return (
    <nav className="doc-outline" aria-label={title}>
      <h2>{titleSlot !== undefined ? titleSlot : title}</h2>
      {heads.map((h) => (
        <button key={h.index} type="button" data-level={h.level} aria-current={h.index === active ? "location" : undefined}
          {...(fire ? itemProps(fire, rowOf(h)) : undefined)}
          onClick={(e) => { onJump(h.index); if (fire) { fire("select", rowOf(h), e); fire("itemPress", rowOf(h), e); } }}>
          {item ? item(rowOf(h), h.index, h.index) : h.text}
        </button>
      ))}
    </nav>
  );
}

/** The Document on screen's headings: side (a column) or sheet (a button that opens the list). */
export function OutlineBlock({ position = "side", title = "On this page", events }: { position?: "side" | "sheet"; title?: string; events?: BlockEvents }) {
  useCompanion();
  const info = useDocInfo();
  const [open, setOpen] = useState(false);
  const titleSlot = useSlot("title"), emptySlot = useSlot("empty"), item = useTemplate("item");
  const fireItem = useItemEvents(events);
  const fire = anyItemEvent(events) ? fireItem : undefined;
  if (!info) return <div className="doc-outline-block">{emptySlot !== undefined ? emptySlot : <p className="doc-muted">Open a page to see its outline.</p>}</div>;
  if (!info.heads.length) return <div className="doc-outline-block">{emptySlot !== undefined ? emptySlot : <p className="doc-muted">This page has no headings.</p>}</div>;
  if (position === "sheet") {
    return (
      <div className="doc-outline-block" data-position="sheet">
        <button type="button" className="doc-outline-toggle" aria-expanded={open} onClick={() => setOpen((o) => !o)}>
          {title}<span className="doc-muted"> · {info.heads[info.active]?.text}</span><Icon name="chevronDown" width={14} height={14} />
        </button>
        {open && <OutlineNav heads={info.heads} active={info.active} onJump={(i) => { setOpen(false); info.jump(i); }} title={title} titleSlot={titleSlot} item={item} fire={fire} />}
      </div>
    );
  }
  return <div className="doc-outline-block"><OutlineNav heads={info.heads} active={info.active} onJump={info.jump} title={title} titleSlot={titleSlot} item={item} fire={fire} /></div>;
}

// ---------- PropertiesCard ----------

export type PropItem = { label: string; value: FrontValue; kind?: PropKind };

const list = (v: FrontValue) => (Array.isArray(v) ? v : v.split(/\s*,\s*/)).filter(Boolean);

function PropValue({ item }: { item: PropItem }) {
  const kind = item.kind ?? propKind(item.label, item.value);
  const text = Array.isArray(item.value) ? item.value.join(", ") : item.value;
  switch (kind) {
    case "tags":
      return <span className="doc-props-tags">{list(item.value).map((t) => <span key={t} className="doc-tag">{t.startsWith("#") ? t : `#${t}`}</span>)}</span>;
    case "project":
      return <span className="doc-props-project"><GlyphTile glyph={monogram(text)} size={16} variant="manager" /><span className="doc-link">{text}</span></span>;
    case "agents":
      return (
        <span className="doc-props-agents">
          {list(item.value).map((a, j) => {
            const g = agentGrant(a);
            const lead = g.name.toLowerCase() === "lead";
            return (
              <Fragment key={j}>
                {j > 0 && <span className="doc-muted"> · </span>}
                {lead ? <span className="doc-agent-dot" aria-hidden="true" /> : null}
                <span className={lead ? undefined : "doc-thread"}>{g.name}</span>{g.detail && <>: {g.detail}</>}
              </Fragment>
            );
          })}
        </span>
      );
    case "file": return <span><Chip kind="source" source="file" label={text} /></span>;
    case "link": return <a className="doc-link" href={text} target="_blank" rel="noopener noreferrer">{text}</a>;
    default: return <span>{text}</span>;
  }
}

/** Key/value properties with chips: tags as pills, a project as its tile, agents with their marks. */
export function PropertiesCard({ items, label = "Properties", item }: { items: PropItem[]; label?: string; item?: Template }) {
  return (
    <dl className="doc-props" aria-label={label}>
      {items.map((it, j) => item
        // A workspace's row (the item slot) spans both columns; $item is {label, value, kind}.
        ? <div key={j} className="doc-props-row" style={{ gridColumn: "1 / -1" }}>{item({ label: it.label, value: it.value, kind: it.kind ?? propKind(it.label, it.value) }, j, j)}</div>
        : <Fragment key={j}><dt>{it.label}</dt><dd><PropValue item={it} /></dd></Fragment>)}
    </dl>
  );
}

/** The catalog's PropertiesCard: given items, else the Document on screen's frontmatter. */
export function PropertiesCardBlock({ items, fields }: { items?: PropItem[]; fields?: string[] }) {
  const info = useDocInfo();
  const item = useTemplate("item"), empty = useSlot("empty");
  if (items?.length) return <PropertiesCard items={items} item={item} />;
  if (!info) return empty !== undefined ? <div className="doc-pad">{empty}</div> : <p className="doc-muted doc-pad">Open a page to see its properties.</p>;
  const rows = frontItems(info.front, undefined, info.path, fields);
  if (!rows.length) return empty !== undefined ? <div className="doc-pad">{empty}</div> : <p className="doc-muted doc-pad">This page has no properties (no frontmatter).</p>;
  return <PropertiesCard items={rows} item={item} />;
}

// ---------- SuggestedEdit ----------

export type SuggestedEditProps = {
  thread?: string; path: string; section?: string; before: string; after: string;
  reason?: string; from?: string; by?: string; consequence?: string;
};

/** An agent's proposed change to a page: the Decision card with the diff in its body. 1 writes
 *  it to the file in the thread's workspace, 0 dismisses. */
export function SuggestedEdit({ thread, path, section, before, after, reason, from, by, consequence, events }: SuggestedEditProps & { events?: BlockEvents }) {
  const [sel] = useSelectedThread(thread);
  // The Decision's slots (catalog Decision), the diff being the body's default.
  const header = useSlot("header"), question = useSlot("question"), bodySlot = useSlot("body"), footer = useSlot("footer");
  const option = useTemplate("option"), answeredTpl = useTemplate("answered");
  const fire = useItemEvents(events);
  const bound = anyItemEvent(events);
  const parts: DecisionParts | undefined = header !== undefined || question !== undefined || bodySlot !== undefined || footer !== undefined || option || answeredTpl || bound
    ? { header, question, body: bodySlot, footer, option: option as DecisionParts["option"], answered: answeredTpl as DecisionParts["answered"], rowProps: bound ? (r: DecisionOptionRow) => itemProps(fire, r) as Record<string, unknown> : undefined }
    : undefined;
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string>();
  const [answered, setAnswered] = useState<string>();
  const diff = useMemo(() => editDiff(before, after), [before, after]);
  const source = [from ?? "Your agent", by && `from the ${by} thread`].filter(Boolean).join(" · ");
  const decision = {
    id: `edit:${path}`, question: reason ?? "Here's the change I'd write:", default: "write",
    options: [{ id: "write", label: "Write to file", detail: consequence ?? "Leaves an uncommitted change in the workspace" }],
  };
  const write = async () => {
    if (!sel) { setError("Select the thread whose workspace has this page."); return; }
    if (!docPathOK(path)) { setError("That path is outside the workspace."); return; }
    setBusy(true); setError(undefined);
    try {
      const f = await readFile(sel, path);
      const next = applyEdit(f.content ?? "", before, after);
      if (next === null) throw new Error("the page no longer has the text this edit replaces");
      await writeFile(sel, path, next);
      setAnswered(`Wrote the change to ${path}. It's uncommitted.`);
      fileChanged(sel, path);
    } catch (e) { setError(`Couldn't write it: ${(e as Error).message}`); }
    finally { setBusy(false); }
  };
  return (
    <div className="doc-suggest">
      <Decision variant="card" source={source} declineLabel="Dismiss" busy={busy} error={error} answered={answered} parts={parts}
        decision={decision}
        body={
          <div className="doc-diff" role="group" aria-label={`Change to ${path}`}>
            <div className="doc-diff-head">{path}{section && ` · ${section}`}</div>
            {diff.map((l, j) => (
              <div key={j} className="doc-diff-line" data-sign={l.sign}>
                <span aria-hidden="true">{l.sign === " " ? " " : l.sign === "-" ? "−" : "+"} </span>
                <span className="sr-only">{l.sign === "-" ? "removed: " : l.sign === "+" ? "added: " : ""}</span>{l.text}
              </div>
            ))}
          </div>
        }
        onAnswer={(a) => {
          const rows = decisionOptionRows(decisionView(decision, { declineLabel: "Dismiss" }));
          const row = "decline" in a ? rows[rows.length - 1] : rows[a.index];
          fire("select", row); fire("itemPress", row);
          if ("decline" in a) setAnswered("Dismissed. The page is unchanged."); else void write();
        }} />
    </div>
  );
}
