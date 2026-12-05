// The Messages starter: a workspace as a tree of routes (the workspace document v2, routes.ts),
// composed only from catalog blocks after the Messages, MessagesNew, MessagesPhone and Routes
// artboards (docs/design/agentic-os-homescreen, INVENTORY.md §3.3), in the daylight preset with
// accent-filled selection. It draws its own chrome (chrome "none": no app top bar):
//
//   /                 Sidebar(large "Messages", compose → /new, search) › PinnedStrip + ThreadList(rich)
//                     beside an empty state
//   /t/:thread        the same sidebar beside Conversation(bubbles): its centred header (agent path
//                     and source chips, info → /t/:thread/info), the stream with attachment cards,
//                     the inline decision and the working line, and the pill composer
//   /t/:thread/files  panels: files, the editor and a shell in the thread's guest
//   /t/:thread/info   a dialog over the thread: its details (linkable)
//   /new              a sheet over the list: NewThread's form rows (linkable)
//   /p/:project       one project's threads beside its conversation
//
// On a phone the SplitView stacks by itself (the list, then the thread pushed over it) and the
// ThreadList turns flat; the terminal gets a list beside the conversation (adapt.terminal).
// Picking a thread goes to /t/<id>; `rux ws Messages /t/97/files` opens the same view in the
// terminal. It's plain data (no imports from setup.ts, which lists it in STARTERS).

import type { Spec } from "@json-render/core";
import { WORKSPACE_PRESETS } from "../ds/presets";
import type { Setup, WorkspaceDef } from "./setup";

type El = { type: string; props?: Record<string, unknown>; children?: El[]; on?: unknown };
let seq = 0;
/** A flat spec from a nested tree, with readable keys. */
function spec(root: El): Spec {
  const elements: Spec["elements"] = {};
  const walk = (e: El): string => {
    const key = `${e.type.toLowerCase()}-m${++seq}`;
    const children = e.children?.map(walk);
    elements[key] = { type: e.type, props: e.props ?? {}, ...(children ? { children } : {}), ...(e.on ? { on: e.on } : {}) } as Spec["elements"][string];
    return key;
  };
  return { root: walk(root), elements };
}
const go = (to: string) => ({ action: "navigate", params: { to } });
const open = (id: string) => ({ action: "openOverlay", params: { id } });
const one = (type: string, props: Record<string, unknown> = {}) => spec({ type, props });

/** The sidebar every page shares: the large title with compose and filters, search, the pins and the threads. */
const sidebar = (): El => ({
  type: "SplitPane",
  props: { width: 340, minWidth: 280, maxWidth: 440, collapsible: false },
  children: [{
    type: "Sidebar",
    props: {
      title: "Messages", variant: "large", search: "Search threads and projects",
      actions: [{ icon: "pencil", label: "New thread", action: go("/new") }, { icon: "filter", label: "Filters", action: open("filters") }],
    },
    children: [
      { type: "PinnedStrip", props: { source: "projects" } },
      { type: "ThreadList", props: { variant: "rich", filter: { $state: "/ui/messages/filter" }, project: { $state: "/selection/project" } } },
    ],
  }],
});

const home: Spec = spec({
  type: "SplitView", props: { id: "messages", label: "Threads and conversation" },
  children: [
    sidebar(),
    {
      type: "SplitPane", props: {},
      children: [{
        type: "Stack", props: { padding: 4, gap: 3, align: "center" },
        children: [
          { type: "Heading", props: { text: "No conversation open", level: 2 } },
          { type: "Text", props: { text: "Pick a thread on the left, or start one in its own guest.", tone: "muted" } },
          { type: "Button", props: { label: "New thread", icon: "plus", variant: "primary" }, on: { press: go("/new") } },
        ],
      }],
    },
  ],
});

const conversation: Spec = spec({
  type: "SplitView", props: { id: "messages", label: "Threads and conversation" },
  children: [
    sidebar(),
    {
      type: "SplitPane", props: {},
      children: [{ type: "Conversation", props: { thread: "selected", density: "bubbles", header: "centered", composer: "pill" }, on: { info: go("/t/:thread/info") } }],
    },
  ],
});

const more: Spec = spec({
  type: "Stack", props: { gap: 1, padding: 1 },
  children: [
    { type: "Button", props: { label: "Files and shell", icon: "folder", variant: "ghost" }, on: { press: go("/t/:thread/files") } },
    { type: "Button", props: { label: "Thread details", icon: "info", variant: "ghost" }, on: { press: go("/t/:thread/info") } },
    { type: "Button", props: { label: "New thread", icon: "plus", variant: "ghost" }, on: { press: go("/new") } },
  ],
});

const info: Spec = spec({
  type: "Stack", props: { gap: 3, padding: 1 },
  children: [
    { type: "ThreadInspector", props: { sections: ["started", "plan", "details"] } },
    {
      type: "Row", props: { justify: "end" },
      children: [{ type: "Button", props: { label: "Done", variant: "primary" }, on: { press: go("..") } }],
    },
  ],
});

const filters: Spec = spec({
  type: "Stack", props: { gap: 3, padding: 3 },
  children: [
    { type: "Heading", props: { text: "Show", level: 3 } },
    {
      type: "SegmentedControl",
      props: {
        label: "Threads to show",
        options: [{ id: "active", label: "Active" }, { id: "working", label: "Working" }, { id: "waiting", label: "Waiting" }, { id: "all", label: "All" }],
        value: { $bindState: "/ui/messages/filter" },
      },
    },
    { type: "Text", props: { text: "Waiting threads need you: a decision or a question.", tone: "muted", size: "sm" } },
  ],
});


export const MESSAGES_WORKSPACE: Omit<WorkspaceDef, "id"> = {
  name: "Messages",
  chrome: "none",
  theme: WORKSPACE_PRESETS.daylight,
  // The "/" route: the list beside an empty state.
  layout: "messages",
  panels: { messages: { title: "Messages", icon: "chat", spec: home } },
  // The terminal: the dense list beside the conversation (and its agent path).
  adapt: {
    terminal: {
      layout: { split: "row", sizes: [34, 66], children: ["tlist", "tchat"] },
      panels: {
        tlist: { title: "Messages", icon: "chat", spec: one("ThreadList", { variant: "dense", filter: "active" }) },
        tchat: { title: "Conversation", icon: "chat", spec: one("Conversation", { density: "bubbles" }) },
      },
    },
  },
  routes: {
    "/t/:thread": {
      title: "Conversation",
      scene: conversation,
      overlays: {
        more: { kind: "menu", title: "More", spec: more },
        details: { kind: "popover", title: "Details", spec: one("ThreadInspector", { sections: ["details"] }) },
      },
    },
    "/t/:thread/files": {
      title: "Files",
      layout: { split: "row", sizes: [22, 78], children: ["files", { split: "column", sizes: [64, 36], children: ["editor", { tabs: ["term", "chat"] }] }] },
      panels: {
        files: { title: "Files", icon: "folder", spec: one("TreeList", { source: "files", title: "Files" }) },
        editor: { title: "Editor", icon: "code", spec: one("CodeEditor") },
        term: { title: "Shell", icon: "terminal", spec: one("Terminal", { target: "thread" }) },
        chat: { title: "Conversation", icon: "chat", spec: one("Conversation", { density: "bubbles", header: "none" }) },
      },
    },
    "/t/:thread/info": { title: "Details", present: "dialog", scene: info },
    "/new": { title: "New thread", present: "sheet", over: "/", scene: one("NewThread") },
    "/p/:project": {
      title: "Project",
      scene: spec({
        type: "SplitView", props: { id: "messages-project", label: "A project's threads and its agent" },
        children: [
          { type: "SplitPane", props: { title: "Threads", width: 340 }, children: [{ type: "ThreadList", props: { variant: "rich", project: { $state: "/route/params/project" } } }] },
          { type: "SplitPane", props: {}, children: [{ type: "Conversation", props: { density: "bubbles" } }] },
        ],
      }),
    },
  },
  overlays: {
    filters: { kind: "drawer", title: "Filters", anchor: "end", spec: filters },
  },
};

export const MESSAGES_STARTER: { id: string; name: string; description: string; setup: Setup } = {
  id: "messages",
  name: "Messages",
  description: "A messages app as routes: the list, a conversation, its files, and a new-thread sheet you can link to.",
  setup: { summary: "Messages: a workspace of routes. Pick a thread to open /t/<id>; files, details and new threads each have their own address.", workspaces: [MESSAGES_WORKSPACE] },
};
