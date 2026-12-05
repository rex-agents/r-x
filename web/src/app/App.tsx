// The app shell: applies the theme, shows setup on first run, then the workspaces: tiling on
// wide screens, a tab bar of the same panels on phones. ⌘K opens the command bar everywhere.

import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import type { DockviewApi } from "dockview-react";
import { ActionProvider, Renderer, StateProvider, VisibilityProvider } from "@json-render/react";
import { applyTheme, resolveTheme } from "../ds/theme";
import { useRootSizeClass } from "../ds/sizeClass";
import { Button, Spinner } from "../ds/components";
import { Icon } from "../ds/icons";
import { registry, handlers } from "../render/registry";
import { setShellHandlers } from "../render/actions";
import { CommandBar } from "../shell/CommandBar";
import { Onboarding } from "../shell/Onboarding";
import { layoutPanels } from "../shell/setup";
import { openBlockIn, Workspace } from "../shell/Workspace";
import { PanelContext } from "../shell/panelContext";
import { dismissRun, runAgent, useAgentRun } from "./agentRun";
import { startLiveSampler, useThreads } from "./api";
import { authorName, commit, getApp, redo, setApp, startWorkspaceSync, uiState, undo, useApp } from "./store";

function useMedia(q: string) {
  const [m, setM] = useState(() => matchMedia(q).matches);
  useEffect(() => { const mm = matchMedia(q); const f = () => setM(mm.matches); mm.addEventListener("change", f); return () => mm.removeEventListener("change", f); }, [q]);
  return m;
}

function useThemeEffect() {
  const theme = useApp((s) => s.theme);
  const more = useMedia("(prefers-contrast: more)");
  const prefersDark = useMedia("(prefers-color-scheme: dark)");
  useRootSizeClass();
  useEffect(() => { applyTheme(resolveTheme(theme, { moreContrast: more, prefersDark })); }, [theme, more, prefersDark]);
}

function RunToast() {
  const run = useAgentRun();
  if (run.status === "idle") return null;
  const busy = run.status === "composing" || run.status === "repairing";
  return (
    <div className="toast" role="status" aria-live="polite" data-tone={run.status === "error" ? "danger" : undefined}>
      {busy ? <Spinner label="" /> : <Icon name={run.status === "error" ? "close" : "sparkle"} width={18} height={18} />}
      <div className="toast-body">
        <strong>{busy ? (run.status === "repairing" ? "Fixing the agent's answer…" : "Composing your interface…") : run.status === "error" ? "The agent couldn't do that" : "Interface updated"}</strong>
        <span>{busy ? run.prompt : run.status === "error" ? run.error : run.summary}</span>
        {run.status === "done" && run.problems.length > 0 && <details><summary>{run.problems.length} thing(s) fixed up</summary><ul>{run.problems.map((p, i) => <li key={i}>{p}</li>)}</ul></details>}
      </div>
      {!busy && (<>
        {run.status === "done" && <Button size="sm" variant="ghost" icon="undo" onPress={() => { undo(); dismissRun(); }}>Undo</Button>}
        {run.status === "error" && run.prompt && <Button size="sm" onPress={() => runAgent(run.prompt!)}>Retry</Button>}
        <Button size="sm" variant="ghost" icon="close" label="Dismiss" onPress={dismissRun} />
      </>)}
    </div>
  );
}

/** When the workspace changes from elsewhere (your lead, another device), say so, with undo. */
function ChangeNotice() {
  const n = useApp((s) => s.notice);
  const [, tick] = useState(0);
  useEffect(() => {
    if (!n) return;
    const t = setTimeout(() => { if (getApp().notice?.at === n.at) setApp({ notice: undefined }); else tick((x) => x + 1); }, 9000);
    return () => clearTimeout(t);
  }, [n]);
  if (!n) return null;
  return (
    <div className="toast notice" role="status" aria-live="polite">
      <Icon name={n.by === "lead" ? "crown" : "history"} width={18} height={18} />
      <div className="toast-body">
        <strong>{n.by === "lead" ? "Your lead changed your workspace" : `${authorName({ by: n.by })} changed the workspace`}</strong>
        <span>{n.text}</span>
      </div>
      <Button size="sm" variant="ghost" icon="undo" onPress={() => { undo(); setApp({ notice: undefined }); }}>Undo</Button>
      <Button size="sm" variant="ghost" icon="close" label="Dismiss" onPress={() => setApp({ notice: undefined })} />
    </div>
  );
}

/** Undo and redo for the whole workspace, plus the timeline. */
function HistoryButtons({ onHistory }: { onHistory: () => void }) {
  const sync = useApp((s) => s.sync);
  return (
    <div className="hist-buttons" role="group" aria-label="Workspace history">
      <Button size="sm" variant="ghost" icon="undo" label="Undo workspace change (⌘Z)" isDisabled={!sync.canUndo} onPress={() => undo()} />
      <Button size="sm" variant="ghost" icon="redo" label="Redo (⇧⌘Z)" isDisabled={!sync.canRedo} onPress={() => redo()} />
      <Button size="sm" variant="ghost" icon="history" label={sync.online ? "Workspace history" : "Workspace history (offline: changes stay in this browser)"} onPress={onHistory} />
      {!sync.online && <span className="sync-dot" aria-hidden="true" title="offline" />}
    </div>
  );
}

/** How many agents are working right now, breathing while they do. Opens the agent map. */
function LiveChip({ onPress }: { onPress: () => void }) {
  const { data } = useThreads();
  const working = (data ?? []).filter((t) => !t.archived && (t.status === "running" || t.status === "working")).length;
  const waiting = (data ?? []).filter((t) => !t.archived && t.status === "idle" && t.connected).length;
  return (
    <button type="button" className="live-chip" data-on={working > 0 || undefined} onClick={onPress}
      aria-label={`${working} agents working, ${waiting} waiting for you. Open the agent map.`}>
      <span className="live-orb" aria-hidden="true" />
      <span aria-hidden="true"><b>{working}</b> working{waiting ? <> · <b>{waiting}</b> waiting</> : null}</span>
    </button>
  );
}

function MobileWorkspace() {
  const ws = useApp((s) => s.workspaces.find((w) => w.id === s.active) ?? s.workspaces[0]);
  const [tab, setTab] = useState<string | null>(null);
  const order = useMemo(() => (ws ? [...new Set([...layoutPanels(ws.layout), ...Object.keys(ws.panels)])].filter((p) => ws.panels[p]) : []), [ws]);
  const current = tab && order.includes(tab) ? tab : order[0];
  // Picking a thread on the list tab jumps to the conversation, as you'd expect on a phone.
  useEffect(() => uiState.subscribe(() => {
    const chat = order.find((p) => ws?.panels[p].spec.elements[ws.panels[p].spec.root]?.type === "Chat");
    if (chat && uiState.get("/selection/thread")) setTab(chat);
  }), [order, ws]);
  if (!ws || !current) return null;
  const def = ws.panels[current];
  return (
    <div className="mobile">
      <main className="mobile-content" id="main" aria-label={def.title}>
        <div className="panel-body">
          <PanelContext.Provider value={{ workspaceId: ws.id, panelId: current }}><Renderer key={current} spec={def.spec} registry={registry} /></PanelContext.Provider>
        </div>
      </main>
      <nav className="tabbar" aria-label={`${ws.name} panels`}>
        {order.slice(0, 5).map((p) => (
          <button key={p} type="button" aria-current={p === current ? "page" : undefined} onClick={() => setTab(p)}>
            <Icon name={ws.panels[p].icon ?? "grid"} /><span>{ws.panels[p].title}</span>
          </button>
        ))}
      </nav>
    </div>
  );
}

export function App() {
  useThemeEffect();
  useEffect(startLiveSampler, []);
  useEffect(startWorkspaceSync, []);
  const docRev = useApp((s) => s.docRev);
  const onboarded = useApp((s) => s.onboarded && s.workspaces.length > 0);
  const workspaces = useApp((s) => s.workspaces);
  const active = useApp((s) => s.workspaces.find((w) => w.id === s.active) ?? s.workspaces[0]);
  const [cmd, setCmd] = useState(false);
  const [setup, setSetup] = useState(false);
  const narrow = useMedia("(max-width: 720px)");
  const dock = useRef<DockviewApi | null>(null);
  const actionHandlers = useMemo(() => handlers(() => undefined, () => uiState.getSnapshot()), []);

  const openBlock = useCallback((block: string, title?: string, props?: Record<string, unknown>) => {
    const ws = getApp().workspaces.find((w) => w.id === getApp().active) ?? getApp().workspaces[0];
    if (ws) openBlockIn(ws, block, title, props);
  }, []);
  useEffect(() => setShellHandlers({ openBlock, askAgent: (p) => runAgent(p) }), [openBlock]);

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      const mod = e.metaKey || e.ctrlKey, k = e.key.toLowerCase();
      if (mod && k === "k") { e.preventDefault(); setCmd((o) => !o); return; }
      // ⌘Z / ⇧⌘Z undo the workspace, unless you're typing (text fields, the editor, the terminal own it).
      if (mod && (k === "z" || k === "y")) {
        const el = e.target as HTMLElement | null;
        if (el?.closest("input, textarea, select, [contenteditable=''], [contenteditable='true'], .cm-editor, .xterm")) return;
        e.preventDefault();
        if (k === "y" || e.shiftKey) redo(); else undo();
      }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, []);

  const resetLayout = useCallback(() => {
    const id = getApp().active;
    if (!id) return;
    setApp((s) => ({ layouts: { ...s.layouts, [id]: undefined }, workspaces: [...s.workspaces] }));
    setWsKey((k) => k + 1);
    commit("Reset the layout", { delay: 800 });
  }, []);
  const [wsKey, setWsKey] = useState(0);
  const onApi = useCallback((a: DockviewApi | null) => { dock.current = a; }, []);

  return (
    <StateProvider store={uiState}>
      <VisibilityProvider>
        <ActionProvider handlers={actionHandlers}>
          <a className="skip-link" href="#main">Skip to content</a>
          {!onboarded || setup ? (
            <Onboarding onDone={() => setSetup(false)} />
          ) : (
            <div className="app">
              <header className="topbar">
                <span className="logo" aria-hidden="true">rux</span>
                <nav className="ws-tabs" aria-label="Workspaces">
                  {narrow ? (
                    <select className="ds-input ws-select" aria-label="Workspace" value={active?.id} onChange={(e) => setApp({ active: e.target.value })}>
                      {workspaces.map((w) => <option key={w.id} value={w.id}>{w.name}</option>)}
                    </select>
                  ) : workspaces.map((w) => (
                    <button key={w.id} type="button" className="ws-tab" aria-current={w.id === active?.id ? "page" : undefined} onClick={() => setApp({ active: w.id })}>{w.name}</button>
                  ))}
                </nav>
                <LiveChip onPress={() => openBlock("AgentMap", "Agent map")} />
                <button type="button" className="ask" onClick={() => setCmd(true)} aria-keyshortcuts="Meta+K Control+K">
                  <Icon name="sparkle" width={16} height={16} /><span>{narrow ? "Ask or search" : "Ask the agent or search…"}</span>{!narrow && <kbd className="ds-kbd">⌘K</kbd>}
                </button>
                {!narrow && <HistoryButtons onHistory={() => openBlock("WorkspaceHistory", "History")} />}
                <Button size="sm" variant="ghost" icon="crown" label="Talk to your lead" onPress={() => openBlock("LeadChat", "Lead")} />
                <Button size="sm" variant="ghost" icon="palette" label="Theme" onPress={() => openBlock("ThemeStudio", "Theme")} />
                <Button size="sm" variant="ghost" icon="plus" label="Add a block" onPress={() => setCmd(true)} />
              </header>
              {narrow ? <MobileWorkspace /> : active && (
                <main className="ws-main" id="main" aria-label={active.name}>
                  <Workspace key={active.id + ":" + wsKey + ":" + docRev} ws={active} onApi={onApi} />
                </main>
              )}
            </div>
          )}
          <CommandBar open={cmd} onOpenChange={setCmd} onOpenBlock={(b) => openBlock(b)} onResetLayout={resetLayout} onSetup={() => setSetup(true)} />
          <RunToast />
          <ChangeNotice />
        </ActionProvider>
      </VisibilityProvider>
    </StateProvider>
  );
}
