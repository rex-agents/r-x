// Agents using this screen ("drive", docs/rux/drive.md). The authority's broker
// (internal/rux/drive.go) streams commands from the lead and its helpers to the screens people have
// open; this is the web app's end of it:
//   - GET  /api/next/drive/stream?client=CID&device=DEV: hello, drive (a command), cancel, pings;
//   - POST /api/next/drive/state: what this screen shows (on connect, on change, every 30 s);
//   - POST /api/next/drive/result: each command's outcome and the Screen after it;
//   - POST /api/next/drive/stop: the person took the screen back (the pill's Stop).
// Commands run one at a time in arrival order; each agent acts through its own cursor
// (app/driveAct.ts, drawn by shell/AgentCursors.tsx).

import { getDevice } from "./device";
import { getApp, subscribeApp, uiState } from "./store";
import { homeShown, onHomeChange } from "../shell/homeState";
import { pathOf } from "../shell/router";
import { backoff, STOPPED_ERROR, type DriveCommand, type DriveResult, type Screen } from "./driveModel";
import { snapshot } from "./driveSnapshot";
import { act, settle } from "./driveAct";
import { leave, leaveAll } from "./driveCursors";

const STATE_EVERY = 30_000;
const STOP_HOLD = 60_000;

/** This page load's id on the broker. */
export const clientId = "w-" + Array.from(crypto.getRandomValues(new Uint8Array(6)), (b) => b.toString(16).padStart(2, "0")).join("");

type Where = { workspace: string; route: string; title: string };
function where(): Where {
  if (homeShown()) return { workspace: "", route: "/", title: "Home" };
  const a = getApp();
  const ws = a.workspaces.find((w) => w.id === a.active) ?? a.workspaces[0];
  if (!ws) return { workspace: "", route: "/", title: a.onboarded ? "No workspaces" : "Setup" };
  const route = (uiState.get("/route") as { path?: string } | undefined)?.path ?? pathOf(ws.id);
  return { workspace: ws.name, route, title: document.title && document.title !== "rux" ? document.title : ws.name };
}

/** The Screen now, as the broker expects it. */
export function look(): Screen {
  return snapshot({ client: clientId, device: getDevice().device, ...where() });
}

async function post(path: string, body: unknown) {
  try {
    await fetch(path, { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body), credentials: "same-origin" });
  } catch { /* offline: the stream reconnects and state is re-sent */ }
}

// ---------- Commands ----------

const queue: DriveCommand[] = [];
let current: { cmd: DriveCommand; ctl: AbortController } | null = null;
let stoppedUntil = 0;

async function run(cmd: DriveCommand): Promise<DriveResult> {
  if (Date.now() < stoppedUntil) return { id: cmd.id, ok: false, error: STOPPED_ERROR };
  const ctl = new AbortController();
  current = { cmd, ctl };
  const limit = window.setTimeout(() => ctl.abort("timed out"), Math.max(1000, cmd.timeoutMs ?? 30_000));
  try {
    await act(cmd, ctl.signal);
    if (cmd.action === "release") { leave(cmd.agent.id); return { id: cmd.id, ok: true }; }
    await settle();
    return { id: cmd.id, ok: true, screen: look() };
  } catch (e) {
    const error = ctl.signal.aborted && Date.now() < stoppedUntil ? STOPPED_ERROR : (e as Error).message || String(e);
    let screen: Screen | undefined;
    try { if (error !== STOPPED_ERROR) screen = look(); } catch { /* no screen to give */ }
    return { id: cmd.id, ok: false, error, ...(screen ? { screen } : {}) };
  } finally {
    clearTimeout(limit);
    current = null;
  }
}

let pumping = false;
async function pump() {
  if (pumping) return;
  pumping = true;
  try {
    while (queue.length) {
      const cmd = queue.shift()!;
      const r = await run(cmd);
      if (!cancelled.delete(cmd.id)) await post("/api/next/drive/result", r);
    }
  } finally { pumping = false; }
}
const cancelled = new Set<string>();

function onCommand(cmd: DriveCommand) {
  if (!cmd?.id || !cmd.agent) return;
  queue.push(cmd);
  pump();
}

function onCancel(id: string) {
  const i = queue.findIndex((c) => c.id === id);
  if (i >= 0) { queue.splice(i, 1); return; }
  if (current?.cmd.id === id) { cancelled.add(id); current.ctl.abort("cancelled by the authority"); }
}

/** The person takes the screen back: every agent stops here, and the authority refuses them for a minute. */
export function stopDriving() {
  stoppedUntil = Date.now() + STOP_HOLD;
  const dropped = queue.splice(0);
  for (const c of dropped) post("/api/next/drive/result", { id: c.id, ok: false, error: STOPPED_ERROR } satisfies DriveResult);
  current?.ctl.abort(STOPPED_ERROR);
  leaveAll();
  post("/api/next/drive/stop", { client: clientId });
}

// ---------- The stream and the state ----------

let lastState = "";
function sendState(force = false) {
  const s = { client: clientId, ...where(), visible: document.visibilityState === "visible" };
  const key = JSON.stringify(s);
  if (!force && key === lastState) return;
  lastState = key;
  post("/api/next/drive/state", s);
}

/** Connect this screen to the broker; returns the disconnect. Called once by the app. */
export function startDrive(): () => void {
  if (typeof EventSource === "undefined" || (import.meta.env.DEV && location.hash === "#nolive")) return () => undefined;
  let es: EventSource | null = null, fails = 0, retry = 0, stopped = false;
  const connect = () => {
    if (stopped) return;
    es = new EventSource(`/api/next/drive/stream?client=${clientId}&device=${getDevice().device}`);
    es.addEventListener("hello", () => { fails = 0; sendState(true); });
    es.addEventListener("drive", (e) => { try { onCommand(JSON.parse((e as MessageEvent).data)); } catch { /* not a command */ } });
    es.addEventListener("cancel", (e) => { try { onCancel(JSON.parse((e as MessageEvent).data).id); } catch { /* ignore */ } });
    // EventSource retries on its own at a fixed pace; we back off instead (an authority that's down, or older without /drive).
    es.onerror = () => {
      es?.close();
      es = null;
      retry = window.setTimeout(connect, backoff(++fails));
    };
  };
  connect();
  let t = 0;
  const changed = () => { clearTimeout(t); t = window.setTimeout(() => sendState(), 300); };
  const offApp = subscribeApp(changed);
  const offUi = uiState.subscribe(changed);
  const offHome = onHomeChange(changed);
  document.addEventListener("visibilitychange", changed);
  const tick = window.setInterval(() => sendState(true), STATE_EVERY);
  return () => {
    stopped = true;
    es?.close();
    clearTimeout(retry); clearTimeout(t); clearInterval(tick);
    offApp(); offUi(); offHome();
    document.removeEventListener("visibilitychange", changed);
  };
}
