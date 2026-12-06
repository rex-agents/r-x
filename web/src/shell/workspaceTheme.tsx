// A workspace's own look. The app theme styles the top bar and is every workspace's default; a
// workspace can layer its own theme (and per-device tweaks) over it. The result is applied as CSS
// variables on the workspace area only, so restyling one workspace leaves the bar and the other
// workspaces alone. Panels carry the same variables, so a popped-out panel keeps its look.
import { createContext, useContext, useEffect, useMemo, type CSSProperties, type ReactNode } from "react";
import { DEVICE_THEME, loadThemeFonts, mergeTheme, resolveTheme, type ThemeSpec } from "../ds/theme";
import { seededRegions, type Region } from "../ds/libraryTokens";
import { useApp } from "../app/store";
import { forDevice, type Device, type WorkspaceDef } from "./setup";

export type AreaTheme = { vars: Record<string, string>; mode: "dark" | "light"; spec: ThemeSpec };
const AreaThemeContext = createContext<AreaTheme | null>(null);
export const useAreaTheme = () => useContext(AreaThemeContext);

/** The theme a workspace shows on a device: app theme, then the workspace's, then device tweaks. */
export function effectiveTheme(app: ThemeSpec, ws: WorkspaceDef | undefined, device: Device): ThemeSpec {
  const variant = ws ? forDevice(ws, device).theme : undefined;
  return mergeTheme(app, ws?.theme, DEVICE_THEME[device], variant);
}

/** A themed workspace area. Its root carries data-mode, data-themed (the workspace has its own
 *  theme), data-regions (the regions the theme seeds: "sidebar rail chrome", for CSS that paints
 *  only seeded regions), data-ambience, and data-region when `region` is given: the whole area is
 *  then that region (atoms.css maps --bg, --text, --muted, --border, --agent, --sel-* to the
 *  region's tokens). Inside an area, mark a part with the ds Region atom instead. */
export function ThemedArea({ ws, device, className, children, region, ...rest }: {
  ws: WorkspaceDef | undefined; device: Device; className?: string; children?: ReactNode; id?: string; "aria-label"?: string; as?: "main" | "div";
  region?: Region;
}) {
  const app = useApp((s) => s.theme);
  const spec = useMemo(() => effectiveTheme(app, ws, device), [app, ws, device]);
  const more = typeof matchMedia !== "undefined" && matchMedia("(prefers-contrast: more)").matches;
  const prefersDark = typeof matchMedia !== "undefined" && matchMedia("(prefers-color-scheme: dark)").matches;
  const theme = useMemo<AreaTheme>(() => { const r = resolveTheme(spec, { moreContrast: more, prefersDark }); return { vars: r.vars, mode: r.mode, spec }; }, [spec, more, prefersDark]);
  useEffect(() => loadThemeFonts(spec), [spec]);
  const style = useMemo(() => {
    const st: Record<string, string> = { ...theme.vars, background: "var(--bg)", color: "var(--text)", fontFamily: "var(--font-sans)", fontSize: "var(--text-size)" };
    return st as CSSProperties;
  }, [theme]);
  const Tag = rest.as ?? "main";
  return (
    <AreaThemeContext.Provider value={theme}>
      <Tag className={className} style={style} data-mode={theme.mode} data-themed={ws?.theme || ws?.adapt?.[device]?.theme ? "own" : undefined}
        data-regions={seededRegions(spec).join(" ") || undefined} data-ambience={spec.ambience ?? "void"} data-region={region} id={rest.id} aria-label={rest["aria-label"]}>{children}</Tag>
    </AreaThemeContext.Provider>
  );
}
