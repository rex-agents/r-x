// Data views (catalog group Data, src/render/catalogData.ts): Table and Kanban draw any rows
// (usually a workspace's data source, src/data), DiffView, LogStream and SourcesPanel. Each is a
// presentational view (DataTable, Board, DiffView, LogView, SourcesView); the rules are in dataModel.ts. Styled from tokens and atoms only (data.css). The terminal
// twins are internal/rux/termui/blocks_data.go (drawn by termui/kit, as TUIKit.dc.html).

import { useEffect, useMemo, useRef, useState, type CSSProperties, type KeyboardEvent, type ReactNode } from "react";
import { useStateBinding } from "@json-render/react";
import { useConversation, useThreads } from "../app/api";
import { field } from "../data/eval";
import { SectionHeader } from "../ds/atoms";
import { Spinner } from "../ds/components";
import { Icon } from "../ds/icons";
import { StatusShape } from "../ds/signals";
import { STATUS_LOOK, type SignalStatus } from "../ds/signalsModel";
import { templateOf, useSlot, useTemplate } from "../render/slots";
import { itemProps, useItemEvents, type BlockEvents, type FireItem } from "../render/itemEvents";
// The diff body is stream A's DiffView (diffView.tsx): syntax-highlighted, unified or split.
import { DiffView, parseDiff, type DiffFile } from "./diffView";
import {
  boardMove, filterLines, formatCell, groupLanes, LOG_LEVELS, nextSort, orderSources, parseSort, SOURCE_LOOK, sortRows, sourcesSummary,
  laneItem, logItem, staticLanes, staticLogLines, staticRows, threadLogLines,
  type CellValue, type KanbanLane, type LogLevel, type LogLine, type SortSpec, type SourceItem, type TableColumn, type TableRow,
} from "./dataModel";
import "./data.css";

/** The selected thread in json-render state (as ThreadList's), and its setter. */
function useSelection() {
  return useStateBinding<string | null>("/selection/thread");
}

/** A data view's frame: an eyebrow title with a count, a meta line or controls at the right. The
 *  workspace's header slot replaces the title, its actions slot the meta. */
function Frame({ title, count, meta, children, className, label }: { title?: string; count?: number; meta?: ReactNode; children: ReactNode; className?: string; label: string }) {
  const header = useSlot("header"), actions = useSlot("actions");
  const right = actions !== undefined ? actions : meta;
  return (
    <section className={`dv${className ? " " + className : ""}`} aria-label={title || label}>
      {(title || right || header !== undefined) && (
        <header className="dv-head">
          {header !== undefined ? <div className="dv-head-slot">{header}</div> : title ? <SectionHeader text={title} count={count} /> : <span />}
          {right && <div className="dv-meta">{right}</div>}
        </header>
      )}
      {children}
    </section>
  );
}

function Loading({ what }: { what: string }) { return <div className="dv-empty"><Spinner label={`Loading ${what}`} /></div>; }

/** "Nothing here" in a data view: the workspace's empty slot, else the words. */
function EmptyState({ children }: { children: ReactNode }) {
  const s = useSlot("empty");
  return s !== undefined ? <div className="dv-empty-slot">{s}</div> : <div className="dv-empty">{children}</div>;
}

/** A status as its shape and its word, never color alone. */
export function StatusCell({ status }: { status: SignalStatus }) {
  return <span className="dv-status" data-status={status}><StatusShape status={status} size={12} /><span>{STATUS_LOOK[status].word}</span></span>;
}

// ---------- Table ----------

/** A table: caps header over a rule, a status column as shape + word, the selected row tinted.
 *  Headers sort; ↑↓ move, ↵ chooses, s cycles the sort through the columns. */
export function DataTable({ columns, rows, sort, onSort, selected, onSelect, label, empty = "Nothing to show.", fire }: {
  columns: readonly TableColumn[]; rows: readonly TableRow[]; sort?: SortSpec; onSort?: (s: SortSpec) => void;
  selected?: string | null; onSelect?: (row: TableRow) => void; label: string; empty?: string;
  /** The element's per-row events (render/itemEvents.ts); rows fire them with $item the source row. */
  fire?: FireItem;
}) {
  const [cursor, setCursor] = useState(0);
  const cellTpl = useTemplate("cell");
  const body = useRef<HTMLTableSectionElement>(null);
  const idx = Math.max(0, Math.min(cursor, rows.length - 1));
  const focusRow = (i: number) => { setCursor(i); (body.current?.rows[i] as HTMLElement | undefined)?.focus(); };
  const onKey = (e: KeyboardEvent<HTMLTableSectionElement>) => {
    if (e.metaKey || e.ctrlKey || e.altKey) return;
    if (e.key === "ArrowDown" || e.key === "j") { e.preventDefault(); focusRow(Math.min(rows.length - 1, idx + 1)); }
    else if (e.key === "ArrowUp" || e.key === "k") { e.preventDefault(); focusRow(Math.max(0, idx - 1)); }
    else if (e.key === "Home") { e.preventDefault(); focusRow(0); }
    else if (e.key === "End") { e.preventDefault(); focusRow(rows.length - 1); }
    else if (e.key === "Enter" || e.key === " ") {
      e.preventDefault();
      const r = rows[idx];
      if (!r) return;
      onSelect?.(r);
      // As Graph: Enter is the row's double click, Space its press.
      fire?.(e.key === "Enter" ? "itemDoubleClick" : "itemPress", r.row);
    }
    else if (e.key === "s" && onSort) {
      e.preventDefault();
      const i = columns.findIndex((c) => c.key === sort?.key);
      onSort(sort?.dir === "asc" && i >= 0 ? { key: sort.key, dir: "desc" } : { key: columns[(i + 1) % columns.length].key, dir: "asc" });
    }
  };
  const widths = columns.map((c) => c.width);
  return (
    <div className="dv-scroll ds-scroll">
      <table className="dv-table" aria-label={label}>
        <colgroup>{widths.map((w, i) => <col key={i} style={w ? { width: w } : undefined} data-optional={columns[i].optional || undefined} />)}</colgroup>
        <thead>
          <tr>
            {columns.map((c) => {
              const on = sort?.key === c.key;
              return (
                <th key={c.key} scope="col" data-align={c.align ?? (c.kind === "number" || c.kind === "money" ? "right" : undefined)} data-optional={c.optional || undefined}
                  aria-sort={on ? (sort!.dir === "asc" ? "ascending" : "descending") : undefined}>
                  {onSort ? <button type="button" onClick={() => onSort(nextSort(sort, c.key))}>{c.label}{on && <span aria-hidden="true">{sort!.dir === "asc" ? " ▴" : " ▾"}</span>}</button> : c.label}
                </th>
              );
            })}
          </tr>
        </thead>
        <tbody ref={body} onKeyDown={onKey}>
          {rows.map((r, i) => (
            <tr key={r.id} tabIndex={i === idx ? 0 : -1} aria-selected={onSelect ? (selected != null && (r.thread ?? r.id) === selected) : undefined}
              data-status={r.status} {...(fire ? itemProps(fire, r.row) : {})}
              onClick={(e) => { if (e.detail > 1) return; setCursor(i); onSelect?.(r); fire?.("itemPress", r.row, e); }} onFocus={() => setCursor(i)}>
              {columns.map((c, j) => <Cell key={c.key} col={c} value={r.cells[c.key]} first={j === 0}
                slot={cellTpl?.({ row: r.row, column: c.key, value: field(r.row, c.key) ?? null }, i * columns.length + j, c.key)} />)}
            </tr>
          ))}
        </tbody>
      </table>
      {rows.length === 0 && <EmptyState>{empty}</EmptyState>}
    </div>
  );
}

/** A cell: its value formatted by the column's kind, or the workspace's cell template (slot). */
function Cell({ col, value, first, slot }: { col: TableColumn; value: CellValue; first: boolean; slot?: ReactNode }) {
  const align = col.align ?? (col.kind === "number" || col.kind === "money" ? "right" : undefined);
  const st = col.kind === "status" && typeof value === "string" && value in STATUS_LOOK ? (value as SignalStatus) : undefined;
  return (
    <td data-kind={col.kind ?? "text"} data-align={align} data-optional={col.optional || undefined} data-first={first || undefined} data-template={slot ? true : undefined}>
      {slot ?? (st ? <StatusCell status={st} /> : formatCell(value, col.kind))}
    </td>
  );
}


/** The columns: those given, else the first row's fields (up to 6). */
function columnsOf(columns: TableColumn[] | undefined, rows: readonly unknown[]): TableColumn[] {
  if (columns?.length) return columns;
  const first = rows.find((r) => r && typeof r === "object") as Record<string, unknown> | undefined;
  return Object.keys(first ?? {}).filter((k) => { const v = first![k]; return v === null || typeof v !== "object"; }).slice(0, 6).map((k) => ({ key: k, label: k }));
}

export function TableBlock(p: { title?: string; columns?: TableColumn[]; rows?: unknown; sort?: string; limit?: number; select?: string; selectPath?: string; events?: BlockEvents }) {
  const [selected, setSelected] = useStateBinding<string | null>(p.selectPath || "/selection/thread");
  const fire = useItemEvents(p.events);
  const [sort, setSort] = useState<SortSpec | undefined>(() => parseSort(p.sort));
  useEffect(() => { const s = parseSort(p.sort); if (s) setSort(s); }, [p.sort]);
  const list = useMemo(() => (Array.isArray(p.rows) ? p.rows : []), [p.rows]);
  const columns = useMemo(() => columnsOf(p.columns, list), [p.columns, list]);
  const rows = useMemo(() => staticRows(columns, list, Date.now(), p.select), [columns, list, p.select]);
  const shown = sortRows(rows, sort).slice(0, p.limit ?? 1000);
  const meta = sort ? <span className="dv-mono">sort: {columns.find((c) => c.key === sort.key)?.label.toLowerCase() ?? sort.key} {sort.dir === "asc" ? "▴" : "▾"} · {shown.length} of {rows.length}</span> : <span className="dv-mono">{rows.length}</span>;
  return (
    <Frame title={p.title} label="Table" meta={meta} className="dv-fill">
      {!Array.isArray(p.rows) ? <Loading what="rows" /> : (
        <DataTable columns={columns} rows={shown} sort={sort} onSort={setSort} label={p.title || "Table"}
          selected={selected} onSelect={(r) => { if (r.thread) { setSelected(r.thread); fire("select", r.row); } }} empty="No rows." fire={fire} />
      )}
    </Frame>
  );
}

// ---------- Kanban ----------

/** Lanes of two-line cards. Arrow keys move between cards and lanes; ↵ chooses. Narrow: one lane
 *  at a time behind a segmented control. */
export function Board({ lanes, selected, onSelect, label, fire }: {
  lanes: readonly KanbanLane[]; selected?: string | null; onSelect?: (threadId: string) => void; label: string;
  /** The element's per-row events: cards fire them with $item the card's source row. */
  fire?: FireItem;
}) {
  const laneTpl = useTemplate("lane"), cardTpl = useTemplate("card");
  const [at, setAt] = useState<[number, number]>(() => { const i = lanes.findIndex((l) => l.cards.length); return [Math.max(0, i), 0]; });
  const [lane, setLane] = useState(0);
  const root = useRef<HTMLDivElement>(null);
  const focus = (p: [number, number]) => { setAt(p); setLane(p[0]); root.current?.querySelector<HTMLElement>(`[data-at="${p[0]}-${p[1]}"]`)?.focus(); };
  const onKey = (e: KeyboardEvent) => {
    if (e.key.startsWith("Arrow")) { e.preventDefault(); focus(boardMove(lanes, at, e.key)); }
  };
  return (
    <div className="dv-board" ref={root} aria-label={label} role="group">
      <div className="dv-lanetabs" role="tablist" aria-label="Lanes">
        {lanes.map((l, i) => (
          <button key={l.id} role="tab" type="button" aria-selected={i === lane} onClick={() => setLane(i)} data-status={l.status}>
            {laneTpl ? laneTpl(laneItem(l), i, l.id) : <>{l.title} <span className="dv-count">{l.cards.length}</span></>}
          </button>
        ))}
      </div>
      <div className="dv-lanes ds-scroll" onKeyDown={onKey} style={{ "--lanes": lanes.length } as CSSProperties}>
        {lanes.map((l, li) => (
          <section key={l.id} className="dv-lane" data-status={l.status} data-current={li === lane || undefined} aria-label={`${l.title}, ${l.cards.length}`}>
            <h4 className="dv-lane-title">{laneTpl ? laneTpl(laneItem(l), li, l.id)
              : <>{l.status && <StatusShape status={l.status} size={11} />}<span>{l.title}</span><span className="dv-count">{l.cards.length}</span></>}</h4>
            <ul className="dv-cards">
              {l.cards.map((c, ci) => (
                <li key={c.id}>
                  <button type="button" className="dv-card" data-status={c.status} data-at={`${li}-${ci}`} tabIndex={at[0] === li && at[1] === ci ? 0 : -1}
                    aria-current={c.thread && c.thread === selected ? "true" : undefined} onFocus={() => setAt([li, ci])}
                    data-template={cardTpl ? true : undefined} {...(fire ? itemProps(fire, c.row) : {})}
                    onClick={(e) => {
                      if (e.detail > 1) return;
                      setAt([li, ci]);
                      if (c.thread) { onSelect?.(c.thread); fire?.("select", c.row); }
                      fire?.("itemPress", c.row, e);
                    }}>
                    {cardTpl ? cardTpl(c.row, ci, c.id) : <>
                      <span className="dv-card-title"><StatusShape status={c.status} size={11} /><span>{c.title}</span><span className="sr-only">, {STATUS_LOOK[c.status].label}</span></span>
                      {c.sub && <span className="dv-card-sub">{c.sub}</span>}
                    </>}
                  </button>
                </li>
              ))}
              {l.cards.length === 0 && <li className="dv-lane-empty">—</li>}
            </ul>
          </section>
        ))}
      </div>
    </div>
  );
}

export function KanbanBlock(p: {
  title?: string; groups?: unknown; laneOrder?: string[]; cardTitle?: string; cardSubtitle?: string; cardStatus?: string; cardId?: string; selectPath?: string;
  lanes?: { title: string; status?: SignalStatus; cards?: { title: string; sub?: string; status?: SignalStatus; thread?: string }[] }[];
  events?: BlockEvents;
}) {
  const [selected, setSelected] = useStateBinding<string | null>(p.selectPath || "/selection/thread");
  const fire = useItemEvents(p.events);
  const lanes = useMemo(() => (p.groups !== undefined
    ? groupLanes(p.groups, { order: p.laneOrder, title: p.cardTitle, subtitle: p.cardSubtitle, status: p.cardStatus, id: p.cardId })
    : staticLanes(p.lanes ?? [])), [p.groups, p.laneOrder, p.cardTitle, p.cardSubtitle, p.cardStatus, p.cardId, p.lanes]);
  const total = lanes.reduce((a, l) => a + l.cards.length, 0);
  return (
    <Frame title={p.title} count={p.title ? total : undefined} label="Board" className="dv-fill">
      {p.groups !== undefined && !Array.isArray(p.groups) ? <Loading what="cards" /> : lanes.length === 0 ? <EmptyState>Nothing here yet.</EmptyState> :
        <Board lanes={lanes} selected={selected} onSelect={setSelected} label={p.title || "Board"} fire={fire} />}
    </Frame>
  );
}

// ---------- DiffView ----------

const fileName = (f: DiffFile) => (f.status === "deleted" ? f.from : f.to);

/** What a file template (and the fileHeader slot) sees as $item (blocks_data.go diffItem). */
const diffItem = (f: DiffFile) => ({ name: fileName(f), add: f.add, del: f.del, status: f.status });

export function DiffViewBlock(p: { title?: string; patch?: string; src?: string; path?: string; mode?: "unified" | "split"; events?: BlockEvents }) {
  const fire = useItemEvents(p.events);
  const fileTpl = useTemplate("file"), fileHead = useSlot("fileHeader"), footer = useSlot("footer");
  const [text, setText] = useState<string | null>(p.patch ?? null);
  const [err, setErr] = useState<string>();
  useEffect(() => {
    if (typeof p.patch === "string") { setText(p.patch); setErr(undefined); return; }
    if (!p.src || !/^\/api\/threads\//.test(p.src)) { setText(null); setErr("Give the DiffView a patch or a src."); return; }
    let live = true;
    fetch(p.src).then((r) => (r.ok ? r.text() : Promise.reject(new Error(r.statusText || String(r.status))))).then((t) => live && setText(t)).catch((e) => live && setErr(`Couldn't load the diff: ${(e as Error).message}`));
    return () => { live = false; };
  }, [p.patch, p.src]);
  const files = useMemo(() => (text ? parseDiff(text) : []), [text]);
  const [sel, setSel] = useState(0);
  useEffect(() => { if (p.path) { const i = files.findIndex((f) => fileName(f) === p.path || fileName(f).endsWith("/" + p.path)); if (i >= 0) setSel(i); } }, [p.path, files]);
  const [mode, setMode] = useState(p.mode ?? "unified");
  useEffect(() => { if (p.mode) setMode(p.mode); }, [p.mode]);
  const view = useRef<HTMLDivElement>(null);
  const f = files[Math.min(sel, files.length - 1)];
  const add = f?.add ?? 0, del = f?.del ?? 0;
  const jump = (d: 1 | -1) => {
    const el = view.current; if (!el) return;
    const marks = [...el.querySelectorAll<HTMLElement>("tr.hunk")];
    const top = el.scrollTop + 4;
    const next = d > 0 ? marks.find((m) => m.offsetTop > top) : [...marks].reverse().find((m) => m.offsetTop < top - 8);
    if (next) el.scrollTo({ top: next.offsetTop, behavior: "smooth" });
  };
  const onKey = (e: KeyboardEvent) => {
    const k = (e.currentTarget as HTMLElement);
    if (e.key === "]" || e.key === "[") { k.dataset.pending = e.key; return; }
    if (e.key === "c" && k.dataset.pending) { e.preventDefault(); jump(k.dataset.pending === "]" ? 1 : -1); }
    delete k.dataset.pending;
  };
  if (err) return <Frame title={p.title} label="Diff"><div className="dv-empty">{err}</div></Frame>;
  if (!text) return <Frame title={p.title} label="Diff"><Loading what="the diff" /></Frame>;
  if (!f) return <Frame title={p.title} label="Diff"><EmptyState>No changes.</EmptyState></Frame>;
  const name = fileName(f);
  return (
    <Frame title={p.title} label="Diff" className="dv-fill dv-diffview"
      meta={<>
        <span className="dv-mono">{files.length > 1 ? `${files.length} files` : ""}</span>
        <div className="dv-seg" role="group" aria-label="Layout">
          {(["unified", "split"] as const).map((m) => <button key={m} type="button" aria-pressed={mode === m} onClick={() => setMode(m)}>{m}</button>)}
        </div>
      </>}>
      <div className="dv-diff-body" data-files={files.length > 1 || undefined}>
        {files.length > 1 && (
          <ul className="dv-files ds-scroll" aria-label="Changed files">
            {files.map((ff, i) => (
              <li key={i}><button type="button" aria-current={i === sel || undefined} title={fileName(ff)} data-template={fileTpl ? true : undefined}
                {...itemProps(fire, diffItem(ff))}
                onClick={(e) => { if (e.detail > 1) return; setSel(i); fire("select", diffItem(ff)); fire("itemPress", diffItem(ff), e); }}>
                {fileTpl ? fileTpl(diffItem(ff), i) : <><span className="dv-file-name">{fileName(ff)}</span><span className="dv-add">+{ff.add}</span><span className="dv-del">−{ff.del}</span></>}
              </button></li>
            ))}
          </ul>
        )}
        <div className="dv-diff-main">
          {fileHead !== undefined ? <div className="dv-diff-file">{templateOf(fileHead)(diffItem(f), sel)}</div>
            : <div className="dv-diff-file"><b>{name}</b><span className="dv-mono">{f.hunks.length} change{f.hunks.length === 1 ? "" : "s"} · <span className="dv-add">+{add}</span> <span className="dv-del">−{del}</span>{f.status !== "modified" ? ` · ${f.status}` : ""}</span></div>}
          <div className="dv-diff-view ds-scroll" ref={view} tabIndex={0} role="region" aria-label={`Changes in ${name}`} onKeyDown={onKey}>
            <DiffView file={f} split={mode === "split"} />
          </div>
          {footer !== undefined ? <div className="dv-hints">{footer}</div> : <div className="dv-hints" aria-hidden="true"><kbd>]c</kbd> next change <kbd>[c</kbd> previous</div>}
        </div>
      </div>
    </Frame>
  );
}

// ---------- LogStream ----------

const LEVEL_WORD: Record<LogLevel, string> = { info: "info", warn: "warn", error: "error" };

/** Log lines in mono: filter chips by level, following ● live, and the lines; style run draws a
 *  run's steps (✓ ✕ working) instead. Scrolling up pauses following; the chip resumes it. */
export function LogView({ lines, style = "log", levels, onLevels, follow, onFollow, live }: {
  lines: readonly LogLine[]; style?: "log" | "run"; levels: readonly LogLevel[]; onLevels: (l: LogLevel[]) => void;
  follow: boolean; onFollow: (f: boolean) => void; live?: boolean;
}) {
  const box = useRef<HTMLDivElement>(null);
  const toolbar = useSlot("toolbar"), lineTpl = useTemplate("line");
  const shown = filterLines(lines, levels);
  useEffect(() => { if (follow && box.current) box.current.scrollTop = box.current.scrollHeight; }, [follow, shown.length]);
  const toggle = (l: LogLevel) => onLevels(levels.includes(l) ? levels.filter((x) => x !== l) : [...levels, l]);
  return (
    <div className="dv-log" data-style={style}>
      {toolbar !== undefined ? <div className="dv-log-bar">{toolbar}</div> : style === "log" && (
        <div className="dv-log-bar">
          <span className="dv-mono dv-dim">filter:</span>
          {LOG_LEVELS.map((l) => <button key={l} type="button" className="dv-chip" data-level={l} aria-pressed={levels.includes(l)} onClick={() => toggle(l)}>level:{l}</button>)}
          <span className="dv-sep" aria-hidden="true">│</span>
          <button type="button" className="dv-follow" aria-pressed={follow} onClick={() => onFollow(!follow)}>
            {follow ? "following" : "paused"} {live && <span className="dv-live-dot" aria-hidden="true">●</span>} {live ? "live" : ""}
          </button>
        </div>
      )}
      <div className="dv-log-lines ds-scroll" ref={box} role="log" aria-live={follow ? "polite" : "off"} tabIndex={0}
        onScroll={(e) => { const el = e.currentTarget; const atEnd = el.scrollHeight - el.scrollTop - el.clientHeight < 8; if (!atEnd && follow) onFollow(false); else if (atEnd && !follow) onFollow(true); }}>
        {shown.map((l, i) => lineTpl ? <div key={l.id} className="dv-line-slot" data-level={l.level}>{lineTpl(logItem(l), i)}</div> : style === "run" ? (
          <div key={l.id} className="dv-run-line" data-step={l.step}>
            <span className="dv-run-mark" aria-label={l.step === "ok" ? "passed" : l.step === "fail" ? "failed" : l.step === "run" ? "running" : undefined}>
              {l.step === "ok" ? "✓" : l.step === "fail" ? "✕" : l.step === "run" ? <StatusShape status="working" size={11} /> : l.source ? <b>{l.source}</b> : ""}
            </span>
            <span className="dv-run-text">{l.step || !l.source ? l.text : <><span className="dv-dim">$ </span>{l.text}</>}</span>
            {l.meta && <span className="dv-dim"> {l.meta}</span>}
          </div>
        ) : (
          <div key={l.id} className="dv-log-line" data-level={l.level} data-agent={l.agent || undefined}>
            <span className="dv-dim">{l.time}</span><span className="dv-lv">{LEVEL_WORD[l.level]}</span><span className="dv-src dv-dim">{l.source}</span><span className="dv-text">{l.text}{l.meta && <span className="dv-dim"> {l.meta}</span>}</span>
          </div>
        ))}
        {shown.length === 0 && <EmptyState>{lines.length ? "No lines at these levels." : "Nothing logged yet."}</EmptyState>}
      </div>
    </div>
  );
}

export function LogStreamBlock(p: {
  title?: string; source?: "thread" | "static"; thread?: string; levels?: LogLevel[]; style?: "log" | "run"; follow?: boolean;
  lines?: { time?: string; level?: LogLevel; source?: string; text: string; meta?: string; step?: "ok" | "fail" | "run" }[];
}) {
  const source = p.source ?? (p.lines ? "static" : "thread");
  const [selected] = useSelection();
  const id = source === "thread" ? (p.thread && p.thread !== "selected" ? p.thread : selected) : null;
  const threads = useThreads();
  const conv = useConversation(id);
  const [levels, setLevels] = useState<LogLevel[]>(p.levels?.length ? p.levels : [...LOG_LEVELS]);
  const [follow, setFollow] = useState(p.follow ?? true);
  const t = threads.data?.find((x) => x.id === id);
  const src = (t?.title || id || "").split(/[:\s]/)[0].toLowerCase().slice(0, 12);
  const lines = useMemo(() => (source === "static" ? staticLogLines(p.lines ?? []) : threadLogLines(conv.items, src)), [source, p.lines, conv.items, src]);
  if (source === "thread" && !id) return <Frame title={p.title} label="Log"><EmptyState>Select a thread to follow its log.</EmptyState></Frame>;
  const meta = source === "thread" && t ? <span className="dv-mono">{t.title}</span> : undefined;
  return (
    <Frame title={p.title} label="Log" meta={meta} className="dv-fill">
      {source === "thread" && conv.state === "loading" && !lines.length ? <Loading what="the log" /> :
        <LogView lines={lines} style={p.style} levels={levels} onLevels={setLevels} follow={follow} onFollow={setFollow} live={source === "thread" && conv.state === "live"} />}
    </Frame>
  );
}

// ---------- SourcesPanel ----------

export function SourcesView({ items }: { items: readonly SourceItem[] }) {
  const itemTpl = useTemplate("item");
  return (
    <ul className="dv-sources">
      {orderSources(items).map((s, i) => {
        const look = SOURCE_LOOK[s.state];
        if (itemTpl) return <li key={i} data-kind={s.kind} data-template>{itemTpl(s, i)}</li>;
        return (
          <li key={i} data-kind={s.kind}>
            <span className="dv-src-icon" aria-hidden="true"><Icon name={s.kind === "folder" ? "folder" : "plug"} width={13} height={13} /></span>
            <span className="dv-src-name" title={s.name}>{s.name}{s.detail && <span className="dv-dim"> {s.detail}</span>}</span>
            <span className="dv-src-state" data-tone={look.tone}><span className="dv-dot" aria-hidden="true" />{look.word}</span>
          </li>
        );
      })}
    </ul>
  );
}

export function SourcesPanelBlock(p: { title?: string; items?: SourceItem[] }) {
  const items = p.items ?? [];
  return (
    <Frame title={p.title} label="Sources" meta={items.length ? <span className="dv-mono">{sourcesSummary(items)}</span> : undefined}>
      {items.length ? <SourcesView items={items} /> : <EmptyState>No sources yet. The folders and services your agents read show here once rux reports them.</EmptyState>}
    </Frame>
  );
}
