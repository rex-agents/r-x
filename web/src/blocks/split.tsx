// The SplitView catalog blocks: the design system's SplitView wired to the workspace (sizes and
// collapsed panes save into it per workspace, panel and id, so they sync and undo like any layout
// change) and to json-render actions (header buttons and menus run action bindings). A pane's
// header, leading, title, actions, accessory and footer slots replace those regions.

import { useCallback, useMemo, useState, type ReactNode } from "react";
import { useActions } from "@json-render/react";
import { useSlot } from "../render/slots";
import { SplitPane, SplitView, type PaneAction } from "../ds/splitview";
import { splitKey, type PaneRole, type SplitSaved } from "../ds/splitModel";
import { saveSplit, uiState, useApp } from "../app/store";
import { usePanelPlace } from "../shell/panelContext";

type Binding = { action: string; params?: Record<string, unknown> };
type ActionDef = { icon: string; label: string; action?: Binding | null; menu?: { label: string; icon?: string | null; action: Binding; tone?: "default" | "danger" | null; separatorBefore?: boolean | null }[] | null };

const EMPTY: SplitSaved = {};

export function SplitViewBlock({ id, label, contentMinWidth, stackBelow, children }: {
  id?: string; label?: string; contentMinWidth?: number; stackBelow?: number; children?: ReactNode;
}) {
  const place = usePanelPlace();
  const key = splitKey(place?.panelId ?? "panel", id);
  const saved = useApp((s) => (place ? s.splits?.[place.workspaceId]?.[key] : undefined)) ?? EMPTY;
  // Outside a workspace panel (a preview, the gallery) the state lives only in this component.
  const [local, setLocal] = useState<SplitSaved>({});
  const onSave = useCallback((next: SplitSaved, what: string, opts: { coalesce: boolean }) => {
    if (place) saveSplit(place.workspaceId, key, next, what, opts);
    else setLocal(next);
  }, [place, key]);
  const onSelectionSignal = useCallback((cb: () => void) => uiState.subscribe(cb), []);
  return (
    <SplitView label={label} saved={place ? saved : local} onSave={onSave} contentMinWidth={contentMinWidth} stackBelow={stackBelow} onSelectionSignal={onSelectionSignal}>
      {children}
    </SplitView>
  );
}

export function SplitPaneBlock({ role, title, actions, tabs, collapsible, collapsed, width, minWidth, maxWidth, padding, children }: {
  role?: PaneRole | null; title?: string | null; actions?: ActionDef[] | null; tabs?: string[] | null; collapsible?: boolean | null; collapsed?: boolean | null;
  width?: number | null; minWidth?: number | null; maxWidth?: number | null; padding?: number | null; children?: ReactNode;
}) {
  const { execute } = useActions();
  const acts = useMemo<PaneAction[] | undefined>(() => actions?.map((a) => ({
    icon: a.icon, label: a.label,
    onPress: a.action ? () => { void execute(a.action as Parameters<typeof execute>[0]); } : undefined,
    menu: a.menu?.map((m, i) => ({
      id: String(i), label: m.label, icon: m.icon ?? undefined, tone: m.tone ?? undefined, separatorBefore: m.separatorBefore ?? undefined,
      onAction: () => { void execute(m.action as Parameters<typeof execute>[0]); },
    })),
  })), [actions, execute]);
  const u = <T,>(v: T | null | undefined) => (v === null ? undefined : v);
  const parts = {
    header: useSlot("header"), leading: useSlot("leading"), title: useSlot("title"),
    actions: useSlot("actions"), accessory: useSlot("accessory"), footer: useSlot("footer"),
  };
  return (
    <SplitPane role={u(role)} title={u(title)} actions={acts} tabs={u(tabs)} collapsible={u(collapsible)} collapsed={u(collapsed)}
      width={u(width)} minWidth={u(minWidth)} maxWidth={u(maxWidth)} padding={u(padding)} parts={parts}>
      {children}
    </SplitPane>
  );
}
