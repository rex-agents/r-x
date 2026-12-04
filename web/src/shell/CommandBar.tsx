// The command bar (⌘K / Ctrl+K): ask the agent for a change, add a block, switch workspace,
// apply a preset, undo. Everything the shell can do, reachable from the keyboard.
import { useMemo, useState } from "react";
import { Dialog, Heading as AriaHeading, Modal, ModalOverlay } from "react-aria-components";
import { runAgent } from "../app/agentRun";
import { addWorkspace, getApp, redo, setApp, setTheme, undo, useApp } from "../app/store";
import { useThreads } from "../app/api";
import { leadOf, sendToLead } from "../blocks/history";
import { List, TextField } from "../ds/components";
import { Icon } from "../ds/icons";
import { THEME_PRESETS } from "../ds/theme";
import { BLOCKS } from "../render/catalog";

type Command = { id: string; label: string; hint?: string; icon: string; run: () => void };

export function CommandBar({ open, onOpenChange, onOpenBlock, onResetLayout, onSetup }: {
  open: boolean; onOpenChange: (o: boolean) => void;
  onOpenBlock: (block: string) => void; onResetLayout: () => void; onSetup: () => void;
}) {
  const [q, setQ] = useState("");
  const workspaces = useApp((s) => s.workspaces);
  const agent = useApp((s) => s.agent);
  const lead = leadOf(useThreads().data);
  const close = () => { onOpenChange(false); setQ(""); };

  const commands = useMemo<Command[]>(() => {
    const list: Command[] = [];
    if (q.trim() && agent) list.push({ id: "ask", label: `Ask the agent: “${q.trim()}”`, hint: "rebuilds the interface", icon: "sparkle", run: () => runAgent(q.trim()) });
    if (q.trim()) list.push({ id: "lead", label: `Tell your lead: “${q.trim()}”`, hint: lead ? "it can change your workspace too" : "starts today's lead", icon: "crown", run: () => { sendToLead(q.trim()).catch(() => undefined); onOpenBlock("LeadChat"); } });
    for (const w of workspaces) list.push({ id: "ws:" + w.id, label: `Go to ${w.name}`, hint: "workspace", icon: "layout", run: () => setApp({ active: w.id }) });
    for (const [name, def] of Object.entries(BLOCKS)) {
      if (def.group === "layout") continue;
      list.push({ id: "add:" + name, label: `Add ${name.replace(/([a-z])([A-Z])/g, "$1 $2")}`, hint: def.description.split(".")[0], icon: "plus", run: () => onOpenBlock(name) });
    }
    for (const [id, t] of Object.entries(THEME_PRESETS)) list.push({ id: "theme:" + id, label: `Theme: ${t.name}`, icon: "palette", run: () => setTheme(t, true) });
    list.push({ id: "new-ws", label: "New empty workspace", icon: "plus", run: () => addWorkspace({ name: `Workspace ${getApp().workspaces.length + 1}`, layout: "welcome", panels: { welcome: { title: "Blocks", icon: "grid", spec: { root: "g", elements: { g: { type: "BlockGallery", props: {} } } } as never } } }) });
    list.push({ id: "reset", label: "Reset this workspace's layout", icon: "grid", run: onResetLayout });
    list.push({ id: "undo", label: "Undo the last workspace change", hint: "⌘Z", icon: "undo", run: () => undo() });
    list.push({ id: "redo", label: "Redo", hint: "⇧⌘Z", icon: "redo", run: () => redo() });
    list.push({ id: "history", label: "Workspace history: every version", hint: "timeline", icon: "history", run: () => onOpenBlock("WorkspaceHistory") });
    list.push({ id: "lead-chat", label: "Talk to your lead", hint: "conversation", icon: "crown", run: () => onOpenBlock("LeadChat") });
    list.push({ id: "setup", label: "Start over: describe a new setup", icon: "sparkle", run: onSetup });
    const words = q.toLowerCase().split(/\s+/).filter(Boolean);
    return words.length ? list.filter((c) => c.id === "ask" || c.id === "lead" || words.every((w) => `${c.label} ${c.hint ?? ""}`.toLowerCase().includes(w))) : list;
  }, [q, workspaces, agent, lead, onOpenBlock, onResetLayout, onSetup]);

  const runCmd = (id: string) => { const c = commands.find((x) => x.id === id); if (c) { close(); c.run(); } };

  return (
    <ModalOverlay className="ds-modal-overlay" isOpen={open} onOpenChange={(o) => (o ? onOpenChange(true) : close())} isDismissable>
      <Modal className="ds-modal">
        <Dialog className="cmd" aria-label="Command bar">
          <AriaHeading slot="title" className="sr-only">Command bar</AriaHeading>
          <div className="cmd-input">
            <TextField label="Ask the agent or search commands" hideLabel autoFocus value={q} onChange={setQ}
              placeholder={agent ? "Describe a change, or search commands…" : "Search commands…"}
              onSubmit={() => commands[0] && runCmd(commands[0].id)} />
          </div>
          <div className="cmd-list ds-scroll">
            <List label="Commands" onAction={runCmd} empty="No matching commands"
              items={commands.slice(0, 60).map((c) => ({ id: c.id, textValue: c.label, leading: <Icon name={c.icon} width={18} height={18} />, primary: c.label, secondary: c.hint }))} />
          </div>
        </Dialog>
      </Modal>
    </ModalOverlay>
  );
}
