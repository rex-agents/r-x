// The lead's system layer (the hot corner's popup and toast, the ⌘K palette) is drawn the same in
// every workspace: the void's dark material, whatever the app or workspace theme (Lead, LeadOpen
// and every example artboard draw it dark over light workspaces). It keeps the app theme's
// accent, fonts and radii; only the mode is forced. Apply the vars as a style and set
// data-mode="dark" on the element (presence.css re-derives the lead's colors under [data-mode]).

import { useMemo } from "react";
import { useApp } from "../app/store";
import { resolveTheme, type ThemeSpec } from "../ds/theme";

export function systemThemeVars(app: ThemeSpec): Record<string, string> {
  return resolveTheme({ ...app, mode: "dark" }).vars;
}

/** The system layer's theme, as props for its root element. */
export function useSystemTheme(): { style: Record<string, string>; "data-mode": "dark" } {
  const theme = useApp((s) => s.theme);
  const style = useMemo(() => systemThemeVars(theme), [theme]);
  return { style, "data-mode": "dark" };
}
