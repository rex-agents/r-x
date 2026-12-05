// The command bar (⌘K / Ctrl+K): ask the agent for a change, add a block, switch workspace,
// apply a preset, undo. Everything the shell can do, reachable from the keyboard.
//
// It has two modes. Search is one line: type, pick a command. Asking the agent to design is a
// multi-line prompt (Shift+Enter for a new line, Enter to send) with a scope: by default a change
// applies to the workspace on screen; "All workspaces" and "Top bar" have to be asked for.
import { useEffect, useMemo, useRef, useState } from "react";
import { Dialog, Heading as AriaHeading, Modal, ModalOverlay, ToggleButton, ToggleButtonGroup } from "react-aria-components";
import { newConversation, runAgent, useAgentRun } from "../app/agentRun";
import { addWorkspace, getApp, redo, setApp, setAppTheme, setWorkspaceTheme, undo, useApp } from "../app/store";
import { useThreads } from "../app/api";
import { leadOf, sendToLead } from "../blocks/history";
import { Button, List, TextField } from "../ds/components";
import { previewDevice, useDevice } from "../app/device";
import type { ScopeChoice } from "./compose";
import { Icon } from "../ds/icons";
import { THEME_PRESETS } from "../ds/theme";
import { BLOCKS } from "../render/catalog";
import { formatShortcut } from "../ds/sizeModel";
import { LEAD_SHORTCUT, openLead } from "./LeadCorner";

type Command = { id: string; label: string; hint?: string; icon: string; run: () => void };

export function CommandBar({ open, onOpenChange, onOpenBlock, onResetLayout, onSetup }: {
  open: boolean; onOpenChange: (o: boolean) => void;
  onOpenBlock: (block: string) => void; onResetLayout: () => void; onSetup: () => void;
}) {
  const [q, setQ] = useState("");
  const [mode, setMode] = useState<"search" | "ask">("search");
  const [scope, setScope] = useState<ScopeChoice>("auto");
  const workspaces = useApp((s) => s.workspaces);
  const activeName = useApp((s) => (s.workspaces.find((w) => w.id === s.active) ?? s.workspaces[0])?.name);
  const agent = useApp((s) => s.agent);
  const lead = leadOf(useThreads().data);
  const device = useDevice();
  const conversation = useAgentRun().conversation;
  const inputRef = useRef<HTMLDivElement>(null);
  const close = () => { onOpenChange(false); setQ(""); setMode("search"); setScope("auto"); };
  const ask = (text = q) => { if (!text.trim() || !agent) return; close(); runAgent(text.trim(), { scope }); };
  // Switching to Ask keeps what was typed and puts the caret at its end.
  useEffect(() => {
    const el = inputRef.current?.querySelector<HTMLTextAreaElement | HTMLInputElement>("textarea, input");
    if (el) { el.focus(); el.setSelectionRange(el.value.length, el.value.length); }
  }, [mode]);

  const commands = useMemo<Command[]>(() => {
    const list: Command[] = [];
    if (q.trim() && agent) list.push({ id: "ask", label: `Ask the agent: “${q.trim()}”`, hint: activeName ? `changes ${activeName}` : "rebuilds the interface", icon: "sparkle", run: () => runAgent(q.trim()) });
    if (agent) list.push({ id: "ask-mode", label: "Design with the agent: write a longer prompt", hint: "multi-line · Shift+Enter", icon: "sparkle", run: () => setMode("ask") });
    if (agent && conversation) list.push({ id: "design-new", label: "New design conversation", hint: "the agent forgets earlier requests", icon: "plus", run: newConversation });
    if (q.trim()) list.push({ id: "lead", label: `Tell your lead: “${q.trim()}”`, hint: lead ? "it can change your workspace too" : "starts today's lead", icon: "crown", run: () => { sendToLead(q.trim()).catch(() => undefined); onOpenBlock("LeadChat"); } });
    for (const w of workspaces) list.push({ id: "ws:" + w.id, label: `Go to ${w.name}`, hint: "workspace", icon: "layout", run: () => setApp({ active: w.id }) });
    for (const [name, def] of Object.entries(BLOCKS)) {
      if (def.group === "layout") continue;
      list.push({ id: "add:" + name, label: `Add ${name.replace(/([a-z])([A-Z])/g, "$1 $2")}`, hint: def.description.split(".")[0], icon: "plus", run: () => onOpenBlock(name) });
    }
    const activeId = getApp().active ?? getApp().workspaces[0]?.id;
    for (const [id, t] of Object.entries(THEME_PRESETS)) {
      list.push({ id: "theme:" + id, label: `Theme: ${t.name}`, hint: activeName ? `for ${activeName}` : undefined, icon: "palette", run: () => (activeId ? setWorkspaceTheme(activeId, t, true) : setAppTheme(t, true)) });
      list.push({ id: "app-theme:" + id, label: `Theme for the whole app: ${t.name}`, hint: "top bar and every workspace", icon: "palette", run: () => setAppTheme(t, true) });
    }
    list.push({ id: "new-ws", label: "New empty workspace", icon: "plus", run: () => addWorkspace({ name: `Workspace ${getApp().workspaces.length + 1}`, layout: "welcome", panels: { welcome: { title: "Blocks", icon: "grid", spec: { root: "g", elements: { g: { type: "BlockGallery", props: {} } } } as never } } }) });
    list.push({ id: "reset", label: "Reset this workspace's layout", icon: "grid", run: onResetLayout });
    list.push({ id: "undo", label: "Undo the last workspace change", hint: "⌘Z", icon: "undo", run: () => undo() });
    list.push({ id: "redo", label: "Redo", hint: "⇧⌘Z", icon: "redo", run: () => redo() });
    list.push({ id: "history", label: "Workspace history: every version", hint: "timeline", icon: "history", run: () => onOpenBlock("WorkspaceHistory") });
    list.push({ id: "lead-chat", label: "Talk to your lead", hint: "conversation", icon: "crown", run: () => onOpenBlock("LeadChat") });
    list.push({ id: "lead-corner", label: "Open your agent", hint: `${formatShortcut(LEAD_SHORTCUT)} · or push into the bottom-right corner`, icon: "crown", run: () => openLead("key") });
    list.push({ id: "setup", label: "Start over: describe a new setup", icon: "sparkle", run: onSetup });
    for (const [d, name] of [["phone", "phone"], ["tablet", "tablet"], ["desktop", "desktop"], ["tv", "TV"]] as const) {
      if (d !== device.device) list.push({ id: "device:" + d, label: `Preview the ${name} design`, hint: "this screen only", icon: d === "tv" ? "window" : "layout", run: () => previewDevice(d) });
    }
    if (device.preview) list.push({ id: "device:off", label: `Stop previewing (back to this ${device.detected === "tv" ? "TV" : device.detected})`, icon: "close", run: () => previewDevice(null) });
    const words = q.toLowerCase().split(/\s+/).filter(Boolean);
    return words.length ? list.filter((c) => c.id === "ask" || c.id === "lead" || words.every((w) => `${c.label} ${c.hint ?? ""}`.toLowerCase().includes(w))) : list;
  }, [q, workspaces, agent, lead, onOpenBlock, onResetLayout, onSetup, activeName, device, conversation]);

  const runCmd = (id: string) => {
    const c = commands.find((x) => x.id === id);
    if (!c) return;
    if (id === "ask-mode") { c.run(); return; }
    close(); c.run();
  };
  const scopes: { id: ScopeChoice; label: string; help: string }[] = [
    { id: "auto", label: "Auto", help: `Changes ${activeName ?? "this workspace"} unless you ask for all workspaces or the top bar` },
    { id: "workspace", label: "This workspace", help: `Only ${activeName ?? "this workspace"}` },
    { id: "all", label: "All workspaces", help: "Every workspace and the app theme" },
    { id: "bar", label: "Top bar", help: "Only the bar at the top" },
  ];

  return (
    <ModalOverlay className="ds-modal-overlay" isOpen={open} onOpenChange={(o) => (o ? onOpenChange(true) : close())} isDismissable>
      <Modal className="ds-modal">
        <Dialog className="cmd" aria-label="Command bar">
          <AriaHeading slot="title" className="sr-only">Command bar</AriaHeading>
          <div className="cmd-input" ref={inputRef} data-mode={mode}
            onKeyDownCapture={(e) => {
              // Shift+Enter in search starts a multi-line prompt for the agent.
              if (mode === "search" && agent && e.key === "Enter" && e.shiftKey) { e.preventDefault(); setQ((v) => v + "\n"); setMode("ask"); }
            }}>
            {mode === "search" ? (
              <TextField key="search" label="Ask the agent or search commands" hideLabel autoFocus value={q} onChange={setQ}
                placeholder={agent ? "Describe a change, or search commands…" : "Search commands…"}
                onSubmit={() => commands[0] && runCmd(commands[0].id)} />
            ) : (
              <TextField key="ask" label="Describe what the agent should design" hideLabel autoFocus multiline value={q} onChange={setQ}
                placeholder={`Describe the design for ${activeName ?? "this workspace"}… (Shift+Enter for a new line)`}
                onSubmit={() => ask()} />
            )}
          </div>
          {mode === "ask" ? (
            <div className="cmd-ask">
              <ToggleButtonGroup className="cmd-scope" aria-label="What the change applies to" selectionMode="single" disallowEmptySelection
                selectedKeys={[scope]} onSelectionChange={(k) => { const v = [...k][0]; if (v) setScope(v as ScopeChoice); }}>
                {scopes.map((sc) => <ToggleButton key={sc.id} id={sc.id} className="ds-segment" aria-description={sc.help}>{sc.label}</ToggleButton>)}
              </ToggleButtonGroup>
              <p className="ds-help cmd-scope-help">{scopes.find((x) => x.id === scope)?.help}. The interface can also adapt per device: ask for a phone, tablet or TV design.</p>
              <div className="cmd-ask-actions">
                <Button variant="ghost" size="sm" icon="search" onPress={() => setMode("search")}>Search commands</Button>
                <Button variant="primary" size="sm" icon="send" isDisabled={!q.trim()} onPress={() => ask()}>Ask the agent</Button>
              </div>
            </div>
          ) : (
            <div className="cmd-list ds-scroll">
              <List label="Commands" onAction={runCmd} empty="No matching commands"
                items={commands.slice(0, 60).map((c) => ({ id: c.id, textValue: c.label, leading: <Icon name={c.icon} width={18} height={18} />, primary: c.label, secondary: c.hint }))} />
            </div>
          )}
        </Dialog>
      </Modal>
    </ModalOverlay>
  );
}
