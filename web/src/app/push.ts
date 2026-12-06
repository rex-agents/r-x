// Web Push for this device and the authority's devices (docs/rux/notifications.md), for the
// Notifications component your agent sends in chat (blocks/notifications.tsx). The browser's
// side: whether this device can get notifications, its permission and subscription. The
// authority's: /api/push/key, subscribe, devices, test and contact (authapi/push.go).

export type PushPrefs = { input: boolean; finished: boolean; errors: boolean; projects?: string[] };
export type PushDevice = {
  id: string; label: string; user_agent?: string; service: string; prefs: PushPrefs; created: string;
  last_sent?: string; last_error?: string; failing_since?: string; this?: boolean;
};
export type PushResult = { id: string; label: string; status?: number; error?: string; gone?: boolean };
export type PushContact = { contact: string; default: boolean };

/** This device: can it get notifications (and if not, why), what it allows, and its subscription's endpoint. */
export type DeviceState = { supported: boolean; why?: string; permission: NotificationPermission | "unsupported"; endpoint?: string };

const ios = () => /iPhone|iPad|iPod/.test(navigator.userAgent) || (navigator.platform === "MacIntel" && navigator.maxTouchPoints > 1);
const standalone = () => matchMedia("(display-mode: standalone)").matches || (navigator as { standalone?: boolean }).standalone === true;

/** Why this device can't get notifications, or undefined when it can. */
export function unsupportedReason(): string | undefined {
  if (!isSecureContext) return "This page is plain http. Open rux over HTTPS (tailscale serve) to get notifications.";
  if (ios() && !standalone()) return "On iPhone and iPad, add rux to your Home Screen (Share → Add to Home Screen) and open it from there.";
  if (!("serviceWorker" in navigator) || !("PushManager" in window) || !("Notification" in window)) return "This browser can't get push notifications.";
  return undefined;
}

async function registration(): Promise<ServiceWorkerRegistration> {
  const r = await navigator.serviceWorker.getRegistration("/");
  if (r) return r;
  await navigator.serviceWorker.register("/sw.js", { scope: "/" });
  return navigator.serviceWorker.ready;
}

export async function deviceState(): Promise<DeviceState> {
  const why = unsupportedReason();
  if (why) return { supported: false, why, permission: "Notification" in window ? Notification.permission : "unsupported" };
  const r = await navigator.serviceWorker.getRegistration("/");
  const sub = await r?.pushManager.getSubscription();
  return { supported: true, permission: Notification.permission, endpoint: sub?.endpoint };
}

async function call<T>(method: string, path: string, body?: unknown): Promise<T> {
  const r = await fetch(path, { method, headers: body === undefined ? {} : { "Content-Type": "application/json" }, body: body === undefined ? undefined : JSON.stringify(body) });
  const text = await r.text();
  if (!r.ok) {
    let msg = text;
    try { msg = JSON.parse(text).error ?? text; } catch { /* plain text */ }
    throw new Error(msg.slice(0, 300) || `${r.status}`);
  }
  return (text ? JSON.parse(text) : undefined) as T;
}

/**
 * Turns notifications on for this device. Call it straight from a tap: the permission prompt
 * needs the gesture (iOS only asks from one), so it comes before anything else is awaited.
 */
export async function enablePush(): Promise<PushDevice> {
  const perm = await Notification.requestPermission();
  if (perm !== "granted") throw new Error(perm === "denied" ? "Notifications are blocked for this site: allow them in the browser's (or iOS Settings') notification settings." : "Permission wasn't given.");
  const reg = await registration();
  const { public_key } = await call<{ public_key: string }>("GET", "/api/push/key");
  const sub = (await reg.pushManager.getSubscription()) ?? (await reg.pushManager.subscribe({ userVisibleOnly: true, applicationServerKey: public_key }));
  return call<PushDevice>("POST", "/api/push/subscribe", { ...sub.toJSON(), user_agent: navigator.userAgent });
}

/** Turns them off for this device: unsubscribes and tells the authority. */
export async function disablePush(): Promise<void> {
  const r = await navigator.serviceWorker.getRegistration("/");
  const sub = await r?.pushManager.getSubscription();
  if (!sub) return;
  await call("DELETE", "/api/push/subscribe", { endpoint: sub.endpoint }).catch(() => undefined);
  await sub.unsubscribe();
}

export const pushApi = {
  devices: (endpoint?: string) => call<PushDevice[]>("GET", "/api/push/devices" + (endpoint ? "?endpoint=" + encodeURIComponent(endpoint) : "")),
  update: (id: string, body: { label?: string; prefs?: PushPrefs }) => call<PushDevice>("PATCH", `/api/push/devices/${encodeURIComponent(id)}`, body),
  remove: (id: string) => call<void>("DELETE", `/api/push/devices/${encodeURIComponent(id)}`),
  test: (id?: string) => call<PushResult[]>("POST", "/api/push/test", id ? { id } : {}),
  contact: () => call<PushContact>("GET", "/api/push/contact"),
  setContact: (contact: string) => call<PushContact>("PUT", "/api/push/contact", { contact }),
};

/** Whether a device gets anything at all (a muted one has every kind off). */
export const muted = (p: PushPrefs) => !p.input && !p.finished && !p.errors;
