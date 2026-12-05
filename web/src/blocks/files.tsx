// File blocks: the FileExplorer (a thread workspace's tree) and the open-files tab strip that the
// CodeEditor shows. Split out of ide.tsx (stream B owns this file; CodeEditor and Terminal stay
// in ide.tsx with stream C). Styles: files.css (explorer and tabs) over ide.css (the shared bar,
// filter, error and note rules).

import { useEffect, useMemo, useState, type ReactNode } from "react";
import { Tree, TreeItem, TreeItemContent, Button as AriaButton } from "react-aria-components";
import { Button, Empty, Row, Spinner, TextField } from "../ds/components";
import { Icon } from "../ds/icons";
import { useThreads } from "../app/api";
import { blockActions } from "../render/actions";
import { listFiles, openFile, useActiveFile, type FileList } from "../app/ide-api";
import { useSelectedThread } from "./threadList";
import "./ide.css";
import "./files.css";

const base = (p: string) => p.slice(p.lastIndexOf("/") + 1);

function useThreadTitle(id: string | null | undefined) {
  const ts = useThreads().data;
  return id ? ts?.find((t) => t.id === id)?.title ?? id : "";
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

// ---------- File explorer ----------

type FNode = { id: string; name: string; dir: boolean; children: FNode[] };

function buildTree(paths: string[]): FNode {
  const root: FNode = { id: "", name: "", dir: true, children: [] };
  const dirs = new Map<string, FNode>([["", root]]);
  const dirOf = (p: string): FNode => {
    let d = dirs.get(p);
    if (d) return d;
    const i = p.lastIndexOf("/");
    const parent = dirOf(i < 0 ? "" : p.slice(0, i));
    d = { id: p + "/", name: p.slice(i + 1), dir: true, children: [] };
    parent.children.push(d); dirs.set(p, d);
    return d;
  };
  for (const p of paths) {
    const i = p.lastIndexOf("/");
    dirOf(i < 0 ? "" : p.slice(0, i)).children.push({ id: p, name: p.slice(i + 1), dir: false, children: [] });
  }
  const sort = (n: FNode) => {
    n.children.sort((a, b) => (a.dir !== b.dir ? (a.dir ? -1 : 1) : a.name.localeCompare(b.name, undefined, { numeric: true })));
    n.children.forEach(sort);
  };
  sort(root);
  return root;
}

function dirsOf(n: FNode, out: string[] = []): string[] {
  for (const c of n.children) if (c.dir) { out.push(c.id); dirsOf(c, out); }
  return out;
}

export function FileExplorer({ thread }: { thread?: string }) {
  const [id] = useSelectedThread(thread);
  const title = useThreadTitle(id);
  const [list, setList] = useState<FileList | null>(null);
  const [error, setError] = useState<string>();
  const [loading, setLoading] = useState(false);
  const [filter, setFilter] = useState("");
  const [expanded, setExpanded] = useState<Set<string>>(new Set());
  const active = useActiveFile();

  const load = () => {
    if (!id) return;
    setLoading(true); setError(undefined);
    listFiles(id).then((l) => { setList(l); setLoading(false); }).catch((e) => { setError((e as Error).message); setLoading(false); });
  };
  useEffect(() => { setList(null); setExpanded(new Set()); setFilter(""); load(); }, [id]); // eslint-disable-line react-hooks/exhaustive-deps

  const f = filter.trim().toLowerCase();
  const matches = useMemo(() => (list && f ? list.paths.filter((p) => p.toLowerCase().includes(f)).slice(0, 400) : null), [list, f]);
  const tree = useMemo(() => (list ? buildTree(matches ?? list.paths) : null), [list, matches]);
  const expandedKeys = useMemo(() => (matches && tree ? new Set(dirsOf(tree)) : expanded), [matches, tree, expanded]);

  if (!id) return <Empty>Select a thread to browse its workspace.</Empty>;

  const open = (path: string) => {
    if (!openFile(id, path)) blockActions.openBlock({ block: "CodeEditor", title: "Editor", props: {} });
  };

  const item = (n: FNode): ReactNode => (
    <TreeItem key={n.id} id={n.id} textValue={n.name} className="tree-item" hasChildItems={n.dir && n.children.length > 0}>
      <TreeItemContent>
        {({ isExpanded, level }) => (
          <div className="tree-row ide-row" style={{ paddingLeft: 4 + (level - 1) * 14 }} title={n.dir ? undefined : n.id}>
            {n.dir
              ? <AriaButton slot="chevron" className="tree-chevron" aria-label={isExpanded ? "Collapse" : "Expand"}><Icon name="chevronDown" width={14} height={14} style={{ transform: isExpanded ? "none" : "rotate(-90deg)" }} /></AriaButton>
              : <span className="tree-chevron"><FileDot name={n.name} /></span>}
            {n.dir && <Icon name="folder" width={15} height={15} className="ide-foldericon" />}
            <span className="tree-title">{n.name}</span>
          </div>
        )}
      </TreeItemContent>
      {n.children.map(item)}
    </TreeItem>
  );

  return (
    <div className="ide-explorer">
      <div className="ide-bar">
        <span className="ide-bar-title" title={list?.root}>{title}</span>
        <Button size="sm" variant="ghost" icon="refresh" label="Refresh files" onPress={load} isDisabled={loading} />
      </div>
      <div className="ide-filter">
        <TextField label="Filter files" hideLabel placeholder="Filter files…" value={filter} onChange={setFilter} />
      </div>
      {error && <div className="ide-error" role="alert">{error}</div>}
      {!list && !error && <Row justify="center" style={{ padding: 24 }}><Spinner label="Listing files" /></Row>}
      {tree && (
        <div className="ds-scroll ds-fill ide-tree-wrap">
          {tree.children.length === 0
            ? <Empty>{f ? "No files match." : "The workspace is empty."}</Empty>
            : (
              <Tree aria-label={`Files in ${title}`} className="tree" selectionMode="single"
                expandedKeys={expandedKeys}
                onExpandedChange={(keys) => { if (!matches) setExpanded(new Set([...keys].map(String))); }}
                selectedKeys={active && active.thread === id ? [active.path] : []}
                onAction={(key) => { const k = String(key); if (k.endsWith("/")) { const s = new Set(expanded); s.has(k) ? s.delete(k) : s.add(k); setExpanded(s); } else open(k); }}>
                {tree.children.map(item)}
              </Tree>
            )}
          {(list?.truncated || (matches && matches.length >= 400)) && <div className="ide-note">Showing the first {matches ? 400 : list?.paths.length} files.</div>}
        </div>
      )}
    </div>
  );
}

// ---------- Open-files tab strip ----------

/** One open file in a FileTabs strip. */
export type FileTab = { key: string; path: string; dirty?: boolean };

/** The editor's tab strip: one tab per open file (type dot, name, unsaved dot) with a close
 *  button; a 2px accent bar marks the active one. Presentational: the owner keeps the tabs. */
export function FileTabs({ tabs, active, onSelect, onClose, label = "Open files" }: {
  tabs: FileTab[]; active?: string; onSelect: (key: string) => void; onClose: (key: string) => void; label?: string;
}) {
  if (tabs.length === 0) return null;
  return (
    <div className="ide-tabs" role="tablist" aria-label={label}>
      {tabs.map((t) => (
        <div key={t.key} className="ide-tab" data-active={t.key === active || undefined}>
          <button role="tab" aria-selected={t.key === active} className="ide-tab-btn" title={t.path} onClick={() => onSelect(t.key)}>
            <FileDot name={t.path} /><span>{base(t.path)}</span>
            {t.dirty && <span className="ide-dirty" aria-label="unsaved changes" />}
          </button>
          <button className="ide-tab-x" aria-label={`Close ${base(t.path)}`} onClick={() => onClose(t.key)}><Icon name="close" width={12} height={12} /></button>
        </div>
      ))}
    </div>
  );
}
