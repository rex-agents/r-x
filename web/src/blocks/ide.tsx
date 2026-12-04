// IDE blocks: a file explorer and code editor for a thread's workspace, a terminal into a
// thread's guest or the host, and the access registry that lists every place you can reach.
// CodeMirror and xterm load on demand (ide-editor.ts, ide-term.ts), so they cost nothing until
// one of these panels opens.

import { useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { Tree, TreeItem, TreeItemContent, Button as AriaButton } from "react-aria-components";
import { Badge, Button, Empty, Row, Spinner, TextField } from "../ds/components";
import { Icon } from "../ds/icons";
import { useThreads } from "../app/api";
import { uiState } from "../app/store";
import { blockActions } from "../render/actions";
import {
  getAccess, listFiles, openFile, readFile, registerEditor, setActiveFile, termURL, useActiveFile, useOpenRequests, writeFile,
  type AccessEntry, type FileList, type OpenRequest,
} from "../app/ide-api";
import { useSelectedThread } from "./threads";
import type { EditorHandle } from "./ide-editor";
import type { TermHandle } from "./ide-term";
import "./ide.css";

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
function FileDot({ name }: { name: string }) {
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

// ---------- Code editor ----------

type Tab = { key: string; thread: string; path: string; loading: boolean; error?: string; readOnly: boolean; note?: string; original: string; dirty: boolean };

export function CodeEditor({ thread, path }: { thread?: string; path?: string }) {
  const [sel] = useSelectedThread(thread);
  const [tabs, setTabs] = useState<Tab[]>([]);
  const [cur, setCur] = useState<string>();
  const [status, setStatus] = useState<string>();
  const [loadErr, setLoadErr] = useState<string>();
  const host = useRef<HTMLDivElement>(null);
  const ed = useRef<EditorHandle | null>(null);
  const tabsRef = useRef(tabs); tabsRef.current = tabs;
  const curRef = useRef(cur); curRef.current = cur;
  const req = useOpenRequests();
  const seen = useRef(0);
  const ready = useRef<Promise<EditorHandle> | null>(null);

  useEffect(() => registerEditor(), []);

  const update = (key: string, patch: Partial<Tab>) => setTabs((ts) => ts.map((t) => (t.key === key ? { ...t, ...patch } : t)));

  const save = async (key: string, doc: string) => {
    const t = tabsRef.current.find((x) => x.key === key);
    if (!t || t.readOnly) return;
    setStatus("Saving…");
    try {
      await writeFile(t.thread, t.path, doc);
      update(key, { original: doc, dirty: false });
      setStatus(`Saved ${base(t.path)}`);
      setTimeout(() => setStatus((s) => (s?.startsWith("Saved") ? undefined : s)), 2500);
    } catch (e) { setStatus(`Couldn't save: ${(e as Error).message}`); }
  };

  const editor = () => {
    if (!ready.current) {
      ready.current = import("./ide-editor").then((m) => {
        const h = m.createEditor(host.current!, {
          onChange: (key, doc) => { const t = tabsRef.current.find((x) => x.key === key); if (t && t.dirty !== (doc !== t.original)) update(key, { dirty: doc !== t.original }); },
          onSave: (key, doc) => { void save(key, doc); },
        });
        ed.current = h;
        return h;
      }).catch((e) => { setLoadErr((e as Error).message); throw e; });
    }
    return ready.current;
  };
  useEffect(() => () => { ed.current?.destroy(); }, []);

  const show = async (key: string) => {
    const t = tabsRef.current.find((x) => x.key === key);
    setCur(key);
    if (!t || t.loading || t.error) return;
    const h = await editor();
    h.show(key, t.path, t.original, t.readOnly);
  };

  const openTab = async (r: Pick<OpenRequest, "thread" | "path">) => {
    const key = `${r.thread}:${r.path}`;
    if (tabsRef.current.some((t) => t.key === key)) { void show(key); return; }
    const tab: Tab = { key, thread: r.thread, path: r.path, loading: true, readOnly: true, original: "", dirty: false };
    tabsRef.current = [...tabsRef.current, tab];
    setTabs(tabsRef.current); setCur(key);
    try {
      const f = await readFile(r.thread, r.path);
      const note = f.too_large ? `This file is ${(f.size / 1048576).toFixed(1)} MB+, over the editor's 2 MB limit.` : f.binary ? "This is a binary file, so it can't be shown as text." : undefined;
      const patch = { loading: false, original: f.content ?? "", readOnly: !!note, note };
      tabsRef.current = tabsRef.current.map((t) => (t.key === key ? { ...t, ...patch } : t));
      setTabs(tabsRef.current);
      if (curRef.current === key && !note) { const h = await editor(); h.show(key, r.path, patch.original, false); }
    } catch (e) {
      tabsRef.current = tabsRef.current.map((t) => (t.key === key ? { ...t, loading: false, error: (e as Error).message } : t));
      setTabs(tabsRef.current);
    }
  };

  // Open requests from the explorer (and a fresh editor picks up the one that opened it).
  useEffect(() => {
    if (!req || req.n <= seen.current) return;
    seen.current = req.n;
    if (thread && req.thread !== thread) return;
    void openTab(req);
  }, [req]); // eslint-disable-line react-hooks/exhaustive-deps
  useEffect(() => { if (path && sel) void openTab({ thread: sel, path }); }, [path, sel]); // eslint-disable-line react-hooks/exhaustive-deps

  const current = tabs.find((t) => t.key === cur);
  useEffect(() => { setActiveFile(current ? { thread: current.thread, path: current.path } : null); }, [current?.key]); // eslint-disable-line react-hooks/exhaustive-deps
  useEffect(() => () => setActiveFile(null), []);

  const close = (key: string) => {
    const t = tabsRef.current.find((x) => x.key === key);
    if (t?.dirty && !confirm(`${base(t.path)} has unsaved changes. Close it anyway?`)) return;
    ed.current?.drop(key);
    const rest = tabsRef.current.filter((x) => x.key !== key);
    tabsRef.current = rest; setTabs(rest);
    if (cur === key) { const next = rest[rest.length - 1]; if (next) void show(next.key); else setCur(undefined); }
  };

  const reload = async () => {
    if (!current) return;
    if (current.dirty && !confirm("Discard your unsaved changes and reload from disk?")) return;
    ed.current?.drop(current.key);
    const r = { thread: current.thread, path: current.path };
    tabsRef.current = tabsRef.current.filter((x) => x.key !== current.key); setTabs(tabsRef.current);
    await openTab(r);
  };

  const showEditor = !!current && !current.loading && !current.error && !current.note;

  return (
    <div className="ide-editor">
      {tabs.length > 0 && (
        <div className="ide-tabs" role="tablist" aria-label="Open files">
          {tabs.map((t) => (
            <div key={t.key} className="ide-tab" data-active={t.key === cur || undefined}>
              <button role="tab" aria-selected={t.key === cur} className="ide-tab-btn" title={t.path} onClick={() => void show(t.key)}>
                <FileDot name={t.path} /><span>{base(t.path)}</span>
                {t.dirty && <span className="ide-dirty" aria-label="unsaved changes" />}
              </button>
              <button className="ide-tab-x" aria-label={`Close ${base(t.path)}`} onClick={() => close(t.key)}><Icon name="close" width={12} height={12} /></button>
            </div>
          ))}
        </div>
      )}
      {current && (
        <div className="ide-bar">
          <span className="ide-path" title={current.path}>{current.path}</span>
          <span className="ide-status" role="status" aria-live="polite">{status}</span>
          {current.readOnly && !current.loading && <Badge>read-only</Badge>}
          <Button size="sm" variant="ghost" icon="refresh" label="Reload from disk" onPress={() => void reload()} />
          <Button size="sm" variant={current.dirty ? "primary" : "ghost"} icon="save" isDisabled={!current.dirty || current.readOnly}
            onPress={() => ed.current && void save(current.key, ed.current.content())} tooltip="Save (⌘S)">Save</Button>
        </div>
      )}
      <div className="ide-editor-body">
        <div ref={host} className="ide-cm" hidden={!showEditor} />
        {!current && (
          <div className="ide-empty">
            <Icon name="code" width={28} height={28} />
            <p>Open a file from the Files panel to edit it here.</p>
            <Button size="sm" icon="folder" onPress={() => blockActions.openBlock({ block: "FileExplorer", title: "Files", props: {} })}>Open Files</Button>
          </div>
        )}
        {current?.loading && <Row justify="center" style={{ padding: 32 }}><Spinner label={`Opening ${base(current.path)}`} /></Row>}
        {current?.error && <div className="ide-error" role="alert">Couldn't open {current.path}: {current.error}</div>}
        {current?.note && <div className="ide-empty"><Icon name="file" width={28} height={28} /><p>{current.note}</p></div>}
        {loadErr && <div className="ide-error" role="alert">The editor didn't load: {loadErr}</div>}
      </div>
    </div>
  );
}

// ---------- Terminal ----------

type TermState = "idle" | "connecting" | "live" | "exited" | "error";

const KEYS: { label: string; seq: string; name: string }[] = [
  { label: "esc", seq: "\x1b", name: "Escape" }, { label: "tab", seq: "\t", name: "Tab" }, { label: "^C", seq: "\x03", name: "Control C" },
  { label: "^D", seq: "\x04", name: "Control D" }, { label: "↑", seq: "\x1b[A", name: "Up" }, { label: "↓", seq: "\x1b[B", name: "Down" },
  { label: "←", seq: "\x1b[D", name: "Left" }, { label: "→", seq: "\x1b[C", name: "Right" },
];

export function Terminal({ target }: { target: "thread" | "host" }) {
  const [sel] = useSelectedThread();
  const want = target === "host" ? "host" : sel ? `thread:${sel}` : null;
  const [on, setOn] = useState<string | null>(null); // the target connected (or last connected)
  const [state, setState] = useState<TermState>("idle");
  const [label, setLabel] = useState("");
  const [msg, setMsg] = useState("");
  const host = useRef<HTMLDivElement>(null);
  const term = useRef<TermHandle | null>(null);
  const ws = useRef<WebSocket | null>(null);
  const selTitle = useThreadTitle(sel);
  const coarse = useMemo(() => matchMedia("(pointer: coarse)").matches, []);

  const send = (d: string) => { const w = ws.current; if (w?.readyState === WebSocket.OPEN) w.send(new TextEncoder().encode(d)); };

  const connect = async (t: string) => {
    ws.current?.close();
    setOn(t); setState("connecting"); setMsg(""); setLabel("");
    let h = term.current;
    if (!h) {
      try {
        const m = await import("./ide-term");
        h = m.createTerminal(host.current!, {
          onData: (d) => send(d),
          onResize: (cols, rows) => { const w = ws.current; if (w?.readyState === WebSocket.OPEN) w.send(JSON.stringify({ type: "resize", cols, rows })); },
        });
        term.current = h;
      } catch (e) { setState("error"); setMsg(`The terminal didn't load: ${(e as Error).message}`); return; }
    } else h.clear();
    const w = new WebSocket(termURL(t));
    w.binaryType = "arraybuffer";
    ws.current = w;
    w.onopen = () => { if (ws.current !== w) return; const { cols, rows } = h!.fit(); w.send(JSON.stringify({ type: "resize", cols, rows })); h!.focus(); };
    w.onmessage = (e) => {
      if (ws.current !== w) return;
      if (typeof e.data !== "string") { h!.write(new Uint8Array(e.data as ArrayBuffer)); return; }
      try {
        const m = JSON.parse(e.data);
        if (m.type === "hello") { setLabel(m.label); setState("live"); }
        else if (m.type === "exit") { setState("exited"); setMsg(`exited ${m.code}`); }
        else if (m.type === "error") { setState("error"); setMsg(m.text); }
      } catch { /* ignore */ }
    };
    w.onclose = (e) => {
      if (ws.current !== w) return;
      setState((s) => (s === "exited" || s === "error" ? s : e.code === 1000 ? "exited" : "error"));
      setMsg((m) => m || (e.code === 1000 ? "closed" : "the connection closed"));
    };
  };

  useEffect(() => { if (want && !on) void connect(want); }, [want]); // eslint-disable-line react-hooks/exhaustive-deps
  useEffect(() => () => { ws.current?.close(); ws.current = null; term.current?.destroy(); }, []);

  const tone = state === "live" ? "success" : state === "connecting" ? "info" : state === "error" ? "danger" : "muted";
  const switched = target === "thread" && want && on && want !== on;

  return (
    <div className="ide-term">
      <div className="ide-bar">
        <span className="ds-dot" data-tone={tone} style={{ color: `var(--${tone === "muted" ? "muted" : tone})` }} aria-hidden="true" />
        <span className="ide-bar-title" role="status" aria-live="polite">
          {state === "connecting" ? "Connecting…" : state === "live" ? `Connected to ${label}` : state === "idle" ? (target === "thread" ? "Select a thread to open a shell in its guest" : "") : `${label ? label + ": " : ""}${msg}`}
        </span>
        {switched && <Button size="sm" variant="primary" icon="terminal" onPress={() => void connect(want!)}>Switch to {selTitle}</Button>}
        {on && (state === "exited" || state === "error") && <Button size="sm" icon="refresh" onPress={() => void connect(want ?? on)}>Reconnect</Button>}
      </div>
      <div ref={host} className="ide-xterm" onClick={() => term.current?.focus()} />
      {!want && !on && <Empty>Select a thread to open a shell in its guest.</Empty>}
      {coarse && on && (
        <div className="ide-keys" role="toolbar" aria-label="Terminal keys">
          {KEYS.map((k) => <button key={k.label} aria-label={k.name} onClick={() => { send(k.seq); term.current?.focus(); }}>{k.label}</button>)}
        </div>
      )}
    </div>
  );
}

// ---------- Access registry ----------

function roleIcon(e: AccessEntry) {
  if (e.kind === "host") return "server";
  if (e.role === "lead") return "crown";
  if (e.role === "manager") return "folder";
  return "threads";
}
function statusTone(s?: string) {
  switch (s) {
    case "running": case "working": return "var(--accent)";
    case "idle": return "var(--success)";
    case "failed": case "lost": return "var(--danger)";
    case "provisioning": case "starting": case "waking": return "var(--info)";
    default: return "var(--muted)";
  }
}

export function Access() {
  const [entries, setEntries] = useState<AccessEntry[] | null>(null);
  const [error, setError] = useState<string>();
  useEffect(() => {
    let live = true;
    const load = () => getAccess().then((e) => { if (live) { setEntries(e); setError(undefined); } }).catch((e) => live && setError((e as Error).message));
    load();
    const t = setInterval(load, 10000);
    return () => { live = false; clearInterval(t); };
  }, []);

  const select = (e: AccessEntry) => { if (e.kind === "thread") uiState.set("/selection/thread", e.id); };
  const terminal = (e: AccessEntry) => {
    select(e);
    blockActions.openBlock(e.kind === "host"
      ? { block: "Terminal", title: "Host terminal", props: { target: "host" } }
      : { block: "Terminal", title: `Shell · ${e.title}`.slice(0, 40), props: { target: "thread" } });
  };
  const files = (e: AccessEntry) => {
    select(e);
    blockActions.openBlock({ block: "FileExplorer", title: `Files · ${e.title}`.slice(0, 40), props: { thread: e.id } });
  };

  if (error && !entries) return <div className="ide-error" role="alert">Couldn't load the registry: {error}</div>;
  if (!entries) return <Row justify="center" style={{ padding: 24 }}><Spinner label="Loading access" /></Row>;
  return (
    <div className="ds-scroll ds-fill ide-access">
      <ul className="ide-access-list" aria-label="Places you can reach">
        {entries.map((e) => (
          <li key={e.kind + e.id} className="ide-access-row">
            <span className="ide-access-icon" style={{ color: e.kind === "host" ? "var(--accent)" : statusTone(e.status) }}><Icon name={roleIcon(e)} width={18} height={18} /></span>
            <button className="ide-access-main" onClick={() => select(e)} disabled={e.kind === "host"}>
              <span className="ide-access-title">{e.title}</span>
              <span className="ide-access-sub">
                {e.kind === "host"
                  ? `this computer${e.backend ? ` · ${e.backend}` : ""}`
                  : [e.role === "lead" ? "lead" : e.role === "manager" ? "manager" : null, e.project, e.guest ? `guest ${e.guest}` : e.backend === "local" ? "on this host" : null, e.status].filter(Boolean).join(" · ")}
              </span>
            </button>
            <Row gap={1} wrap={false}>
              {e.terminal && <Button size="sm" variant="ghost" icon="terminal" label={`Terminal into ${e.title}`} onPress={() => terminal(e)} />}
              {e.kind === "thread" && <Button size="sm" variant="ghost" icon="folder" label={e.files ? `Files of ${e.title}` : e.note ?? "No files yet"} isDisabled={!e.files} onPress={() => files(e)} />}
            </Row>
          </li>
        ))}
      </ul>
    </div>
  );
}
