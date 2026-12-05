import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import "dockview-react/dist/styles/dockview.css";
import "./ds/base.css";
import "./shell/shell.css";
import "./shell/magic.css";
import { App } from "./app/App";
import { applySetup, getApp, setApp, setAppTheme, uiState } from "./app/store";
import { STARTERS } from "./shell/setup";
import { previewDevice } from "./app/device";

// ?starter=<id> loads a ready-made setup (for demos and links), then cleans the URL.
const params = new URLSearchParams(location.search);
const starter = STARTERS.find((s) => s.id === params.get("starter"));
if (starter) applySetup(starter.setup, starter.name, { instant: true });
// &workspace=<name> opens that workspace.
const wsName = params.get("workspace");
if (wsName) { const w = getApp().workspaces.find((x) => x.name.toLowerCase() === wsName.toLowerCase()); if (w) setApp({ active: w.id }); }
// &appearance=light|dark|system sets the app theme's mode (demos, screenshots); background seeds give way to it.
const appearance = params.get("appearance");
if (appearance === "light" || appearance === "dark" || appearance === "system") {
  const t = getApp().theme;
  setAppTheme({ ...t, mode: appearance, colors: { ...t.colors, background: undefined, surface: undefined, text: undefined, muted: undefined } });
}
// &device=phone|tablet|desktop|tv previews that device, like the command bar's device preview.
const dev = params.get("device");
if (dev === "phone" || dev === "tablet" || dev === "desktop" || dev === "tv") previewDevice(dev);
// ?thread=<id> selects a thread (links from notifications, other apps).
if (params.get("thread")) uiState.set("/selection/thread", params.get("thread"));
if (params.size) history.replaceState(null, "", location.pathname + location.hash);

// Dev only: #dev-setup loads public/dev-setup.txt (raw agent output) through the real parser.
if (import.meta.env.DEV && location.hash === "#dev-setup") {
  const { parseSetup } = await import("./shell/compose");
  const r = parseSetup(await (await fetch("/next/dev-setup.txt")).text());
  applySetup(r.setup, "dev", { instant: true });
}

createRoot(document.getElementById("root")!).render(
  <StrictMode>
    <App />
  </StrictMode>,
);

