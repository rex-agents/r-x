// The system catalog blocks (src/render/catalogSystem.ts) over their ds components: Backdrop
// (ds/backdrop.tsx), Notification, Help and Form (ds/system.tsx), PresenceStack, SourceChip and
// AgentCursor (ds/presence.tsx). Live where a prop is left out: the Backdrop's glyphs are your
// workspaces', a PresenceStack's lead state and helpers come from the threads.
//
// Slots (render/slots.tsx): a Notification's header, title, body, actions and accessory; Help's
// header and a group template ($item = the group: {title, keys}); Form's header, an item template
// for each field's label cell ($item = the field, with value its current value) and its actions
// and footer. Unfilled slots draw the defaults.

import { useEffect, useId, useState, type ReactNode } from "react";
import { useActions, useStateBinding } from "@json-render/react";
import { useThreads } from "../app/api";
import { useApp } from "../app/store";
import { Backdrop, type BackdropKind, type BackdropTone } from "../ds/backdrop";
import { Button, Heading } from "../ds/components";
import { FrameActions, useInFrame } from "../ds/overlay";
import { AgentCursor, PresenceStack, SourceChip, type PresenceState } from "../ds/presence";
import { CheckField, FormRow, FormRows, KeysHelp, Notification, ReadonlyField, SegmentedField, SelectField, TextInput, type KeyGroup } from "../ds/system";
import type { SignalStatus } from "../ds/signalsModel";
import { formatShortcut } from "../ds/sizeModel";
import { glyphOf } from "../shell/homeModel";
import { closeOverlay } from "../shell/router";
import { leadOf } from "./history";
import { useSlot, useTemplate, type Template } from "../render/slots";

type Binding = { action: string; params?: Record<string, unknown> };
type Ctx = { props: Record<string, unknown>; emit: (e: string) => void };
const u = <T,>(v: T | null | undefined): T | undefined => (v === null ? undefined : v);

export function BackdropBlock({ props }: Ctx) {
  const workspaces = useApp((s) => s.workspaces);
  const glyphs = u(props.glyphs as string[] | undefined) ?? workspaces.map((w) => glyphOf(w.name));
  return <Backdrop kind={u(props.kind as BackdropKind | undefined)} tone={u(props.tone as BackdropTone | undefined)} glyphs={glyphs} />;
}

export function NotificationBlock({ props, emit }: Ctx) {
  const { execute } = useActions();
  const [gone, setGone] = useState(false);
  const variant = u(props.variant as "toast" | "notification" | undefined);
  const ttl = u(props.ttl as number | undefined) ?? (variant === "toast" ? 6 : 0);
  useEffect(() => { if (!ttl) return; const t = setTimeout(() => setGone(true), ttl * 1000); return () => clearTimeout(t); }, [ttl]);
  const slots = { header: useSlot("header"), title: useSlot("title"), body: useSlot("body"), actions: useSlot("actions"), accessory: useSlot("accessory") };
  if (gone) return null;
  const actions = ((props.actions as { label: string; key?: string | null; action?: Binding | null }[] | undefined) ?? []).map((a) => ({
    label: a.label, key: u(a.key),
    onPress: () => { if (a.action) void execute(a.action as Parameters<typeof execute>[0]); emit("action"); },
  }));
  return (
    <Notification variant={variant} from={u(props.from as string | undefined)} when={u(props.when as string | undefined)}
      title={String(props.title ?? "")} body={u(props.body as string | undefined)} status={u(props.status as SignalStatus | undefined)}
      actions={actions} globalKeys={actions.some((a) => a.key)} onDismiss={() => { setGone(true); emit("dismiss"); }}
      slots={Object.values(slots).some((v) => v !== undefined) ? slots : undefined} />
  );
}

export function HelpBlock({ props }: Ctx) {
  const tpl = useTemplate("group");
  return <KeysHelp title={u(props.title as string | undefined)} groups={u(props.groups as KeyGroup[] | undefined)}
    header={useSlot("header")} group={tpl ? (g, i) => tpl(g, i) : undefined} />;
}

type FieldDef = {
  label: string; kind: "text" | "textarea" | "segmented" | "select" | "toggle" | "readonly"; bind?: string | null;
  options?: { value: string; label?: string | null; detail?: string | null }[] | null; placeholder?: string | null; value?: string | null; detail?: string | null;
};

/** One row, its value in state at `bind` (or its own when unbound). `label` is the item template
 *  drawn for it: the row's label cell, the field (with its current value) as $item. */
function Field({ f, onSubmit, index, label: tpl }: { f: FieldDef; onSubmit: () => void; index: number; label?: Template }) {
  const id = useId();
  const path = u(f.bind) ?? `/ui/form/${id.replace(/[^A-Za-z0-9]/g, "")}`;
  const [bound, setBound] = useStateBinding<unknown>(path);
  const init = f.kind === "toggle" ? f.value === "true" : f.value ?? (f.kind === "segmented" || f.kind === "select" ? f.options?.[0]?.value : "") ?? "";
  const value = bound ?? init;
  const options = (f.options ?? []).map((o) => ({ value: o.value, label: u(o.label), detail: u(o.detail) }));
  const set = (v: unknown) => setBound(v);
  const ls: ReactNode = tpl ? tpl({ ...f, value }, index) : undefined;
  switch (f.kind) {
    case "textarea":
      // With its own label cell the textarea names itself.
      return <FormRow label={f.label} htmlFor={id} stacked labelSlot={ls}><TextInput id={id} multiline value={String(value)} onChange={set} onSubmit={onSubmit} placeholder={u(f.placeholder)} label={tpl ? f.label : undefined} /></FormRow>;
    case "segmented":
      return <FormRow label={f.label} labelSlot={ls}><SegmentedField label={f.label} options={options} value={String(value)} onChange={set} /></FormRow>;
    case "select":
      return <FormRow label={f.label} labelSlot={ls}><SelectField label={f.label} options={options} value={String(value)} onChange={set} />{f.detail && <span className="sys-select-note">{f.detail}</span>}</FormRow>;
    case "toggle":
      return <FormRow label={f.label} labelSlot={ls}><CheckField label={u(f.detail) ?? f.label} value={value === true} onChange={set} /></FormRow>;
    case "readonly":
      return <FormRow label={f.label} labelSlot={ls}><ReadonlyField>{f.value ?? ""}</ReadonlyField></FormRow>;
    default:
      return <FormRow label={f.label} htmlFor={id} labelSlot={ls}><TextInput id={id} value={String(value)} onChange={set} onSubmit={onSubmit} placeholder={u(f.placeholder)} label={f.label} />{f.detail && <span className="sys-select-note">{f.detail}</span>}</FormRow>;
  }
}

export function FormBlock({ props, emit }: Ctx) {
  const { execute } = useActions();
  const inFrame = useInFrame();
  const fields = (props.fields as FieldDef[] | undefined) ?? [];
  const submit = u(props.submit as { label: string; action?: Binding | null } | undefined);
  const cancel = u(props.cancel as string | undefined);
  const title = u(props.title as string | undefined);
  const go = () => { if (submit?.action) void execute(submit.action as Parameters<typeof execute>[0]); emit("submit"); };
  const header = useSlot("header"), actions = useSlot("actions"), footer = useSlot("footer");
  const item = useTemplate("item");
  return (
    <div>
      {header !== undefined ? header : title && !inFrame && <Heading level={3}>{title}</Heading>}
      <FormRows label={title ?? "Form"}>{fields.map((f, i) => <Field key={i} f={f} onSubmit={go} index={i} label={item} />)}</FormRows>
      {actions !== undefined ? <FrameActions>{actions}</FrameActions> : (submit || cancel) && (
        <FrameActions>
          {cancel && <Button variant="ghost" onPress={() => { emit("cancel"); if (inFrame) closeOverlay(); }}>{cancel}</Button>}
          {submit && <Button variant="primary" shape="pill" shortcut="mod+enter" onPress={go}>{submit.label}<kbd className="sys-btn-kbd" aria-hidden="true">{formatShortcut("mod+enter").replace(/Enter$/, "⏎")}</kbd></Button>}
        </FrameActions>
      )}
      {footer}
    </div>
  );
}

export function PresenceStackBlock({ props }: Ctx) {
  const threads = useThreads().data;
  const lead = leadOf(threads);
  const working = (threads ?? []).filter((t) => !t.archived && t.kind !== "lead" && (t.status === "running" || t.status === "working"));
  const live: PresenceState = !lead ? "asleep" : lead.status === "running" || lead.status === "working" ? "working" : "ready";
  return <PresenceStack state={u(props.state as PresenceState | undefined) ?? live}
    helpers={u(props.helpers as string[] | undefined) ?? working.slice(0, 3).map((t) => t.title ?? t.id)} you={u(props.you as string | undefined)} />;
}

export function SourceChipBlock({ props }: Ctx) {
  const chip = <SourceChip kind={props.kind as "folder" | "file" | "service"} health={u(props.health as "ok" | "needs" | "off" | undefined)}>{String(props.label ?? "")}</SourceChip>;
  const href = u(props.href as string | undefined);
  return href ? <a className="atom-chip-link" href={href} target={/^https?:/.test(href) ? "_blank" : undefined} rel="noopener noreferrer">{chip}</a> : chip;
}

export function AgentCursorBlock({ props }: Ctx) {
  // The cursor is zero-size (it points at where it sits); give its tag room in a block.
  return <span style={{ display: "inline-block", position: "relative", minWidth: 140, height: 46 }}><AgentCursor kind={u(props.kind as "lead" | "helper" | "you" | undefined)} label={String(props.label ?? "")} /></span>;
}
