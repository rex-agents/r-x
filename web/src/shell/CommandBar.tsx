// The palette (⌘K / Ctrl+K; INVENTORY.md S3, the Lead artboard's palette): the lead's way to jump
// anywhere or ask anything, over a blurred scrim. One line: "Ask your agent, or jump anywhere…".
// Sections (paletteModel.ts): ask your agent (the lead) or design (the composer), from your
// sources, your agent's last message, go to (the void and every workspace), needs you, and the
// shell's commands (add a block, themes, undo, devices…). ↑↓ move, ↵ asks or opens, ⌃↵ always
// asks the lead, esc closes. Shift+Enter turns the line into a multi-line design prompt with a
// scope (this workspace, all, the top bar), as before.
//
// It also owns two global keys: ⌘⇧H goes to the void, and ? (when not typing) shows the keys.

import { useEffect, useId, useMemo, useRef, useState } from "react";
import { Dialog, Heading as AriaHeading, Modal, ModalOverlay, ToggleButton, ToggleButtonGroup } from "react-aria-components";
import { newConversation, runAgent, useAgentRun } from "../app/agentRun";
import { addWorkspace, getApp, redo, setApp, setAppTheme, setWorkspaceTheme, undo, uiState, useApp } from "../app/store";
import { useConversation, useOverview, useProjects, useThreads } from "../app/api";
import { leadOf, sendToLead } from "../blocks/history";
import { Button, TextField } from "../ds/components";
import { GlyphTile } from "../ds/atoms";
import { LeadDot } from "../ds/presence";
import { StatusShape } from "../ds/signals";
import { OverlayFrame } from "../ds/overlay";
import { KeysHelp } from "../ds/system";
import { previewDevice, useDevice } from "../app/device";
import type { ScopeChoice } from "./compose";
import { Icon } from "../ds/icons";
import { THEME_PRESETS } from "../ds/theme";
import { BLOCKS } from "../render/catalog";
import { formatShortcut } from "../ds/sizeModel";
import { LEAD_SHORTCUT, openLead } from "./LeadCorner";
import { showHome } from "./homeState";
import { glyphOf } from "./homeModel";
import { needsOf, type LeadThread } from "./leadModel";
import { moveActive, paletteRows, paletteSections, type PaletteRow } from "./paletteModel";
import { useSystemTheme } from "./systemTheme";
import "./palette.css";
import { plainText } from "../blocks/md";

type Command = { id: string; label: string; hint?: string; icon: string; run: () => void };
export const VOID_SHORTCUT = "mod+shift+h";

const typingIn = (t: EventTarget | null) => t instanceof HTMLElement && (t.isContentEditable || /^(INPUT|TEXTAREA|SELECT)$/.test(t.tagName) || !!t.closest(".cm-editor, .xterm"));

export function CommandBar({ open, onOpenChange, onOpenBlock, onResetLayout, onSetup }: {
  open: boolean; onOpenChange: (o: boolean) => void;
  onOpenBlock: (block: string) => void; onResetLayout: () => void; onSetup: () => void;
}) {
  const [q, setQ] = useState("");
  const [mode, setMode] = useState<"search" | "ask">("search");
  const [scope, setScope] = useState<ScopeChoice>("auto");
  const [active, setActive] = useState(0);
  const [help, setHelp] = useState(false);
  const workspaces = useApp((s) => s.workspaces);
  const activeId = useApp((s) => (s.workspaces.find((w) => w.id === s.active) ?? s.workspaces[0])?.id);
  const activeName = workspaces.find((w) => w.id === activeId)?.name;
  const agent = useApp((s) => s.agent);
  const threads = useThreads().data;
  const lead = leadOf(threads);
  const projects = useProjects().data;
  const host = useOverview().data?.host.name;
  const { items } = useConversation(open ? lead?.id : undefined);
  const lastWord = [...items].reverse().find((i) => i.kind === "assistant") as { text: string; ts: number } | undefined;
  const device = useDevice();
  const conversation = useAgentRun().conversation;
  const inputRef = useRef<HTMLDivElement>(null);
  const listRef = useRef<HTMLDivElement>(null);
  const ids = useId();
  const system = useSystemTheme();
  const close = () => { onOpenChange(false); setQ(""); setMode("search"); setScope("auto"); setActive(0); };

  // ⌘⇧H: the void. ?: the keys. (⌘K itself is App's.)
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      const mod = e.metaKey || e.ctrlKey;
      if (mod && e.shiftKey && e.key.toLowerCase() === "h") { e.preventDefault(); onOpenChange(false); showHome(true); return; }
      if (e.key === "?" && !mod && !e.altKey && !typingIn(e.target) && !e.defaultPrevented) { e.preventDefault(); setHelp(true); }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [onOpenChange]);

  // Switching to Ask keeps what was typed and puts the caret at its end.
  useEffect(() => {
    const el = inputRef.current?.querySelector<HTMLTextAreaElement | HTMLInputElement>("textarea, input");
    if (el) { el.focus(); el.setSelectionRange(el.value.length, el.value.length); }
  }, [mode]);

  const commands = useMemo<Command[]>(() => {
    const list: Command[] = [];
    if (agent) list.push({ id: "ask-mode", label: "Design with the agent: write a longer prompt", hint: "multi-line · Shift+Enter", icon: "sparkle", run: () => setMode("ask") });
    if (agent && conversation) list.push({ id: "design-new", label: "New design conversation", hint: "the agent forgets earlier requests", icon: "plus", run: newConversation });
    for (const [name, def] of Object.entries(BLOCKS)) {
      if (def.group === "layout") continue;
      list.push({ id: "add:" + name, label: `Add ${name.replace(/([a-z])([A-Z])/g, "$1 $2")}`, hint: def.description.split(".")[0], icon: "plus", run: () => onOpenBlock(name) });
    }
    for (const [id, t] of Object.entries(THEME_PRESETS)) {
      list.push({ id: "theme:" + id, label: `Theme: ${t.name}`, hint: activeName ? `for ${activeName}` : undefined, icon: "palette", run: () => (activeId ? setWorkspaceTheme(activeId, t, true) : setAppTheme(t, true)) });
      list.push({ id: "app-theme:" + id, label: `Theme for the whole app: ${t.name}`, hint: "top bar and every workspace", icon: "palette", run: () => setAppTheme(t, true) });
    }
    list.push({ id: "new-ws", label: "New empty workspace", icon: "plus", run: () => addWorkspace({ name: `Workspace ${getApp().workspaces.length + 1}`, layout: "welcome", panels: { welcome: { title: "Blocks", icon: "grid", spec: { root: "g", elements: { g: { type: "BlockGallery", props: {} } } } as never } } }) });
    list.push({ id: "reset", label: "Reset this workspace's layout", icon: "grid", run: onResetLayout });
    list.push({ id: "undo", label: "Undo the last workspace change", hint: "⌘Z", icon: "undo", run: () => undo() });
    list.push({ id: "redo", label: "Redo", hint: "⇧⌘Z", icon: "redo", run: () => redo() });
    list.push({ id: "history", label: "Workspace history: every version", hint: "timeline", icon: "history", run: () => onOpenBlock("WorkspaceHistory") });
    list.push({ id: "theme-studio", label: "Theme studio: this workspace's look", hint: "colors, type, shape", icon: "palette", run: () => onOpenBlock("ThemeStudio") });
    list.push({ id: "lead-chat", label: "Talk to your lead", hint: "conversation", icon: "crown", run: () => onOpenBlock("LeadChat") });
    list.push({ id: "lead-corner", label: "Open your agent", hint: `${formatShortcut(LEAD_SHORTCUT)} · or push into the bottom-right corner`, icon: "crown", run: () => openLead("key") });
    list.push({ id: "keys", label: "Keyboard shortcuts", hint: "?", icon: "key", run: () => setHelp(true) });
    list.push({ id: "setup", label: "Start over: describe a new setup", icon: "sparkle", run: onSetup });
    for (const [d, name] of [["phone", "phone"], ["tablet", "tablet"], ["desktop", "desktop"], ["tv", "TV"]] as const) {
      if (d !== device.device) list.push({ id: "device:" + d, label: `Preview the ${name} design`, hint: "this screen only", icon: d === "tv" ? "window" : "layout", run: () => previewDevice(d) });
    }
    if (device.preview) list.push({ id: "device:off", label: `Stop previewing (back to this ${device.detected === "tv" ? "TV" : device.detected})`, icon: "close", run: () => previewDevice(null) });
    return list;
  }, [agent, onOpenBlock, onResetLayout, onSetup, activeName, activeId, device, conversation]);

  const needs = useMemo(() => {
    const n = needsOf(threads as LeadThread[] | undefined, Date.now());
    const names = Object.fromEntries((projects ?? []).map((p) => [p.id, p.name]));
    const where = (t: LeadThread) => [t.project ? names[t.project] ?? t.project : "", t.title].filter(Boolean).join(" · ");
    return [
      ...n.waiting.map((t) => ({ id: t.id, title: (t.decision?.question ?? t.title ?? "A decision").replace(/\?*$/, "?"), sub: where(t), status: "waiting" as const })),
      ...n.failed.map((t) => ({ id: t.id, title: t.title ?? "A thread", sub: [t.project ? names[t.project] ?? t.project : "", "failed"].filter(Boolean).join(" · "), status: "failed" as const })),
    ];
  }, [threads, projects]);

  const sections = useMemo(() => paletteSections({
    query: q, canAsk: true, canDesign: !!agent, here: activeId, voidKey: formatShortcut(VOID_SHORTCUT),
    workspaces: workspaces.map((w) => ({ id: w.id, name: w.name, glyph: glyphOf(w.name), sub: Object.values(w.panels).map((p) => p.title).filter((t) => t && t !== w.name).slice(0, 3).join(" · ") || undefined })),
    needs, sources: (projects ?? []).map((p) => ({ id: p.id, name: p.name, where: p.repo })),
    commands: commands.map((c) => ({ id: c.id, label: c.label, hint: c.hint, icon: c.icon })),
  }), [q, agent, activeId, workspaces, needs, projects, commands]);
  const rows = paletteRows(sections);
  const act = Math.min(active, Math.max(0, rows.length - 1));
  useEffect(() => { setActive(0); }, [q]);
  useEffect(() => { document.getElementById(`${ids}-r${act}`)?.scrollIntoView({ block: "nearest" }); }, [act, ids]);

  const askLead = (text: string) => { if (!text.trim()) return; close(); sendToLead(text.trim()).then(() => openLead("key")).catch(() => undefined); };
  const design = (text = q) => { if (!text.trim() || !agent) return; close(); runAgent(text.trim(), { scope }); };
  const run = (r: PaletteRow | undefined) => {
    if (!r) return;
    if (r.kind === "command") {
      const c = commands.find((x) => "cmd:" + x.id === r.id);
      if (!c) return;
      if (c.id === "ask-mode") { c.run(); return; }
      close(); c.run(); return;
    }
    if (r.kind === "ask") { askLead(q); return; }
    if (r.kind === "design") { design(); return; }
    close();
    if (r.kind === "void") showHome(true);
    else if (r.kind === "workspace") { setApp({ active: r.id.slice(3) }); showHome(false); }
    else if (r.kind === "needs") { uiState.set("/selection/thread", r.id.slice(5)); showHome(false); if (r.status === "waiting") openLead("key"); }
    else if (r.kind === "source") { uiState.set("/selection/project", r.id.slice(4)); showHome(false); }
  };

  const scopes: { id: ScopeChoice; label: string; help: string }[] = [
    { id: "auto", label: "Auto", help: `Changes ${activeName ?? "this workspace"} unless you ask for all workspaces or the top bar` },
    { id: "workspace", label: "This workspace", help: `Only ${activeName ?? "this workspace"}` },
    { id: "all", label: "All workspaces", help: "Every workspace and the app theme" },
    { id: "bar", label: "Top bar", help: "Only the bar at the top" },
  ];

  let n = -1;
  return (
    <>
      <ModalOverlay className="ov-scrim pal-scrim" isOpen={open} onOpenChange={(o) => (o ? onOpenChange(true) : close())} isDismissable>
        <Modal className="pal" style={system.style} data-mode="dark">
          <Dialog className="pal-dialog" aria-label="Your agent: ask or jump anywhere">
            <AriaHeading slot="title" className="sr-only">Ask your agent, or jump anywhere</AriaHeading>
            <div className="pal-head" ref={inputRef} data-mode={mode}
              onKeyDownCapture={(e) => {
                if (mode !== "search") return;
                if (e.key === "ArrowDown" || e.key === "ArrowUp") { e.preventDefault(); setActive(moveActive(act, e.key === "ArrowDown" ? 1 : -1, rows.length)); return; }
                if (e.key === "Enter" && e.ctrlKey) { e.preventDefault(); askLead(q); return; }
                // Shift+Enter starts a multi-line prompt for the composer.
                if (e.key === "Enter" && e.shiftKey && agent) { e.preventDefault(); setQ((v) => v + "\n"); setMode("ask"); }
              }}>
              <LeadDot state={q ? "listening" : "ready"} size={12} />
              {mode === "search" ? (
                <TextField key="search" label="Ask your agent, or jump anywhere" hideLabel autoFocus value={q} onChange={setQ}
                  placeholder="Ask your agent, or jump anywhere…" onSubmit={() => run(rows[act])} />
              ) : (
                <TextField key="ask" label="Describe what the agent should design" hideLabel autoFocus multiline value={q} onChange={setQ}
                  placeholder={`Describe the design for ${activeName ?? "this workspace"}… (Shift+Enter for a new line)`} onSubmit={() => design()} />
              )}
              <button type="button" className="pal-esc" onClick={close}>esc</button>
            </div>
            {mode === "ask" ? (
              <div className="pal-ask">
                <ToggleButtonGroup className="cmd-scope" aria-label="What the change applies to" selectionMode="single" disallowEmptySelection
                  selectedKeys={[scope]} onSelectionChange={(k) => { const v = [...k][0]; if (v) setScope(v as ScopeChoice); }}>
                  {scopes.map((sc) => <ToggleButton key={sc.id} id={sc.id} className="ds-segment" aria-description={sc.help}>{sc.label}</ToggleButton>)}
                </ToggleButtonGroup>
                <p className="ds-help cmd-scope-help">{scopes.find((x) => x.id === scope)?.help}. The interface can also adapt per device: ask for a phone, tablet or TV design.</p>
                <div className="cmd-ask-actions">
                  <Button variant="ghost" size="sm" icon="search" onPress={() => setMode("search")}>Back to the palette</Button>
                  <Button variant="primary" size="sm" icon="send" isDisabled={!q.trim()} onPress={() => design()}>Ask the agent</Button>
                </div>
              </div>
            ) : (
              <div className="pal-body ds-scroll" ref={listRef} role="listbox" aria-label="Ask or jump" id={`${ids}-list`}>
                {!q && lastWord && (
                  <section className="pal-agent" aria-label="Your agent's last message">
                    <span className="pal-eyebrow">Your agent</span>
                    <div className="pal-agent-by"><LeadDot size={7} /><b>Your agent</b><span>· {new Date(lastWord.ts).toLocaleTimeString([], { hour: "numeric", minute: "2-digit" })}</span></div>
                    <p className="pal-agent-text">{(() => { const t = plainText(lastWord.text); return t.length > 280 ? t.slice(0, 277) + "…" : t; })()}</p>
                  </section>
                )}
                {sections.map((s) => (
                  <div key={s.id} role="group" aria-label={s.title ?? "Ask"}>
                    {s.title && <span className="pal-eyebrow" aria-hidden="true">{s.title}</span>}
                    {s.rows.map((r) => {
                      n++;
                      const i = n;
                      return (
                        <div key={r.id} id={`${ids}-r${i}`} role="option" aria-selected={i === act} className="pal-row" data-kind={r.kind} data-active={i === act || undefined}
                          onMouseDown={(e) => e.preventDefault()} onMouseMove={() => i !== act && setActive(i)} onClick={() => run(r)}>
                          <span className="pal-mark" aria-hidden="true">{markOf(r)}</span>
                          <span className="pal-text">
                            <span className="pal-label">{r.label}</span>
                            {r.sub && <span className="pal-sub" data-mono={r.kind === "source" || undefined}>{r.sub}</span>}
                          </span>
                          {r.trail && (r.key ? <kbd className="pal-key">{r.trail}</kbd> : <span className="pal-trail">{r.trail}</span>)}
                        </div>
                      );
                    })}
                  </div>
                ))}
                {!rows.length && <p className="pal-empty">Nothing matches “{q}”.</p>}
              </div>
            )}
            <footer className="pal-foot" aria-hidden="true">
              <span>↵ ask or open</span><span>⌃↵ ask your agent</span><span>{formatShortcut("mod+k")} anywhere</span><span>{formatShortcut(VOID_SHORTCUT)} the void</span>
              {host && <span className="pal-host"><span className="pal-host-dot" />{host}</span>}
            </footer>
          </Dialog>
        </Modal>
      </ModalOverlay>
      <ModalOverlay className="ov-scrim" data-place="center" isOpen={help} onOpenChange={setHelp} isDismissable>
        <Modal className="ov-frame" data-size="wide">
          <Dialog className="route-frame-dialog" aria-label="Keyboard shortcuts">
            <OverlayFrame title="Keys" routeTag="?" hint="? anywhere · esc closes" onClose={() => setHelp(false)}>
              <KeysHelp />
            </OverlayFrame>
          </Dialog>
        </Modal>
      </ModalOverlay>
    </>
  );
}

function markOf(r: PaletteRow) {
  switch (r.kind) {
    case "ask": return <span className="pal-lead"><span /></span>;
    case "void": return <svg width="22" height="22" viewBox="0 0 24 24" fill="none" stroke="var(--agent)" strokeWidth="1.6"><circle cx="12" cy="12" r="9" /><circle cx="12" cy="12" r="3.5" fill="var(--agent)" /></svg>;
    case "workspace": return <GlyphTile glyph={r.glyph} size={28} />;
    case "needs": return r.status === "waiting" ? <span className="pal-needs-dot" /> : <StatusShape status="failed" size={16} />;
    case "source": return <span className="pal-src"><Icon name="folder" width={12} height={12} /></span>;
    default: return <span className="pal-src"><Icon name={r.icon ?? "sparkle"} width={14} height={14} /></span>;
  }
}
