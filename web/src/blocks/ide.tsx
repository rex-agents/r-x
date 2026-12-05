// IDE blocks: a code editor for a thread's workspace (with the agents working in the file), a
// terminal into a thread's guest or the host under an owner header, a run log of an agent's
// steps, and the access registry that lists every place you can reach. The FileExplorer and the
// editor's tab strip are in files.tsx (FileExplorer is re-exported here).
// CodeMirror and xterm load on demand (ide-editor.ts, ide-term.ts), so they cost nothing until
// one of these panels opens.

import { useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { Badge, Button, Empty, Row, Spinner } from "../ds/components";
import { Icon } from "../ds/icons";
import { StatusShape } from "../ds/signals";
import { useThreads } from "../app/api";
import { uiState } from "../app/store";
import { blockActions } from "../render/actions";
import { Slot, useSlot, useTemplate } from "../render/slots";
import { itemProps, useItemEvents, type BlockEvents } from "../render/itemEvents";
import {
  getAccess, readFile, registerEditor, setActiveFile, termURL, useOpenRequests, writeFile,
  type AccessEntry, type OpenRequest,
} from "../app/ide-api";
import { useSelectedThread } from "./threadList";
import { FileTabs } from "./files";
import { changedLines, runSummary, type RunStep } from "./docModel";
import type { EditorHandle, Presence } from "./ide-editor";
import type { TermHandle } from "./ide-term";
import "./ide.css";

export { FileExplorer } from "./files";

const base = (p: string) => p.slice(p.lastIndexOf("/") + 1);
const WORKING = new Set(["running", "working", "thinking"]);

function useThreadTitle(id: string | null | undefined) {
  const ts = useThreads().data;
  return id ? ts?.find((t) => t.id === id)?.title ?? id : "";
}

// ---------- Code editor ----------

type Tab = { key: string; thread: string; path: string; loading: boolean; error?: string; readOnly: boolean; note?: string; original: string; dirty: boolean };

/** An agent in the open file, given by the composer: who, which lines it changed, where its caret is. */
export type EditorPresence = { agent?: string; lines?: number[]; cursor?: { line: number; col?: number }; state?: "editing" | "reading" | "waiting" };

export function CodeEditor({ thread, path, presence = true }: { thread?: string; path?: string; presence?: boolean | EditorPresence }) {
  const [sel] = useSelectedThread(thread);
  const threads = useThreads().data;
  const [tabs, setTabs] = useState<Tab[]>([]);
  const [cur, setCur] = useState<string>();
  const [status, setStatus] = useState<string>();
  const [loadErr, setLoadErr] = useState<string>();
  const [live, setLive] = useState<{ key: string; p: Presence } | null>(null); // what an agent just changed on disk
  const [ready, setReady] = useState(false);
  const host = useRef<HTMLDivElement>(null);
  const ed = useRef<EditorHandle | null>(null);
  const tabsRef = useRef(tabs); tabsRef.current = tabs;
  const curRef = useRef(cur); curRef.current = cur;
  const req = useOpenRequests();
  const seen = useRef(0);
  const loading = useRef<Promise<EditorHandle> | null>(null);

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
    if (!loading.current) {
      loading.current = import("./ide-editor").then((m) => {
        const h = m.createEditor(host.current!, {
          onChange: (key, doc) => { const t = tabsRef.current.find((x) => x.key === key); if (t && t.dirty !== (doc !== t.original)) update(key, { dirty: doc !== t.original }); },
          onSave: (key, doc) => { void save(key, doc); },
        });
        ed.current = h;
        setReady(true);
        return h;
      }).catch((e) => { setLoadErr((e as Error).message); throw e; });
    }
    return loading.current;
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

  // Live presence: while the file's thread is working, re-read the file; what changed on disk
  // is the agent's edit, marked with its caret at the last changed line.
  const owner = current ? threads?.find((t) => t.id === current.thread) : undefined;
  const ownerWorking = !!owner && WORKING.has(owner.status);
  useEffect(() => {
    if (presence === false || !current || current.loading || current.error || current.note || !ownerWorking) return;
    const key = current.key;
    const timer = setInterval(async () => {
      const t = tabsRef.current.find((x) => x.key === key);
      if (!t || t.dirty || curRef.current !== key) return;
      try {
        const f = await readFile(t.thread, t.path);
        const next = f.content ?? "";
        const t2 = tabsRef.current.find((x) => x.key === key);
        if (!t2 || t2.dirty || next === t2.original || f.binary || f.too_large) return;
        const lines = changedLines(t2.original, next);
        ed.current?.replace(key, next);
        update(key, { original: next, dirty: false });
        const last = lines[lines.length - 1] ?? 1;
        setLive({ key, p: { lines, cursor: { line: last }, label: `${owner?.title ?? "an agent"} · editing` } });
      } catch { /* try again next time */ }
    }, 4000);
    return () => clearInterval(timer);
  }, [presence === false, current?.key, current?.loading, ownerWorking]); // eslint-disable-line react-hooks/exhaustive-deps

  // What the editor draws: the composer's presence, else the live one for this file.
  const given = typeof presence === "object" ? presence : null;
  const drawn: Presence | null = !current || presence === false ? null
    : given ? { lines: given.lines ?? [], cursor: given.cursor, label: `${given.agent ?? owner?.title ?? "an agent"} · ${given.state ?? "editing"}` }
    : live?.key === current.key ? { ...live.p, cursor: ownerWorking ? live.p.cursor : undefined } : null;
  const drawnKey = JSON.stringify(drawn);
  useEffect(() => { if (ready && current && !current.loading) ed.current?.presence(drawn); }, [ready, drawnKey, current?.key, current?.loading]); // eslint-disable-line react-hooks/exhaustive-deps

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
  const toolbarSlot = useSlot("toolbar");
  const quiet = current && !status && !current.dirty && !current.readOnly;

  return (
    <div className="ide-editor">
      {/* A tab carries the agent's dot while an agent is editing that file (the composer's presence on the open one, or a live edit). */}
      <Slot name="tabs"><FileTabs tabs={tabs.map((t) => ({ ...t, agent: presence !== false && ((!!given && t.key === cur) || (live?.key === t.key && ownerWorking)) }))} active={cur} onSelect={(k) => void show(k)} onClose={close} /></Slot>
      {/* A toolbar slot is always shown (the default bar hides while there's nothing to say). */}
      {toolbarSlot !== undefined ? <div className="ide-bar">{toolbarSlot}</div> : current && !quiet && (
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
        {quiet && showEditor && <button type="button" className="ide-float" onClick={() => void reload()} aria-label={`Reload ${base(current.path)} from disk`} title="Reload from disk"><Icon name="refresh" width={13} height={13} /></button>}
        {!current && (
          <Slot name="empty">
            <div className="ide-empty">
              <Icon name="code" width={28} height={28} />
              <p>Open a file from the Files panel to edit it here.</p>
              <Button size="sm" icon="folder" onPress={() => blockActions.openBlock({ block: "FileExplorer", title: "Files", props: {} })}>Open Files</Button>
            </div>
          </Slot>
        )}
        {current?.loading && <Row justify="center" style={{ padding: 32 }}><Spinner label={`Opening ${base(current.path)}`} /></Row>}
        {current?.error && <div className="ide-error" role="alert">Couldn't open {current.path}: {current.error}</div>}
        {current?.note && <div className="ide-empty"><Icon name="file" width={28} height={28} /><p>{current.note}</p></div>}
        {loadErr && <div className="ide-error" role="alert">The editor didn't load: {loadErr}</div>}
      </div>
      <Slot name="footer" />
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

/** "Terminal · ● splitview · zsh": what it is, whose it is (an agent's thread, mint, or the
 *  host), and where it runs. */
function OwnerHeader({ title, owner, agent, where, live, children }: {
  title: string; owner: string; agent: boolean; where?: string; live: boolean; children?: ReactNode;
}) {
  return (
    <div className="ide-owner">
      <span className="ide-owner-title">{title}</span>
      <span className="ide-owner-who" data-agent={agent || undefined} data-live={live || undefined}>
        <span className="ide-owner-dot" aria-hidden="true" />{owner}
      </span>
      {where && <span className="ide-owner-where">{where}</span>}
      <span className="ide-owner-gap" />
      {children}
    </div>
  );
}

export function Terminal({ target, thread, title = "Terminal" }: { target: "thread" | "host"; thread?: string; title?: string }) {
  const [sel] = useSelectedThread(thread);
  const want = target === "host" ? "host" : sel ? `thread:${sel}` : null;
  const [on, setOn] = useState<string | null>(null); // the target connected (or last connected)
  const [state, setState] = useState<TermState>("idle");
  const [label, setLabel] = useState("");
  const [msg, setMsg] = useState("");
  const host = useRef<HTMLDivElement>(null);
  const term = useRef<TermHandle | null>(null);
  const ws = useRef<WebSocket | null>(null);
  const selTitle = useThreadTitle(sel);
  const onTitle = useThreadTitle(on?.startsWith("thread:") ? on.slice(7) : null);
  const coarse = useMemo(() => matchMedia("(pointer: coarse)").matches, []);
  const headerSlot = useSlot("header");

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

  const switched = target === "thread" && want && on && want !== on;
  const owner = !on ? (target === "host" ? "host" : "no thread") : on === "host" ? "host" : onTitle;
  const where = state === "connecting" ? "connecting…" : state === "live" ? label : state === "idle" ? undefined : msg;

  return (
    <div className="ide-term">
      {/* The header slot replaces the owner line; actions replace its buttons (the live status stays for screen readers). */}
      {headerSlot !== undefined ? <div className="ide-owner">{headerSlot}</div> : (
        <OwnerHeader title={title} owner={owner} agent={!!on && on !== "host"} where={where} live={state === "live"}>
          <span className="sr-only" role="status" aria-live="polite">{state === "live" ? `Connected to ${label}` : state === "connecting" ? "Connecting" : msg}</span>
          <Slot name="actions">
            {switched && <Button size="sm" variant="primary" icon="terminal" onPress={() => void connect(want!)}>Switch to {selTitle}</Button>}
            {on && (state === "exited" || state === "error") && <Button size="sm" icon="refresh" onPress={() => void connect(want ?? on)}>Reconnect</Button>}
          </Slot>
        </OwnerHeader>
      )}
      <div ref={host} className="ide-xterm" onClick={() => term.current?.focus()} />
      {!want && !on && <Slot name="empty"><Empty>Select a thread to open a shell in its guest.</Empty></Slot>}
      {coarse && on && (
        <div className="ide-keys" role="toolbar" aria-label="Terminal keys">
          <Slot name="keys">{KEYS.map((k) => <button key={k.label} aria-label={k.name} onClick={() => { send(k.seq); term.current?.focus(); }}>{k.label}</button>)}</Slot>
        </div>
      )}
    </div>
  );
}

// ---------- Run log ----------

const STEP_SHAPE = { done: "done", running: "working", failed: "failed", pending: "idle", waiting: "waiting" } as const;

/** An agent's run as structured steps under the terminal's owner header: the command at its
 *  prompt, then ✓ done, the spinning arc on the running step, ✕ failed, with muted context.
 *  Given steps, or the thread's current step while it works. */
export function RunLog({ thread, title = "Terminal", owner, shell = "zsh", command, steps }: {
  thread?: string; title?: string; owner?: string; shell?: string; command?: string; steps?: RunStep[];
}) {
  const [sel] = useSelectedThread(thread);
  const t = useThreads().data?.find((x) => x.id === sel);
  const who = owner ?? t?.title ?? "your agent";
  const list: RunStep[] = steps?.length ? steps : t?.step ? [{ text: t.step, status: WORKING.has(t.status) ? "running" : t.status === "failed" ? "failed" : "done" }] : [];
  const running = list.some((s) => s.status === "running");
  const headerSlot = useSlot("header"), stepTpl = useTemplate("step");
  return (
    <section className="ide-term ide-run" aria-label={`${title}: ${who}`}>
      {headerSlot !== undefined ? <div className="ide-owner">{headerSlot}</div> : <OwnerHeader title={title} owner={who} agent where={shell} live={running} />}
      <div className="ide-run-body ds-scroll">
        {command && <Slot name="command"><div className="ide-run-cmd"><span className="ide-run-who">{who}</span> <span className="ide-run-muted">$</span> {command}</div></Slot>}
        {!list.length && !command && <Slot name="empty"><div className="ide-run-muted">Nothing has run yet.</div></Slot>}
        <ol className="ide-run-steps" aria-label={list.length ? runSummary(list) : "Steps"}>
          {list.map((s, i) => (
            <li key={i} data-status={s.status}>
              {stepTpl ? stepTpl(s, i) : <>
                <span className="ide-run-mark">
                  {s.status === "done" ? <span aria-hidden="true">✓</span> : <StatusShape status={STEP_SHAPE[s.status]} size={12} />}
                  <span className="sr-only">{s.status}: </span>
                </span>
                <span>{s.text}{s.detail && <span className="ide-run-muted"> {s.detail}</span>}</span>
              </>}
            </li>
          ))}
        </ol>
      </div>
    </section>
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

export function Access({ events }: { events?: BlockEvents } = {}) {
  const itemTpl = useTemplate("item"), actionsTpl = useTemplate("actions"), empty = useSlot("empty");
  const fire = useItemEvents(events);
  const [entries, setEntries] = useState<AccessEntry[] | null>(null);
  const [error, setError] = useState<string>();
  useEffect(() => {
    let live = true;
    const load = () => getAccess().then((e) => { if (live) { setEntries(e); setError(undefined); } }).catch((e) => live && setError((e as Error).message));
    load();
    const t = setInterval(load, 10000);
    return () => { live = false; clearInterval(t); };
  }, []);

  const select = (e: AccessEntry) => { if (e.kind === "thread") { uiState.set("/selection/thread", e.id); fire("select", e); } };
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
  if (!entries.length && empty !== undefined) return <div className="ds-scroll ds-fill ide-access">{empty}</div>;
  return (
    <div className="ds-scroll ds-fill ide-access">
      <ul className="ide-access-list" aria-label="Places you can reach">
        {entries.map((e, i) => (
          <li key={e.kind + e.id} className="ide-access-row" {...itemProps(fire, e)}>
            {itemTpl
              ? <button className="ide-access-main" onClick={() => { select(e); fire("itemPress", e); }}>{itemTpl(e, i, e.kind + e.id)}</button>
              : <>
                <span className="ide-access-icon" style={{ color: e.kind === "host" ? "var(--accent)" : statusTone(e.status) }}><Icon name={roleIcon(e)} width={18} height={18} /></span>
                <button className="ide-access-main" onClick={() => { select(e); fire("itemPress", e); }} disabled={e.kind === "host"}>
                  <span className="ide-access-title">{e.title}</span>
                  <span className="ide-access-sub">
                    {e.kind === "host"
                      ? `this computer${e.backend ? ` · ${e.backend}` : ""}`
                      : [e.role === "lead" ? "lead" : e.role === "manager" ? "manager" : null, e.project, e.guest ? `guest ${e.guest}` : e.backend === "local" ? "on this host" : null, e.status].filter(Boolean).join(" · ")}
                  </span>
                </button>
              </>}
            {actionsTpl ? actionsTpl(e, i, "actions") : <Row gap={1} wrap={false}>
              {e.terminal && <Button size="sm" variant="ghost" icon="terminal" label={`Terminal into ${e.title}`} onPress={() => terminal(e)} />}
              {e.kind === "thread" && <Button size="sm" variant="ghost" icon="folder" label={e.files ? `Files of ${e.title}` : e.note ?? "No files yet"} isDisabled={!e.files} onPress={() => files(e)} />}
            </Row>}
          </li>
        ))}
      </ul>
    </div>
  );
}
