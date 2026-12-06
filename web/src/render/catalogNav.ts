// Catalog group: navigation and lists (stream B; INVENTORY.md §2.2 N1-N7, L1, L2, L4):
// WorkspaceHeader, Rail, Sidebar, SidebarSection, PinnedStrip, TabStrip, StatusBar, AgentPath,
// ThreadList, TreeList, FileExplorer and OptionList. Spread into BLOCKS in catalog.ts; each entry
// renders through registryNav.tsx, the server checks what its schema can't in
// internal/rux/next_validate_nav.go, and the terminal draws it in
// internal/rux/termui/blocks_nav.go (ThreadList: blocks_live.go; FileExplorer: blocks_ide.go).
//
// How they compose (the homescreen canvas's workspaces are settings of these):
//   a SplitPane sidebar (collapsible false, no title) holding a Sidebar: its header, search and
//   rail, then children: PinnedStrip, SidebarSection rows, a ThreadList or a TreeList;
//   a WorkspaceHeader over the panes; a TabStrip over documents; a StatusBar at the foot.
//
// Every region is a slot (render/slots.tsx): a header, a title, a search field, a row's insides
// (item, tab, crumb, option: drawn per row with the row as $item, navModel.ts navRowItem …).

import { z } from "zod";
import { ICON_NAMES } from "../ds/icons";
import { SIGNAL_STATUSES } from "../ds/signalsModel";
import type { BlockDef } from "./catalog";
import { ITEM_EVENTS_NOTE } from "./itemEvents";

// Kept local (not imported from catalog.ts) to avoid an import cycle; the same shape as there.
const NAV_ACTIONS = ["selectThread", "openBlock", "applyThemePreset", "askAgent", "navigate", "openOverlay", "closeOverlay", "setState", "pushState", "removeState"] as const;
const binding = z.object({
  action: z.enum(NAV_ACTIONS).describe("An action name"),
  params: z.record(z.string(), z.unknown()).optional().describe("The action's params"),
});
const status = z.enum(SIGNAL_STATUSES);
const glyph = z.string().min(1).max(2).describe('Two letters for a glyph tile ("rx")');
const label = z.string().min(1).max(60);
const id = z.string().min(1).max(80);

/** A row or tile of a Rail or SidebarSection. */
const navItem = z.object({
  id: id.optional().describe("Defaults to the label"),
  label,
  glyph: glyph.optional(),
  icon: z.enum(ICON_NAMES).optional().describe("An icon instead of a glyph tile"),
  status: status.optional().describe("A status shape instead of a glyph or icon"),
  badge: z.number().int().min(0).max(999).optional().describe("How many wait on you: an amber dot or count"),
  detail: z.string().max(40).optional().describe('Right-aligned mono text ("all context")'),
  active: z.boolean().optional().describe("The current one"),
  action: binding.optional().describe("What pressing it does"),
});

/** A node of a hand-written tree, four levels deep at most (spelled out, not recursive, so the
 *  JSON Schema the server checks has no $refs). */
const treeLeaf = z.object({
  id: id.optional().describe("Defaults to the labels' path"),
  label,
  glyph: glyph.optional().describe("A top-level item with a glyph and children is a project group header"),
  icon: z.enum(ICON_NAMES).optional(),
  marker: z.enum(["M", "A", "D"]).optional().describe("Git: changed, added, deleted"),
  status: status.optional().describe("working = an agent is editing it"),
  active: z.boolean().optional(),
});
const treeNode = treeLeaf.extend({
  children: z.array(treeLeaf.extend({
    children: z.array(treeLeaf.extend({ children: z.array(treeLeaf).max(60).optional() })).max(60).optional(),
  })).max(60).optional(),
});

const statusItem = z.object({
  kind: z.enum(["agent", "branch", "path", "text", "count", "needs"]).describe("agent: a status shape in the agents' green; branch and path: their icons; needs: an amber dot"),
  label: z.string().min(1).max(60),
  status: status.optional().describe("For agent"),
});

export const NAV_BLOCK_NAMES = ["WorkspaceHeader", "Rail", "Sidebar", "SidebarSection", "PinnedStrip", "TabStrip", "StatusBar", "AgentPath", "ThreadList", "TreeList", "FileExplorer", "OptionList"] as const;

export const NAV_BLOCKS = {
  WorkspaceHeader: {
    group: "content",
    props: z.object({
      variant: z.enum(["bar", "wordmark"]).optional().describe("bar (default): a glyph or project switcher with the branch, presence and actions (Code, Release Room); wordmark: the title in the display face with a centred search pill (Wiki)"),
      title: z.string().max(40).optional().describe("The workspace or project name; with switcher, the selected project's name is used"),
      glyph: glyph.optional().describe("A glyph tile before the title"),
      subtitle: z.string().max(60).optional().describe('Mono text after it: a branch ("feat/splitview") or a path'),
      switcher: z.enum(["projects"]).optional().describe("projects: the title opens a menu of projects; picking one sets /selection/project"),
      branch: z.enum(["selected"]).optional().describe("selected: the selected thread's branch as the subtitle"),
      search: z.object({
        placeholder: z.string().max(60).describe('"Search docs, or ask your agent"'),
        shortcut: z.string().max(8).optional().describe('A key hint shown in the pill ("⌘K")'),
      }).optional().describe("A centred search-or-ask pill; what's typed goes to your agent (askAgent)"),
      presence: z.boolean().optional().describe("The lead, its working helpers and you, on the right"),
      you: z.string().max(2).optional().describe('Your initial for presence ("C")'),
      actions: z.array(z.object({
        label: z.string().min(1).max(24), icon: z.enum(ICON_NAMES).optional(),
        variant: z.enum(["default", "primary", "tinted", "ghost", "inverted"]).optional(),
        action: binding.optional(),
      })).max(3).optional().describe('Buttons on the right ("Run")'),
    }),
    description: "A WORKSPACE'S TOP BAR, painted in the theme's chrome region: leading glyph/wordmark/project switcher (+ mono branch), an optional centred search-or-ask pill, trailing presence and up to 3 buttons. Put it first in a Stack above a SplitView, or at the top of a content pane. Takes no children.",
    slots: {
      leading: "The left group instead of the glyph, title and subtitle",
      title: "The title instead of the glyph tile and name (or the wordmark, or the project switcher)",
      search: "The centre instead of the search pill",
      trailing: "The right group instead of presence and actions",
      actions: "The buttons instead of actions (presence stays)",
    },
  },
  Rail: {
    group: "content",
    props: z.object({
      source: z.enum(["workspaces", "projects"]).optional().describe("workspaces (default): every workspace as a tile, the open one active, pressing switches; projects: project tiles with waiting counts, pressing sets /selection/project"),
      items: z.array(navItem).max(12).optional().describe("Hand-written tiles or icons instead of a source"),
      variant: z.enum(["tiles", "icons"]).optional().describe("tiles (default): 42px glyph tiles in a 68px strip (Team); icons: 40px icons in a 52px ribbon (Notebook)"),
      canAdd: z.boolean().optional().describe("A dashed + tile at the end (on.add fires; with no handler it asks your agent for a new workspace)"),
      lead: z.boolean().optional().describe("Your agent's button pinned at the foot (opens the lead)"),
      label: z.string().max(40).optional().describe("Accessible name"),
    }),
    description: `A narrow vertical strip at the far left, in the theme's rail region: workspaces or projects as glyph tiles with amber counts, or tool icons with the lead's button at the foot. Usually given to a Sidebar as its rail; on its own, give it a narrow column. Takes no children. ${ITEM_EVENTS_NOTE}`,
    slots: {
      item: "One tile's insides, inside the button that keeps pressing and focus ($item: {id, label, glyph, icon, status, badge, detail, active, selected})",
      trailing: "After the tiles instead of the dashed + tile",
      footer: "The foot instead of your agent's button",
    },
  },
  Sidebar: {
    group: "layout",
    props: z.object({
      title: z.string().max(40).optional().describe('"Messages", "Team", "Notebook"'),
      subtitle: z.string().max(60).optional().describe('Mono under the title ("~/Notes")'),
      variant: z.enum(["large", "compact"]).optional().describe("large (default): actions on top, a 30px title (Messages); compact: an 18px title with boxed actions inline (Team, Notebook)"),
      actions: z.array(z.object({ icon: z.enum(ICON_NAMES), label: z.string().min(1).max(40), action: binding.optional() })).max(3).optional().describe('Icon buttons ("pencil" compose → {"action":"navigate","params":{"to":"/new"}})'),
      search: z.string().max(60).optional().describe('A search field with this placeholder; it filters the ThreadList and SidebarSection rows inside (state /nav/query)'),
      rail: z.object({
        source: z.enum(["workspaces", "projects"]).optional(),
        items: z.array(navItem).max(12).optional(),
        variant: z.enum(["tiles", "icons"]).optional(),
        canAdd: z.boolean().optional(),
        lead: z.boolean().optional(),
      }).optional().describe("A Rail at its left edge, full height (same props as Rail)"),
    }),
    description: "A SIDEBAR COLUMN painted in the theme's sidebar region (dusk's dark sidebar shows here): a large or compact title, actions, a search field and an optional rail, then its children stacked and scrolling: PinnedStrip, SidebarSection, ThreadList, TreeList. Make it the only child of a SplitPane sidebar with collapsible false and no title. Every part is a slot: build your own header, title or search, and design the rows in its SidebarSections' item slot.",
    slots: {
      header: "The top instead of the title and actions (the search field, or the search slot, stays under it); the body still scrolls below",
      title: "The title (and subtitle) instead of the text",
      actions: "The buttons instead of actions",
      search: 'The search field instead of the default; a SearchField bound to {"$bindState": "/nav/query"} filters the lists inside',
      rail: "The left strip instead of rail (a Rail with slots of its own, or anything narrow)",
      footer: "A strip pinned under the scrolling body (an account row, a new-thread button)",
    },
  },
  SidebarSection: {
    group: "layout",
    props: z.object({
      title: z.string().max(40).optional().describe('An eyebrow ("Projects", "Threads")'),
      source: z.enum(["projects", "lead"]).optional().describe("projects: each project with a tile and an amber dot while something waits; pressing sets /selection/project. lead: your agent's row (\"Lead · all context\"); pressing selects its thread"),
      items: z.array(navItem).max(30).optional().describe("Hand-written rows instead of a source"),
      badge: z.enum(["dot", "count"]).optional().describe("How waiting shows: an amber dot (default) or the count"),
    }),
    description: `A sidebar section: an eyebrow and 36px rows (glyph tile, status shape or icon; label; mono detail; amber dot), static or live. Children (a ThreadList) follow the rows. Selection uses the theme's fill or tint. ${ITEM_EVENTS_NOTE}`,
    slots: {
      header: "The section's top instead of the eyebrow",
      title: "The eyebrow instead of the title text",
      item: "One row's insides, inside the row that keeps selection and keys ($item: {id, label, glyph, icon, status, badge, detail, active, selected})",
      empty: "What shows when it has no rows",
      footer: "After the rows and children (a \"Show all\" row)",
    },
  },
  PinnedStrip: {
    group: "content",
    props: z.object({
      source: z.enum(["projects"]).optional().describe("projects (default): your agent first, then each project with its waiting count pinging"),
      items: z.array(z.object({
        id: id.optional(), kind: z.enum(["lead", "project", "thread"]), name: label, glyph: glyph.optional(),
        badge: z.number().int().min(0).max(999).optional(), status: status.optional(), action: binding.optional(),
      })).max(8).optional().describe("Hand-written pins instead"),
      size: z.number().int().min(40).max(72).optional().describe("Tile edge in px (58 desktop, 60 phone)"),
    }),
    description: `The pinned row under a sidebar's search (Messages): 4 columns of big avatars, your agent's circle and project tiles with amber counts and their names. Pressing the lead selects its thread; a project sets /selection/project (bind a ThreadList's project to {\"$state\":\"/selection/project\"} to filter). ${ITEM_EVENTS_NOTE}`,
    slots: {
      item: "One pin's insides, inside its button ($item: {id, kind, name, glyph, badge, status, active})",
    },
  },
  TabStrip: {
    group: "layout",
    props: z.object({
      tabs: z.array(z.object({ id: id.optional(), label: z.string().min(1).max(40), dirty: z.boolean().optional(), agent: z.boolean().optional().describe("An agent is editing it: a green dot") })).min(1).max(12),
      value: z.string().optional().describe('The selected tab id; bind it with {"$bindState": "/path"}'),
      variant: z.enum(["editor", "document"]).optional().describe("editor (default): mono 12.5 with a 2px accent bar on the active tab (Code); document: the UI face, taller (Notebook)"),
      label: z.string().max(40).optional().describe("Accessible name"),
    }),
    description: `Document tabs over a pane, in the theme's chrome region. With children, child N is tab N's content; without, it's a strip whose value drives other blocks (on.change). ←/→ move between tabs. ${ITEM_EVENTS_NOTE} select fires when the open tab changes.`,
    slots: {
      tab: "One tab's insides, inside the tab button that keeps selection and keys ($item: {id, label, dirty, agent, active, index})",
      leading: "Before the tabs (a menu, a back button)",
      trailing: "After the tabs (a + button, a split toggle)",
    },
  },
  StatusBar: {
    group: "content",
    props: z.object({
      left: z.array(statusItem).max(6).optional().describe("Items on the left; omitted = live: the selected thread's project and how many agents work, its branch, its folder, what waits"),
      right: z.array(statusItem).max(6).optional().describe('Items on the right ("Ln 19, Col 61", "TSX")'),
      live: z.boolean().optional().describe("Prepend the live items even when left is given"),
    }),
    description: "A 28px mono footer in the theme's chrome region, with left and right item groups (Code, Notebook). Put it last in a Stack under the panes.",
    slots: {
      leading: "The left group instead of left (and the live items)",
      trailing: "The right group instead of right",
      item: "One status item, drawn per item on both sides ($item: {kind, label, status})",
    },
  },
  AgentPath: {
    group: "content",
    props: z.object({
      thread: z.string().min(1).max(80).optional().describe('"selected" (default) or a thread id: lead › project › task › thread, derived'),
      path: z.array(z.object({ level: z.enum(["lead", "manager", "thread", "subagent"]), label, status: status.optional(), glyph: glyph.optional() })).min(1).max(6).optional().describe("A hand-written path instead"),
      align: z.enum(["start", "center"]).optional(),
    }),
    description: `A breadcrumb of agents: ● Lead › ▢ r-x › ⟳ SplitView component. Each crumb but the last selects that agent's thread. Use in conversation and document headers. ${ITEM_EVENTS_NOTE}`,
    slots: {
      crumb: "One crumb's insides ($item: {level, label, status, glyph, id, index, last})",
      separator: "Between crumbs instead of the chevron",
    },
  },
  ThreadList: {
    group: "rux",
    props: z.object({
      filter: z.enum(["active", "all", "working", "waiting"]).optional().describe("active = not archived; working = agent busy; waiting = waiting for the user"),
      project: z.string().optional().describe('Only this project\'s threads (project id); {"$state":"/selection/project"} follows a PinnedStrip or SidebarSection'),
      compact: z.boolean().optional().describe("Older spelling of variant dense"),
      title: z.string().optional(),
      variant: z.enum(["rich", "flat", "dense", "cards"]).optional().describe("rich: 42px project tile with the status in its corner, title, time, mono project line, two-line preview (Messages; phones get flat automatically). flat: full-bleed rows, project · preview on one line (phones). dense: status shape, title, mono project (Team). cards: bordered cards, the selected one ringed in the agents' green (Code). Omitted: the plain list with a filter field"),
      nest: z.boolean().optional().describe("Sub-agents indented under their task (default true; flat: false); false leaves them out"),
      preview: z.boolean().optional().describe("Show the last message (default true)"),
      search: z.boolean().optional().describe("Its own filter field; without it, it follows the Sidebar's search"),
    }),
    description: `Live list of agent threads with status. Selecting one sets /selection/thread, which Chat and ThreadInfo follow (a routed workspace goes to /t/<id>). The lead is never a row; a manager is one only while it waits on you. Inside a Sidebar, give it a variant; on its own it fills its panel. ${ITEM_EVENTS_NOTE} Design the row yourself in the item slot (with any slot and no variant it draws rich rows).`,
    slots: {
      header: "The top instead of the title and search field",
      title: "The heading instead of the title text",
      search: 'The search field; a SearchField bound to {"$bindState": "/nav/query"} filters the list',
      item: "One row's insides, inside the row that keeps selection and keys ($item: {id, title, status, level, depth, glyph, project, meta, preview, updated, unread, time, selected})",
      empty: "What shows when no thread matches",
      loading: "What shows while the threads load",
    },
  },
  TreeList: {
    group: "rux",
    props: z.object({
      source: z.enum(["files", "docs", "notes"]).optional().describe("files (default): the selected thread's workspace; docs: its markdown pages; notes: the host's notes folders (not connected yet: give items)"),
      items: z.array(treeNode).max(60).optional().describe("A hand-written tree instead of a source; a top-level item with a glyph and children is a project group"),
      thread: z.string().optional().describe("thread id; omitted = the selected thread"),
      variant: z.enum(["mono", "sans"]).optional().describe("mono: 28px code rows (files default); sans: 32px rows in the UI face (notes, pages)"),
      group: z.enum(["project", "none"]).optional().describe("project: the files under their project's tile"),
      markers: z.boolean().optional().describe("M/A/D and the agent-editing dot on the right (default true)"),
      title: z.string().max(40).optional().describe('An eyebrow over it ("Explorer")'),
      root: z.string().max(80).optional().describe('Mono beside the title ("~/Notes")'),
      value: z.string().optional().describe('The selected item id; bind it with {"$bindState": "/path"} (items only)'),
    }),
    description: `A tree of files, pages or notes: chevrons, ←/→ fold, ↵ opens (a file in the CodeEditor or Document; select fires when a file or item opens). The explorer of Code (mono, markers, project group) and the page and note trees of Wiki and Notebook (sans, project groups). Fills its pane. ${ITEM_EVENTS_NOTE}`,
    slots: {
      header: "The top instead of the title and root",
      title: "The eyebrow instead of the title text",
      accessory: "Beside the title instead of the root path",
      item: "One row's insides, inside the row that keeps folding, selection and keys ($item: {id, label, depth, folder, open, group, glyph, icon, marker, status, active, selected})",
      empty: "What shows when the tree is empty",
      loading: "What shows while the files load",
      error: "What shows when the files can't load ($item.message is why)",
    },
  },
  FileExplorer: {
    group: "rux",
    props: z.object({
      thread: z.string().optional().describe("thread id; omitted = the selected thread"),
      variant: z.enum(["mono", "sans"]).optional(),
      group: z.enum(["project", "none"]).optional().describe("project: under the project's tile"),
      markers: z.boolean().optional().describe("M/A/D and the agent-editing dot (default true)"),
      filter: z.boolean().optional().describe("The filter field (default true)"),
      title: z.string().max(40).optional().describe("Replaces the thread's name in its bar"),
    }),
    description: `A file tree of the selected thread's workspace (its guest's checkout), with a refresh bar and a filter. Opening a file shows it in the CodeEditor block. Fills its panel; pair it with CodeEditor. For a bare explorer in a sidebar use TreeList. ${ITEM_EVENTS_NOTE}`,
    slots: {
      header: "The bar instead of the title and refresh button",
      title: "The bar's title instead of the thread's name",
      actions: "The bar's buttons instead of refresh",
      search: 'The filter field; a SearchField bound to {"$bindState": "/nav/query"} filters the files',
      item: "One row's insides, as TreeList's ($item: {id, label, depth, folder, open, group, glyph, icon, marker, status, active, selected})",
      empty: "What shows when there are no files (or none match)",
      footer: "A strip under the tree",
    },
  },
  OptionList: {
    group: "controls",
    props: z.object({
      source: z.enum(["workspaces", "projects", "threads"]).optional().describe("Live options; picking a workspace switches to it, a thread selects it"),
      items: z.array(z.object({ id, label, detail: z.string().max(60).optional(), glyph: glyph.optional(), status: status.optional() })).max(40).optional().describe("Hand-written options"),
      title: z.string().max(40).optional().describe('An eyebrow ("Workspaces")'),
      query: z.string().max(80).optional().describe('Filters and highlights; bind it to a field with {"$state": "/path"}'),
      value: z.union([z.string(), z.array(z.string())]).optional().describe('The picked id (ids with multi); bind with {"$bindState": "/path"}'),
      multi: z.boolean().optional().describe("Check several"),
      create: z.string().max(40).optional().describe('A dashed "new …" row at the end (on.create)'),
      hints: z.boolean().optional().describe("Key hints in the header (↑↓ move · ↵ pick · esc)"),
    }),
    description: `A popover-style list to pick from (the void's @ picker, a guest picker): an eyebrow and key hints, rows with a glyph or status, the query highlighted, a mono detail, ↵ on the focused row, and an optional dashed \"new …\" row. ↑↓ ↵ work. Use in a popover overlay or a sheet; on.select fires with the pick. ${ITEM_EVENTS_NOTE}`,
    slots: {
      header: "The top instead of the eyebrow and key hints",
      title: "The eyebrow instead of the title text",
      accessory: "Beside the title instead of the key hints",
      option: "One option's insides, inside the row that keeps picking and keys ($item: {id, label, detail, glyph, status, selected, before, match, after}: the label split around the query)",
      empty: "What shows when nothing matches",
      footer: "The create row's insides (it still fires on.create): give create too, or the footer alone",
    },
  },
} as const satisfies Record<string, BlockDef>;
