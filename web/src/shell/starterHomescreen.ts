// The "homescreen" starter (?starter=homescreen): the example workspaces of the Agentic OS
// homescreen canvas (docs/design/agentic-os-homescreen, INVENTORY.md §3), each composed ONLY from
// catalog blocks with its artboard's theme preset (ds/presets.ts). They are examples of the design
// library, not screens to copy: the same agents and blocks everywhere; the routing, the tokens and
// the props change. Each that draws its own header or rail has chrome "none" (no app top bar);
// each has a terminal design (adapt.terminal) for the terminal UI (rux), and the TV rooms a TV design.
//
//   Release Room  void      WorkspaceHeader · Document + Checklist + Decision(row) + StatusPill · LeadChat
//   Messages      daylight  routes: Sidebar › PinnedStrip + ThreadList(rich) · Conversation(bubbles); /new sheet
//   Team          dusk      Sidebar(rail: workspaces) › lead, projects, ThreadList(dense) · channel · ThreadInspector
//   Code          graphite  WorkspaceHeader · TreeList · CodeEditor + RunLog · project threads · StatusBar
//   Wiki          paper     WorkspaceHeader(wordmark) · TreeList(docs) · Document(read) · Outline + SuggestedEdit
//   Notebook      ink       Sidebar(rail: icons) › TreeList(notes) · TabStrip + Document(write) + StatusBar · Outline
//   Living Room   cinema    TV: TVScreen(lift): TVHero(focus), agent cards, project pills, voice hint
//   Den           ember     TV: TVScreen(ring): bar tabs, the brief banner, project tiles, thread cards
//
// A function, not a constant: setup.ts lists it in STARTERS, and this module uses setup.ts's spec
// helper, so it's built when STARTERS is (after setup.ts has loaded), not at import.

import type { Spec } from "@json-render/core";
import { WORKSPACE_PRESETS } from "../ds/presets";
import { spec, type PanelDef, type Setup } from "./setup";
import { MESSAGES_WORKSPACE } from "./starterMessages";

type El = Parameters<typeof spec>[0];
const block = (type: string, props: Record<string, unknown> = {}) => spec({ type, props });
const panel = (title: string, icon: string, root: El): PanelDef => ({ title, icon, spec: spec(root) });
const newThread = { action: "openBlock", params: { block: "NewThread", title: "New thread" } };

// ---------- Release Room (Workspace.dc.html): an agent-written document with the lead beside it ----------

const releaseRoom = (): El => ({
  type: "Stack", props: { gap: 0 },
  children: [
    { type: "WorkspaceHeader", props: { variant: "bar", glyph: "RR", title: "Release Room", presence: true, you: "C" } },
    {
      type: "SplitView", props: { id: "room", label: "The release notes and your agent" },
      children: [
        {
          type: "SplitPane", props: { role: "content" },
          children: [{
            type: "Stack", props: { gap: 4, padding: 6, scroll: true },
            children: [
              { type: "Row", props: { justify: "end" }, children: [{ type: "Notification", props: { from: "Your agent", when: "Just now", title: "Changelog draft is ready for review." } }] },
              { type: "Document", props: { mode: "read", path: "release-notes/week-49.md", outline: false, byline: { maintainer: "Your agent", reviewed: true } } },
              { type: "Checklist", props: { title: "Before we ship", source: "markdown", variant: "checkbox", markdown: "- [x] Changelog reviewed\n- [x] Screenshots updated" } },
              { type: "Decision", props: { variant: "row", question: "Approve the signing certificate", source: "Your agent needs you for this one", options: [{ label: "Approve" }] } },
              { type: "StatusPill", props: { agent: "lead", caption: "Drafting release notes" } },
            ],
          }],
        },
        { type: "SplitPane", props: { role: "inspector", width: 340, minWidth: 280, collapsible: false }, children: [{ type: "LeadChat", props: { density: "byline", header: "lead", composer: "panel" } }] },
      ],
    },
  ],
});

// ---------- Team (Team.dc.html): Slack-like channels with the workspace rail ----------

const team = (): El => ({
  type: "SplitView", props: { id: "team", label: "Channels, the project's channel and a thread" },
  children: [
    {
      type: "SplitPane", props: { width: 318, minWidth: 260, collapsible: false },
      children: [{
        type: "Sidebar",
        props: { title: "Team", variant: "compact", actions: [{ icon: "pencil", label: "New thread", action: newThread }], rail: { source: "workspaces", canAdd: true } },
        children: [
          { type: "SidebarSection", props: { source: "lead" } },
          { type: "SidebarSection", props: { title: "Projects", source: "projects" } },
          { type: "SidebarSection", props: { title: "Threads" }, children: [{ type: "ThreadList", props: { variant: "dense", nest: false, preview: false } }] },
        ],
      }],
    },
    {
      type: "SplitPane", props: {},
      children: [{ type: "Conversation", props: { thread: "project/r-x", density: "channel", header: "channel", composer: "boxed", placeholder: "Message #r-x, or @ a thread" } }],
    },
    {
      type: "SplitPane", props: { width: 340, minWidth: 280, collapsible: false },
      children: [{
        type: "Stack", props: { gap: 0 },
        children: [
          { type: "ThreadInspector", props: { thread: "selected", sections: ["started", "plan", "latest"] } },
          { type: "Composer", props: { variant: "inline", target: "selected" } },
        ],
      }],
    },
  ],
});

// ---------- Code (Code.dc.html): an IDE with the agents in it ----------

const code = (): El => ({
  type: "Stack", props: { gap: 0 },
  children: [
    { type: "WorkspaceHeader", props: { variant: "bar", switcher: "projects", branch: "selected", presence: true, you: "C", actions: [{ label: "Run", icon: "arrowRight", variant: "primary" }] } },
    {
      type: "SplitView", props: { id: "code", label: "Files, the editor and the project's threads" },
      children: [
        { type: "SplitPane", props: { width: 232, minWidth: 180, collapsible: false }, children: [{ type: "TreeList", props: { source: "files", title: "Explorer", group: "project", markers: true } }] },
        {
          type: "SplitPane", props: {},
          children: [{
            type: "Stack", props: { gap: 0 },
            children: [
              // The agent's lines and caret are given here (live presence needs a working thread's diff).
              { type: "CodeEditor", props: { path: "packages/hig/SplitView.tsx", presence: { agent: "splitview", lines: [14, 19], cursor: { line: 19 }, state: "editing" } } },
              {
                type: "RunLog",
                props: {
                  owner: "splitview", command: "pnpm test SplitView --breakpoints phone,tablet,desktop,tv",
                  steps: [
                    { text: "collapses to a sheet below 900px", detail: "phone, tablet", status: "done" },
                    { text: "sidebar rows meet 44pt touch targets", detail: "desktop", status: "done" },
                    { text: "focus lift and 66pt rows", detail: "tv 1920×1080", status: "running" },
                  ],
                },
              },
            ],
          }],
        },
        {
          type: "SplitPane", props: { width: 300, minWidth: 260, collapsible: false },
          children: [{
            type: "Stack", props: { gap: 0 },
            children: [
              { type: "ConversationHeader", props: { variant: "project", subject: "project/r-x", presence: false } },
              { type: "ThreadList", props: { variant: "cards", project: "p-rx", nest: false, title: "Threads" } },
              { type: "Conversation", props: { thread: "selected", density: "byline", header: "none", limit: 1, decision: "none", composer: "pill", placeholder: "Ask r-x, or @ a thread" } },
            ],
          }],
        },
      ],
    },
    { type: "StatusBar", props: { right: [{ kind: "text", label: "Ln 19, Col 61" }, { kind: "text", label: "TSX" }, { kind: "text", label: "breakpoint: desktop" }] } },
  ],
});

// ---------- Wiki (Wiki.dc.html): pages by project, a serif article, its outline and an agent's edit ----------

const wiki = (): El => ({
  type: "Stack", props: { gap: 0 },
  children: [
    { type: "WorkspaceHeader", props: { variant: "wordmark", title: "Wiki", search: { placeholder: "Search docs, or ask your agent", shortcut: "⌘K" }, you: "C" } },
    {
      type: "SplitView", props: { id: "wiki", label: "Pages, the page and its outline" },
      children: [
        { type: "SplitPane", props: { width: 248, minWidth: 200, collapsible: false }, children: [{ type: "TreeList", props: { source: "docs", group: "project", variant: "sans", markers: false } }] },
        { type: "SplitPane", props: {}, children: [{ type: "Document", props: { mode: "read", path: "docs/workspaces.md" } }] },
        {
          type: "SplitPane", props: { width: 300, minWidth: 240, collapsible: false },
          children: [{
            type: "Stack", props: { gap: 5, padding: 4, scroll: true },
            children: [
              { type: "Outline", props: {} },
              {
                type: "SuggestedEdit",
                props: {
                  path: "docs/workspaces.md", section: "Breakpoints", from: "r-x", by: "splitview",
                  reason: "PR #97 changed the tv row height, so this page is out of date. Here's the change I'd write:",
                  before: "On tv, rows keep the desktop height.", after: "On tv, every focusable row grows to 66pt and lifts on focus.",
                  consequence: "Leaves an uncommitted change in r-x",
                },
              },
              { type: "Composer", props: { variant: "compact", target: "lead", placeholder: "Ask about this page", chip: "Wiki" } },
            ],
          }],
        },
      ],
    },
  ],
});

// ---------- Notebook (Notebook.dc.html): a ribbon, notes, a serif writing editor ----------

const page = (label: string, extra: Record<string, unknown> = {}) => ({ label, ...extra });
const notebook = (): El => ({
  type: "SplitView", props: { id: "notebook", label: "Notes, the note and its outline" },
  children: [
    {
      type: "SplitPane", props: { width: 300, minWidth: 240, collapsible: false },
      children: [{
        type: "Sidebar",
        props: {
          title: "Notebook", subtitle: "~/Notes", variant: "compact", actions: [{ icon: "pencil", label: "New note" }],
          rail: { variant: "icons", lead: true, items: [{ label: "Files", icon: "folder", active: true }, { label: "Search", icon: "search" }, { label: "Graph", icon: "share" }, { label: "Daily", icon: "calendar" }] },
        },
        children: [{
          type: "TreeList",
          props: {
            source: "notes", variant: "sans", value: "r-x/Workspaces as a DSL",
            items: [
              { label: "Daily", children: [page("2026-12-05", { status: "working" })] },
              { label: "r-x", glyph: "rx", children: [page("Workspaces as a DSL"), page("Breakpoints"), page("Agent hierarchy", { status: "working" }), page("HIG components")] },
              { label: "home-lab", glyph: "hl", children: [page("Proxmox runbook")] },
              { label: "chrisdmacrae.com", glyph: "cm", children: [page("Theme ideas")] },
              { label: "Inbox", children: [page("Ideas")] },
            ],
          },
        }],
      }],
    },
    {
      type: "SplitPane", props: {},
      children: [{
        type: "Stack", props: { gap: 0 },
        children: [
          { type: "TabStrip", props: { variant: "document", tabs: [{ id: "dsl", label: "Workspaces as a DSL", agent: true }, { id: "daily", label: "2026-12-05" }, { id: "bp", label: "Breakpoints" }], value: "dsl" } },
          {
            type: "Document",
            props: {
              mode: "write", path: "notes/Workspaces as a DSL.md",
              ghost: "stays put, so a workspace can look like paper, a cinema or a terminal while the lead agent, project tiles and thread dots read the same everywhere.",
            },
          },
          { type: "StatusBar", props: { left: [{ kind: "agent", label: "lead · read + write", status: "working" }, { kind: "text", label: "3 backlinks" }], right: [{ kind: "text", label: "412 words" }, { kind: "path", label: "saved to ~/Notes/r-x" }] } },
        ],
      }],
    },
    { type: "SplitPane", props: { width: 260, minWidth: 220, collapsible: false }, children: [{ type: "Stack", props: { gap: 4, padding: 4 }, children: [{ type: "Outline", props: { title: "In this note" } }] }] },
  ],
});

// ---------- TV rooms (TV.dc.html, FireTV.dc.html) ----------

/** Living Room (tvOS, cinema): the hero follows focus over the thread shelf and the project pills. */
const LIVING_ROOM_TV: () => Spec = () => spec({
  type: "TVScreen", props: { label: "Living Room", title: "Living Room", subtitle: "on jarvis", backdrop: "orbit", focusStyle: "lift" },
  children: [{
    type: "TVTabBar",
    props: { label: "Living Room", tabs: [{ label: "Home" }, { label: "Threads" }, { label: "Projects" }, { label: "Activity" }] },
    children: [
      {
        type: "TVSection", props: { gap: "tight" },
        children: [
          { type: "TVHero", props: { variant: "focus", title: "Your agents" } },
          { type: "TVShelf", props: { title: "Threads", source: "threads", filter: "active", cardStyle: "agent" } },
          { type: "TVShelf", props: { source: "projects", cardStyle: "project-pill" } },
          { type: "TVVoiceHint", props: {} },
        ],
      },
      { type: "TVList", props: { title: "Every active thread", source: "threads", filter: "active", limit: 12 } },
      { type: "TVShelf", props: { title: "Projects", source: "projects", cardStyle: "project-tile", create: true } },
      {
        type: "TVSection", props: { title: "Activity", columns: 2 },
        children: [
          { type: "TVChart", props: { title: "Turns per day", source: "turns14d", kind: "bar", tone: "accent" } },
          { type: "TVChart", props: { title: "Host load", source: "load", kind: "line", tone: "info" } },
        ],
      },
    ],
  }],
});

/** Den (Fire TV, ember): a nav bar, tonight's brief as a banner, project tiles and thread cards. */
const DEN_TV: () => Spec = () => spec({
  type: "TVScreen", props: { label: "Den", backdrop: "none", focusStyle: "ring" },
  children: [{
    type: "TVTabBar",
    props: {
      label: "Den", variant: "bar", avatar: "C",
      tabs: [{ label: "Home" }, { label: "Find", icon: "search" }, { label: "Threads" }, { label: "Projects" }, { label: "Library" }],
      actions: [{ icon: "gear", label: "Settings", action: { action: "openBlock", params: { block: "ThemeStudio", title: "Settings" } } }],
    },
    children: [
      {
        type: "TVSection", props: { gap: "tight" },
        children: [
          {
            type: "TVHero", props: { eyebrow: "From your lead agent · on jarvis", title: "Tonight’s brief", source: "brief", pages: 3 },
            children: [{
              type: "TVButtonRow",
              props: { label: "Brief", buttons: [{ label: "Listen to brief", role: "primary", waveform: true }, { label: "Review what needs you", action: { action: "openBlock", params: { block: "LeadChat", title: "Your agent" } } }] },
            }],
          },
          { type: "TVShelf", props: { title: "Your projects", caption: "Each tile is a project agent", source: "projects", cardStyle: "project-tile", create: true } },
          { type: "TVVoiceHint", props: { placement: "inline", label: "Press and hold the voice button to ask your agent" } },
          { type: "TVShelf", props: { title: "Threads", caption: "Agents working for your projects", source: "threads", cardStyle: "agent", cardSize: "small" } },
        ],
      },
      { type: "TVList", props: { title: "Find a thread", source: "threads", filter: "all" } },
      { type: "TVShelf", props: { title: "Waiting for you", source: "threads", filter: "waiting", cardStyle: "agent" } },
      { type: "TVShelf", props: { title: "Projects", source: "projects", cardStyle: "project-tile", create: true } },
      {
        type: "TVSection", props: { title: "Library", columns: 2 },
        children: [
          { type: "TVChart", props: { title: "Turns per day", source: "turns14d", kind: "bar", tone: "accent" } },
          { type: "TVChart", props: { title: "Last 24 hours", source: "turns24h", kind: "area", tone: "success" } },
        ],
      },
    ],
  }],
});

// ---------- the starter ----------

export function homescreenStarter(): { id: string; name: string; description: string; setup: Setup } {
  const P = WORKSPACE_PRESETS;
  return {
    id: "homescreen",
    name: "Homescreen",
    description: "The homescreen canvas's example workspaces, one theme each: Release Room, Messages, Team, Code, Wiki, Notebook and two TV rooms.",
    setup: {
      summary: "Eight workspaces composed from one design library, each with its own token theme: Messages (daylight), Release Room (void), Team (dusk), Code (graphite), Wiki (paper), Notebook (ink), Living Room (cinema) and Den (ember).",
      workspaces: [
        // Messages: the routed workspace (starterMessages.ts).
        MESSAGES_WORKSPACE,
        {
          name: "Release Room", chrome: "none", theme: P.void,
          layout: "room",
          panels: { room: panel("Release Room", "file", releaseRoom()) },
          adapt: {
            // The terminal: the notes over the lead's chat, the threads and health beside them (TUIChat's right column).
            terminal: {
              layout: { split: "row", sizes: [62, 38], children: [{ split: "column", sizes: [50, 50], children: ["tdoc", "tlead"] }, { split: "column", sizes: [45, 55], children: ["tthreads", "thealth"] }] },
              panels: {
                tdoc: { title: "Release notes", icon: "file", spec: block("Document", { mode: "read", path: "release-notes/week-49.md" }) },
                tlead: { title: "Lead", icon: "crown", spec: block("LeadChat", {}) },
                tthreads: { title: "Threads", icon: "threads", spec: block("ThreadList", { variant: "dense", filter: "active" }) },
                thealth: { title: "Health", icon: "activity", spec: block("HealthPanel", {}) },
              },
            },
            phone: { layout: "plead", panels: { plead: { title: "Lead", icon: "crown", spec: block("LeadChat", {}) } } },
          },
        },
        {
          name: "Team", chrome: "none", theme: P.dusk,
          layout: "team",
          panels: { team: panel("Team", "user", team()) },
          adapt: {
            terminal: {
              layout: { split: "row", sizes: [28, 44, 28], children: ["tthreads", "tchannel", "tthread"] },
              panels: {
                tthreads: { title: "Team", icon: "threads", spec: block("ThreadList", { variant: "dense", filter: "active" }) },
                tchannel: { title: "# r-x", icon: "chat", spec: block("Conversation", { thread: "project/r-x", density: "channel" }) },
                tthread: { title: "Thread", icon: "info", spec: block("ThreadInspector", {}) },
              },
            },
          },
        },
        {
          name: "Code", chrome: "none", theme: P.graphite,
          layout: "code",
          panels: { code: panel("Code", "code", code()) },
          adapt: {
            terminal: {
              layout: { split: "row", sizes: [24, 50, 26], children: ["tfiles", { split: "column", sizes: [70, 30], children: ["teditor", "trun"] }, "tthreads"] },
              panels: {
                tfiles: { title: "Explorer", icon: "folder", spec: block("TreeList", { source: "files" }) },
                teditor: { title: "Editor", icon: "code", spec: block("CodeEditor", { path: "packages/hig/SplitView.tsx" }) },
                trun: { title: "Run", icon: "terminal", spec: block("RunLog", { command: "pnpm test SplitView" }) },
                tthreads: { title: "Threads", icon: "threads", spec: block("ThreadList", { variant: "dense", project: "p-rx" }) },
              },
            },
          },
        },
        {
          name: "Wiki", chrome: "none", theme: P.paper,
          layout: "wiki",
          panels: { wiki: panel("Wiki", "bookmark", wiki()) },
          adapt: {
            terminal: {
              layout: { split: "row", sizes: [28, 72], children: ["tpages", "tpage"] },
              panels: {
                tpages: { title: "Pages", icon: "bookmark", spec: block("TreeList", { source: "docs" }) },
                tpage: { title: "Page", icon: "file", spec: block("Document", { mode: "read", path: "docs/workspaces.md" }) },
              },
            },
          },
        },
        {
          name: "Notebook", chrome: "none", theme: P.ink,
          layout: "notebook",
          panels: { notebook: panel("Notebook", "pencil", notebook()) },
          adapt: {
            terminal: {
              layout: { split: "row", sizes: [28, 72], children: ["tnotes", "tnote"] },
              panels: {
                tnotes: { title: "Notes", icon: "folder", spec: block("TreeList", { source: "files" }) },
                tnote: { title: "Note", icon: "pencil", spec: block("Document", { mode: "write", path: "notes/Workspaces as a DSL.md" }) },
              },
            },
          },
        },
        {
          // Living Room: a tvOS screen on the TV; elsewhere (and in the terminal) the same live data as panels.
          name: "Living Room", theme: P.cinema,
          layout: { split: "row", sizes: [58, 42], children: ["threads", { split: "column", children: ["projects", "activity"] }] },
          panels: {
            threads: { title: "Threads", icon: "threads", spec: block("ThreadList", { variant: "cards", filter: "active" }) },
            projects: { title: "Projects", icon: "folder", spec: block("Projects", {}) },
            activity: { title: "Activity", icon: "activity", spec: block("ActivityChart", { range: "14d" }) },
          },
          adapt: {
            tv: { layout: "tv", panels: { tv: { title: "Living Room", icon: "window", spec: LIVING_ROOM_TV() } } },
            terminal: {
              layout: { split: "row", sizes: [60, 40], children: ["tthreads", "tpulse"] },
              panels: {
                tthreads: { title: "Threads", icon: "threads", spec: block("ThreadList", { variant: "dense", filter: "active" }) },
                tpulse: { title: "Pulse", icon: "activity", spec: block("Pulse", {}) },
              },
            },
          },
        },
        {
          // Den: a Fire TV-style screen on the TV (ember's warm tokens over the same TV blocks).
          name: "Den", theme: P.ember,
          layout: { split: "row", sizes: [58, 42], children: ["brief", { split: "column", children: ["fleet", "projects"] }] },
          panels: {
            brief: { title: "Tonight", icon: "calendar", spec: block("ThreadRecap", { days: 1 }) },
            fleet: { title: "Fleet", icon: "activity", spec: block("Fleet", {}) },
            projects: { title: "Projects", icon: "folder", spec: block("Projects", {}) },
          },
          adapt: {
            tv: { layout: "tv", panels: { tv: { title: "Den", icon: "window", spec: DEN_TV() } } },
            terminal: {
              layout: { split: "row", sizes: [60, 40], children: ["tbrief", "tprojects"] },
              panels: {
                tbrief: { title: "Tonight", icon: "calendar", spec: block("ThreadRecap", { days: 1 }) },
                tprojects: { title: "Projects", icon: "folder", spec: block("Projects", {}) },
              },
            },
          },
        },
      ],
    },
  };
}
