// The conversation's presentational parts (INVENTORY §2.4): the speaker's avatar, ToolLines, the
// WorkingLine, source chips, the AttachmentCard, the Composer in its variants, the
// ConversationHeader in its variants and the Checklist. No data hooks here: the live blocks in
// conversation.tsx and inspector.tsx feed them. Styled from tokens in conversation.css.

import { useEffect, useId, useRef, useState, type CSSProperties, type ReactNode } from "react";
import { Chip, GlyphTile } from "../ds/atoms";
import { Icon } from "../ds/icons";
import { mdEditor, type MdEditor } from "../ds/mdEditor";
import { StatusShape, type SignalStatus } from "../ds/signals";
import { STATUS_LOOK } from "../ds/signalsModel";
import type { Template } from "../render/slots";
import { anyItemEvent, itemProps, useItemEvents, type BlockEvents } from "../render/itemEvents";
import type { AttachmentKind, CheckItem, ComposerVariant, HeaderVariant, Source, ToolLine } from "./conversationModel";
import { admit, fmtBytes, outgoing, readFile, type ComposerFile, type OutgoingFile } from "./composerFiles";
import "./conversation.css";

// ---------- avatar ----------

export type AvatarKind = "lead" | "manager" | "thread" | "you";

/** Who speaks, as the artboards draw it: the lead a ring with a glowing mint dot, a manager its
 *  outlined glyph tile, a thread its status shape (or, with `ring`, the agent's mint dot in a
 *  ring: bubbles mark who speaks, not how it's doing), you your initial in periwinkle. Decorative. */
export function Avatar({ kind, size = 28, glyph, status = "working", initial = "Y", ring }: {
  kind: AvatarKind; size?: number; glyph?: string; status?: SignalStatus; initial?: string; ring?: boolean;
}) {
  const style = { "--av": `${size}px` } as CSSProperties;
  if (kind === "manager") return <GlyphTile glyph={glyph} size={size} variant="manager" />;
  if (kind === "you") return <span className="conv-av" data-kind="you" style={style} aria-hidden="true">{initial.slice(0, 1).toUpperCase()}</span>;
  if (kind === "lead") return <span className="conv-av" data-kind="lead" style={style} aria-hidden="true"><span className="conv-av-dot m-glow" /></span>;
  if (kind === "thread" && ring) return <span className="conv-av" data-kind="agent" style={style} aria-hidden="true"><span className="conv-av-dot" data-plain /></span>;
  return <span className="conv-av" data-kind="thread" style={style} aria-hidden="true"><StatusShape status={status} size={Math.round(size * (status === "working" ? .57 : .43))} /></span>;
}

// ---------- tool lines ----------

const TOOL_GLYPH: Record<ToolLine["state"], ReactNode> = { done: "✓", failed: "✕", running: <StatusShape status="working" size={12} /> };

/** "✓ read  packages/hig/index.ts": a run of tool calls, mono. Folded to one line ("✓ 3 steps ·
 *  read, edited, ran") unless `open`; the live one shows while the turn runs. */
export function ToolLines({ lines, summary, foldAt = 3, template }: { lines: ToolLine[]; summary: string; foldAt?: number; template?: Template }) {
  const [open, setOpen] = useState(false);
  const running = lines.find((l) => l.state === "running");
  const failed = lines.some((l) => l.state === "failed");
  if (lines.length < foldAt || open) {
    return (
      <ol className="conv-tools" aria-label="Tool calls">
        {lines.map((l, i) => template ? (
          // A workspace's tool template: one line, $item {verb, target, state}.
          <li key={l.key} data-state={l.state}>{template({ verb: l.verb, target: l.target, state: l.state }, i)}</li>
        ) : (
          <li key={l.key} data-state={l.state}>
            <span className="g" aria-hidden="true">{TOOL_GLYPH[l.state]}</span>
            <span className="v">{l.verb}</span>
            {l.target && <span className="t" title={l.target}>{l.target}</span>}
            <span className="sr-only">{l.state === "running" ? " (running)" : l.state === "failed" ? " (failed)" : ""}</span>
          </li>
        ))}
        {open && <li><button type="button" className="conv-tools-toggle" onClick={() => setOpen(false)}>Fold</button></li>}
      </ol>
    );
  }
  const state: ToolLine["state"] = running ? "running" : failed ? "failed" : "done";
  return (
    <button type="button" className="conv-tools-fold" data-state={state} aria-expanded={false} onClick={() => setOpen(true)}>
      <span className="g" aria-hidden="true">{TOOL_GLYPH[state]}</span>
      <span className="v">{lines.length} steps</span>
      <span className="t">{running ? `${running.verb} ${running.target}` : summary}</span>
    </button>
  );
}

// ---------- working line ----------

/** What the agent is doing now (the thread's step) beside the working arc: a bubble in bubbles,
 *  a pill with a title in channel, a plain line in byline. A live region. */
export function WorkingLine({ text, variant = "line", title = "Working" }: { text: string; variant?: "bubble" | "pill" | "line"; title?: string }) {
  return (
    <div className="conv-working" data-variant={variant} role="status">
      <StatusShape status="working" size={16} />
      {variant === "pill" ? <span className="conv-working-txt"><b>{title}</b><span>{text}</span></span> : <span className="conv-working-txt">{text}</span>}
    </div>
  );
}

// ---------- sources ----------

/** The sources a message used, as chips under it. */
export function SourceChips({ sources, label = "Sources" }: { sources: Source[]; label?: string }) {
  if (!sources.length) return null;
  return (
    <div className="conv-sources" role="list" aria-label={label}>
      {sources.map((s) => <span role="listitem" key={s.kind + s.label}><Chip kind="source" source={s.kind} label={s.label} /></span>)}
    </div>
  );
}

// ---------- attachment card ----------

export type { AttachmentKind } from "./conversationModel";
const ATT_ICON: Record<AttachmentKind, string> = { pr: "pr", file: "file", link: "share", run: "terminal", thread: "chat" };

export type AttachmentCardProps = {
  kind: AttachmentKind;
  title: ReactNode;
  subtitle?: ReactNode;
  /** The footer's left side ("Stacked on #96", checks); the action sits at its right. */
  footer?: ReactNode;
  href?: string;
  onPress?: () => void;
  /** The action's word ("Open"); with neither href nor onPress there is none. */
  action?: string;
  /** For thread: the thread's status (its shape replaces the icon). */
  status?: SignalStatus;
  /** Extra rows between the head and the footer (checks, a summary). */
  children?: ReactNode;
  /** A workspace's slots (AttachmentCard's catalog slots), each replacing that part. */
  slots?: { leading?: ReactNode; title?: ReactNode; subtitle?: ReactNode; body?: ReactNode; footer?: ReactNode; actions?: ReactNode };
};

/** A thing an agent made or points at, in the conversation: a PR, a file, a link, a run, another
 *  thread. Radius 18, an icon tile, title and subtitle, a footer with the action. */
export function AttachmentCard({ kind, title, subtitle, footer, href, onPress, action = "Open", status, children, slots = {} }: AttachmentCardProps) {
  const external = !!href && /^https?:/.test(href);
  const sub = slots.subtitle ?? subtitle;
  const inner = slots.body ?? children;
  const foot = slots.footer ?? footer;
  const head = (
    <span className="conv-att-head">
      <span className="conv-att-icon" aria-hidden="true">{slots.leading ?? (kind === "thread" && status ? <StatusShape status={status} size={16} /> : <Icon name={ATT_ICON[kind] as never} width={18} height={18} />)}</span>
      <span className="conv-att-text"><span className="conv-att-title">{slots.title ?? title}</span>{sub && <span className="conv-att-sub">{sub}</span>}</span>
    </span>
  );
  const act = slots.actions !== undefined ? <span className="conv-att-act">{slots.actions}</span>
    : (href || onPress) ? <span className="conv-att-act">{action}{external ? " ↗" : ""}</span> : null;
  const body = (<>{head}{inner && <span className="conv-att-body">{inner}</span>}{(foot || act) && <span className="conv-att-foot"><span>{foot}</span>{act}</span>}</>);
  if (href) return <a className="conv-att" data-kind={kind} href={href} target={external ? "_blank" : undefined} rel="noopener noreferrer">{body}</a>;
  if (onPress) return <button type="button" className="conv-att" data-kind={kind} onClick={onPress}>{body}</button>;
  return <div className="conv-att" data-kind={kind}>{body}</div>;
}

// ---------- composer ----------

export type ComposerProps = {
  variant?: ComposerVariant;
  placeholder?: string;
  /** The accessible name of the field ("Message SplitView"). */
  label?: string;
  /** Sends the text (Markdown) and any attached files; resolves when sent (the field clears),
   *  rejects with the reason. */
  onSend: (text: string, files: OutgoingFile[]) => Promise<void> | void;
  /** Shows the attach (+) button: it picks files when `files` is on, else it calls onAttach. */
  attach?: boolean;
  onAttach?: () => void;
  /** Messages here can carry files: the attach button, a paste and a drop attach them. */
  files?: boolean;
  /** Shows the @ button (boxed), which starts a mention. */
  mention?: boolean;
  /** A chip before the text: who it goes to ("@Code"). */
  chip?: string;
  /** Prefilled text (Markdown). */
  initial?: string;
  disabled?: boolean;
  autoFocus?: boolean;
  /** Changes the field's text from outside (a starter suggestion). */
  value?: string;
  /** A workspace's slots (Composer's catalog slots): leading replaces the attach button, chip the
   *  chip, actions the toolbar's buttons, send what's inside the send button, footer goes under it. */
  slots?: { leading?: ReactNode; chip?: ReactNode; actions?: ReactNode; send?: ReactNode; footer?: ReactNode };
};

/** Enter sends where there's a keyboard; on a touch screen it's a new line (send with the button). */
const enterSends = () => typeof matchMedia === "undefined" || matchMedia("(pointer: fine)").matches;

/** Where you type to an agent, in one of the artboards' shapes: pill (Messages: a round attach
 *  button, a 42px pill, a round accent send), boxed (Team: a field over a toolbar with attach, @
 *  and a square send), inline (an inspector's reply), panel (the lead panel: radius 24, the send
 *  lights up when there's text), compact (the lead popup) and hero (the void's big prompt).
 *  The field is a Markdown editor (ds/mdEditor.ts): formatting shows as it's typed and the text
 *  is sent as Markdown. Enter sends, shift+enter is a new line; with `files`, files attach from
 *  the + button, a paste or a drop, and show in a strip above the field until sent. */
export function Composer({ variant = "pill", placeholder = "Message…", label, onSend, attach, onAttach, files: takesFiles, mention, chip, initial = "", disabled, autoFocus, value, slots = {} }: ComposerProps) {
  const [hasText, setHasText] = useState(!!initial.trim());
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<string>();
  const [files, setFiles] = useState<ComposerFile[]>([]);
  const [reading, setReading] = useState(0);
  const host = useRef<HTMLDivElement>(null);
  const ed = useRef<MdEditor | null>(null);
  const picker = useRef<HTMLInputElement>(null);
  const id = useId();
  // the editor reads these on each update, so it always sees the latest render's
  const live = useRef({ placeholder, label, disabled, busy, takesFiles, err, files, send: () => {}, add: (_: File[]) => {} });

  const add = async (fs: File[]) => {
    if (!fs.length) return;
    const { take, why } = admit(live.current.files, fs);
    setErr(why);
    if (!take.length) return;
    setReading((n) => n + take.length);
    try {
      const read = await Promise.all(take.map(readFile));
      setFiles((have) => { const { take: fit, why } = admit(have, read); if (why) setErr(why); return [...have, ...fit]; });
    } catch (e) { setErr((e as Error).message); }
    finally { setReading((n) => n - take.length); }
  };
  const drop = (f: ComposerFile) => { if (f.preview) URL.revokeObjectURL(f.preview); setFiles((have) => have.filter((x) => x.id !== f.id)); };

  const ready = (hasText || files.length > 0) && !busy && !reading && !disabled;
  const send = async () => {
    const e = ed.current;
    const t = e?.text().trim() ?? "";
    const sending = live.current.files;
    if ((!t && !sending.length) || live.current.busy || live.current.disabled || reading) return;
    setBusy(true); live.current.busy = true; setErr(undefined);
    try {
      await onSend(t, outgoing(sending));
      if (e && e.text().trim() === t) e.set("");
      sending.forEach((f) => f.preview && URL.revokeObjectURL(f.preview));
      setFiles((have) => have.filter((f) => !sending.includes(f)));
    }
    catch (x) { setErr((x as Error).message || "Couldn't send"); }
    finally { setBusy(false); live.current.busy = false; e?.focus(); }
  };
  Object.assign(live.current, { placeholder, label, disabled, takesFiles, err, files, send, add });

  useEffect(() => {
    const L = live.current;
    const e = mdEditor(host.current!, {
      cls: "conv-cmp-input",
      label: () => L.label ?? L.placeholder,
      placeholder: () => L.placeholder,
      editable: () => !L.disabled,
      newlineSends: enterSends,
      onChange: () => setHasText(!!e.text().trim()),
      onSubmit: () => L.send(),
      onFiles: (fs) => { if (!L.takesFiles) return false; L.add(fs); return true; },
      attrs: () => ({ id, ...(L.err ? { "aria-invalid": "true", "aria-describedby": id + "-err" } : {}) }),
    }, initial);
    ed.current = e;
    if (autoFocus) e.focus();
    return () => { e.destroy(); ed.current = null; };
  }, []); // eslint-disable-line react-hooks/exhaustive-deps
  useEffect(() => { ed.current?.refresh(); }, [placeholder, label, disabled, err]);
  useEffect(() => { if (value !== undefined) { ed.current?.set(value); ed.current?.focus(); } }, [value]);
  useEffect(() => () => live.current.files.forEach((f) => f.preview && URL.revokeObjectURL(f.preview)), []);

  const pick = takesFiles ? () => picker.current?.click() : onAttach;
  const attachBtn = slots.leading !== undefined ? slots.leading : attach && (
    <button type="button" className="conv-cmp-btn" data-role="attach" aria-label="Attach files" onClick={pick} disabled={disabled}
      aria-disabled={!pick || undefined} title={pick ? "Attach files" : "Attachments aren't available here yet"}>
      <Icon name="plus" width={18} height={18} />
    </button>
  );
  const mentionBtn = slots.actions !== undefined ? slots.actions : mention && (
    <button type="button" className="conv-cmp-btn" data-role="mention" aria-label="Mention an agent"
      onClick={() => { const e = ed.current; if (!e) return; const t = e.text(); e.focus(); e.insert(t && !/\s$/.test(t) ? " @" : "@"); }}>@</button>
  );
  const sendBtn = (
    <button type="submit" className="conv-cmp-send" data-ready={ready || undefined} aria-label="Send" disabled={!ready}>
      {slots.send !== undefined ? slots.send : <Icon name="arrowUp" width={16} height={16} />}
    </button>
  );
  const strip = (files.length > 0 || reading > 0) && (
    <ul className="conv-cmp-files" aria-label="Attachments">
      {files.map((f) => (
        <li key={f.id} className="conv-cmp-file" data-kind={f.preview ? "image" : "file"}>
          {f.preview ? <img src={f.preview} alt="" /> : <Icon name="file" width={16} height={16} aria-hidden="true" />}
          <span className="conv-cmp-file-t"><span className="conv-cmp-file-n">{f.name}</span><span className="conv-cmp-file-s">{fmtBytes(f.size)}</span></span>
          <button type="button" className="conv-cmp-file-x" aria-label={`Remove ${f.name}`} onClick={() => drop(f)} disabled={busy}>
            <Icon name="close" width={12} height={12} />
          </button>
        </li>
      ))}
      {reading > 0 && <li className="conv-cmp-file" data-kind="reading" aria-busy="true">Reading {reading} file{reading > 1 ? "s" : ""}…</li>}
    </ul>
  );
  const field = (
    <>
      {slots.chip !== undefined ? <span className="conv-cmp-chip">{slots.chip}</span> : chip && <span className="conv-cmp-chip">@{chip}</span>}
      <div ref={host} className="conv-cmp-field" />
    </>
  );
  return (
    <form className="conv-cmp" data-variant={variant} aria-busy={busy || undefined} onSubmit={(e) => { e.preventDefault(); void send(); }}>
      {takesFiles && <input ref={picker} type="file" multiple hidden tabIndex={-1} aria-hidden="true"
        onChange={(e) => { void add([...(e.target.files ?? [])]); e.target.value = ""; }} />}
      {variant === "boxed" ? (
        <div className="conv-cmp-box">
          {strip}
          <div className="conv-cmp-row">{field}</div>
          <div className="conv-cmp-bar"><span className="conv-cmp-tools">{attachBtn}{mentionBtn}</span>{sendBtn}</div>
        </div>
      ) : variant === "pill" ? (
        <>{strip}<div className="conv-cmp-line">{attachBtn}<div className="conv-cmp-box">{field}{sendBtn}</div></div></>
      ) : (
        <>{strip}<div className="conv-cmp-box">{attachBtn}{field}{mentionBtn}{sendBtn}</div></>
      )}
      {err && <span className="conv-cmp-err" id={id + "-err"} role="alert">{err}</span>}
      {slots.footer}
    </form>
  );
}

// ---------- conversation header ----------

export type HeaderChip = { kind: "folder" | "file" | "service" | "plain"; label: string; health?: "ok" | "needs" | "off" };
export type PathCrumb = { label: string; level: "lead" | "manager" | "thread"; glyph?: string; status?: SignalStatus };

export type ConversationHeaderProps = {
  variant: HeaderVariant;
  title: string;
  /** channel/project: the project's glyph ("rx"); lead: none. */
  glyph?: string;
  /** inspector/centered: the subject's status (its shape). */
  status?: SignalStatus;
  /** centered: the agent path (● Lead › ▢ r-x › ⟳ thread); the last crumb is the subject. */
  path?: PathCrumb[];
  chips?: HeaderChip[];
  /** inspector: the mono line under the title ("thread · r-x · working"); lead: the status word. */
  meta?: string;
  /** Who's here (a PresenceStack), at the right. */
  presence?: ReactNode;
  onInfo?: () => void;
  onClose?: () => void;
  onStop?: () => void;
  /** A workspace's slots (ConversationHeader's catalog slots), each replacing that part; chip is
   *  drawn per chip with the chip as $item. */
  slots?: HeaderSlots;
};
export type HeaderSlots = { leading?: ReactNode; title?: ReactNode; subtitle?: ReactNode; path?: ReactNode; chip?: Template; actions?: ReactNode; presence?: ReactNode };

function Chips({ chips, template }: { chips: HeaderChip[]; template?: Template }) {
  return (
    <span className="conv-head-chips">
      {chips.map((c, i) => template ? template(c, i, c.label) : c.kind === "plain"
        ? <span key={c.label} className="atom-chip">{c.label}</span>
        : <Chip key={c.label} kind="source" source={c.kind} health={c.health} label={c.label} />)}
    </span>
  );
}

function Crumb({ c, last }: { c: PathCrumb; last: boolean }) {
  return (
    <span className="conv-crumb" aria-current={last ? "page" : undefined}>
      {c.level === "lead" ? <span className="conv-crumb-dot" aria-hidden="true" />
        : c.level === "manager" ? <GlyphTile glyph={c.glyph} size={16} variant="manager" />
        : <StatusShape status={c.status ?? "working"} size={12} />}
      {c.label}
    </span>
  );
}

/** The top of a conversation, in one of the artboards' shapes: centered (Messages: the agent path
 *  over source chips, info at the right), channel (Team: a glyph tile, "# r-x", chips, who's
 *  here), project (Code: tile, name, chips), inspector (a side panel: the status shape, the title,
 *  a mono meta line, close) and lead (the lead panel: its avatar, "Lead", its status word). */
export function ConversationHeaderView(p: ConversationHeaderProps) {
  const { variant, title, glyph, status, path, chips = [], meta, presence, onInfo, onClose, onStop, slots = {} } = p;
  const stop = onStop && <button type="button" className="conv-head-btn" aria-label="Stop the agent" title="Stop" onClick={onStop}><Icon name="stop" width={16} height={16} /></button>;
  const info = onInfo && <button type="button" className="conv-head-btn" data-accent aria-label="Details" onClick={onInfo}><Icon name="info" width={20} height={20} /></button>;
  const close = onClose && <button type="button" className="conv-head-btn" aria-label="Close" onClick={onClose}><Icon name="close" width={16} height={16} /></button>;
  // The slots: each replaces its region; the chips row is the subtitle where a variant has no meta line.
  const has = (v: ReactNode) => v !== undefined;
  const actions = (dflt: ReactNode) => (has(slots.actions) ? slots.actions : dflt);
  const chipRow = has(slots.subtitle) ? slots.subtitle : chips.length > 0 && <Chips chips={chips} template={slots.chip} />;
  switch (variant) {
    case "centered": {
      const crumbs = path?.length ? path : [{ label: title, level: "thread" as const, status }];
      return (
        <header className="conv-head" data-variant="centered">
          <span className="conv-head-side">{slots.leading}</span>
          <div className="conv-head-mid">
            <nav aria-label="Agent path" className="conv-path">
              {has(slots.path) ? slots.path : crumbs.map((c, i) => {
                const last = i === crumbs.length - 1;
                return <span key={i} className="conv-path-step">{i > 0 && <span aria-hidden="true" className="conv-path-sep">›</span>}{last && has(slots.title) ? <span className="conv-crumb" aria-current="page">{slots.title}</span> : <Crumb c={c} last={last} />}</span>;
              })}
            </nav>
            {chipRow}
          </div>
          <span className="conv-head-side" data-end>{has(slots.presence) && slots.presence}{actions(<>{stop}{info}</>)}</span>
        </header>
      );
    }
    case "channel": case "project":
      return (
        <header className="conv-head" data-variant={variant}>
          <div className="conv-head-lead">
            {has(slots.leading) ? slots.leading : glyph !== undefined && <GlyphTile glyph={glyph} size={30} variant="manager" />}
            <span className="conv-head-titles">
              <span className="conv-head-title">{has(slots.title) ? slots.title : variant === "channel" ? `# ${title}` : title}</span>
              {chipRow}
            </span>
          </div>
          <div className="conv-head-end">{has(slots.presence) ? slots.presence : presence}{actions(<>{stop}{info}</>)}</div>
        </header>
      );
    case "inspector":
      return (
        <header className="conv-head" data-variant="inspector">
          {has(slots.leading) ? slots.leading : status && <StatusShape status={status} size={16} />}
          <span className="conv-head-titles">
            <span className="conv-head-title">{has(slots.title) ? slots.title : title}</span>
            {has(slots.subtitle) ? <span className="conv-head-meta">{slots.subtitle}</span> : meta && <span className="conv-head-meta">{meta}</span>}
          </span>
          <span className="conv-head-end">{has(slots.presence) && slots.presence}{actions(<>{stop}{info}{close}</>)}</span>
        </header>
      );
    case "lead":
      return (
        <header className="conv-head" data-variant="lead">
          {has(slots.leading) ? slots.leading : <Avatar kind="lead" size={28} />}
          <span className="conv-head-title">{has(slots.title) ? slots.title : title}</span>
          <span className="conv-head-end">{has(slots.subtitle) ? <span className="conv-head-meta">{slots.subtitle}</span> : meta && <span className="conv-head-meta">{meta}</span>}{has(slots.presence) && slots.presence}{actions(<>{stop}{close}</>)}</span>
        </header>
      );
  }
}

// ---------- checklist ----------

const CHECK_GLYPH: Record<CheckItem["state"], ReactNode> = {
  done: <Icon name="check" width={16} height={16} />,
  active: <StatusShape status="working" size={16} />,
  pending: <span className="conv-check-hollow" />,
  failed: <span className="conv-check-x">✕</span>,
};
const CHECK_WORD: Record<CheckItem["state"], string> = { done: "done", active: STATUS_LOOK.working.word, pending: "to do", failed: "failed" };

/** A plan or a task list: done ✓ in mint, the active step with the working arc in bold, pending a
 *  hollow ring, failed ✕. card (a titled card, the inspector's Plan), plain (rows only) or
 *  checkbox (44px rows with boxes you can tick, Workspace's "Before we ship"). */
/** What a Checklist's item template (and its per-row events) see as $item. The terminal's twin
 *  is checkItem in blocks_conversation.go. */
export const checkRowItem = (it: CheckItem, index: number) => ({ label: it.label, state: it.state, owner: it.owner ?? "", detail: it.detail ?? "", index });

export type ChecklistSlots = { header?: ReactNode; item?: Template; empty?: ReactNode; footer?: ReactNode };

export function ChecklistView({ title, items, variant = "card", onToggle, empty = "Nothing planned yet.", slots = {}, events }: {
  title?: string; items: CheckItem[]; variant?: "card" | "plain" | "checkbox"; onToggle?: (index: number, done: boolean) => void; empty?: string;
  /** A workspace's slots (Checklist's catalog slots); item is drawn per step, inside its row. */
  slots?: ChecklistSlots;
  /** The element's events: its rows fire the per-row ones. */
  events?: BlockEvents;
}) {
  const hid = useId();
  const fire = useItemEvents(events);
  const live = anyItemEvent(events);
  // Only with a per-row event bound do rows take a pointer and focus; otherwise the DOM is as it was.
  const rowProps = (it: CheckItem, i: number) => {
    if (!live) return {};
    const row = checkRowItem(it, i);
    return {
      ...itemProps(fire, row), tabIndex: variant === "checkbox" ? undefined : 0,
      // A checkbox row's press is its toggle (below); a label click would also click the box.
      onClick: variant === "checkbox" ? undefined : (e: React.MouseEvent) => { if (e.detail <= 1) fire("itemPress", row, e); },
      onKeyDown: (e: React.KeyboardEvent) => {
        itemProps(fire, row).onKeyDown(e);
        if (variant !== "checkbox" && e.target === e.currentTarget && (e.key === "Enter" || e.key === " ")) { e.preventDefault(); fire("itemPress", row); if (e.key === "Enter") fire("itemDoubleClick", row); }
      },
    };
  };
  const hasTitle = !!title || slots.header !== undefined;
  return (
    <section className="conv-check" data-variant={variant} aria-labelledby={hasTitle ? hid : undefined} aria-label={hasTitle ? undefined : "Checklist"}>
      {slots.header !== undefined ? <div className="conv-check-title" id={hid}>{slots.header}</div> : title && <h3 className="conv-check-title" id={hid}>{title}</h3>}
      {!items.length ? (slots.empty !== undefined ? slots.empty : <p className="conv-check-empty">{empty}</p>) : (
        <ul>
          {items.map((it, i) => slots.item && variant !== "checkbox" ? (
            <li key={i} data-state={it.state} {...rowProps(it, i)}>{slots.item(checkRowItem(it, i), i)}</li>
          ) : (
            <li key={i} data-state={it.state} {...rowProps(it, i)}>
              {variant === "checkbox" ? (
                <label className="conv-check-box">
                  <input type="checkbox" checked={it.state === "done"} onChange={(e) => { onToggle?.(i, e.target.checked); if (live) fire("itemPress", checkRowItem({ ...it, state: e.target.checked ? "done" : "pending" }, i)); }} readOnly={!onToggle} />
                  {/* With a checkbox, the item template draws the label beside the box you tick. */}
                  <span>{slots.item ? slots.item(checkRowItem(it, i), i) : it.label}</span>
                </label>
              ) : (<>
                <span className="conv-check-g" aria-hidden="true">{CHECK_GLYPH[it.state]}</span>
                <span className="conv-check-l">{it.label}<span className="sr-only"> ({CHECK_WORD[it.state]})</span>{it.detail && <span className="conv-check-d">{it.detail}</span>}</span>
              </>)}
              {it.owner && <span className="conv-check-owner"><Chip kind="thread" status={it.state === "active" ? "working" : it.state === "done" ? "done" : it.state === "failed" ? "failed" : "idle"} label={it.owner} /></span>}
            </li>
          ))}
        </ul>
      )}
      {slots.footer}
    </section>
  );
}
