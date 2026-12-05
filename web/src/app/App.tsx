// The app shell: applies the theme, shows setup on first run, then the workspaces: tiling on
// wide screens, a tab bar of the same panels on phones. ⌘K opens the command bar everywhere.
//
// A workspace's "chrome" (setup.ts) says whether the app's top bar sits above it ("app", the
// default) or the workspace fills the screen with its own header, rail and status bar ("none",
// as on the homescreen canvas, where only the lead is global). Without the bar you still get
// everywhere: ⌘K (workspaces, the void, undo), the hot corner (the void, versions, undo), a Rail
// with source "workspaces", ⌃⌥← / ⌃⌥→ for the previous / next workspace, ⌘⇧H for the void, and a
// second skip link that opens the palette.

import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import type { DockviewApi } from "dockview-react";
import { ActionProvider, Renderer, StateProvider, VisibilityProvider } from "@json-render/react";
import { applyTheme, DEVICE_THEME, mergeTheme, resolveTheme } from "../ds/theme";
import { useRootSizeClass } from "../ds/sizeClass";
import { Button, Spinner } from "../ds/components";
import { Icon } from "../ds/icons";
import { registry, handlers } from "../render/registry";
import { setShellHandlers } from "../render/actions";
import { CommandBar } from "../shell/CommandBar";
import { LeadCorner } from "../shell/LeadCorner";
import { Home } from "../shell/Home";
import { showHome, useHome } from "../shell/homeState";
import { barePanel, chromeOf, forDevice, layoutPanels, tvFullScreenPanel, type Device, type WorkspaceDef } from "../shell/setup";
import { TvFullScreenContext } from "../blocks/tv";
import { layoutKey, openBlockIn, Workspace } from "../shell/Workspace";
import { ThemedArea } from "../shell/workspaceTheme";
import { RouteView, usesRoutes } from "../shell/RouteView";
import { onActiveWorkspace, startRouter } from "../shell/router";
import { getDevice, previewDevice, useDevice } from "./device";
import { PanelContext } from "../shell/panelContext";
import { dismissRun, newConversation, runAgent, useAgentRun } from "./agentRun";
import { startLiveSampler, useThreads } from "./api";
import { authorName, commit, getApp, redo, setApp, startWorkspaceSync, uiState, undo, useApp } from "./store";

function useMedia(q: string) {
  const [m, setM] = useState(() => matchMedia(q).matches);
  useEffect(() => { const mm = matchMedia(q); const f = () => setM(mm.matches); mm.addEventListener("change", f); return () => mm.removeEventListener("change", f); }, [q]);
  return m;
}

/** The app theme styles the top bar and is every workspace's default; TVs get bigger type. */
function useThemeEffect(device: Device) {
  const theme = useApp((s) => s.theme);
  const more = useMedia("(prefers-contrast: more)");
  const prefersDark = useMedia("(prefers-color-scheme: dark)");
  useRootSizeClass();
  useEffect(() => { applyTheme(resolveTheme(mergeTheme(theme, DEVICE_THEME[device]), { moreContrast: more, prefersDark })); }, [theme, more, device, prefersDark]);
}

function RunToast() {
  const run = useAgentRun();
  const activeName = useApp((s) => (s.workspaces.find((w) => w.id === s.active) ?? s.workspaces[0])?.name);
  if (run.status === "idle") return null;
  const busy = run.status === "composing" || run.status === "repairing";
  return (
    <div className="toast" role="status" aria-live="polite" data-tone={run.status === "error" ? "danger" : undefined}>
      {busy ? <Spinner label="" /> : <Icon name={run.status === "error" ? "close" : "sparkle"} width={18} height={18} />}
      <div className="toast-body">
        <strong>{busy ? (run.status === "repairing" ? "Fixing the agent's answer…" : "Composing your interface…") : run.status === "error" ? "The agent couldn't do that"
          : run.scope === "bar" ? "Top bar updated" : run.scope === "workspace" ? `${activeName ?? "Workspace"} updated` : "Interface updated"}</strong>
        <span>{busy ? run.prompt : run.status === "error" ? run.error : run.summary}</span>
        {!busy && run.turns > 1 && <span className="toast-meta">{run.turns} requests in this conversation: the next one follows on.</span>}
        {run.status === "done" && run.problems.length > 0 && <details><summary>{run.problems.length} thing(s) fixed up</summary><ul>{run.problems.map((p, i) => <li key={i}>{p}</li>)}</ul></details>}
      </div>
      {!busy && (<>
        {run.status === "done" && <Button size="sm" variant="ghost" icon="undo" onPress={() => { undo(); dismissRun(); }}>Undo</Button>}
        {run.status === "error" && run.prompt && <Button size="sm" onPress={() => runAgent(run.prompt!, { scope: run.choice })}>Retry</Button>}
        {run.conversation && <Button size="sm" variant="ghost" icon="plus" onPress={newConversation}>New conversation</Button>}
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

/** Phones: the workspace's phone design (or its panels in layout order) as a tab bar. */
function MobileWorkspace() {
  const base = useApp((s) => s.workspaces.find((w) => w.id === s.active) ?? s.workspaces[0]);
  const view = useMemo(() => (base ? forDevice(base, "phone") : null), [base]);
  const [tab, setTab] = useState<string | null>(null);
  const panels = view?.panels ?? {};
  const order = useMemo(() => (view ? [...new Set([...layoutPanels(view.layout), ...Object.keys(view.panels)])].filter((p) => view.panels[p]) : []), [view]);
  const current = tab && order.includes(tab) ? tab : order[0];
  // Picking a thread on the list tab jumps to the conversation, as you'd expect on a phone.
  useEffect(() => uiState.subscribe(() => {
    const chat = order.find((p) => panels[p].spec.elements[panels[p].spec.root]?.type === "Chat");
    if (chat && uiState.get("/selection/thread")) setTab(chat);
  }), [order, panels]);
  if (!base || !current) return null;
  const def = panels[current];
  return (
    <ThemedArea ws={base} device="phone" as="div" className="mobile">
      <main className="mobile-content" id="main" aria-label={def.title}>
        <div className="panel-body">
          <PanelContext.Provider value={{ workspaceId: base.id, panelId: current }}><Renderer key={current} spec={def.spec} registry={registry} /></PanelContext.Provider>
        </div>
      </main>
      {order.length > 1 && (
        <nav className="tabbar" aria-label={`${base.name} panels`}>
          {order.slice(0, 5).map((p) => (
            <button key={p} type="button" aria-current={p === current ? "page" : undefined} onClick={() => setTab(p)}>
              <Icon name={panels[p].icon ?? "grid"} /><span>{panels[p].title}</span>
            </button>
          ))}
        </nav>
      )}
    </ThemedArea>
  );
}

/** TVs: a TV design that is one TVScreen fills the screen, with no top bar, tabs or panel headers (tvOS HIG). ⌘K still works. */
function TvFullScreen({ panelId }: { panelId: string }) {
  const base = useApp((s) => s.workspaces.find((w) => w.id === s.active) ?? s.workspaces[0]);
  const def = base ? forDevice(base, "tv").panels[panelId] : undefined;
  if (!base || !def) return null;
  return (
    <div className="app tv-app">
      <ThemedArea ws={base} device="tv" className="tv-main" id="main" aria-label={base.name}>
        <TvFullScreenContext.Provider value={true}>
          <PanelContext.Provider value={{ workspaceId: base.id, panelId }}><Renderer key={base.id + panelId} spec={def.spec} registry={registry} /></PanelContext.Provider>
        </TvFullScreenContext.Provider>
      </ThemedArea>
    </div>
  );
}

/** A workspace with chrome "none" and one panel: that panel is the whole screen, with no tab strip. */
function BareWorkspace({ ws, panelId, device }: { ws: WorkspaceDef; panelId: string; device: Device }) {
  const def = forDevice(ws, device).panels[panelId];
  if (!def) return null;
  return (
    <ThemedArea ws={ws} device={device} className="ws-main ws-bare" id="main" aria-label={ws.name}>
      <div className="panel-body">
        <PanelContext.Provider value={{ workspaceId: ws.id, panelId }}><Renderer key={ws.id + panelId} spec={def.spec} registry={registry} /></PanelContext.Provider>
      </div>
    </ThemedArea>
  );
}

/** The previous (-1) or next (+1) workspace, wrapping. */
function stepWorkspace(d: 1 | -1) {
  const { workspaces: ws, active } = getApp();
  if (ws.length < 2) return;
  const i = Math.max(0, ws.findIndex((w) => w.id === active));
  setApp({ active: ws[(i + d + ws.length) % ws.length].id });
  showHome(false);
}

const DEVICE_NAMES: Record<Device, string> = { phone: "phone", tablet: "tablet", desktop: "desktop", tv: "TV", terminal: "terminal" };

/** While previewing another device, say so, with a way back. */
function PreviewChip() {
  const d = useDevice();
  if (!d.preview) return null;
  return (
    <button type="button" className="preview-chip" onClick={() => previewDevice(null)} aria-label={`Previewing the ${DEVICE_NAMES[d.preview]} design. Stop previewing.`}>
      Previewing {DEVICE_NAMES[d.preview]} <Icon name="close" width={14} height={14} />
    </button>
  );
}

export function App() {
  const device = useDevice().device;
  useThemeEffect(device);
  useEffect(startLiveSampler, []);
  useEffect(startWorkspaceSync, []);
  useEffect(startRouter, []);
  const docRev = useApp((s) => s.docRev);
  const onboarded = useApp((s) => s.onboarded && s.workspaces.length > 0);
  const workspaces = useApp((s) => s.workspaces);
  const active = useApp((s) => s.workspaces.find((w) => w.id === s.active) ?? s.workspaces[0]);
  const [cmd, setCmd] = useState(false);
  const [setup, setSetup] = useState(false);
  const home = useHome();
  const narrow = device === "phone";
  const tvPanel = device === "tv" && active ? tvFullScreenPanel(active) : null;
  const bare = chromeOf(active) === "none";
  const barePid = active && !usesRoutes(active) ? barePanel(active, device) : null;
  const dock = useRef<DockviewApi | null>(null);
  const actionHandlers = useMemo(() => handlers(() => undefined, () => uiState.getSnapshot()), []);
  useEffect(() => onActiveWorkspace(), [active?.id, workspaces]); // the address bar follows (shell/router.ts)

  const openBlock = useCallback((block: string, title?: string, props?: Record<string, unknown>) => {
    const ws = getApp().workspaces.find((w) => w.id === getApp().active) ?? getApp().workspaces[0];
    if (ws) openBlockIn(ws, block, title, props, getDevice().device);
    showHome(false);
  }, []);
  // Switching workspace from elsewhere (⌘K, your lead) leaves home; a whole new set of workspaces doesn't.
  const prevActive = useRef(active?.id);
  useEffect(() => {
    const prev = prevActive.current;
    prevActive.current = active?.id;
    if (prev && active?.id && prev !== active.id && getApp().workspaces.some((w) => w.id === prev)) showHome(false);
  }, [active?.id]);
  useEffect(() => setShellHandlers({ openBlock, askAgent: (p) => runAgent(p) }), [openBlock]);

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      const mod = e.metaKey || e.ctrlKey, k = e.key.toLowerCase();
      if (mod && k === "k") { e.preventDefault(); setCmd((o) => !o); return; }
      // ⌃⌥← / ⌃⌥→: the previous / next workspace (the way round when a workspace draws no tabs).
      if (e.ctrlKey && e.altKey && !e.metaKey && (e.key === "ArrowLeft" || e.key === "ArrowRight")) { e.preventDefault(); stepWorkspace(e.key === "ArrowLeft" ? -1 : 1); return; }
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

  // Tell the authority which workspace is on screen (and on what device), so the lead changes that one by default.
  useEffect(() => {
    if (!active?.name) return;
    const t = setTimeout(() => fetch("/api/next/workspace/viewing", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ name: active.name, device }) }).catch(() => undefined), 400);
    return () => clearTimeout(t);
  }, [active?.name, device]);

  const resetLayout = useCallback(() => {
    const id = getApp().active;
    if (!id) return;
    setApp((s) => ({ layouts: { ...s.layouts, [layoutKey(id, getDevice().device)]: undefined }, workspaces: [...s.workspaces] }));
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
          {onboarded && bare && !home && (
            // No top bar here: the second skip link is the way to every workspace, the void and undo.
            <button type="button" className="skip-link" onClick={() => setCmd(true)} aria-keyshortcuts="Meta+K Control+K">Workspaces and commands (⌘K)</button>
          )}
          {!onboarded || setup || home ? (
            // The void: home, and the first run (or starting over), where what you type designs a workspace.
            <Home onOpenBlock={(b, t) => openBlock(b, t)} onNewWorkspace={() => setCmd(true)}
              design={!onboarded || setup} onDesigned={() => { setSetup(false); showHome(false); }} />
          ) : tvPanel ? (
            <TvFullScreen panelId={tvPanel} />
          ) : (
            <div className="app" data-chrome={bare ? "none" : undefined}>
              {!bare && <header className="topbar">
                <button type="button" className="logo logo-home" aria-label="Home" onClick={() => showHome(true)}>rux</button>
                <nav className="ws-tabs" aria-label="Workspaces">
                  {narrow ? (
                    <select className="ds-input ws-select" aria-label="Workspace" value={active?.id} onChange={(e) => setApp({ active: e.target.value })}>
                      {workspaces.map((w) => <option key={w.id} value={w.id}>{w.name}</option>)}
                    </select>
                  ) : workspaces.map((w) => (
                    <button key={w.id} type="button" className="ws-tab" aria-current={w.id === active?.id ? "page" : undefined} onClick={() => setApp({ active: w.id })}>{w.name}</button>
                  ))}
                </nav>
                <PreviewChip />
                <LiveChip onPress={() => openBlock("AgentMap", "Agent map")} />
                <button type="button" className="ask" onClick={() => setCmd(true)} aria-keyshortcuts="Meta+K Control+K">
                  <Icon name="sparkle" width={16} height={16} /><span>{narrow ? "Ask or search" : "Ask the agent or search…"}</span>{!narrow && <kbd className="ds-kbd">⌘K</kbd>}
                </button>
                {!narrow && <HistoryButtons onHistory={() => openBlock("WorkspaceHistory", "History")} />}
                <Button size="sm" variant="ghost" icon="crown" label="Talk to your lead" onPress={() => openBlock("LeadChat", "Lead")} />
                <Button size="sm" variant="ghost" icon="palette" label="Theme" onPress={() => openBlock("ThemeStudio", "Theme")} />
                <Button size="sm" variant="ghost" icon="plus" label="Add a block" onPress={() => setCmd(true)} />
              </header>}
              {active && usesRoutes(active) ? (
                <RouteView key={active.id} ws={active} device={device} layoutRev={`${wsKey}:${docRev}`} onApi={onApi} />
              ) : active && barePid ? (
                <BareWorkspace key={active.id + ":" + docRev + ":" + device} ws={active} panelId={barePid} device={device} />
              ) : narrow ? <MobileWorkspace /> : active && (
                <ThemedArea ws={active} device={device} className="ws-main" id="main" aria-label={active.name}>
                  <Workspace key={active.id + ":" + wsKey + ":" + docRev + ":" + device} ws={active} device={device} onApi={onApi} />
                </ThemedArea>
              )}
            </div>
          )}
          <CommandBar open={cmd} onOpenChange={setCmd} onOpenBlock={(b) => openBlock(b)} onResetLayout={resetLayout} onSetup={() => { setSetup(true); showHome(true); }} />
          {/* The system layer: only the lead is global, over every workspace. */}
          {onboarded && <LeadCorner onPalette={() => setCmd(true)} onOpenBlock={openBlock} onHome={() => showHome(true)} />}
          <RunToast />
          <ChangeNotice />
        </ActionProvider>
      </VisibilityProvider>
    </StateProvider>
  );
}
