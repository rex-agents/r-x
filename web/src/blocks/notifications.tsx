// The Notifications component of agent-made interfaces (rux ui; uispec/catalog.go): your agent
// sends it when you ask about notifications, and it's live. This device's state (can it get them,
// has it allowed them, is it subscribed), the "Turn on for this device" tap the permission prompt
// needs, every registered device (rename, mute or choose what notifies, remove), a test, and the
// contact Apple's push service wants. Everything goes to the authority's /api/push (app/push.ts).

import "./notifications.css";
import { useCallback, useEffect, useState } from "react";
import { Badge, Button, Switch } from "../ds/components";
import { Icon } from "../ds/icons";
import { deviceState, disablePush, enablePush, muted, pushApi, type DeviceState, type PushContact, type PushDevice, type PushPrefs } from "../app/push";

const ago = (iso?: string) => {
  const ms = Date.now() - Date.parse(iso ?? "");
  if (!(ms >= 0)) return "";
  const m = Math.round(ms / 60000);
  return m < 1 ? "just now" : m < 60 ? `${m}m ago` : m < 1440 ? `${Math.round(m / 60)}h ago` : `${Math.round(m / 1440)}d ago`;
};

const KINDS: [keyof Omit<PushPrefs, "projects">, string][] = [["input", "Needs you"], ["finished", "Finished"], ["errors", "Errors"]];

/** What this device's line says, and its badge. */
function thisDevice(st: DeviceState | undefined, mine: PushDevice | undefined): { text: string; badge: string; tone: "success" | "warning" | "danger" | "muted" } {
  if (!st) return { text: "Checking this device…", badge: "…", tone: "muted" };
  if (!st.supported) return { text: st.why ?? "This browser can't get notifications.", badge: "Not available", tone: "muted" };
  if (st.permission === "denied") return { text: "Notifications are blocked for rux in this browser. Allow them in the site's (or iOS Settings') notification settings, then come back.", badge: "Blocked", tone: "danger" };
  if (st.endpoint && mine) return { text: muted(mine.prefs) ? "Subscribed, but muted." : "This device gets notifications when an agent needs you, finishes or fails.", badge: muted(mine.prefs) ? "Muted" : "On", tone: muted(mine.prefs) ? "warning" : "success" };
  return { text: "This device doesn't get notifications yet.", badge: "Off", tone: "muted" };
}

export function NotificationsBlock({ p }: { p: Record<string, unknown> }) {
  const [st, setSt] = useState<DeviceState>();
  const [devices, setDevices] = useState<PushDevice[]>();
  const [busy, setBusy] = useState<string>();
  const [msg, setMsg] = useState<{ text: string; tone?: "danger" | "success" }>();
  const showDevices = p.devices !== false;

  const load = useCallback(async () => {
    const s = await deviceState().catch(() => ({ supported: false, permission: "unsupported" } as DeviceState));
    setSt(s);
    setDevices(await pushApi.devices(s.endpoint).catch(() => undefined));
  }, []);
  useEffect(() => { load(); const t = setInterval(() => { if (!document.hidden) load(); }, 20000); return () => clearInterval(t); }, [load]);

  /** Runs one action: busy while it runs, its error (or done message) shown, the devices reloaded after. */
  const act = (name: string, f: () => Promise<string | void>) => async () => {
    setBusy(name); setMsg(undefined);
    try { const done = await f(); if (done) setMsg({ text: done, tone: "success" }); }
    catch (e) { setMsg({ text: (e as Error).message, tone: "danger" }); }
    finally { setBusy(undefined); load(); }
  };
  const mine = devices?.find((d) => d.this);
  const line = thisDevice(st, mine);
  const on = !!(st?.endpoint && mine);
  // The permission prompt needs this tap's gesture: enablePush asks before awaiting anything else.
  const turnOn = act("on", async () => { await enablePush(); return "Turned on. Send a test to check it arrives."; });
  const test = (id?: string) => act("test" + (id ?? ""), async () => {
    const rs = await pushApi.test(id);
    const bad = rs.filter((r) => r.error);
    if (bad.length) throw new Error(bad.map((r) => `${r.label}: ${r.error}`).join(" · "));
    return `Sent to ${rs.length === 1 ? rs[0].label : `${rs.length} devices`}.`;
  });

  return (
    <section className="tui-card tui-push" aria-label={String(p.title || "Notifications")}>
      <header className="tui-card-h"><div className="t"><Icon name="bell" /> {String(p.title || "Notifications")}</div></header>
      <div className="tui-push-this">
        <div className="tui-push-this-h"><b>This device</b><Badge tone={line.tone} dot={line.tone === "success"}>{line.badge}</Badge></div>
        <p className="tui-faint">{line.text}</p>
        <div className="tui-btns">
          {st?.supported && !on && st.permission !== "denied" && (
            <Button variant="primary" icon="bell" onPress={turnOn} isDisabled={!!busy}>{busy === "on" ? "Turning on…" : "Turn on for this device"}</Button>
          )}
          {on && <Button icon="send" onPress={test(mine!.id)} isDisabled={!!busy}>{busy === "test" + mine!.id ? "Sending…" : "Send a test"}</Button>}
          {!on && !!devices?.length && <Button icon="send" onPress={test()} isDisabled={!!busy}>{busy === "test" ? "Sending…" : "Send a test to every device"}</Button>}
          {on && <Button variant="ghost" onPress={act("off", async () => { await disablePush(); return "Turned off for this device."; })} isDisabled={!!busy}>Turn off here</Button>}
        </div>
      </div>
      {msg && <p className="tui-push-msg" role={msg.tone === "danger" ? "alert" : "status"} data-tone={msg.tone}>{msg.text}</p>}
      {showDevices && devices && (
        <div className="tui-push-devices">
          <div className="tui-h" data-level="3">{devices.length ? `Devices (${devices.length})` : "No device gets notifications yet"}</div>
          {devices.map((d) => <DeviceRow key={d.id} d={d} busy={!!busy} onChange={load} onError={(text) => setMsg({ text, tone: "danger" })} onTest={test(d.id)} />)}
        </div>
      )}
      {showDevices && devices?.some((d) => d.service.endsWith("push.apple.com")) && <Contact />}
    </section>
  );
}

function DeviceRow({ d, busy, onChange, onError, onTest }: { d: PushDevice; busy: boolean; onChange: () => void; onError: (m: string) => void; onTest: () => void }) {
  const [name, setName] = useState<string | null>(null); // renaming: the draft
  const run = (f: () => Promise<unknown>) => { f().catch((e) => onError((e as Error).message)).finally(onChange); };
  const prefs = (next: PushPrefs) => run(() => pushApi.update(d.id, { prefs: next }));
  const sub = [d.service, d.last_sent ? `last sent ${ago(d.last_sent)}` : "nothing sent yet"].join(" · ");
  return (
    <div className="tui-push-dev" data-muted={muted(d.prefs) || undefined}>
      <div className="tui-push-dev-h">
        {name === null ? (
          <b title={d.user_agent}>{d.label}{d.this && <Badge tone="info">this device</Badge>}</b>
        ) : (
          <form className="tui-push-rename" onSubmit={(e) => { e.preventDefault(); const v = name.trim(); setName(null); if (v && v !== d.label) run(() => pushApi.update(d.id, { label: v })); }}>
            <input aria-label={`New name for ${d.label}`} value={name} autoFocus maxLength={60} onChange={(e) => setName(e.target.value)} onKeyDown={(e) => { if (e.key === "Escape") setName(null); }} />
            <Button size="sm" type="submit" icon="check" label="Save the name" />
          </form>
        )}
        <Switch label={muted(d.prefs) ? "Muted" : "On"} isSelected={!muted(d.prefs)} onChange={(v) => prefs(v ? { ...d.prefs, input: true, finished: true, errors: true } : { ...d.prefs, input: false, finished: false, errors: false })} />
      </div>
      <div className="tui-faint">{sub}</div>
      {d.last_error && <div className="tui-push-err">{d.failing_since ? `failing since ${ago(d.failing_since)}: ` : ""}{d.last_error}</div>}
      <div className="tui-push-dev-a">
        {KINDS.map(([k, label]) => (
          <button key={k} type="button" className="tui-mini tui-push-kind" aria-pressed={d.prefs[k]} onClick={() => prefs({ ...d.prefs, [k]: !d.prefs[k] })}>
            <Icon name={d.prefs[k] ? "check" : "minus"} />{label}
          </button>
        ))}
        <span className="tui-push-gap" />
        <button type="button" className="tui-mini" onClick={onTest} disabled={busy}><Icon name="send" />Test</button>
        <button type="button" className="tui-mini" onClick={() => setName(d.label)}><Icon name="pencil" />Rename</button>
        <button type="button" className="tui-mini tui-push-rm" onClick={() => { if (confirm(`Stop notifying ${d.label}? It can turn them on again from rux.`)) run(() => pushApi.remove(d.id)); }}><Icon name="trash" />Remove</button>
      </div>
    </div>
  );
}

/** The contact push services see (Apple's wants a mailto:). Only shown when an Apple device is registered. */
function Contact() {
  const [c, setC] = useState<PushContact>();
  const [draft, setDraft] = useState("");
  const [err, setErr] = useState<string>();
  useEffect(() => { pushApi.contact().then((x) => { setC(x); setDraft(x.default ? "" : x.contact); }).catch(() => undefined); }, []);
  if (!c) return null;
  return (
    <details className="tui-push-contact" open={c.default || undefined}>
      <summary>Contact for push services{c.default ? " (Apple wants your email)" : `: ${c.contact}`}</summary>
      <form onSubmit={(e) => { e.preventDefault(); setErr(undefined); pushApi.setContact(draft.trim()).then((x) => { setC(x); setDraft(x.default ? "" : x.contact); }).catch((e) => setErr((e as Error).message)); }}>
        <input aria-label="Contact (mailto: address or https: URL)" placeholder="mailto:you@example.com" value={draft} onChange={(e) => setDraft(e.target.value)} />
        <Button size="sm" type="submit">Save</Button>
      </form>
      {err && <p className="tui-push-msg" role="alert" data-tone="danger">{err}</p>}
    </details>
  );
}
