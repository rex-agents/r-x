// The "homescreen" starter (?starter=homescreen): the workspaces of the Agentic OS homescreen
// canvas (docs/design/agentic-os-homescreen, "Workspaces: one language, a token theme each"), each
// built from catalog blocks with its artboard's theme preset (ds/presets.ts). Same agents and
// blocks everywhere; only the routing and the tokens change.
//
// A function, not a constant: setup.ts lists it in STARTERS, and this module uses setup.ts's spec
// helper, so it's built when STARTERS is (after setup.ts has loaded), not at import.

import type { Spec } from "@json-render/core";
import { WORKSPACE_PRESETS } from "../ds/presets";
import { spec, type Setup } from "./setup";

const block = (type: string, props: Record<string, unknown> = {}) => spec({ type, props });
const newThread = { icon: "plus", label: "New thread", action: { action: "openBlock", params: { block: "NewThread", title: "New thread" } } };
const files = { type: "FileExplorer", props: {} };

/** Living Room (tvOS, cinema): the tab bar on top, live shelves of what's working and waiting, the numbers, the activity. */
const LIVING_ROOM_TV: () => Spec = () => spec({
  type: "TVScreen", props: { label: "Living Room" },
  children: [{
    type: "TVTabBar",
    props: { label: "Living Room", tabs: [{ label: "Home", icon: "house" }, { label: "Threads", icon: "threads" }, { label: "Activity", icon: "activity" }] },
    children: [
      {
        type: "TVSection", props: {},
        children: [
          { type: "TVShelf", props: { title: "Working now", source: "threads", filter: "working", cardSize: "large", empty: "No agents are working right now" } },
          { type: "TVShelf", props: { title: "Waiting for you", source: "threads", filter: "waiting", empty: "Nothing's waiting on you" } },
          {
            type: "TVSection", props: { columns: 4 },
            children: [
              { type: "TVStatTile", props: { label: "Working", live: "working", icon: "bolt", tone: "success" } },
              { type: "TVStatTile", props: { label: "Waiting for you", live: "waiting", icon: "bell", tone: "warning" } },
              { type: "TVStatTile", props: { label: "Active threads", live: "threads", icon: "threads", tone: "accent" } },
              { type: "TVStatTile", props: { label: "Guests running", live: "guests", icon: "server", tone: "info" } },
            ],
          },
        ],
      },
      { type: "TVList", props: { title: "Every active thread", source: "threads", filter: "active", limit: 12 } },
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

/** Den (Fire TV style, ember): a featured brief up top, then rows of small tiles: what needs you and what's working. */
const DEN_TV: () => Spec = () => spec({
  type: "TVScreen", props: { label: "Den" },
  children: [{
    type: "TVTabBar",
    props: { label: "Den", tabs: [{ label: "Home", icon: "house" }, { label: "Threads", icon: "threads" }, { label: "Library", icon: "bookmark" }] },
    children: [
      {
        type: "TVSection", props: {},
        children: [
          { type: "TVHero", props: { eyebrow: "From your lead agent", title: "Tonight's brief", summary: "What's running, what's ready for review and what needs you, live from your agents.", icon: "sparkle", tone: "accent" } },
          {
            type: "TVSection", props: { columns: 3 },
            children: [
              { type: "TVStatTile", props: { label: "Working", live: "working", icon: "bolt", tone: "success" } },
              { type: "TVStatTile", props: { label: "Need you", live: "waiting", icon: "bell", tone: "warning" } },
              { type: "TVStatTile", props: { label: "Active threads", live: "threads", icon: "threads", tone: "accent" } },
            ],
          },
          { type: "TVShelf", props: { title: "Needs you", source: "threads", filter: "waiting", cardSize: "small", empty: "Nothing needs you tonight" } },
          { type: "TVShelf", props: { title: "Threads", source: "threads", filter: "working", cardSize: "small", empty: "No agents are working right now" } },
        ],
      },
      { type: "TVList", props: { title: "Threads", source: "threads", filter: "active", limit: 12 } },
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

export function homescreenStarter(): { id: string; name: string; description: string; setup: Setup } {
  const P = WORKSPACE_PRESETS;
  return {
    id: "homescreen",
    name: "Homescreen",
    description: "The homescreen canvas's workspaces, one theme each: Messages, Team, Code, Wiki, Notebook and two TV rooms.",
    setup: {
      summary: "Seven workspaces in one language, each with its own token theme: Messages (daylight), Team (dusk), Code (graphite), Wiki (paper), Notebook (ink), Living Room (cinema) and Den (ember).",
      workspaces: [{
        // Messages: conversations beside the chat, details on demand.
        name: "Messages", theme: P.daylight,
        layout: "messages",
        panels: {
          messages: {
            title: "Messages", icon: "chat",
            spec: spec({
              type: "SplitView", props: { id: "messages", label: "Conversations and chat" },
              children: [
                { type: "SplitPane", props: { title: "Messages", width: 340, minWidth: 280, maxWidth: 440, actions: [newThread] }, children: [{ type: "ThreadList", props: { filter: "active" } }] },
                { type: "SplitPane", props: {}, children: [{ type: "Chat", props: {} }] },
                { type: "SplitPane", props: { title: "Details", width: 300, collapsed: true }, children: [{ type: "ThreadInfo", props: {} }] },
              ],
            }),
          },
        },
      }, {
        // Team: projects and threads as channels, the lead's channel in the middle, the thread open beside it.
        name: "Team", theme: P.dusk,
        layout: "team",
        panels: {
          team: {
            title: "Team", icon: "user",
            spec: spec({
              type: "SplitView", props: { id: "team", label: "Channels, the lead's channel and a thread" },
              children: [
                { type: "SplitPane", props: { title: "Team", tabs: ["Threads", "Projects"], width: 280, actions: [newThread] }, children: [{ type: "ThreadList", props: { filter: "active", compact: true } }, { type: "Projects", props: {} }] },
                { type: "SplitPane", props: { title: "Lead" }, children: [{ type: "LeadChat", props: {} }] },
                { type: "SplitPane", props: { title: "Thread", tabs: ["Chat", "Details"], width: 380 }, children: [{ type: "Chat", props: { showTools: false } }, { type: "ThreadInfo", props: {} }] },
              ],
            }),
          },
        },
      }, {
        // Code: explorer, editor over the terminal, the project's threads and conversation on the right.
        name: "Code", theme: P.graphite,
        layout: { split: "row", sizes: [18, 56, 26], children: ["files", { split: "column", sizes: [68, 32], children: ["editor", "term"] }, { split: "column", sizes: [36, 64], children: ["threads", "chat"] }] },
        panels: {
          files: { title: "Explorer", icon: "folder", spec: block("FileExplorer", {}) },
          editor: { title: "Editor", icon: "code", spec: block("CodeEditor", {}) },
          term: { title: "Terminal", icon: "terminal", spec: block("Terminal", { target: "thread" }) },
          threads: { title: "Threads", icon: "threads", spec: block("ThreadList", { filter: "active", compact: true }) },
          chat: { title: "Conversation", icon: "chat", spec: block("Chat", { showTools: false }) },
        },
      }, {
        // Wiki: pages on the left, the page with its outline, your agent on demand.
        name: "Wiki", theme: P.paper,
        layout: "wiki",
        panels: {
          wiki: {
            title: "Wiki", icon: "bookmark",
            spec: spec({
              type: "SplitView", props: { id: "wiki", label: "Pages, the page and your agent" },
              children: [
                { type: "SplitPane", props: { title: "Pages", width: 260 }, children: [files] },
                { type: "SplitPane", props: {}, children: [{ type: "Document", props: { mode: "read" } }] },
                { type: "SplitPane", props: { title: "Your agent", width: 320, collapsed: true }, children: [{ type: "LeadChat", props: {} }] },
              ],
            }),
          },
        },
      }, {
        // Notebook: notes on the left, a writing editor, the agent graph and your agent beside it.
        name: "Notebook", theme: P.ink,
        layout: "notebook",
        panels: {
          notebook: {
            title: "Notebook", icon: "pencil",
            spec: spec({
              type: "SplitView", props: { id: "notebook", label: "Notes, the note and what links to it" },
              children: [
                { type: "SplitPane", props: { title: "Notebook", width: 260 }, children: [files] },
                { type: "SplitPane", props: {}, children: [{ type: "Document", props: { mode: "write" } }] },
                { type: "SplitPane", props: { title: "Linked", tabs: ["Graph", "Agent"], width: 320 }, children: [{ type: "AgentMap", props: {} }, { type: "LeadChat", props: {} }] },
              ],
            }),
          },
        },
      }, {
        // Living Room: a tvOS screen on the TV; elsewhere the same live data as panels.
        name: "Living Room", theme: P.cinema,
        layout: { split: "row", sizes: [58, 42], children: ["threads", { split: "column", children: ["pulse", "activity"] }] },
        panels: {
          threads: { title: "Threads", icon: "threads", spec: block("ThreadList", { filter: "active" }) },
          pulse: { title: "Pulse", icon: "activity", spec: block("Pulse", {}) },
          activity: { title: "Activity", icon: "activity", spec: block("ActivityChart", { range: "14d" }) },
        },
        adapt: { tv: { layout: "tv", panels: { tv: { title: "Living Room", icon: "window", spec: LIVING_ROOM_TV() } } } },
      }, {
        // Den: a Fire TV-style screen on the TV (ember's warm tokens over the same TV blocks).
        name: "Den", theme: P.ember,
        layout: { split: "row", sizes: [58, 42], children: ["brief", { split: "column", children: ["fleet", "projects"] }] },
        panels: {
          brief: { title: "Tonight", icon: "calendar", spec: block("ThreadRecap", { days: 1 }) },
          fleet: { title: "Fleet", icon: "activity", spec: block("Fleet", {}) },
          projects: { title: "Projects", icon: "folder", spec: block("Projects", {}) },
        },
        adapt: { tv: { layout: "tv", panels: { tv: { title: "Den", icon: "window", spec: DEN_TV() } } } },
      }],
    },
  };
}
