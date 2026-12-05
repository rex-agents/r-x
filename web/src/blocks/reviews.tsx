// Reviews: a thread's review queue in a conversation (the `rux ui` Reviews component; uispec
// catalog, docs/rux/review.md). The authority posts one when a review starts and when notes start
// waiting; the lead can show any thread's. It's live: the queue comes from GET
// /api/threads/{id}/reviews and every action is the owner's own API call (never an answer to the
// agent), so nothing a reviewer wrote reaches the agent until the person sends it here.

import "./reviews.css";
import { useEffect, useState, useSyncExternalStore } from "react";
import { Checkbox } from "react-aria-components";
import { ago, useThread } from "../app/api";
import { Badge, Button, Select, TextField } from "../ds/components";
import { Icon } from "../ds/icons";
import { ZoomImage } from "./md";
import {
  byRound, countsLine, isOpen, kindIcon, liveLinks, reactOf, reviewLine, reviewer, scope, sendLabel, sortReviews, whereOf,
  type ReviewInfo, type ReviewNote, type ReviewQueue,
} from "./reviewsModel";

// ---------- the queue, polled once per thread however many blocks show it ----------

type QueueState = { data?: ReviewQueue; error?: string; denied?: boolean };
type Poller = { state: QueueState; subs: Set<() => void>; timer?: number; load: () => Promise<void>; subscribe: (f: () => void) => () => void };
const pollers = new Map<string, Poller>();
const POLL_MS = 5000;

function poller(thread: string): Poller {
  let p = pollers.get(thread);
  if (p) return p;
  const me: Poller = {
    state: {}, subs: new Set(),
    load: async () => {
      try {
        const r = await fetch(`/api/threads/${encodeURIComponent(thread)}/reviews`, { headers: { Accept: "application/json" } });
        if (r.status === 401 || r.status === 403) me.state = { denied: true };
        else if (!r.ok) me.state = { ...me.state, error: (await r.text()).slice(0, 200) || String(r.status) };
        else me.state = { data: await r.json() };
      } catch (e) { me.state = { ...me.state, error: (e as Error).message }; }
      me.subs.forEach((f) => f());
    },
    subscribe: (f) => {
      me.subs.add(f);
      if (me.subs.size === 1) {
        me.load();
        me.timer = window.setInterval(() => { if (!document.hidden) me.load(); }, POLL_MS);
      }
      return () => { me.subs.delete(f); if (!me.subs.size) clearInterval(me.timer); };
    },
  };
  pollers.set(thread, me);
  return me;
}

function useQueue(thread: string) {
  const p = poller(thread);
  const state = useSyncExternalStore(p.subscribe, () => p.state);
  return { ...state, reload: p.load };
}

async function call(method: string, path: string, body?: unknown): Promise<any> {
  const r = await fetch(path, { method, headers: body ? { "Content-Type": "application/json" } : undefined, body: body ? JSON.stringify(body) : undefined });
  const text = await r.text();
  if (!r.ok) {
    let msg = text;
    try { msg = JSON.parse(text).error ?? text; } catch { /* plain text */ }
    throw new Error(msg.slice(0, 300) || String(r.status));
  }
  return text ? JSON.parse(text) : {};
}

// ---------- the block ----------

export function ReviewsBlock({ thread, review, here }: { thread: string; review?: string; here: boolean }) {
  const q = useQueue(thread);
  const other = useThread(here ? undefined : thread);
  const [picked, setPicked] = useState<Set<string>>(new Set());
  const [words, setWords] = useState("");
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<string>();
  const [showClosed, setShowClosed] = useState(false);
  const base = `/api/threads/${encodeURIComponent(thread)}`;

  const data = q.data ? scope(q.data, review) : undefined;
  const open = data?.notes.filter(isOpen) ?? [];
  const closed = data?.notes.filter((n) => !isOpen(n)) ?? [];
  // Picks follow the queue: a note sent or dismissed elsewhere drops out.
  useEffect(() => {
    setPicked((s) => { const ids = new Set(open.map((n) => n.id)); const k = [...s].filter((id) => ids.has(id)); return k.length === s.size ? s : new Set(k); });
  }, [q.data]); // eslint-disable-line react-hooks/exhaustive-deps

  const act = async (fn: () => Promise<unknown>) => {
    if (busy) return;
    setBusy(true); setErr(undefined);
    try { await fn(); } catch (e) { setErr((e as Error).message); }
    setBusy(false);
    await q.reload();
  };
  const setStatus = (n: ReviewNote, status: string) => act(() => call("PATCH", `${base}/review-notes/${encodeURIComponent(n.id)}`, { status }));
  const send = () => act(async () => {
    await call("POST", `${base}/review-notes/send`, { notes: [...picked], text: words });
    setPicked(new Set()); setWords("");
  });
  const pick = (id: string, on: boolean) => setPicked((s) => { const n = new Set(s); on ? n.add(id) : n.delete(id); return n; });
  const allPicked = open.length > 0 && open.every((n) => picked.has(n.id));

  const head = (
    <header className="rv-head">
      <Icon name="tray" />
      <b>Review queue</b>
      {!here && <span className="rv-faint">{other?.title || thread}</span>}
      {open.length > 0 && <Badge tone="warning" dot>{open.length} waiting</Badge>}
    </header>
  );
  if (q.denied) return <div className="rv">{head}<p className="rv-faint">Only the authority's owner sees the review queue.</p></div>;
  if (!data) return <div className="rv" aria-busy="true">{head}<p className="rv-faint">{q.error ? `Couldn't load the queue: ${q.error}` : "Loading…"}</p></div>;

  return (
    <div className="rv" aria-busy={busy || undefined}>
      {head}
      {err && <p className="rv-err" role="alert">{err}</p>}
      {sortReviews(data.reviews).map((r) => <ReviewRow key={r.id} r={r} base={base} act={act} />)}
      {!data.reviews.length && <p className="rv-faint">{review ? "This review isn't on the authority any more." : "No reviews yet. The agent starts one with rux review."}</p>}
      {data.reviews.length > 0 && (<>
        <div className="rv-qh">
          <b>Notes</b>
          {open.length > 0 && <Button size="sm" variant="ghost" onPress={() => setPicked(allPicked ? new Set() : new Set(open.map((n) => n.id)))}>{allPicked ? "Pick none" : "Pick all"}</Button>}
        </div>
        {data.shots_off && <p className="rv-faint">{data.shots_off}</p>}
        {byRound(open, data.reviews).map((g) => (
          <div key={g.key} className="rv-group">
            {g.heading && <div className="rv-round">{g.heading}</div>}
            {g.notes.map((n) => <NoteCard key={n.id} n={n} base={base} picked={picked.has(n.id)} onPick={(on) => pick(n.id, on)} setStatus={setStatus} busy={busy} />)}
          </div>
        ))}
        {!open.length && <p className="rv-faint">No new notes. Reviewers' notes land here, and nothing reaches the agent until you send it.</p>}
        {closed.length > 0 && <Button size="sm" variant="ghost" onPress={() => setShowClosed((v) => !v)}>{showClosed ? "Hide handled" : `Show handled (${closed.length})`}</Button>}
        {showClosed && byRound(closed, data.reviews).map((g) => (
          <div key={g.key} className="rv-group">
            {g.heading && <div className="rv-round">{g.heading}</div>}
            {g.notes.map((n) => <NoteCard key={n.id} n={n} base={base} picked={false} onPick={() => {}} setStatus={setStatus} busy={busy} />)}
          </div>
        ))}
        {open.length > 0 && (
          <div className="rv-send">
            <TextField label="Your words for the agent" hideLabel multiline value={words} onChange={setWords} placeholder="Your own words for the agent (optional); they go first" />
            <Button variant="primary" icon="send" isDisabled={!picked.size || busy} onPress={send}>{sendLabel(picked.size)}</Button>
          </div>
        )}
      </>)}
    </div>
  );
}

function ReviewRow({ r, base, act }: { r: ReviewInfo; base: string; act: (fn: () => Promise<unknown>) => Promise<void> }) {
  const [sharing, setSharing] = useState(false);
  const [shared, setShared] = useState<{ url: string; name: string; devices: number }>();
  const [stopping, setStopping] = useState(false);
  const rb = `${base}/reviews/${encodeURIComponent(r.id)}`;
  const links = liveLinks(r);
  return (
    <section className="rv-review" data-stopped={r.stopped || undefined} aria-label={`Review ${r.title || r.id}`}>
      <div className="rv-rh">
        <div className="rv-rt"><b>{r.title || r.id}</b><span className="rv-faint">{reviewLine(r)}</span></div>
        {!r.stopped && (
          <div className="rv-acts">
            {r.url && /^https?:\/\//.test(r.url) && <a className="ds-button rv-open" data-variant="default" data-size="sm" href={r.url} target="_blank" rel="noopener noreferrer">Open <Icon name="popout" /></a>}
            <Button size="sm" icon="share" onPress={() => { setSharing((v) => !v); setShared(undefined); }}>Share…</Button>
            {stopping
              ? <><Button size="sm" variant="danger" onPress={() => act(() => call("DELETE", rb))}>Stop review</Button><Button size="sm" variant="ghost" onPress={() => setStopping(false)}>Cancel</Button></>
              : <Button size="sm" variant="ghost" role="destructive" onPress={() => setStopping(true)}>Stop</Button>}
          </div>
        )}
      </div>
      {stopping && <p className="rv-faint">Stopping ends the review: its link and every reviewer link stop working.</p>}
      {!r.stopped && !r.url && r.url_error && <p className="rv-err">{r.url_error}</p>}
      {sharing && <ShareForm onCancel={() => setSharing(false)} onMake={(name, days, devices) => act(async () => {
        const out = await call("POST", `${rb}/links`, { name, days, devices });
        setShared({ url: String(out.url ?? ""), name: out.link?.name ?? name, devices: out.link?.max_devices ?? devices }); setSharing(false);
      })} />}
      {shared && (
        <div className="rv-share">
          <p><b>Link for {shared.name}</b> · send it to them now: it's shown only once and works on {shared.devices === 1 ? "one device" : `${shared.devices} devices`}.</p>
          <div className="rv-row">
            <input className="ds-input rv-url" readOnly value={shared.url} aria-label="Reviewer link" onFocus={(e) => e.currentTarget.select()} />
            <Button size="sm" variant="primary" onPress={() => { navigator.clipboard?.writeText(shared.url).catch(() => {}); }}>Copy</Button>
            <Button size="sm" onPress={() => setShared(undefined)}>Done</Button>
          </div>
        </div>
      )}
      {links.length > 0 && (
        <div className="rv-links" aria-label="Reviewer links">
          {links.map((l) => (
            <span key={l.id} className="rv-link">
              {l.name}<small>{l.state === "claimed" ? "opened" : "not opened yet"}</small>
              <Button size="sm" variant="ghost" shape="round" icon="close" label={`Turn off ${l.name}'s link`} onPress={() => act(() => call("DELETE", `${rb}/links/${encodeURIComponent(l.id)}`))} />
            </span>
          ))}
        </div>
      )}
      <div className="rv-faint">{countsLine(r)}</div>
    </section>
  );
}

function ShareForm({ onMake, onCancel }: { onMake: (name: string, days: number, devices: number) => void; onCancel: () => void }) {
  const [name, setName] = useState("");
  const [days, setDays] = useState<"1" | "7" | "30">("7");
  const [devices, setDevices] = useState<"1" | "2" | "3" | "5">("1");
  return (
    <div className="rv-share">
      <p className="rv-warn">A reviewer link opens this review from anywhere on the internet, as the person you name, on the first device that opens it. Your tailnet stays closed to them.</p>
      <div className="rv-row">
        <TextField label="Who it's for" value={name} onChange={setName} placeholder="e.g. Sam" autoFocus onSubmit={() => onMake(name, +days, +devices)} />
        <Select label="Lasts" value={days} onChange={setDays} options={[{ id: "1", label: "1 day" }, { id: "7", label: "7 days" }, { id: "30", label: "30 days" }]} />
        <Select label="Devices" value={devices} onChange={setDevices} options={(["1", "2", "3", "5"] as const).map((v) => ({ id: v, label: v === "1" ? "1 device" : `${v} devices` }))} />
      </div>
      <div className="rv-row">
        <Button size="sm" variant="primary" onPress={() => onMake(name, +days, +devices)}>Make link</Button>
        <Button size="sm" variant="ghost" onPress={onCancel}>Cancel</Button>
      </div>
    </div>
  );
}

function NoteCard({ n, base, picked, onPick, setStatus, busy }: {
  n: ReviewNote; base: string; picked: boolean; onPick: (on: boolean) => void; setStatus: (n: ReviewNote, s: string) => void; busy: boolean;
}) {
  const open = isOpen(n);
  const who = reviewer(n);
  const where = whereOf(n), react = reactOf(n);
  // The screenshot is the owner's (made with the reviewer's cookies): only this route serves it.
  const shot = n.shot ? `${base}/review-notes/${encodeURIComponent(n.id)}/shot` : null;
  return (
    <article className="rv-note" data-open={open || undefined} aria-label={`Note from ${who.name}`}>
      {open
        ? <Checkbox className="rv-pick" isSelected={picked} onChange={onPick} aria-label={`Pick ${who.name}'s note`}>{({ isSelected }) => <span className="mk" data-on={isSelected || undefined} aria-hidden="true">{isSelected && <Icon name="check" />}</span>}</Checkbox>
        : <Badge tone={n.status === "sent" ? "accent" : n.status === "done" ? "success" : "muted"}>{n.status}</Badge>}
      <div className="rv-body">
        <div className="rv-meta">
          <span aria-hidden="true">{kindIcon(n.kind)}</span>
          <b>{who.name}</b>
          {who.badge && <Badge tone={who.verified ? "success" : "default"}>{who.badge}</Badge>}
          <span className="rv-faint">{ago(n.at)}</span>
        </div>
        <div className="rv-text">{n.comment || "(a drawing)"}</div>
        {where && <div className="rv-where">{where}</div>}
        {n.element?.text && <div className="rv-where">“{n.element.text.slice(0, 120)}”</div>}
        {react && <div className="rv-where rv-react" title="from the page's React development build">{react}</div>}
        {shot
          ? <ZoomImage className="rv-shot" src={shot} alt={n.sim ? "the screen as the reviewer saw it, with their mark in red" : "the page as the reviewer saw it, with their mark in red"} name={`Note from ${who.name}`} />
          : n.shot_note ? <div className="rv-faint">{n.shot_note === "rendering" ? "Making a screenshot…" : n.shot_note}</div> : null}
      </div>
      <div className="rv-nacts">
        {open && <Button size="sm" variant="ghost" isDisabled={busy} onPress={() => setStatus(n, "dismissed")}>Dismiss</Button>}
        {open && <Button size="sm" variant="ghost" isDisabled={busy} onPress={() => setStatus(n, "done")}>Done</Button>}
        {!open && n.status !== "sent" && <Button size="sm" variant="ghost" isDisabled={busy} onPress={() => setStatus(n, "new")}>Reopen</Button>}
      </div>
    </article>
  );
}
