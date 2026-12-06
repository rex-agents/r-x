// Starting a thread (catalog NewThread; the MessagesNew sheet). Split out of threads.tsx (which
// re-exports it); stream D owns this file.
//
// Form rows (ds/system.tsx): the project (its manager owns the thread), what it should do, the
// model (opus / sonnet / codex), the guest size, racing sub-agents, and the branch it will get.
// In an overlay frame (a /new sheet) the title is the frame's, the subtitle and the Cancel /
// Start thread ⌘⏎ buttons go to the frame's slots; in a panel they render in place.
//
// What the API takes today is project, prompt and model (createThread). Guest size and race are
// shown and kept but not sent: the server has no field for them yet (INVENTORY.md §3.11).
//
// Slots (catalog.ts): header (the heading and subtitle), actions (Cancel / Start thread: put a
// button that runs your own action there) and footer (under the form). The rows stay this form's.

import { useId, useMemo, useState } from "react";
import { createThread, useOverview, useProjects } from "../app/api";
import { GlyphTile } from "../ds/atoms";
import { Button, Heading, TextBlock } from "../ds/components";
import { FrameActions, FrameSubtitle, useInFrame } from "../ds/overlay";
import { CheckField, FormRow, FormRows, ReadonlyField, SegmentedField, SelectField, TextInput } from "../ds/system";
import { monogram } from "../ds/signalsModel";
import { formatShortcut } from "../ds/sizeModel";
import { useSelectedThread } from "./threadList";
import { closeOverlay } from "../shell/router";
import { useSlot } from "../render/slots";

export const MODELS = [{ value: "opus" }, { value: "sonnet" }, { value: "codex" }];
export const GUEST_SIZES = [
  { value: "small", label: "Small", cpu: 2, mem: 4, cloud: false },
  { value: "medium", label: "Medium", cpu: 4, mem: 8, cloud: false },
  { value: "large", label: "Large", cpu: 8, mem: 16, cloud: true },
];

/** The branch a thread on this prompt would get: feat/ and its first words ("Make the sidebar
 *  rows 66pt…" → "feat/sidebar-rows-66pt"). Pure, so it's tested. */
export function branchFor(prompt: string): string {
  const stop = new Set(["a", "an", "the", "and", "or", "to", "of", "in", "on", "for", "with", "make", "add", "please", "can", "you", "it"]);
  const words = prompt.toLowerCase().replace(/[^a-z0-9\s-]/g, " ").split(/\s+/).filter((w) => w && !stop.has(w)).slice(0, 3);
  return "feat/" + (words.join("-") || "new-thread");
}

export function NewThread({ project: fixedProject }: { project?: string | null }) {
  const projects = useProjects();
  const host = useOverview().data?.host?.name ?? "this host";
  const [, setSel] = useSelectedThread();
  const inFrame = useInFrame();
  const id = useId();
  const options = useMemo(() => (projects.data ?? []).map((p) => ({ value: p.id, label: p.name })), [projects.data]);
  const [project, setProject] = useState<string>(fixedProject ?? "");
  const [prompt, setPrompt] = useState("");
  const [model, setModel] = useState("opus");
  const [guest, setGuest] = useState("medium");
  const [race, setRace] = useState(false);
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<string>();
  const [done, setDone] = useState<string>();
  const picked = project || options[0]?.value || "";
  const go = async () => {
    if (!prompt.trim() || busy) return;
    setBusy(true); setErr(undefined); setDone(undefined);
    try {
      const r = await createThread({ prompt: prompt.trim(), project: picked || undefined, model });
      setPrompt(""); setDone("Started. It shows up in your thread list in a moment.");
      if (r.id) setSel(r.id);
    } catch (e) { setErr((e as Error).message); }
    finally { setBusy(false); }
  };
  const header = useSlot("header"), ownActions = useSlot("actions"), footer = useSlot("footer");
  const guests = GUEST_SIZES.map((g) => ({ value: g.value, label: g.label, detail: `${g.cpu} CPU · ${g.cloud ? "cloud" : host}`, summary: `${g.cpu} CPU · ${g.mem} GB` }));
  const actions = (
    <>
      {inFrame && <Button variant="ghost" onPress={() => closeOverlay()}>Cancel</Button>}
      <Button variant="primary" shape="pill" shortcut="mod+enter" onPress={go} isDisabled={!prompt.trim() || busy}>{busy ? "Starting…" : "Start thread"}<kbd className="sys-btn-kbd" aria-hidden="true">{formatShortcut("mod+enter").replace(/Enter$/, "⏎")}</kbd></Button>
    </>
  );
  return (
    <div className="sys-newthread" style={inFrame ? undefined : { padding: 16 }}>
      {header !== undefined ? header : (<>
        {!inFrame && <Heading level={3}>New thread</Heading>}
        <FrameSubtitle>Starts an agent in its own guest on a new branch.</FrameSubtitle>
      </>)}
      <FormRows label="New thread">
        {!fixedProject && options.length > 0 && (
          <FormRow label="Project">
            <SelectField label="Project" options={options} value={picked} onChange={setProject} chevron={false} note="· manager will own it"
              leading={(o) => <GlyphTile glyph={monogram(o.label)} size={20} variant="manager" />} />
          </FormRow>
        )}
        <FormRow label="What should it do?" htmlFor={`${id}-prompt`} stacked>
          <TextInput id={`${id}-prompt`} multiline value={prompt} onChange={setPrompt} onSubmit={go} placeholder="Describe the task…" />
        </FormRow>
        <FormRow label="Model"><SegmentedField label="Model" options={MODELS} value={model} onChange={setModel} /></FormRow>
        <FormRow label="Guest"><SelectField label="Guest size" options={guests} value={guest} onChange={setGuest} /></FormRow>
        <FormRow label="Race"><CheckField label="2 sub-agents + critic" value={race} onChange={setRace} /></FormRow>
        <FormRow label="Branch"><ReadonlyField>{branchFor(prompt)}</ReadonlyField></FormRow>
      </FormRows>
      {(err || done) && <div style={{ marginTop: 12 }}><TextBlock size="sm" tone={err ? "danger" : "success"}>{err ?? done}</TextBlock></div>}
      {footer}
      <FrameActions>{ownActions !== undefined ? ownActions : actions}</FrameActions>
    </div>
  );
}
