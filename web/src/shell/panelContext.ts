// Which workspace and panel a block renders in. Blocks that keep per-instance layout state in the
// workspace (SplitView) key it by these, so two panels with the same spec stay independent.
import { createContext, useContext } from "react";

export type PanelPlace = { workspaceId: string; panelId: string };
export const PanelContext = createContext<PanelPlace | null>(null);
export const usePanelPlace = () => useContext(PanelContext);
