import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import "dockview-react/dist/styles/dockview.css";
import "./ds/base.css";
import "./shell/shell.css";
import "./shell/magic.css";
import { App } from "./app/App";
import { applySetup, getApp, setApp, uiState } from "./app/store";
import { STARTERS } from "./shell/setup";

// ?starter=<id> loads a ready-made setup (for demos and links), then cleans the URL.
const params = new URLSearchParams(location.search);
const starter = STARTERS.find((s) => s.id === params.get("starter"));
if (starter) applySetup(starter.setup, starter.name, { instant: true });
// &workspace=<name> opens that workspace.
const wsName = params.get("workspace");
if (wsName) { const w = getApp().workspaces.find((x) => x.name.toLowerCase() === wsName.toLowerCase()); if (w) setApp({ active: w.id }); }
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

