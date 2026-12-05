// Data views (catalog group Data, src/render/catalogData.ts): Table, Kanban, DiffView, LogStream,
// HealthPanel, ProcessMonitor and SourcesPanel. Each is a presentational view (DataTable, Board,
// DiffPane, LogView, HealthView, ProcessView, SourcesView) fed by a live block that reads the rux
// API; the rules are in dataModel.ts. Styled from tokens and atoms only (data.css). The terminal
// twins are internal/rux/termui/blocks_data.go (drawn by termui/kit, as TUIKit.dc.html).

import { useEffect, useMemo, useRef, useState, type CSSProperties, type KeyboardEvent, type ReactNode } from "react";
import { useStateBinding } from "@json-render/react";
import { useConversation, useLive, useMetrics, useOverview, useProjects, useThreads, type Thread } from "../app/api";
import { useProjectRollup } from "../app/rollup";
import { SectionHeader } from "../ds/atoms";
import { Sparkline } from "../ds/charts";
import { Spinner } from "../ds/components";
import { Icon } from "../ds/icons";
import { StatusShape } from "../ds/signals";
import { STATUS_LOOK, type SignalStatus } from "../ds/signalsModel";
// TODO(stream A): import { DiffView } from "./threadui" once A exports it, and draw DiffPane's
// file body with it. Until then DiffPane draws the rows itself from parseDiff's files.
import { parseDiff } from "./threadui";
import {
  boardMove, bytesShort, filterLines, formatCell, guestRows, healthModel, lanesByProject, lanesByStatus, LOG_LEVELS, nextSort,
  orderSources, parseSort, processModel, SOURCE_LOOK, sortRows, sourcesSummary, splitRows, staticLanes, staticLogLines, staticRows,
  threadLogLines, threadRows, GUEST_COLUMNS, THREAD_COLUMNS,
  type CellValue, type DiffLineT, type HealthModel, type HealthStat, type KanbanLane, type LogLevel, type LogLine, type ProcessModel,
  type SortSpec, type SourceItem, type TableColumn, type TableRow, type Tone,
} from "./dataModel";
import "./data.css";

/** The selected thread in json-render state (as ThreadList's), and its setter. */
function useSelection() {
  return useStateBinding<string | null>("/selection/thread");
}

/** Project names by id, from the projects API. */
function useProjectNames(): Record<string, string> {
  const ps = useProjects().data;
  return useMemo(() => Object.fromEntries((ps ?? []).map((p) => [p.id, p.name])), [ps]);
}

/** A data view's frame: an eyebrow title with a count, a meta line or controls at the right. */
function Frame({ title, count, meta, children, className, label }: { title?: string; count?: number; meta?: ReactNode; children: ReactNode; className?: string; label: string }) {
  return (
    <section className={`dv${className ? " " + className : ""}`} aria-label={title || label}>
      {(title || meta) && (
        <header className="dv-head">
          {title ? <SectionHeader text={title} count={count} /> : <span />}
          {meta && <div className="dv-meta">{meta}</div>}
        </header>
      )}
      {children}
    </section>
  );
}

function Loading({ what }: { what: string }) { return <div className="dv-empty"><Spinner label={`Loading ${what}`} /></div>; }

/** A status as its shape and its word, never color alone. */
export function StatusCell({ status }: { status: SignalStatus }) {
  return <span className="dv-status" data-status={status}><StatusShape status={status} size={12} /><span>{STATUS_LOOK[status].word}</span></span>;
}

// ---------- Table ----------

/** A table: caps header over a rule, a status column as shape + word, the selected row tinted.
 *  Headers sort; ↑↓ move, ↵ chooses, s cycles the sort through the columns. */
export function DataTable({ columns, rows, sort, onSort, selected, onSelect, label, empty = "Nothing to show." }: {
  columns: readonly TableColumn[]; rows: readonly TableRow[]; sort?: SortSpec; onSort?: (s: SortSpec) => void;
  selected?: string | null; onSelect?: (row: TableRow) => void; label: string; empty?: string;
}) {
  const [cursor, setCursor] = useState(0);
  const body = useRef<HTMLTableSectionElement>(null);
  const idx = Math.max(0, Math.min(cursor, rows.length - 1));
  const focusRow = (i: number) => { setCursor(i); (body.current?.rows[i] as HTMLElement | undefined)?.focus(); };
  const onKey = (e: KeyboardEvent<HTMLTableSectionElement>) => {
    if (e.metaKey || e.ctrlKey || e.altKey) return;
    if (e.key === "ArrowDown" || e.key === "j") { e.preventDefault(); focusRow(Math.min(rows.length - 1, idx + 1)); }
    else if (e.key === "ArrowUp" || e.key === "k") { e.preventDefault(); focusRow(Math.max(0, idx - 1)); }
    else if (e.key === "Home") { e.preventDefault(); focusRow(0); }
    else if (e.key === "End") { e.preventDefault(); focusRow(rows.length - 1); }
    else if (e.key === "Enter" || e.key === " ") { e.preventDefault(); if (rows[idx]) onSelect?.(rows[idx]); }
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
              data-status={r.status} onClick={() => { setCursor(i); onSelect?.(r); }} onFocus={() => setCursor(i)}>
              {columns.map((c, j) => <Cell key={c.key} col={c} value={r.cells[c.key]} first={j === 0} />)}
            </tr>
          ))}
        </tbody>
      </table>
      {rows.length === 0 && <div className="dv-empty">{empty}</div>}
    </div>
  );
}

function Cell({ col, value, first }: { col: TableColumn; value: CellValue; first: boolean }) {
  const align = col.align ?? (col.kind === "number" || col.kind === "money" ? "right" : undefined);
  const st = col.kind === "status" && typeof value === "string" && value in STATUS_LOOK ? (value as SignalStatus) : undefined;
  return (
    <td data-kind={col.kind ?? "text"} data-align={align} data-optional={col.optional || undefined} data-first={first || undefined}>
      {st ? <StatusCell status={st} /> : formatCell(value, col.kind)}
    </td>
  );
}

function pickColumns(base: readonly TableColumn[], keep?: readonly { key: string; label?: string }[] | null): TableColumn[] {
  if (!keep?.length) return [...base];
  return keep.map((k) => { const b = base.find((c) => c.key === k.key); return b ? { ...b, label: k.label || b.label } : null; }).filter((c): c is TableColumn => !!c);
}

export function TableBlock(p: {
  title?: string; source?: "threads" | "guests" | "static"; filter?: "active" | "all" | "working" | "waiting"; project?: string;
  columns?: TableColumn[]; rows?: Record<string, CellValue>[]; sort?: string; limit?: number;
}) {
  const source = p.source ?? (p.rows ? "static" : "threads");
  const threads = useThreads();
  const overview = useOverview();
  const names = useProjectNames();
  const [selected, setSelected] = useSelection();
  const [sort, setSort] = useState<SortSpec | undefined>(() => parseSort(p.sort) ?? (source === "threads" ? { key: "status", dir: "asc" } : undefined));
  useEffect(() => { const s = parseSort(p.sort); if (s) setSort(s); }, [p.sort]);
  const now = Date.now();
  const { columns, rows, loading } = useMemo(() => {
    if (source === "static") return { columns: p.columns ?? [], rows: staticRows(p.columns ?? [], p.rows ?? []), loading: false };
    if (source === "guests") return { columns: pickColumns(GUEST_COLUMNS, p.columns), rows: guestRows(overview.data, threads.data ?? []), loading: !overview.data };
    return { columns: pickColumns(THREAD_COLUMNS, p.columns), rows: threadRows(threads.data ?? [], now, { filter: p.filter, project: p.project, names }), loading: !threads.data };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [source, p.columns, p.rows, p.filter, p.project, threads.data, overview.data, names]);
  const shown = sortRows(rows, sort).slice(0, p.limit ?? 200);
  const meta = sort ? <span className="dv-mono">sort: {columns.find((c) => c.key === sort.key)?.label.toLowerCase() ?? sort.key} {sort.dir === "asc" ? "▴" : "▾"} · {shown.length} of {rows.length}</span> : <span className="dv-mono">{rows.length}</span>;
  return (
    <Frame title={p.title} label="Table" meta={meta} className="dv-fill">
      {loading ? <Loading what="rows" /> : (
        <DataTable columns={columns} rows={shown} sort={sort} onSort={setSort} label={p.title || (source === "guests" ? "Guests" : source === "threads" ? "Threads" : "Table")}
          selected={selected} onSelect={(r) => r.thread && setSelected(r.thread)}
          empty={source === "threads" ? "No threads here yet." : source === "guests" ? "No guests on this host." : "No rows."} />
      )}
    </Frame>
  );
}

// ---------- Kanban ----------

/** Lanes of two-line cards. Arrow keys move between cards and lanes; ↵ chooses. Narrow: one lane
 *  at a time behind a segmented control. */
export function Board({ lanes, selected, onSelect, label }: { lanes: readonly KanbanLane[]; selected?: string | null; onSelect?: (threadId: string) => void; label: string }) {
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
            {l.title} <span className="dv-count">{l.cards.length}</span>
          </button>
        ))}
      </div>
      <div className="dv-lanes ds-scroll" onKeyDown={onKey} style={{ "--lanes": lanes.length } as CSSProperties}>
        {lanes.map((l, li) => (
          <section key={l.id} className="dv-lane" data-status={l.status} data-current={li === lane || undefined} aria-label={`${l.title}, ${l.cards.length}`}>
            <h4 className="dv-lane-title">{l.status && <StatusShape status={l.status} size={11} />}<span>{l.title}</span><span className="dv-count">{l.cards.length}</span></h4>
            <ul className="dv-cards">
              {l.cards.map((c, ci) => (
                <li key={c.id}>
                  <button type="button" className="dv-card" data-status={c.status} data-at={`${li}-${ci}`} tabIndex={at[0] === li && at[1] === ci ? 0 : -1}
                    aria-current={c.thread && c.thread === selected ? "true" : undefined} onFocus={() => setAt([li, ci])}
                    onClick={() => { setAt([li, ci]); if (c.thread) onSelect?.(c.thread); }}>
                    <span className="dv-card-title"><StatusShape status={c.status} size={11} /><span>{c.title}</span><span className="sr-only">, {STATUS_LOOK[c.status].label}</span></span>
                    {c.sub && <span className="dv-card-sub">{c.sub}</span>}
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
  title?: string; group?: "status" | "project"; source?: "threads" | "static"; project?: string; showDone?: boolean;
  lanes?: { title: string; status?: SignalStatus; cards?: { title: string; sub?: string; status?: SignalStatus; thread?: string }[] }[];
}) {
  const source = p.source ?? (p.lanes ? "static" : "threads");
  const threads = useThreads();
  const { rollups } = useProjectRollup();
  const names = useProjectNames();
  const [selected, setSelected] = useSelection();
  const now = Date.now();
  const lanes = useMemo(() => {
    if (source === "static") return staticLanes(p.lanes ?? []);
    const ts: Thread[] = threads.data ?? [];
    return p.group === "project" ? lanesByProject(ts, rollups, now) : lanesByStatus(ts, now, { project: p.project, showDone: p.showDone, names });
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [source, p.lanes, p.group, p.project, p.showDone, threads.data, rollups, names]);
  const total = lanes.reduce((a, l) => a + l.cards.length, 0);
  return (
    <Frame title={p.title} count={p.title ? total : undefined} label="Board" className="dv-fill">
      {source === "threads" && !threads.data ? <Loading what="threads" /> : lanes.length === 0 ? <div className="dv-empty">No threads yet.</div> :
        <Board lanes={lanes} selected={selected} onSelect={setSelected} label={p.title || "Threads by status"} />}
    </Frame>
  );
}

// ---------- DiffView ----------

type DiffFile = ReturnType<typeof parseDiff>[number];
const fileName = (f: DiffFile) => (f.status === "deleted" ? f.from : f.to);

/** One file's changes, unified or side by side: line numbers, − in red, + in the agents' green. */
export function DiffPane({ file, mode }: { file: DiffFile; mode: "unified" | "split" }) {
  if (file.binary) return <div className="dv-empty">Binary file</div>;
  const num = (v?: number) => <td className="dv-ln">{v ?? ""}</td>;
  const text = (l?: DiffLineT, side?: "del" | "add") => <td className="dv-code" data-t={l ? (l.t === "ctx" ? "ctx" : side) : "empty"}>{l?.text ?? ""}</td>;
  return (
    <table className="dv-diff" data-mode={mode}>
      <colgroup>{mode === "split" ? <><col className="dv-col-ln" /><col /><col className="dv-col-ln" /><col /></> : <><col className="dv-col-ln" /><col className="dv-col-sign" /><col /></>}</colgroup>
      {file.hunks.map((h, i) => (
        <tbody key={i} data-hunk={i}>
          <tr className="dv-hunk"><td colSpan={mode === "split" ? 4 : 3}>{h.head}</td></tr>
          {mode === "split"
            ? splitRows(h.lines).map((r, j) => <tr key={j}>{num(r.left?.o)}{text(r.left, "del")}{num(r.right?.n)}{text(r.right, "add")}</tr>)
            : h.lines.map((l, j) => (
              <tr key={j} data-t={l.t}>{num(l.t === "add" ? l.n : l.o)}<td className="dv-sign" aria-label={l.t === "add" ? "added" : l.t === "del" ? "removed" : undefined}>{l.t === "add" ? "+" : l.t === "del" ? "−" : ""}</td><td className="dv-code">{l.text}</td></tr>
            ))}
        </tbody>
      ))}
    </table>
  );
}

export function DiffViewBlock(p: { title?: string; patch?: string; src?: string; path?: string; mode?: "unified" | "split" }) {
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
    const marks = [...el.querySelectorAll<HTMLElement>("tbody[data-hunk]")];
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
  if (!f) return <Frame title={p.title} label="Diff"><div className="dv-empty">No changes.</div></Frame>;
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
              <li key={i}><button type="button" aria-current={i === sel || undefined} onClick={() => setSel(i)} title={fileName(ff)}>
                <span className="dv-file-name">{fileName(ff)}</span><span className="dv-add">+{ff.add}</span><span className="dv-del">−{ff.del}</span>
              </button></li>
            ))}
          </ul>
        )}
        <div className="dv-diff-main">
          <div className="dv-diff-file"><b>{name}</b><span className="dv-mono">{f.hunks.length} change{f.hunks.length === 1 ? "" : "s"} · <span className="dv-add">+{add}</span> <span className="dv-del">−{del}</span>{f.status !== "modified" ? ` · ${f.status}` : ""}</span></div>
          <div className="dv-diff-view ds-scroll" ref={view} tabIndex={0} role="region" aria-label={`Changes in ${name}`} onKeyDown={onKey}>
            <DiffPane file={f} mode={mode} />
          </div>
          <div className="dv-hints" aria-hidden="true"><kbd>]c</kbd> next change <kbd>[c</kbd> previous</div>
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
  const shown = filterLines(lines, levels);
  useEffect(() => { if (follow && box.current) box.current.scrollTop = box.current.scrollHeight; }, [follow, shown.length]);
  const toggle = (l: LogLevel) => onLevels(levels.includes(l) ? levels.filter((x) => x !== l) : [...levels, l]);
  return (
    <div className="dv-log" data-style={style}>
      {style === "log" && (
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
        {shown.map((l) => style === "run" ? (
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
        {shown.length === 0 && <div className="dv-empty">{lines.length ? "No lines at these levels." : "Nothing logged yet."}</div>}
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
  if (source === "thread" && !id) return <Frame title={p.title} label="Log"><div className="dv-empty">Select a thread to follow its log.</div></Frame>;
  const meta = source === "thread" && t ? <span className="dv-mono">{t.title}</span> : undefined;
  return (
    <Frame title={p.title} label="Log" meta={meta} className="dv-fill">
      {source === "thread" && conv.state === "loading" && !lines.length ? <Loading what="the log" /> :
        <LogView lines={lines} style={p.style} levels={levels} onLevels={setLevels} follow={follow} onFollow={setFollow} live={source === "thread" && conv.state === "live"} />}
    </Frame>
  );
}

// ---------- Meters (Health, ProcessMonitor) ----------

function Meter({ label, frac, value, tone, spark }: { label: string; frac: number; value: string; tone: Tone; spark?: number[] }) {
  return (
    <div className="dv-meter" data-tone={tone} role="group" aria-label={`${label}: ${value}`}>
      <span className="dv-meter-label">{label}</span>
      {spark ? <span className="dv-meter-spark"><Sparkline data={spark} height={18} /></span>
        : <span className="dv-meter-track" aria-hidden="true"><span style={{ width: `${Math.round(frac * 100)}%` }} /></span>}
      <span className="dv-meter-value">{value}</span>
    </div>
  );
}

/** Health: a line of numbers, the host's meters, threads by project as bars. */
export function HealthView({ model }: { model: HealthModel }) {
  return (
    <div className="dv-health">
      <dl className="dv-stats">
        {model.stats.map((s) => <div key={s.label} data-tone={s.tone}><dt>{s.label}</dt><dd>{s.value}{s.sub && <span className="dv-dim"> {s.sub}</span>}</dd></div>)}
      </dl>
      {model.meters.length > 0 && <div className="dv-meters">{model.meters.map((m) => <Meter key={m.label} {...m} />)}</div>}
      {model.projects.length > 0 && (
        <div className="dv-meters" data-kind="projects" role="list" aria-label="Threads by project">
          {model.projects.map((b) => <div role="listitem" key={b.label}><Meter label={b.label} frac={b.frac} value={String(b.value)} tone={b.tone} /></div>)}
        </div>
      )}
    </div>
  );
}

export function HealthPanelBlock(p: { title?: string; stats?: HealthStat[]; showHost?: boolean; showProjects?: boolean }) {
  const threads = useThreads();
  const overview = useOverview();
  const metrics = useMetrics();
  const live = useLive();
  const { rollups } = useProjectRollup();
  const model = useMemo(() => healthModel({ threads: threads.data ?? [], overview: overview.data, metrics: metrics.data, live, rollups, stats: p.stats, show: { host: p.showHost, projects: p.showProjects } }),
    [threads.data, overview.data, metrics.data, live, rollups, p.stats, p.showHost, p.showProjects]);
  return <Frame title={p.title} label="Health">{!threads.data ? <Loading what="health" /> : <HealthView model={model} />}</Frame>;
}

// ---------- ProcessMonitor ----------

const PROC_COLUMNS: TableColumn[] = [
  { key: "guest", label: "Guest", kind: "mono", width: 96, optional: true },
  { key: "agent", label: "Agent" },
  { key: "project", label: "Project", kind: "mono", width: 110, optional: true },
  { key: "status", label: "State", kind: "status", width: 110 },
  { key: "cpu", label: "CPU", kind: "number", width: 56 },
  { key: "mem", label: "Mem", kind: "mono", align: "right", width: 64 },
  { key: "step", label: "Step", kind: "mono", optional: true },
];

export function ProcessView({ model, selected, onSelect }: { model: ProcessModel; selected?: string | null; onSelect?: (thread: string) => void }) {
  const [sort, setSort] = useState<SortSpec | undefined>();
  const rows: TableRow[] = model.rows.map((r) => ({
    id: r.id, thread: r.thread, status: r.status,
    cells: { guest: r.guest, agent: r.agent, project: r.project, status: r.status, cpu: `${r.cpu}%`, mem: r.mem ? bytesShort(r.mem) : "—", step: r.step },
    sort: { cpu: r.cpu, mem: r.mem },
  }));
  return (
    <div className="dv-proc">
      <div className="dv-proc-head">
        <Meter label="cpu" frac={model.cpu} value={`${Math.round(model.cpu * 100)}%`} tone="agent" />
        <Meter label="mem" frac={model.mem} value={`${Math.round(model.mem * 100)}%`} tone="you" />
        <span className="dv-mono dv-dim">{model.summary}</span>
      </div>
      <DataTable columns={PROC_COLUMNS} rows={sortRows(rows, sort)} sort={sort} onSort={setSort} label="Agents" selected={selected}
        onSelect={(r) => r.thread && onSelect?.(r.thread)} empty="No guests running." />
    </div>
  );
}

export function ProcessMonitorBlock(p: { title?: string; showAsleep?: boolean }) {
  const overview = useOverview();
  const threads = useThreads();
  const names = useProjectNames();
  const [selected, setSelected] = useSelection();
  const model = useMemo(() => {
    const m = processModel(overview.data, threads.data ?? [], names);
    if (p.showAsleep && overview.data) {
      for (const g of overview.data.guests.filter((x) => x.phase !== "running")) m.rows.push({ id: g.name, guest: g.name, agent: g.thread_title || g.name, project: "—", status: "idle", cpu: 0, mem: 0, step: g.phase, thread: g.thread_id });
    }
    return m;
  }, [overview.data, threads.data, p.showAsleep, names]);
  return <Frame title={p.title} label="Processes" className="dv-fill">{!overview.data ? <Loading what="the host" /> : <ProcessView model={model} selected={selected} onSelect={setSelected} />}</Frame>;
}

// ---------- SourcesPanel ----------

export function SourcesView({ items }: { items: readonly SourceItem[] }) {
  return (
    <ul className="dv-sources">
      {orderSources(items).map((s, i) => {
        const look = SOURCE_LOOK[s.state];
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
      {items.length ? <SourcesView items={items} /> : <div className="dv-empty">No sources yet. The folders and services your agents read show here once rux reports them.</div>}
    </Frame>
  );
}
