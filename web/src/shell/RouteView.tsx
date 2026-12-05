// A workspace with routes (or overlays): the active route drawn as a stack of layers, back to
// front: its backdrop (art, never interactive), its surface (one scene spec, or a layout of
// panels in dockview), then its overlays (Overlays.tsx). Only the lead's system layer sits above,
// and it's global (App). Phones stack routes: below "/", a bar with Back, and panels as tabs.

import { useEffect, useMemo, useRef, useState } from "react";
import type { DockviewApi } from "dockview-react";
import { Renderer } from "@json-render/react";
import { registry } from "../render/registry";
import { Button, Empty } from "../ds/components";
import { Icon } from "../ds/icons";
import { mergeTheme } from "../ds/theme";
import { uiState } from "../app/store";
import { PanelContext } from "./panelContext";
import { RoutePanelsContext } from "./routeContext";
import { OverlayLayer } from "./Overlays";
import { back, pathOf, presentDecision, setSystemLayer, useRouter } from "./router";
import { openLead } from "./LeadCorner";
import { useThreads } from "../app/api";
import type { DecisionThread } from "../blocks/signals";
import { backPath, isRouted, layoutPanelOrder, resolveRoute, ROOT, type Surface } from "./routes";
import { ThemedArea } from "./workspaceTheme";
import { Workspace } from "./Workspace";
import { chromeOf, type Device, type PanelDef, type WorkspaceDef } from "./setup";

// Decisions that aren't this workspace's go to the lead's system layer: the hot corner opens.
setSystemLayer({ presentDecision: () => openLead("key") });

/** A new decision from the thread this route is about opens as the workspace's own dialog. */
function useRouteDecisions(threadId: string | undefined) {
  const { data } = useThreads();
  const seen = useRef(new Set<string>());
  useEffect(() => {
    if (!threadId) return;
    const d = (data as DecisionThread[] | undefined)?.find((t) => t.id === threadId)?.decision;
    if (!d || seen.current.has(d.id)) return;
    seen.current.add(d.id);
    presentDecision({ threadId, decisionId: d.id });
  }, [data, threadId]);
}

/** Whether a workspace uses the v2 document (routes or overlays); others render as before. */
export const usesRoutes = (ws: WorkspaceDef) => isRouted(ws) || Object.keys(ws.overlays ?? {}).length > 0;

/** Phones: a surface's panels as a tab bar, in layout order. */
function PhonePanels({ ws, surface }: { ws: WorkspaceDef; surface: Extract<Surface, { kind: "panels" }> }) {
  const order = useMemo(() => layoutPanelOrder(surface.layout, surface.panels), [surface]);
  const [tab, setTab] = useState<string | null>(null);
  const current = tab && order.includes(tab) ? tab : order[0];
  // Picking a thread on a list tab jumps to the conversation, as on any phone.
  useEffect(() => uiState.subscribe(() => {
    const chat = order.find((p) => surface.panels[p].spec.elements[surface.panels[p].spec.root]?.type === "Chat");
    if (chat && uiState.get("/selection/thread")) setTab(chat);
  }), [order, surface]);
  if (!current) return <Empty>Nothing to show here.</Empty>;
  const def: PanelDef = surface.panels[current];
  return (
    <>
      <div className="mobile-content">
        <div className="panel-body">
          <PanelContext.Provider value={{ workspaceId: ws.id, panelId: current }}><Renderer key={surface.from + current} spec={def.spec} registry={registry} /></PanelContext.Provider>
        </div>
      </div>
      {order.length > 1 && (
        <nav className="tabbar" aria-label={`${ws.name} panels`}>
          {order.slice(0, 5).map((p) => (
            <button key={p} type="button" aria-current={p === current ? "page" : undefined} onClick={() => setTab(p)}>
              <Icon name={surface.panels[p].icon ?? "grid"} /><span>{surface.panels[p].title}</span>
            </button>
          ))}
        </nav>
      )}
    </>
  );
}

function SurfaceView({ ws, surface, device, layoutRev, onApi }: { ws: WorkspaceDef; surface: Surface; device: Device; layoutRev: string; onApi?: (a: DockviewApi | null) => void }) {
  if (surface.kind === "scene") {
    return (
      <div className="panel-body route-scene" data-route={surface.from}>
        <PanelContext.Provider value={{ workspaceId: ws.id, panelId: "route:" + surface.from }}>
          <Renderer key={surface.from} spec={surface.spec} registry={registry} fallback={({ element }) => <Empty>Unknown block “{element.type}”</Empty>} />
        </PanelContext.Provider>
      </div>
    );
  }
  // chrome "none" and a single panel: that panel is the screen, with no tab strip (App's BareWorkspace).
  const one = Object.keys(surface.panels);
  if (chromeOf(ws) === "none" && typeof surface.layout === "string" && one.length === 1 && surface.panels[surface.layout]) {
    return (
      <div className="panel-body route-scene" data-route={surface.from}>
        <PanelContext.Provider value={{ workspaceId: ws.id, panelId: surface.layout }}>
          <Renderer key={surface.from} spec={surface.panels[surface.layout].spec} registry={registry} />
        </PanelContext.Provider>
      </div>
    );
  }
  if (device === "phone") return <PhonePanels ws={ws} surface={surface} />;
  if (surface.from === ROOT) return <Workspace key={`${ws.id}:${layoutRev}:${device}`} ws={ws} device={device} onApi={onApi} />;
  // A route's own layout: its panels stand in for the workspace's (routeContext.ts).
  const routed: WorkspaceDef = { ...ws, layout: surface.layout, panels: surface.panels, adapt: undefined };
  return (
    <RoutePanelsContext.Provider value={surface.panels}>
      <Workspace key={`${ws.id}:${layoutRev}:${device}:${surface.from}`} ws={routed} device={device} onApi={onApi} route={surface.from} />
    </RoutePanelsContext.Provider>
  );
}

export function RouteView({ ws, device, layoutRev, onApi }: { ws: WorkspaceDef; device: Device; layoutRev: string; onApi?: (a: DockviewApi | null) => void }) {
  const path = useRouter((s) => s.paths[ws.id] ?? pathOf(ws.id));
  const r = useMemo(() => resolveRoute(ws, path, device), [ws, path, device]);
  const themed = useMemo(() => (r.theme ? { ...ws, theme: mergeTheme(ws.theme, r.theme) } : ws), [ws, r.theme]);
  const phone = device === "phone";
  const up = r.present === "page" && r.pattern !== ROOT ? backPath(ws, r) : null;
  const upTitle = up ? resolveRoute(ws, up, device).title : "";
  useRouteDecisions(r.params.thread);
  return (
    <ThemedArea ws={themed} device={device} as={phone ? "div" : "main"} className={(phone ? "mobile" : "ws-main") + " route-area"} id={phone ? undefined : "main"} aria-label={`${ws.name}: ${r.title}`}>
      {r.backdrop && (
        <div className="route-backdrop" aria-hidden="true">
          <PanelContext.Provider value={{ workspaceId: ws.id, panelId: "backdrop:" + r.pattern }}><Renderer spec={r.backdrop} registry={registry} /></PanelContext.Provider>
        </div>
      )}
      <div className="route-surface" id={phone ? "main" : undefined}>
        {phone && up && (
          <nav className="route-nav" aria-label="Back">
            <Button size="sm" variant="ghost" icon="chevronLeft" onPress={back}>{upTitle}</Button>
            <strong>{r.title}</strong>
          </nav>
        )}
        <SurfaceView ws={ws} surface={r.surface} device={device} layoutRev={layoutRev} onApi={onApi} />
      </div>
      <OverlayLayer ws={ws} r={r} device={device} />
    </ThemedArea>
  );
}
