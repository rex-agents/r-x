// The Messages starter: a workspace as a tree of routes (the workspace document v2, routes.ts),
// after the Routes and MessagesNew artboards (docs/design/agentic-os-homescreen):
//
//   /                 the thread list beside an empty state
//   /t/:thread        the list beside the conversation (its own "more" menu and details popover)
//   /t/:thread/files  panels: files, the editor and a shell in the thread's guest
//   /t/:thread/info   a dialog over the thread: its details (linkable)
//   /new              a sheet over the list: start a thread (linkable)
//   /p/:project       one project's threads
//
// Picking a thread goes to /t/<id>; `rux ws Messages /t/97/files` opens the same view in the
// terminal. It's plain data (no imports from setup.ts, which lists it in STARTERS).

import type { Spec } from "@json-render/core";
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

/** The sidebar every page shares: the threads, a new-thread button and the filters drawer. */
const sidebar = (): El => ({
  type: "SplitPane",
  props: {
    title: "Messages", width: 320, minWidth: 260, maxWidth: 440,
    actions: [
      { icon: "plus", label: "New thread", action: go("/new") },
      { icon: "filter", label: "Filters", action: open("filters") },
    ],
  },
  children: [{ type: "ThreadList", props: { filter: { $state: "/ui/messages/filter" }, compact: true } }],
});

const home: Spec = spec({
  type: "SplitView", props: { id: "messages", label: "Threads and conversation" },
  children: [
    sidebar(),
    {
      type: "SplitPane", props: { title: "Messages" },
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
      type: "SplitPane",
      props: {
        title: "Conversation",
        actions: [
          { icon: "folder", label: "Files", action: go("/t/:thread/files") },
          { icon: "info", label: "Details", action: open("details") },
          { icon: "dots", label: "More", action: open("more") },
        ],
      },
      children: [{ type: "Chat", props: {} }],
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
    { type: "ThreadInfo", props: {} },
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
  theme: { name: "Daylight", mode: "light", colors: { background: "#ffffff", surface: "#f5f5f7", text: "#1d1d1f", accent: "#2f6bff" }, fonts: { sans: "Inter", display: "Inter", mono: "Geist Mono" }, shape: { radius: 10, gap: 0 }, density: "cozy" },
  // The "/" route: the list beside an empty state.
  layout: "messages",
  panels: { messages: { title: "Messages", icon: "chat", spec: home } },
  routes: {
    "/t/:thread": {
      title: "Conversation",
      scene: conversation,
      overlays: {
        more: { kind: "menu", title: "More", spec: more },
        details: { kind: "popover", title: "Details", spec: one("ThreadInfo") },
      },
    },
    "/t/:thread/files": {
      title: "Files",
      layout: { split: "row", sizes: [22, 78], children: ["files", { split: "column", sizes: [64, 36], children: ["editor", { tabs: ["term", "chat"] }] }] },
      panels: {
        files: { title: "Files", icon: "folder", spec: one("FileExplorer") },
        editor: { title: "Editor", icon: "code", spec: one("CodeEditor") },
        term: { title: "Shell", icon: "terminal", spec: one("Terminal", { target: "thread" }) },
        chat: { title: "Conversation", icon: "chat", spec: one("Chat", { showTools: false }) },
      },
    },
    "/t/:thread/info": { title: "Details", present: "dialog", scene: info },
    "/new": { title: "New thread", present: "sheet", over: "/", scene: one("NewThread") },
    "/p/:project": {
      title: "Project",
      layout: { split: "row", sizes: [34, 66], children: ["pthreads", "pchat"] },
      panels: {
        pthreads: { title: "Threads", icon: "threads", spec: one("ThreadList", { project: { $state: "/route/params/project" }, compact: true }) },
        pchat: { title: "Conversation", icon: "chat", spec: one("Chat") },
      },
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
