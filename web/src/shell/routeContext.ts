// The panels a route's own layout shows (RouteView.tsx), for the workspace's dockview panels and
// tabs: a route can name panels that aren't the workspace's base ones.
import { createContext, useContext } from "react";
import type { PanelDef } from "./setup";

export const RoutePanelsContext = createContext<Record<string, PanelDef> | null>(null);
export const useRoutePanels = () => useContext(RoutePanelsContext);
