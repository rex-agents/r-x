// File blocks: the TreeList (files, notes or docs as a tree; catalog TreeList), the FileExplorer
// (a thread workspace's files: a TreeList with a refresh bar and a filter) and the open-files tab
// strip the CodeEditor shows. Split out of ide.tsx (stream B owns this file; CodeEditor and
// Terminal stay in ide.tsx with stream C). Styles: files.css and nav.css (tabs) over ide.css
// (the shared bar, filter, error and note rules).
//
// TreeList looks (INVENTORY.md L2):
//   mono  the code explorer: 28px rows in the mono face, 12px indent, chevrons on folders,
//         markers on the right (M changed, A added, D deleted, an agent's dot while it edits)
//   sans  notes and wiki pages: 34px rows in the UI face; top-level items with a glyph are
//         project group headers (a tile and the name, bold)
// Sources: files (the selected thread's workspace), docs (its markdown files) and notes (the
// host's notes folders: not served yet, so it shows `items` or an empty state). `items` draws a
// hand-written tree instead of a source.
//
// Slots (render/slots.tsx): TreeList's header, title, accessory (the root), item (one row's
// insides, $item navModel.ts treeItem), empty, loading and error; FileExplorer's header, title,
// actions, search, item, empty and footer. TreeView reads the item and empty slots itself, so
// either block's give its rows. Rows fire the per-row events (render/itemEvents.ts).

import { useEffect, useMemo, useState, type KeyboardEvent, type ReactNode } from "react";
import { ListBox, ListBoxItem } from "react-aria-components";
import { Button, Empty, Row, Spinner, TextField } from "../ds/components";
import { GlyphTile, SectionHeader } from "../ds/atoms";
import { Icon } from "../ds/icons";
import { StatusShape } from "../ds/signals";
import { monogram } from "../ds/signalsModel";
import { useThreads } from "../app/api";
import { blockActions } from "../render/actions";
import { listFiles, openFile, useActiveFile, type FileList } from "../app/ide-api";
import { pathsToItems, treeItem, treeRows, type TreeItem, type TreeRow } from "./navModel";
import { useNavQuery, useProjectNames, useSelectedThread } from "./threadList";
import { Slot, templateOf, useHasSlot, useSlot, useTemplate } from "../render/slots";
import { itemProps, useItemEvents, type BlockEvents } from "../render/itemEvents";
import { SkeletonRows } from "../ds/skeleton";
import "./ide.css";
import "./nav.css";
import "./files.css";

const base = (p: string) => p.slice(p.lastIndexOf("/") + 1);

function useThreadInfo(id: string | null | undefined) {
  const ts = useThreads().data;
  return id ? ts?.find((t) => t.id === id) : undefined;
}

// File-type colors: a categorical series slot per family, so a file's dot reads at a glance.
const FAMILY: Record<string, number> = {
  ts: 1, tsx: 1, js: 2, jsx: 2, mjs: 2, cjs: 2, go: 3, py: 4, rs: 5, rb: 5, swift: 5, java: 6, kt: 6, c: 6, h: 6, cpp: 6,
  json: 7, yaml: 7, yml: 7, toml: 7, md: 8, mdx: 8, txt: 8, css: 4, scss: 4, html: 2, sh: 3, sql: 7,
};
export function FileDot({ name }: { name: string }) {
  const ext = name.includes(".") ? name.slice(name.lastIndexOf(".") + 1).toLowerCase() : "";
  const n = FAMILY[ext];
  return <span className="ide-filedot" style={n ? { background: `var(--series-${n})` } : undefined} aria-hidden="true" />;
}

/** A thread workspace's file list, with markers when the API sends them (changed/editing: not
 *  served yet; the active file of a working thread counts as being edited by its agent). */
type MarkedList = FileList & { changed?: Record<string, string> | string[]; editing?: string[] };

function useFileList(id: string | null) {
  const [list, setList] = useState<MarkedList | null>(null);
  const [error, setError] = useState<string>();
  const [loading, setLoading] = useState(false);
  const load = () => {
    if (!id) return;
    setLoading(true); setError(undefined);
    listFiles(id).then((l) => { setList(l as MarkedList); setLoading(false); }).catch((e) => { setError((e as Error).message); setLoading(false); });
  };
  useEffect(() => { setList(null); load(); }, [id]); // eslint-disable-line react-hooks/exhaustive-deps
  return { list, error, loading, load };
}

function marksOf(list: MarkedList | null): Record<string, Pick<TreeItem, "marker" | "status">> {
  const out: Record<string, Pick<TreeItem, "marker" | "status">> = {};
  const ch = list?.changed;
  if (Array.isArray(ch)) for (const p of ch) out[p] = { marker: "M" };
  else if (ch) for (const [p, m] of Object.entries(ch)) out[p] = { marker: m.slice(0, 1).toUpperCase() };
  for (const p of list?.editing ?? []) out[p] = { ...out[p], status: "working" };
  return out;
}

// ---------- The tree view ----------

export type TreeViewProps = {
  items: TreeItem[];
  variant?: "mono" | "sans";
  selected?: string | null;
  onOpen: (row: TreeRow) => void;
  label: string;
  /** Folders open at first (ids); groups and top-level folders are open unless closed. */
  initiallyOpen?: string[];
  /** Every folder open unless folded (hand-written trees are short). */
  openByDefault?: boolean;
  empty?: ReactNode;
  /** The block's events: its rows fire the item events (select when a file opens). */
  events?: BlockEvents;
};

/** A tree as a list of rows: ↑↓ move, ↵ opens a file or folds a folder, → opens, ← closes. */
export function TreeView({ items, variant = "mono", selected, onOpen, label, initiallyOpen = [], openByDefault, empty, events }: TreeViewProps) {
  const tpl = useTemplate("item");
  const fire = useItemEvents(events);
  const [open, setOpen] = useState<Record<string, boolean>>(() => Object.fromEntries(initiallyOpen.map((k) => [k, true])));
  const rows = useMemo(() => treeRows(items, (id, d) => open[id] ?? (openByDefault || (variant === "sans" ? d : false))), [items, open, variant, openByDefault]);
  const byId = useMemo(() => new Map(rows.map((r) => [r.id, r])), [rows]);
  const toggle = (r: TreeRow, to = !r.open) => setOpen((o) => ({ ...o, [r.id]: to }));
  const onKey = (e: KeyboardEvent<HTMLDivElement>) => {
    if (e.key !== "ArrowRight" && e.key !== "ArrowLeft") return;
    const key = (document.activeElement as HTMLElement | null)?.closest("[data-key]")?.getAttribute("data-key");
    const r = key ? byId.get(key) : undefined;
    if (r?.folder) { e.preventDefault(); toggle(r, e.key === "ArrowRight"); }
  };
  if (rows.length === 0) return <Slot name="empty">{empty}</Slot>;
  return (
    <div className="tree2" data-variant={variant} onKeyDownCapture={onKey}>
      <ListBox aria-label={label} className="tree2-list" selectionMode="single" selectedKeys={selected ? [selected] : []}
        onAction={(k) => {
          const r = byId.get(String(k));
          if (!r) return;
          const row = treeItem(r, !r.folder || r.id === selected);
          if (r.folder) toggle(r); else onOpen(r);
          fire("itemPress", row);
          if (!r.folder) fire("select", row);
        }}>
        {rows.map((r, i) => (
          <ListBoxItem key={r.id} id={r.id} textValue={r.label} className="tree2-row" data-key={r.id} data-group={r.group || undefined}
            data-folder={r.folder || undefined} data-active={r.item.active || undefined} style={{ ["--depth" as string]: r.depth }}
            data-template={tpl ? true : undefined} {...itemProps(fire, treeItem(r, r.id === selected))}>
            {tpl ? tpl(treeItem(r, r.id === selected), i, r.id) : <>
            <span className="tree2-chevron" aria-hidden="true">{r.folder && !r.group && <Icon name="chevronDown" width={12} height={12} style={{ transform: r.open ? "none" : "rotate(-90deg)" }} />}</span>
            {r.group && <GlyphTile glyph={r.item.glyph} size={16} variant="manager" />}
            {!r.group && r.item.glyph && <GlyphTile glyph={r.item.glyph} size={16} variant="manager" />}
            {r.item.icon && !r.item.glyph && <Icon name={r.item.icon} width={14} height={14} className="tree2-icon" />}
            <span className="tree2-label">{r.label}</span>
            {r.folder && <span className="sr-only">{r.open ? ", expanded" : ", collapsed"}</span>}
            {r.item.status && <span className="tree2-mark" data-kind="status"><StatusShape status={r.item.status} size={8} /><span className="sr-only">, {r.item.status === "working" ? "an agent is editing" : r.item.status}</span></span>}
            {r.item.marker && <span className="tree2-mark" data-kind="git" data-marker={r.item.marker} aria-label={r.item.marker === "M" ? "changed" : r.item.marker === "A" ? "added" : r.item.marker === "D" ? "deleted" : r.item.marker}>{r.item.marker}</span>}
            </>}
          </ListBoxItem>
        ))}
      </ListBox>
    </div>
  );
}

// ---------- TreeList (catalog) ----------

export type TreeListProps = {
  source?: "files" | "notes" | "docs";
  items?: TreeItem[];
  thread?: string;
  variant?: "mono" | "sans";
  group?: "project" | "none";
  markers?: boolean;
  title?: string;
  root?: string;
  selected?: string | null;
  onSelect?: (id: string) => void;
  events?: BlockEvents;
};

export function TreeList({ source = "files", items, thread, variant, group = "none", markers = true, title, root, selected, onSelect, events }: TreeListProps) {
  const hasHeader = useHasSlot("header"), hasTitle = useHasSlot("title"), hasAccessory = useHasSlot("accessory");
  const loadingSlot = useSlot("loading"), errorSlot = useSlot("error");
  const v = variant ?? (source === "files" ? "mono" : "sans");
  const [id] = useSelectedThread(thread);
  const live = !items && (source === "files" || source === "docs");
  const { list, error } = useFileList(live ? id : null);
  const t = useThreadInfo(id);
  const names = useProjectNames();
  const active = useActiveFile();
  const tree = useMemo<TreeItem[]>(() => {
    if (items) return items;
    if (!list) return [];
    const paths = source === "docs" ? list.paths.filter((p) => /\.(md|mdx|markdown|txt)$/i.test(p)) : list.paths;
    const marks = markers ? marksOf(list) : {};
    if (markers && active && active.thread === id && t && (t.status === "running" || t.status === "working")) marks[active.path] = { ...marks[active.path], status: "working" };
    const kids = pathsToItems(paths, marks);
    if (group !== "project") return kids;
    const pname = t?.project ? names[t.project] ?? t.project : t?.title ?? "workspace";
    return [{ id: "§group", label: pname, glyph: monogram(pname), children: kids }];
  }, [items, list, source, markers, active, id, t, group, names]);

  const open = (r: TreeRow) => {
    onSelect?.(r.id);
    if (items || !id) return;
    if (!openFile(id, r.id)) blockActions.openBlock({ block: source === "files" ? "CodeEditor" : "Document", title: source === "files" ? "Editor" : base(r.id), props: source === "files" ? {} : { path: r.id } });
  };
  const sel = selected ?? (active && active.thread === id ? active.path : null);

  let body: ReactNode;
  if (!items && source === "notes") body = <Empty>Notes folders on this computer aren't connected yet. Give the tree its items, or use files.</Empty>;
  else if (live && !id) body = <Empty>Select a thread to browse its workspace.</Empty>;
  // The error slot sees the message as $item.message.
  else if (live && error) body = errorSlot !== undefined ? templateOf(errorSlot)({ message: error }, 0) : <div className="ide-error" role="alert">{error}</div>;
  else if (live && !list) body = loadingSlot !== undefined ? loadingSlot : <SkeletonRows count={7} tree label="Listing files" />;
  else body = <TreeView items={tree} variant={v} selected={sel} onOpen={open} label={title ?? root ?? "Files"} initiallyOpen={group === "project" ? ["§group"] : []} openByDefault={!!items}
    empty={<Empty>{source === "docs" ? "No pages yet." : "The workspace is empty."}</Empty>} events={events} />;
  return (
    <div className="tree2-block" data-variant={v}>
      {hasHeader ? <Slot name="header" /> : (title || root || hasTitle || hasAccessory) && (
        <div className="tree2-head">
          {hasTitle ? <Slot name="title" /> : title && <SectionHeader text={title} />}
          {hasAccessory ? <Slot name="accessory" /> : root && <span className="tree2-root">{root}</span>}
        </div>
      )}
      <div className="tree2-scroll">{body}</div>
    </div>
  );
}

// ---------- File explorer ----------

/** A thread workspace's files: a mono TreeList with the thread's name, a refresh button and a
 *  filter (filter false hides it, as the artboards do). */
export function FileExplorer({ thread, variant = "mono", group = "none", markers = true, filter: showFilter = true, title, events }: {
  thread?: string; variant?: "mono" | "sans"; group?: "project" | "none"; markers?: boolean; filter?: boolean; title?: string; events?: BlockEvents;
}) {
  const [id] = useSelectedThread(thread);
  const t = useThreadInfo(id);
  const names = useProjectNames();
  const { list, error, loading, load } = useFileList(id);
  const [filter, setFilter] = useState("");
  const active = useActiveFile();
  useEffect(() => setFilter(""), [id]);
  const hasHeader = useHasSlot("header"), hasSearch = useHasSlot("search");
  // A search slot replaces the filter field: a field there filters by binding /nav/query.
  const [navQuery] = useNavQuery();

  const f = (hasSearch ? navQuery : filter).trim().toLowerCase();
  const items = useMemo<TreeItem[]>(() => {
    if (!list) return [];
    const paths = f ? list.paths.filter((p) => p.toLowerCase().includes(f)).slice(0, 400) : list.paths;
    const marks = markers ? marksOf(list) : {};
    if (markers && active && active.thread === id && t && (t.status === "running" || t.status === "working")) marks[active.path] = { ...marks[active.path], status: "working" };
    const kids = pathsToItems(paths, marks);
    if (group !== "project") return kids;
    const pname = t?.project ? names[t.project] ?? t.project : t?.title ?? "workspace";
    return [{ id: "§group", label: pname, glyph: monogram(pname), children: kids }];
  }, [list, f, markers, active, id, t, group, names]);
  // A filter opens every folder so matches show.
  const openAll = useMemo(() => {
    if (!f) return group === "project" ? ["§group"] : [];
    const out: string[] = ["§group"];
    const walk = (its: TreeItem[]) => its.forEach((i) => { if (i.children) { out.push(i.id!); walk(i.children); } });
    walk(items);
    return out;
  }, [f, items, group]);

  if (!id) return <Empty>Select a thread to browse its workspace.</Empty>;
  const open = (r: TreeRow) => { if (!openFile(id, r.id)) blockActions.openBlock({ block: "CodeEditor", title: "Editor", props: {} }); };
  const name = title ?? t?.title ?? id;
  return (
    <div className="ide-explorer tree2-block" data-variant={variant}>
      {hasHeader ? <Slot name="header" /> : (
        <div className="ide-bar tree2-bar">
          <Slot name="title"><span className="ide-bar-title" title={list?.root}>{name}</span></Slot>
          <Slot name="actions"><Button size="sm" variant="ghost" icon="refresh" label="Refresh files" onPress={load} isDisabled={loading} /></Slot>
        </div>
      )}
      {hasSearch ? <div className="ide-filter"><Slot name="search" /></div> : showFilter && (
        <div className="ide-filter">
          <TextField label="Filter files" hideLabel placeholder="Filter files…" value={filter} onChange={setFilter} />
        </div>
      )}
      {error && <div className="ide-error" role="alert">{error}</div>}
      {!list && !error && <Row justify="center" style={{ padding: 24 }}><Spinner label="Listing files" /></Row>}
      {list && (
        <div className="tree2-scroll">
          <TreeView key={f ? "filtered" : "all"} items={items} variant={variant} selected={active && active.thread === id ? active.path : null} onOpen={open}
            label={`Files in ${name}`} initiallyOpen={openAll} empty={<Empty>{f ? "No files match." : "The workspace is empty."}</Empty>} events={events} />
          {(list.truncated || (f && list.paths.filter((p) => p.toLowerCase().includes(f)).length > 400)) && <div className="ide-note">Showing the first {f ? 400 : list.paths.length} files.</div>}
        </div>
      )}
      <Slot name="footer" />
    </div>
  );
}

// ---------- Open-files tab strip ----------

/** One open file in a FileTabs strip. */
export type FileTab = { key: string; path: string; dirty?: boolean; agent?: boolean };

/** The editor's tab strip: one tab per open file (name, unsaved dot or the agent's dot) with a
 *  close button; a 2px accent bar marks the active one (TabStrip's editor look). Presentational:
 *  the owner keeps the tabs. */
export function FileTabs({ tabs, active, onSelect, onClose, label = "Open files" }: {
  tabs: FileTab[]; active?: string; onSelect: (key: string) => void; onClose: (key: string) => void; label?: string;
}) {
  if (tabs.length === 0) return null;
  return (
    <div className="nav-tabs" data-variant="editor" role="tablist" aria-label={label}>
      {tabs.map((t) => (
        <div key={t.key} className="nav-tab" data-active={t.key === active || undefined}>
          <button role="tab" aria-selected={t.key === active} className="nav-tab-btn" title={t.path} onClick={() => onSelect(t.key)}>
            <span className="nav-tab-label">{base(t.path)}</span>
            {t.agent && <span className="nav-tab-agent" role="img" aria-label="an agent is editing" />}
            {t.dirty && !t.agent && <span className="nav-tab-dirty" role="img" aria-label="unsaved changes" />}
          </button>
          <button className="nav-tab-x" aria-label={`Close ${base(t.path)}`} onClick={() => onClose(t.key)}><Icon name="close" width={12} height={12} /></button>
        </div>
      ))}
    </div>
  );
}
