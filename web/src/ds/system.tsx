// The system layer's presentational pieces (INVENTORY.md S5, S7, S9), styled in system.css from
// theme tokens. The catalog blocks that wrap them are blocks/system.tsx.
//
//   <Notification variant="toast" title="SplitView passed at all four breakpoints." status="done"
//     actions={[{ label: "open", key: "o", onPress }]} onDismiss={…} />
//   <KeysHelp groups={[{ title: "Global", keys: [{ keys: "⌘K", label: "palette" }] }]} />
//   <FormRows> <FormRow label="Model"> <SegmentedField …/> </FormRow> … </FormRows>
//
// Notification: what an agent tells you, from the glass corner toast (Lead artboard) to the large
// notification (AgentKit, Workspace). The byline is the lead's dot, or a status shape when the news
// is a thread's. Actions are pill buttons; their keys answer while it shows.
// KeysHelp: the keys overlay (TUIKit 20): groups of mono key caps and labels in two columns.
// Form rows: the NewThread sheet's layout (MessagesNew): a 110px label column, controls on the
// right; a full-width field puts its label above. Phones stack every label above.

import { useEffect, useRef, type KeyboardEvent as ReactKeyboardEvent, type ReactNode } from "react";
import {
  Button as AriaButton, Checkbox, ListBox, ListBoxItem, Popover, Select, SelectValue, ToggleButton, ToggleButtonGroup,
} from "react-aria-components";
import { LeadDot } from "./presence";
import { StatusShape } from "./signals";
import { STATUS_LOOK, type SignalStatus } from "./signalsModel";
import "./motion.css";
import "./system.css";

// ---------- Notification ----------

export type NotificationAction = { label: string; key?: string; primary?: boolean; onPress: () => void };

export type NotificationProps = {
  /** toast: the compact corner card; notification: the large glass card with an 18–20px headline. */
  variant?: "toast" | "notification";
  /** Who says it ("Your agent", a project or thread). */
  from?: string;
  /** When ("Just now"). */
  when?: string;
  title: ReactNode;
  body?: ReactNode;
  /** A thread's status: its shape in the byline (and its word for screen readers). */
  status?: SignalStatus;
  actions?: NotificationAction[];
  /** Pressing the card itself (opens what it's about). */
  onPress?: () => void;
  /** A close button, and esc while focus is in it. */
  onDismiss?: () => void;
  /** Action keys answer from anywhere on the page while it shows (one notification at a time). */
  globalKeys?: boolean;
  /** A workspace's own parts: header (the byline), title, body, actions (the buttons' row) and
   *  accessory (the dismiss button's corner). */
  slots?: { header?: ReactNode; title?: ReactNode; body?: ReactNode; actions?: ReactNode; accessory?: ReactNode };
};

const typing = (t: EventTarget | null) => t instanceof HTMLElement && (t.isContentEditable || /^(INPUT|TEXTAREA|SELECT)$/.test(t.tagName));

export function Notification(p: NotificationProps) {
  const acts = useRef(p.actions ?? []);
  acts.current = p.actions ?? [];
  useEffect(() => {
    if (!p.globalKeys) return;
    const h = (e: KeyboardEvent) => {
      if (e.metaKey || e.ctrlKey || e.altKey || e.defaultPrevented || typing(e.target)) return;
      const a = acts.current.find((x) => x.key && x.key.toLowerCase() === e.key.toLowerCase());
      if (a) { e.preventDefault(); a.onPress(); }
    };
    window.addEventListener("keydown", h);
    return () => window.removeEventListener("keydown", h);
  }, [p.globalKeys]);
  return NotificationCard(p);
}

/** The card itself, with no hooks (so tests can render it); Notification adds the global keys. */
export function NotificationCard({ variant = "notification", from = "Your agent", when, title, body, status, actions = [], onPress, onDismiss, slots }: NotificationProps) {
  return (
    <div className="sys-note m-toast-in" data-variant={variant} role="status" aria-live="polite"
      onKeyDown={(e) => { if (e.key === "Escape" && onDismiss) { e.stopPropagation(); onDismiss(); } }}>
      {onPress && <button type="button" className="sys-note-hit" aria-label={typeof title === "string" ? `Open: ${title}` : "Open"} onClick={onPress} />}
      <div className="sys-note-by">
        {slots?.header !== undefined ? slots.header : (<>
          {status ? <StatusShape status={status} size={12} /> : <LeadDot state="ready" size={8} />}
          <b>{from}</b>
          {when && <span>· {when}</span>}
          {status && <span className="sr-only">, {STATUS_LOOK[status].label}</span>}
        </>)}
      </div>
      <div className="sys-note-title">{slots?.title ?? title}</div>
      {slots?.body !== undefined ? <div className="sys-note-body">{slots.body}</div> : body && <div className="sys-note-body">{body}</div>}
      {slots?.actions !== undefined ? <div className="sys-note-actions">{slots.actions}</div> : actions.length > 0 && (
        <div className="sys-note-actions">
          {actions.map((a, i) => (
            <AriaButton key={i} className="sys-note-action" data-primary={a.primary ?? i === 0 ? true : undefined}
              aria-keyshortcuts={a.key} onPress={a.onPress}>
              {a.key && <kbd aria-hidden="true">{a.key}</kbd>}{a.label}
            </AriaButton>
          ))}
        </div>
      )}
      {slots?.accessory !== undefined ? <span className="sys-note-accessory">{slots.accessory}</span> : onDismiss && (
        <AriaButton className="sys-note-x" aria-label="Dismiss" onPress={onDismiss}>
          <svg width="10" height="10" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2.6" strokeLinecap="round" aria-hidden="true"><path d="M6 6l12 12M18 6L6 18" /></svg>
        </AriaButton>
      )}
    </div>
  );
}

// ---------- KeysHelp ----------

export type KeyGroup = { title: string; keys: { keys: string; label: string }[] };

/** The shell's own keys, for the help overlay when a workspace names none. */
export const DEFAULT_KEY_GROUPS: KeyGroup[] = [
  { title: "Global", keys: [{ keys: "⌘K", label: "palette" }, { keys: "⌘.", label: "your agent" }, { keys: "⌘⇧H", label: "the void" }, { keys: "⌃⌥← →", label: "previous / next workspace" }, { keys: "?", label: "these keys" }] },
  { title: "Decisions", keys: [{ keys: "1–9", label: "answer" }, { keys: "0", label: "decline" }] },
  { title: "Workspace", keys: [{ keys: "⌘Z", label: "undo" }, { keys: "⇧⌘Z", label: "redo" }, { keys: "esc", label: "back / close" }] },
  { title: "Lists", keys: [{ keys: "↑↓", label: "move" }, { keys: "↵", label: "open" }, { keys: "⇥", label: "next field" }] },
];

export function KeysHelp({ groups = DEFAULT_KEY_GROUPS, title = "Keys", header, group }: {
  groups?: KeyGroup[]; title?: string;
  /** Above the groups, the width of the whole box. */
  header?: ReactNode;
  /** Each group's content, in its column. */
  group?: (g: KeyGroup, i: number) => ReactNode;
}) {
  return (
    <section className="sys-help" aria-label={title}>
      {header !== undefined && <div className="sys-help-header">{header}</div>}
      {groups.map((g, gi) => (
        <div key={g.title} className="sys-help-group">
          {group ? group(g, gi) : (<>
            <h3 className="sys-help-title">{g.title}</h3>
            <dl>
              {g.keys.map((k, i) => <div key={i}><dt><kbd>{k.keys}</kbd></dt><dd>{k.label}</dd></div>)}
            </dl>
          </>)}
        </div>
      ))}
    </section>
  );
}

// ---------- Form rows ----------

export function FormRows({ children, label }: { children: ReactNode; label?: string }) {
  return <div className="sys-form" role="group" aria-label={label}>{children}</div>;
}

/** One labelled row; `stacked` puts the label above (a textarea, a long field). */
export function FormRow({ label, htmlFor, stacked, children, labelSlot }: {
  label: string; htmlFor?: string; stacked?: boolean; children: ReactNode;
  /** A workspace's own label cell (the control keeps its label for screen readers). */
  labelSlot?: ReactNode;
}) {
  return (
    <div className="sys-row" data-stacked={stacked || undefined}>
      {labelSlot !== undefined ? <span className="sys-row-label">{labelSlot}</span>
        : htmlFor ? <label className="sys-row-label" htmlFor={htmlFor}>{label}</label> : <span className="sys-row-label">{label}</span>}
      <div className="sys-row-control">{children}</div>
    </div>
  );
}

export type FieldOption = { value: string; label?: string; detail?: string; /** What the closed select shows after the label (default: detail). */ summary?: string };

/** A segmented control: the selected segment is a raised pill on the surface-2 track. */
export function SegmentedField({ label, options, value, onChange }: { label: string; options: FieldOption[]; value?: string; onChange: (v: string) => void }) {
  return (
    <ToggleButtonGroup className="sys-seg" aria-label={label} selectionMode="single" disallowEmptySelection
      selectedKeys={value ? [value] : []} onSelectionChange={(k) => { const v = [...k][0]; if (v !== undefined) onChange(String(v)); }}>
      {options.map((o) => <ToggleButton key={o.value} id={o.value} className="sys-seg-item">{o.label ?? o.value}</ToggleButton>)}
    </ToggleButtonGroup>
  );
}

/** A popover portals to the page's root, out of the themed area its trigger sits in (a workspace's
 *  ThemedArea or an overlay carry their theme as inline custom properties). Copy the nearest
 *  ones onto the popover so it paints in the same theme. */
export function inheritTheme(pop: HTMLElement | null, from: HTMLElement | null) {
  if (!pop || !from) return;
  for (let el: HTMLElement | null = from; el; el = el.parentElement) {
    const s = el.style;
    if (!s || !s.getPropertyValue("--bg")) continue;
    for (let i = 0; i < s.length; i++) { const k = s[i]; if (k.startsWith("--")) pop.style.setProperty(k, s.getPropertyValue(k)); }
    pop.setAttribute("data-mode", el.getAttribute("data-mode") ?? "");
    return;
  }
}

/** A dropdown that opens a popover list: check, label, mono detail (MessagesNew's guest picker). */
export function SelectField({ label, options, value, onChange, defaultOpen, leading, note, chevron = true }: {
  label: string; options: FieldOption[]; value?: string; onChange: (v: string) => void; defaultOpen?: boolean;
  /** Drawn before the value (a project's glyph tile). */
  leading?: (o: FieldOption) => ReactNode;
  /** Muted words after the value ("· manager will own it"); the value's detail otherwise. */
  note?: string;
  chevron?: boolean;
}) {
  const trigger = useRef<HTMLButtonElement>(null);
  return (
    <Select className="sys-select" aria-label={label} selectedKey={value ?? null} onSelectionChange={(k) => k !== null && onChange(String(k))} defaultOpen={defaultOpen}>
      <AriaButton ref={trigger} className="sys-select-button" data-plain={!chevron || undefined}>
        <SelectValue className="sys-select-value">
          {() => {
            const o = options.find((x) => x.value === value);
            if (!o) return "Choose…";
            if (note !== undefined || leading) return <>{leading?.(o)}<span>{o.label ?? o.value}</span>{note && <span className="sys-select-note">{note}</span>}</>;
            return [o.label ?? o.value, o.summary ?? o.detail].filter(Boolean).join(" · ");
          }}
        </SelectValue>
        {chevron && <svg width="12" height="12" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2.2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true"><path d="m6 9 6 6 6-6" /></svg>}
      </AriaButton>
      <Popover className="sys-pop" placement="bottom start" offset={6} ref={(el) => inheritTheme(el, trigger.current)}>
        <ListBox className="sys-pop-list">
          {options.map((o) => (
            <ListBoxItem key={o.value} id={o.value} textValue={o.label ?? o.value} className="sys-pop-item">
              {({ isSelected }) => (
                <>
                  <span className="sys-pop-check" aria-hidden="true">{isSelected && <svg width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2.6" strokeLinecap="round" strokeLinejoin="round"><path d="M5 12.5 10 17 19 7" /></svg>}</span>
                  <span className="sys-pop-label">{o.label ?? o.value}</span>
                  {o.detail && <span className="sys-pop-detail">{o.detail}</span>}
                </>
              )}
            </ListBoxItem>
          ))}
        </ListBox>
      </Popover>
    </Select>
  );
}

/** A checkbox with its label to the right ("2 sub-agents + critic"). */
export function CheckField({ label, value, onChange }: { label: string; value: boolean; onChange: (v: boolean) => void }) {
  return (
    <Checkbox className="sys-check" isSelected={value} onChange={onChange}>
      <span className="sys-check-box" aria-hidden="true">
        <svg width="12" height="12" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="3" strokeLinecap="round" strokeLinejoin="round"><path d="M5 12.5 10 17 19 7" /></svg>
      </span>
      {label}
    </Checkbox>
  );
}

/** A value you can't edit, in mono ("feat/tv-sidebar-rows"). */
export function ReadonlyField({ children }: { children: ReactNode }) {
  return <span className="sys-readonly">{children}</span>;
}

/** A labelled text input or textarea in the form's style. */
export function TextInput({ id, value, onChange, placeholder, multiline, onSubmit, label }: {
  id?: string; value: string; onChange: (v: string) => void; placeholder?: string; multiline?: boolean; onSubmit?: () => void; label?: string;
}) {
  const onKeyDown = (e: ReactKeyboardEvent) => { if (e.key === "Enter" && (e.metaKey || e.ctrlKey) && onSubmit) { e.preventDefault(); onSubmit(); } };
  return multiline
    ? <textarea id={id} aria-label={label} className="sys-input" data-multiline="" rows={3} value={value} placeholder={placeholder} onChange={(e) => onChange(e.target.value)} onKeyDown={onKeyDown} />
    : <input id={id} aria-label={label} className="sys-input" value={value} placeholder={placeholder} onChange={(e) => onChange(e.target.value)} onKeyDown={onKeyDown} />;
}

