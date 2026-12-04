// A workspace: dockview tiling (split, tab, drag, float, pop out, maximize) where every panel
// renders a json-render spec from the catalog. Layout changes save as the person makes them.

import { useEffect, useMemo, useRef } from "react";
import {
  DockviewReact, type DockviewApi, type DockviewReadyEvent, type IDockviewHeaderActionsProps, type IDockviewPanelHeaderProps, type IDockviewPanelProps,
} from "dockview-react";
import { useStateValue } from "@json-render/react";
import { threadTone, useThread } from "../app/api";
import { Icon } from "../ds/icons";
import { Renderer } from "@json-render/react";
import { registry } from "../render/registry";
import { addPanel, getApp, removePanel, saveLayout, useApp } from "../app/store";
import { Button, Empty } from "../ds/components";
import { toDockview } from "./layout";
import type { WorkspaceDef } from "./setup";
import { PanelContext } from "./panelContext";

/** One panel's content: its spec, rendered with the catalog's registry. */
function SpecPanel({ params }: IDockviewPanelProps<{ panelId: string; workspaceId: string }>) {
  const def = useApp((s) => s.workspaces.find((w) => w.id === params.workspaceId)?.panels[params.panelId]);
  const vars = useApp((s) => s.theme); // re-render on theme change so popouts pick it up
  const style = useMemo(() => {
    // Popped-out windows have their own document; carry the theme variables with the panel.
    const root = document.documentElement.style;
    const out: Record<string, string> = {};
    for (let i = 0; i < root.length; i++) { const k = root[i]; if (k.startsWith("--")) out[k] = root.getPropertyValue(k); }
    return out;
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [vars]);
  const revealAt = useApp((s) => s.revealAt ?? 0);
  const order = useApp((s) => Object.keys(s.workspaces.find((w) => w.id === params.workspaceId)?.panels ?? {}).indexOf(params.panelId));
  const place = useMemo(() => ({ workspaceId: params.workspaceId, panelId: params.panelId }), [params.workspaceId, params.panelId]);
  if (!def) return <Empty>This panel's block is gone.</Empty>;
  const fresh = Date.now() - revealAt < 2500;
  return (
    <div className="panel-body" style={{ ...style, ["--i" as string]: Math.max(0, order) }} data-reveal={fresh || undefined}>
      <PanelContext.Provider value={place}>
        <Renderer spec={def.spec} registry={registry} fallback={({ element }) => <Empty>Unknown block “{element.type}”</Empty>} />
      </PanelContext.Provider>
    </div>
  );
}

function HeaderActions({ group, containerApi }: IDockviewHeaderActionsProps) {
  const maximized = group.api.isMaximized();
  const floating = group.api.location.type === "floating";
  const popout = group.api.location.type === "popout";
  return (
    <div className="dv-actions">
      {!popout && <Button size="sm" variant="ghost" icon="window" label={floating ? "Dock this group" : "Float this group"}
        onPress={() => { if (floating) group.api.moveTo({ position: "right" }); else containerApi.addFloatingGroup(group, { width: 520, height: 420, position: { right: 24, bottom: 24 } }); }} />}
      {!popout && !floating && <Button size="sm" variant="ghost" icon="popout" label="Open in a new window" onPress={() => containerApi.addPopoutGroup(group)} />}
      {!floating && !popout && <Button size="sm" variant="ghost" icon="grid" label={maximized ? "Restore" : "Maximize"} onPress={() => (maximized ? group.api.exitMaximized() : group.api.maximize())} />}
    </div>
  );
}

/** A tab: the panel's icon and title, a live status dot for conversation panels, and close. */
function Tab({ api, params }: IDockviewPanelHeaderProps<{ panelId: string; workspaceId: string }>) {
  const def = useApp((s) => s.workspaces.find((w) => w.id === params.workspaceId)?.panels[params.panelId]);
  const root = def?.spec.elements[def.spec.root];
  const follows = root?.type === "Chat" || root?.type === "ThreadInfo";
  const selected = useStateValue<string | null>("/selection/thread");
  const t = useThread(follows ? ((root?.props as { threadId?: string })?.threadId || selected) : null);
  return (
    <div className="rux-tab">
      <Icon name={def?.icon ?? "grid"} className="rux-tab-icon" />
      <span className="rux-tab-title">{def?.title ?? api.title}</span>
      {t && <span className="ds-text rux-tab-dot" data-tone={threadTone(t)} title={t.status}><span className="ds-dot" data-pulse={t.status === "running" || undefined} style={{ display: "block" }} /></span>}
      <button type="button" className="rux-tab-close" aria-label={`Close ${def?.title ?? "panel"}`} onPointerDown={(e) => e.stopPropagation()} onClick={(e) => { e.stopPropagation(); api.close(); }}>
        <Icon name="close" />
      </button>
    </div>
  );
}

const components = { spec: SpecPanel };
const tabComponents = { rux: Tab };
const theme = { name: "rux", className: "dockview-theme-rux" };

export function Workspace({ ws, onApi }: { ws: WorkspaceDef; onApi?: (api: DockviewApi | null) => void }) {
  const api = useRef<DockviewApi | null>(null);
  const gap = useApp((s) => s.theme.shape?.gap ?? 4);

  const onReady = (e: DockviewReadyEvent) => {
    api.current = e.api;
    onApi?.(e.api);
    const saved = getApp().layouts[ws.id];
    try {
      e.api.fromJSON(saved ?? toDockview(ws));
    } catch {
      e.api.fromJSON(toDockview(ws));
    }
    // Every panel needs to know its workspace, including ones from a saved layout.
    for (const p of e.api.panels) p.api.updateParameters({ panelId: (p.params as { panelId?: string })?.panelId ?? p.id, workspaceId: ws.id });
    // Panels the layout lost (or never had) still show, as tabs.
    for (const pid of Object.keys(ws.panels)) {
      if (!e.api.getPanel(pid)) e.api.addPanel({ id: pid, component: "spec", title: ws.panels[pid].title, params: { panelId: pid, workspaceId: ws.id } });
    }
    let t: number | undefined;
    e.api.onDidLayoutChange(() => { clearTimeout(t); t = window.setTimeout(() => saveLayout(ws.id, e.api.toJSON()), 300); });
    e.api.onDidRemovePanel((p) => {
      // A panel closed by the person goes from the workspace too (not when moving to a popout).
      setTimeout(() => { if (!e.api.getPanel(p.id)) removePanel(ws.id, p.id); }, 0);
    });
  };

  // Panels added to the workspace data (openBlock, the agent) appear in the layout.
  useEffect(() => {
    const a = api.current;
    if (!a) return;
    for (const [pid, def] of Object.entries(ws.panels)) {
      if (!a.getPanel(pid)) {
        a.addPanel({ id: pid, component: "spec", title: def.title, params: { panelId: pid, workspaceId: ws.id }, position: a.activePanel ? { referencePanel: a.activePanel.id, direction: "right" } : undefined });
      }
    }
  }, [ws.panels, ws.id]);

  useEffect(() => () => onApi?.(null), [onApi]);

  return (
    <DockviewReact
      className="workspace"
      components={components}
      tabComponents={tabComponents}
      defaultTabComponent={Tab}
      onReady={onReady}
      theme={{ ...theme, gap }}
      rightHeaderActionsComponent={HeaderActions}
      floatingGroupBounds="boundedWithinViewport"
      popoutUrl="/next/popout.html"
    />
  );
}

/** Open a block in a new panel of the active workspace. */
export function openBlockIn(ws: WorkspaceDef, block: string, title?: string, props?: Record<string, unknown>) {
  const id = `${block.toLowerCase()}-${Math.random().toString(36).slice(2, 6)}`;
  addPanel(ws.id, id, { title: title ?? block.replace(/([a-z])([A-Z])/g, "$1 $2"), spec: { root: "b", elements: { b: { type: block, props: props ?? {} } } } as WorkspaceDef["panels"][string]["spec"] });
}
