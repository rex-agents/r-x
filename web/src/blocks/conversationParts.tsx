// The conversation's presentational parts (INVENTORY §2.4): the speaker's avatar, ToolLines, the
// WorkingLine, source chips, the AttachmentCard, the Composer in its variants, the
// ConversationHeader in its variants and the Checklist. No data hooks here: the live blocks in
// conversation.tsx and inspector.tsx feed them. Styled from tokens in conversation.css.

import { useEffect, useId, useRef, useState, type CSSProperties, type KeyboardEvent, type ReactNode } from "react";
import { Chip, GlyphTile } from "../ds/atoms";
import { Icon } from "../ds/icons";
import { StatusShape, type SignalStatus } from "../ds/signals";
import { STATUS_LOOK } from "../ds/signalsModel";
import type { AttachmentKind, CheckItem, ComposerVariant, HeaderVariant, Source, ToolLine } from "./conversationModel";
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
export function ToolLines({ lines, summary, foldAt = 3 }: { lines: ToolLine[]; summary: string; foldAt?: number }) {
  const [open, setOpen] = useState(false);
  const running = lines.find((l) => l.state === "running");
  const failed = lines.some((l) => l.state === "failed");
  if (lines.length < foldAt || open) {
    return (
      <ol className="conv-tools" aria-label="Tool calls">
        {lines.map((l) => (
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
};

/** A thing an agent made or points at, in the conversation: a PR, a file, a link, a run, another
 *  thread. Radius 18, an icon tile, title and subtitle, a footer with the action. */
export function AttachmentCard({ kind, title, subtitle, footer, href, onPress, action = "Open", status, children }: AttachmentCardProps) {
  const external = !!href && /^https?:/.test(href);
  const head = (
    <span className="conv-att-head">
      <span className="conv-att-icon" aria-hidden="true">{kind === "thread" && status ? <StatusShape status={status} size={16} /> : <Icon name={ATT_ICON[kind] as never} width={18} height={18} />}</span>
      <span className="conv-att-text"><span className="conv-att-title">{title}</span>{subtitle && <span className="conv-att-sub">{subtitle}</span>}</span>
    </span>
  );
  const act = (href || onPress) ? <span className="conv-att-act">{action}{external ? " ↗" : ""}</span> : null;
  const body = (<>{head}{children && <span className="conv-att-body">{children}</span>}{(footer || act) && <span className="conv-att-foot"><span>{footer}</span>{act}</span>}</>);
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
  /** Sends the text; resolves when sent (the field clears), rejects with the reason. */
  onSend: (text: string) => Promise<void> | void;
  /** Shows the attach (+) button; it opens onAttach. */
  attach?: boolean;
  onAttach?: () => void;
  /** Shows the @ button (boxed), which starts a mention. */
  mention?: boolean;
  /** A chip before the text: who it goes to ("@Code"). */
  chip?: string;
  /** Prefilled text. */
  initial?: string;
  disabled?: boolean;
  autoFocus?: boolean;
  /** Changes the field's text from outside (a starter suggestion). */
  value?: string;
};

/** Where you type to an agent, in one of the artboards' shapes: pill (Messages: a round attach
 *  button, a 42px pill, a round accent send), boxed (Team: a field over a toolbar with attach, @
 *  and a square send), inline (an inspector's reply), panel (the lead panel: radius 24, the send
 *  lights up when there's text), compact (the lead popup) and hero (the void's big prompt). Enter
 *  sends, shift+enter is a new line. */
export function Composer({ variant = "pill", placeholder = "Message…", label, onSend, attach, onAttach, mention, chip, initial = "", disabled, autoFocus, value }: ComposerProps) {
  const [text, setText] = useState(initial);
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<string>();
  const ta = useRef<HTMLTextAreaElement>(null);
  const id = useId();
  useEffect(() => { if (value !== undefined) setText(value); }, [value]);
  useEffect(() => {
    const el = ta.current;
    if (!el) return;
    // Grow with the text (up to 7 lines); measure again when the field's width changes (a pane
    // that opens from collapsed measures 0 wide at first).
    const fit = () => {
      el.style.height = "";
      if (el.value) el.style.height = `${Math.min(el.scrollHeight, 168)}px`;
    };
    fit();
    const ro = typeof ResizeObserver !== "undefined" ? new ResizeObserver(fit) : undefined;
    ro?.observe(el);
    return () => ro?.disconnect();
  }, [text]);
  const ready = !!text.trim() && !busy && !disabled;
  const send = async () => {
    const t = text.trim();
    if (!t || busy || disabled) return;
    setBusy(true); setErr(undefined);
    try { await onSend(t); setText(""); }
    catch (e) { setErr((e as Error).message || "Couldn't send"); }
    finally { setBusy(false); ta.current?.focus(); }
  };
  const onKey = (e: KeyboardEvent<HTMLTextAreaElement>) => {
    if (e.key === "Enter" && !e.shiftKey && !e.nativeEvent.isComposing) { e.preventDefault(); send(); }
  };
  const attachBtn = attach && (
    <button type="button" className="conv-cmp-btn" data-role="attach" aria-label="Attach" onClick={onAttach}
      aria-disabled={!onAttach || undefined} title={onAttach ? "Attach" : "Attachments aren't available here yet"}>
      <Icon name="plus" width={18} height={18} />
    </button>
  );
  const mentionBtn = mention && (
    <button type="button" className="conv-cmp-btn" data-role="mention" aria-label="Mention an agent"
      onClick={() => { setText((t) => (t && !t.endsWith(" ") ? t + " @" : t + "@")); ta.current?.focus(); }}>@</button>
  );
  const sendBtn = (
    <button type="submit" className="conv-cmp-send" data-ready={ready || undefined} aria-label="Send" disabled={!ready}>
      <Icon name="arrowUp" width={16} height={16} />
    </button>
  );
  const field = (
    <>
      <label htmlFor={id} className="sr-only">{label ?? placeholder}</label>
      {chip && <span className="conv-cmp-chip">@{chip}</span>}
      <textarea id={id} ref={ta} className="conv-cmp-input" rows={1} value={text} placeholder={placeholder} disabled={disabled}
        autoFocus={autoFocus} onChange={(e) => setText(e.target.value)} onKeyDown={onKey} aria-invalid={!!err || undefined}
        aria-describedby={err ? id + "-err" : undefined} />
    </>
  );
  return (
    <form className="conv-cmp" data-variant={variant} aria-busy={busy || undefined} onSubmit={(e) => { e.preventDefault(); send(); }}>
      {variant === "boxed" ? (
        <div className="conv-cmp-box">
          <div className="conv-cmp-row">{field}</div>
          <div className="conv-cmp-bar"><span className="conv-cmp-tools">{attachBtn}{mentionBtn}</span>{sendBtn}</div>
        </div>
      ) : variant === "pill" ? (
        <div className="conv-cmp-line">{attachBtn}<div className="conv-cmp-box">{field}{sendBtn}</div></div>
      ) : (
        <div className="conv-cmp-box">{attachBtn}{field}{mentionBtn}{sendBtn}</div>
      )}
      {err && <span className="conv-cmp-err" id={id + "-err"} role="alert">{err}</span>}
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
};

function Chips({ chips }: { chips: HeaderChip[] }) {
  return (
    <span className="conv-head-chips">
      {chips.map((c) => c.kind === "plain"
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
  const { variant, title, glyph, status, path, chips = [], meta, presence, onInfo, onClose, onStop } = p;
  const stop = onStop && <button type="button" className="conv-head-btn" aria-label="Stop the agent" title="Stop" onClick={onStop}><Icon name="stop" width={16} height={16} /></button>;
  const info = onInfo && <button type="button" className="conv-head-btn" data-accent aria-label="Details" onClick={onInfo}><Icon name="info" width={20} height={20} /></button>;
  const close = onClose && <button type="button" className="conv-head-btn" aria-label="Close" onClick={onClose}><Icon name="close" width={16} height={16} /></button>;
  switch (variant) {
    case "centered": {
      const crumbs = path?.length ? path : [{ label: title, level: "thread" as const, status }];
      return (
        <header className="conv-head" data-variant="centered">
          <span className="conv-head-side" />
          <div className="conv-head-mid">
            <nav aria-label="Agent path" className="conv-path">
              {crumbs.map((c, i) => <span key={i} className="conv-path-step">{i > 0 && <span aria-hidden="true" className="conv-path-sep">›</span>}<Crumb c={c} last={i === crumbs.length - 1} /></span>)}
            </nav>
            {chips.length > 0 && <Chips chips={chips} />}
          </div>
          <span className="conv-head-side" data-end>{stop}{info}</span>
        </header>
      );
    }
    case "channel": case "project":
      return (
        <header className="conv-head" data-variant={variant}>
          <div className="conv-head-lead">
            {glyph !== undefined && <GlyphTile glyph={glyph} size={30} variant="manager" />}
            <span className="conv-head-titles">
              <span className="conv-head-title">{variant === "channel" ? `# ${title}` : title}</span>
              {chips.length > 0 && <Chips chips={chips} />}
            </span>
          </div>
          <div className="conv-head-end">{presence}{stop}{info}</div>
        </header>
      );
    case "inspector":
      return (
        <header className="conv-head" data-variant="inspector">
          {status && <StatusShape status={status} size={16} />}
          <span className="conv-head-titles">
            <span className="conv-head-title">{title}</span>
            {meta && <span className="conv-head-meta">{meta}</span>}
          </span>
          <span className="conv-head-end">{stop}{info}{close}</span>
        </header>
      );
    case "lead":
      return (
        <header className="conv-head" data-variant="lead">
          <Avatar kind="lead" size={28} />
          <span className="conv-head-title">{title}</span>
          <span className="conv-head-end">{meta && <span className="conv-head-meta">{meta}</span>}{stop}{close}</span>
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
export function ChecklistView({ title, items, variant = "card", onToggle, empty = "Nothing planned yet." }: {
  title?: string; items: CheckItem[]; variant?: "card" | "plain" | "checkbox"; onToggle?: (index: number, done: boolean) => void; empty?: string;
}) {
  const hid = useId();
  return (
    <section className="conv-check" data-variant={variant} aria-labelledby={title ? hid : undefined} aria-label={title ? undefined : "Checklist"}>
      {title && <h3 className="conv-check-title" id={hid}>{title}</h3>}
      {!items.length ? <p className="conv-check-empty">{empty}</p> : (
        <ul>
          {items.map((it, i) => (
            <li key={i} data-state={it.state}>
              {variant === "checkbox" ? (
                <label className="conv-check-box">
                  <input type="checkbox" checked={it.state === "done"} onChange={(e) => onToggle?.(i, e.target.checked)} readOnly={!onToggle} />
                  <span>{it.label}</span>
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
    </section>
  );
}
