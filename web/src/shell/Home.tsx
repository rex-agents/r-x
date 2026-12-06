// The homescreen: the void. Your agent's presence, one composer ("Message your agents"), and ideas
// to scroll. Typing @ opens the workspace autocomplete (↑↓ move, ↵ pick, esc close); a picked
// workspace sits in the composer as a chip, ↵ on its own opens it, and a message goes to your lead
// about it. Messages go to the lead (sendToLead), the same as the LeadChat block and ⌘K.
// The design is docs/design/agentic-os-homescreen (Main, Light, Autocomplete); the logic is in
// homeModel.ts. Dark and light come from the theme; the backdrop is decorative and still under
// reduce motion or a theme with motion "none".
//
// It's also the first run (and ⌘K's "Start over"): with `design`, the composer describes a workspace to
// the composer agent (picked for you from the CLIs installed on the host) instead of messaging the
// lead, and the ideas are setups to describe and the ready-made starters.
import "./home.css";
import { useEffect, useId, useMemo, useRef, useState, type CSSProperties, type KeyboardEvent } from "react";
import { listAgents, useProjects, useThreads, type ComposeAgent } from "../app/api";
import { runAgent, useAgentRun } from "../app/agentRun";
import { applySetup, setApp, useApp } from "../app/store";
import { leadOf, sendToLead } from "../blocks/history";
import { motionOK } from "../ds/motion";
import { Backdrop } from "../ds/backdrop";
import { STARTERS, SUGGESTIONS, type WorkspaceDef } from "./setup";
import { showHome } from "./homeState";
import { Button as AriaButton, Menu, MenuItem, MenuTrigger, Popover } from "react-aria-components";
import { Icon } from "../ds/icons";
import { openLead } from "./LeadCorner";
import {
  atQuery, autocompleteKey, dropAtQuery, firstRunIdeas, glyphOf, homeIdeas, ideaStyle, IDEA_ROW, leadMessage, matchWorkspaces, presenceLine,
  type HomeWorkspace, type Idea,
} from "./homeModel";

/** The block types a workspace holds, for ideas that suit it. */
function blocksOf(w: WorkspaceDef): string[] {
  const out = new Set<string>();
  for (const p of Object.values(w.panels)) for (const el of Object.values(p.spec.elements)) out.add(el.type);
  return [...out];
}

const toHome = (w: WorkspaceDef): HomeWorkspace => ({
  id: w.id, name: w.name, glyph: glyphOf(w.name),
  desc: Object.values(w.panels).map((p) => p.title).filter(Boolean).slice(0, 4).join(" · ") || "Empty workspace",
});

/** Open a workspace from home. */
function openWorkspace(id: string) {
  setApp({ active: id });
  showHome(false);
}

/** The composer agent for the first run: the one connected, else the first installed (and connect it). */
function useDesignAgent(on: boolean): { agent?: ComposeAgent; none: boolean } {
  const id = useApp((s) => s.agent);
  const [agents, setAgents] = useState<ComposeAgent[] | null>(null);
  useEffect(() => { if (on) listAgents().then(setAgents).catch(() => setAgents([])); }, [on]);
  const usable = (agents ?? []).filter((a) => a.available);
  const agent = usable.find((a) => a.id === id) ?? usable[0];
  useEffect(() => { if (on && agent && agent.id !== id) setApp({ agent: agent.id }); }, [on, agent, id]);
  return { agent, none: agents !== null && !usable.length };
}

export function Home({ onNewWorkspace, design = false, onDesigned }: {
  /** "New workspace from DSL…": describe a new workspace to the composer. */
  onNewWorkspace: (name?: string) => void;
  /** The first run, or starting over: messages describe a workspace to the composer agent. */
  design?: boolean;
  /** A design (or a starter) was applied. */
  onDesigned?: () => void;
}) {
  const designer = useDesignAgent(design);
  const run = useAgentRun();
  const composing = run.status === "composing" || run.status === "repairing";
  const defs = useApp((s) => s.workspaces);
  const activeId = useApp((s) => s.active ?? s.workspaces[0]?.id);
  const workspaces = useMemo(() => defs.map(toHome), [defs]);
  const threads = useThreads().data;
  const projects = useProjects().data;
  const live = (threads ?? []).filter((t) => !t.archived);
  const working = live.filter((t) => t.status === "running" || t.status === "working").length;
  const waiting = live.filter((t) => t.status === "idle" && t.connected).length;

  const [value, setValue] = useState("");
  const [chip, setChip] = useState<HomeWorkspace | null>(null);
  const [active, setActive] = useState(0);
  const [focused, setFocused] = useState(false);
  const [scrollTop, setScrollTop] = useState(0);
  const [sent, setSent] = useState<"sending" | "sent" | "error">();
  const input = useRef<HTMLInputElement>(null);
  const ideasRef = useRef<HTMLDivElement>(null);
  const ids = useId();
  const listId = `${ids}-ws`;
  const optId = (i: number) => `${ids}-opt-${i}`;

  const query = atQuery(value);
  const open = query !== null;
  const matches = useMemo(() => (open ? matchWorkspaces(workspaces, query) : []), [open, query, workspaces]);
  const rows = matches.length + 1; // the matches, then "New workspace from DSL…"
  const act = Math.min(active, rows - 1);
  const hasText = !open && value.trim().length > 0;

  const ideas = useMemo(() => design ? firstRunIdeas(SUGGESTIONS, STARTERS, !designer.none)
    : homeIdeas({ waiting, workspaces: defs.map((w) => ({ name: w.name, blocks: blocksOf(w) })) }), [design, designer.none, waiting, defs]);

  // Keep the highlighted row in view as the arrows move it.
  // (Scrolled by hand: scrollIntoView would also scroll the page, which hides its overflow.)
  useEffect(() => {
    const list = open ? document.getElementById(listId) : null;
    const el = list && document.getElementById(optId(act));
    if (!list || !el) return;
    if (el.offsetTop < list.scrollTop) list.scrollTop = el.offsetTop;
    else if (el.offsetTop + el.offsetHeight > list.scrollTop + list.clientHeight) list.scrollTop = el.offsetTop + el.offsetHeight - list.clientHeight;
  }, [open, act]); // eslint-disable-line react-hooks/exhaustive-deps

  // Start in the composer on a keyboard-and-mouse screen (not on touch, where it'd pop the keyboard).
  useEffect(() => { if (matchMedia("(pointer: fine)").matches) input.current?.focus(); }, []);

  const choose = (w: HomeWorkspace) => { setChip(w); setValue(dropAtQuery(value)); setActive(0); input.current?.focus(); };
  const newFromDsl = () => {
    setValue(dropAtQuery(value));
    if (design) input.current?.focus(); // what you type here already designs one
    else onNewWorkspace(query || undefined);
  };
  const pickIdea = (i: Idea) => {
    const starter = i.starter && STARTERS.find((s) => s.id === i.starter);
    if (starter) { applySetup(starter.setup, starter.name); onDesigned?.(); return; }
    setValue(i.text);
    if (i.ws) setChip(workspaces.find((w) => w.name === i.ws) ?? chip);
    setSent(undefined);
    input.current?.focus();
  };

  const submit = async () => {
    if (open) return;
    const text = value.trim();
    if (!text) { if (chip) openWorkspace(chip.id); return; }
    if (design) {
      if (composing || !designer.agent) return;
      if (await runAgent(text, { fresh: true })) { setValue(""); onDesigned?.(); }
      return;
    }
    if (sent === "sending") return;
    setSent("sending");
    try {
      await sendToLead(leadMessage(text, chip?.name));
      setValue("");
      setSent("sent");
      if (chip) openWorkspace(chip.id); // your lead answers there
    } catch {
      setSent("error");
    }
  };

  const onKeyDown = (e: KeyboardEvent<HTMLInputElement>) => {
    if (open) {
      const a = autocompleteKey(e.key, act, rows);
      if (!a) return;
      e.preventDefault();
      if (a.kind === "move") setActive(a.active);
      else if (a.kind === "close") setValue(dropAtQuery(value));
      else if (a.index < matches.length) choose(matches[a.index]);
      else newFromDsl();
      return;
    }
    if (e.key === "Backspace" && value === "" && chip) setChip(null);
  };

  const line = presenceLine({
    open, text: value, chip: chip?.name, awake: !!leadOf(threads), projects: projects?.length ?? 0, working, waiting, sent,
    design: design ? { agent: designer.agent?.name, composing, error: run.status === "error", noAgent: designer.none } : undefined,
  });
  const listening = open || hasText || focused || composing;
  const showCursor = open || (value === "" && scrollTop < 30);
  const announce = open ? (matches.length ? `${matches.length} workspace${matches.length === 1 ? "" : "s"}` : `No workspace matches “${query}”`) : "";

  return (
    <div className="home">
      <Backdrop kind="orbit" glyphs={workspaces.map((w) => w.glyph)} center="calc(18vh + 178px)" />
      <header className="home-head">
        {/* The workspace switcher: every workspace, the one on screen checked; picking one opens it. */}
        {defs.length > 0 && (
          <MenuTrigger>
            <AriaButton className="home-iconbtn" aria-label="Switch workspace">
              <svg width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.6" strokeLinecap="round" aria-hidden="true"><rect x="4" y="4" width="6.5" height="6.5" rx="1.5" /><rect x="13.5" y="4" width="6.5" height="6.5" rx="1.5" /><rect x="4" y="13.5" width="6.5" height="6.5" rx="1.5" /><rect x="13.5" y="13.5" width="6.5" height="6.5" rx="1.5" /></svg>
            </AriaButton>
            <Popover className="ds-popover ds-menu-popover home-switcher" offset={6} placement="bottom end">
              <Menu className="ds-menu" aria-label="Workspaces" onAction={(k) => openWorkspace(String(k))}>
                {workspaces.map((w) => (
                  <MenuItem key={w.id} id={w.id} textValue={w.name} className="ds-option ds-menu-item home-switcher-item">
                    <span className="home-tile home-tile-sm" aria-hidden="true">{w.glyph}</span>
                    <span className="home-switcher-name">{w.name}</span>
                    {w.id === activeId && <><Icon name="check" width={14} height={14} className="home-switcher-check" /><span className="sr-only">(current)</span></>}
                  </MenuItem>
                ))}
              </Menu>
            </Popover>
          </MenuTrigger>
        )}
      </header>

      <main className="home-main" id="main" aria-label="Home">
        <div className="home-col">
          <div className="home-presence-row">
            <div className="home-presence" role="status" aria-live="polite">
              <span className="home-agent-dot home-agent-dot-lg" data-state={listening ? "ping" : "glow"} aria-hidden="true" />
              <span className="home-presence-text">
                <span className="home-presence-name">Your agent</span>
                <span className="home-presence-line">{line}</span>
              </span>
            </div>
          </div>

          {showCursor && (
            <div className="home-cursor" data-open={open || undefined} aria-hidden="true">
              <svg width="20" height="22" viewBox="0 0 20 22"><path d="M2.5 1.5 L2.5 17.5 L7 13.3 L10.2 20 L12.9 18.8 L9.8 12.2 L16 12.2 Z" /></svg>
              <span>{open ? "your agent · suggests" : "your agent"}</span>
            </div>
          )}

          <form className="home-composer" data-focus={focused || open || undefined} onSubmit={(e) => { e.preventDefault(); void submit(); }}>
            {chip && (
              <span className="home-chip">
                <button type="button" className="home-chip-open" onClick={() => openWorkspace(chip.id)} aria-label={`Open ${chip.name}`}>
                  <span className="home-tile home-tile-sm" data-active="" aria-hidden="true">{chip.glyph}</span>
                  <span aria-hidden="true">{chip.name}</span>
                </button>
                <button type="button" className="home-chip-x" aria-label={`Remove workspace ${chip.name}`} onClick={() => { setChip(null); input.current?.focus(); }}>
                  <svg width="12" height="12" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2.2" strokeLinecap="round" aria-hidden="true"><path d="M6 6l12 12M18 6L6 18" /></svg>
                </button>
              </span>
            )}
            <label htmlFor={`${ids}-prompt`} className="sr-only">Message your agents</label>
            <input
              ref={input} id={`${ids}-prompt`} className="home-input" value={value} autoComplete="off" spellCheck={false}
              placeholder={design ? "Describe the workspace you want…" : chip ? `Ask ${chip.name}…` : "Ask anything, or type @ for a workspace"}
              role="combobox" aria-autocomplete="list" aria-expanded={open} aria-controls={open ? listId : undefined}
              aria-activedescendant={open ? optId(act) : undefined}
              aria-describedby={`${ids}-hints`}
              onChange={(e) => { setValue(e.target.value); setActive(0); if (sent !== "sending") setSent(undefined); }}
              onKeyDown={onKeyDown} onFocus={() => setFocused(true)} onBlur={() => setFocused(false)}
            />
            <button type="submit" className="home-send" data-ready={(hasText && !composing) || undefined}
              aria-label={design ? "Design it" : hasText ? (chip ? `Send to your agent about ${chip.name}` : "Send to your agent") : chip ? `Open ${chip.name}` : "Send"}
              aria-disabled={!hasText && !chip ? true : undefined}>
              <svg width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true"><path d="M12 19V5M5.5 11.5L12 5l6.5 6.5" /></svg>
            </button>
          </form>
          <span className="sr-only" role="status" aria-live="polite">{announce}</span>

          {open && (
            <div className="home-pop">
              <div className="home-pop-head" aria-hidden="true">
                <span className="home-pop-title">Workspaces</span>
                <span className="home-pop-keys">↑↓ move · ↵ open · esc close</span>
              </div>
              <div id={listId} role="listbox" aria-label="Workspaces" className="home-list">
                {matches.map((w, i) => (
                  <div key={w.id} id={optId(i)} role="option" aria-selected={i === act} className="home-opt" data-active={i === act || undefined}
                    onMouseDown={(e) => e.preventDefault()} onClick={() => choose(w)} onMouseEnter={() => setActive(i)}>
                    <span className="home-tile" data-active={i === act || undefined} aria-hidden="true">{w.glyph}</span>
                    <span className="home-opt-text">
                      <span className="home-opt-name">{w.pre}<mark>{w.hit}</mark>{w.post}</span>
                      <span className="home-opt-desc">{w.desc}</span>
                    </span>
                    <span className="home-opt-kbd" aria-hidden="true">↵</span>
                  </div>
                ))}
                {matches.length === 0 && <div className="home-pop-empty" aria-hidden="true">No workspace matches “{query}”</div>}
                <div className="home-pop-sep" role="separator" />
                <div id={optId(matches.length)} role="option" aria-selected={act === matches.length} className="home-opt home-opt-new" data-active={act === matches.length || undefined}
                  onMouseDown={(e) => e.preventDefault()} onClick={newFromDsl} onMouseEnter={() => setActive(matches.length)}>
                  <span className="home-tile home-tile-dashed" aria-hidden="true">
                    <svg width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round"><path d="M12 5v14M5 12h14" /></svg>
                  </span>
                  <span>{design ? "Describe a new workspace…" : "New workspace from DSL…"}</span>
                </div>
              </div>
            </div>
          )}

          {sent === "sent" && !open && value === "" && (
            <div className="home-after">
              {/* The lead's chat widget (the hot corner's popup), over the void; it doesn't leave home. */}
              <button type="button" className="home-link" onClick={() => openLead("key")}>Open the conversation</button>
            </div>
          )}

          {!open && value === "" && (
            <div className="home-ideas" ref={ideasRef} role="group" aria-label="Ideas" onScroll={(e) => setScrollTop(e.currentTarget.scrollTop)}>
              <div style={{ height: 6 }} />
              {ideas.map((idea, i) => {
                const s = ideaStyle(i, scrollTop);
                const style = { transform: `scale(${s.scale.toFixed(3)})`, opacity: s.opacity.toFixed(3), filter: s.blur > 0.05 ? `blur(${s.blur.toFixed(2)}px)` : "none" } as CSSProperties;
                return (
                  <div key={idea.text} className="home-idea-row">
                    <button type="button" className="home-idea" style={style} disabled={composing} onClick={() => pickIdea(idea)}
                      // Keyboard focus brings an idea to the top, where it's whole.
                      onFocus={() => ideasRef.current?.scrollTo({ top: i * IDEA_ROW, behavior: motionOK() ? "smooth" : "auto" })}>
                      <span className="home-idea-text">{idea.text}</span>
                      {idea.ws && <span className="home-idea-ws">@{idea.ws}</span>}
                    </button>
                  </div>
                );
              })}
              <div style={{ height: 320 }} />
            </div>
          )}
        </div>
      </main>

      <footer className="home-foot" id={`${ids}-hints`}>
        {design ? <span><kbd>↵</kbd> design it</span> : <span><kbd>@</kbd> open a workspace</span>}
        <span><kbd>scroll</kbd> more ideas</span>
      </footer>
    </div>
  );
}
