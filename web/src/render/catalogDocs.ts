// Catalog group: documents and code (stream C; INVENTORY.md D1-D7): Document (a wiki page or a
// writing editor), Outline, PropertiesCard, SuggestedEdit, CodeEditor (with the agents working in
// the file), Terminal (under an owner header) and RunLog. The components are src/blocks/doc.tsx
// and src/blocks/ide.tsx; they render through registryDocs.tsx, the server checks what their
// schemas can't in internal/rux/next_validate_doc.go, and the terminal draws them in
// internal/rux/termui/blocks_doc.go and blocks_ide.go. Spread into BLOCKS in catalog.ts.

import { z } from "zod";
import type { BlockDef } from "./catalog";
import { ITEM_EVENTS_NOTE } from "./itemEvents";

/** Whether a path stays inside the workspace: relative, without ".." segments or backslashes. The server checks the same. */
export const docPathOK = (p: string) => !!p && !p.startsWith("/") && !p.includes("\\") && !p.split("/").includes("..");

const thread = z.string().optional().describe("thread id whose workspace holds the file; omitted = the selected thread");
const filePath = (what: string) => z.string().min(1).max(400).describe(`${what}, relative to the thread's workspace ("docs/workspaces.md"), without ".."`);
const name = z.string().min(1).max(60);

const runStep = z.object({
  text: z.string().min(1).max(200).describe('What the step checks or does ("collapses to a sheet below 900px")'),
  detail: z.string().max(80).optional().describe('Muted context after it ("phone, tablet")'),
  status: z.enum(["done", "running", "failed", "pending", "waiting"]).describe("done ✓, running (the spinning arc), failed ✕, pending, waiting (on you)"),
});

const propItem = z.object({
  label: z.string().min(1).max(40),
  value: z.union([z.string().max(300), z.array(z.string().max(80)).max(20)]),
  kind: z.enum(["text", "tags", "project", "agents", "file", "link"]).optional()
    .describe('How the value draws: tags as #pills, project as its glyph tile, agents as "lead: read + write" with marks, file as a source chip, link; by default from the label'),
});

export const DOC_BLOCKS = {
  Document: {
    group: "rux",
    props: z.object({
      thread,
      path: filePath("The file").optional().describe('The file, relative to the workspace ("docs/workspaces.md"); omitted = the file last opened in a FileExplorer'),
      mode: z.enum(["read", "write"]).optional()
        .describe("read (default): a wiki page: header with title, byline and file chips, the page in the theme's reading font and measure, tables, numbered code, an On this page outline; write: the writing editor: the page as you'd read it, each block turning into markdown when clicked, tasks you can tick, the frontmatter as a PropertiesCard, Cmd-S saves, a Source view"),
      outline: z.boolean().optional().describe("read: an On this page outline beside a wide page (default true; it steps aside when an Outline block is on screen)"),
      header: z.enum(["auto", "none"]).optional().describe("read: the page header (crumb, display title, byline, file and branch chips); auto (default) or none"),
      byline: z.object({
        maintainer: z.string().max(60).optional().describe('The project agent that maintains the page ("r-x"); default the frontmatter maintainer/project, else the thread\'s project'),
        edited: z.string().max(60).optional().describe('The thread that last edited it ("splitview")'),
        reviewed: z.union([z.boolean(), z.string().max(40)]).optional().describe('true = "reviewed by you", or who reviewed it'),
      }).optional().describe("read: who keeps the page (the frontmatter's maintainer, edited and reviewed keys say the same)"),
      properties: z.boolean().optional().describe("Show the frontmatter as a PropertiesCard above the page (default: in write mode when the file has frontmatter)"),
      ghost: z.string().max(600).optional().describe("write: a completion your agent offers at the end of the page, shown as ghost text (Tab accepts, Esc dismisses). Usually bound to state an agent fills"),
      highlight: z.array(z.string().min(1).max(300)).max(20).optional().describe("Passages to mark as an agent's change (the mint highlight). The page can also mark them itself with ==text=="),
    }),
    description: "A DOCUMENT: a markdown (or text) file in a thread's workspace. mode read is a wiki page (title, 'Maintained by' byline, chips, tables, numbered code, task lists, the agent's highlight, an outline); mode write is a calm writing editor for notes in the theme's reading font (a notebook). Pair it with a FileExplorer in a sidebar (opening a file shows it here), an Outline and PropertiesCard in an inspector, a SuggestedEdit under it. Fills its panel; takes no children.",
    slots: {
      header: "read: the page header ($item: {title, path, crumb, maintainer, edited, branch}); header none hides it",
      properties: "The PropertiesCard above the page, when it shows",
      outline: "read: the On this page column beside a wide page",
      footer: "The status line: saved or unsaved, the word count ($item: {status, words, dirty}); its Source and Save buttons stay",
      ghostHint: "write: the line under a ghost completion (Tab and Esc keep working)",
      empty: "Before a page is open (no thread, or no file yet)",
    },
  },
  Outline: {
    group: "rux",
    props: z.object({
      position: z.enum(["side", "sheet"]).optional().describe("side (default): an On this page column; sheet: a button that opens the list (narrow panels, phones)"),
      title: z.string().min(1).max(40).optional().describe('Its heading (default "On this page")'),
    }),
    description: "ON THIS PAGE: the headings of the Document on screen, the one being read in full text (it follows the scroll), jumping on click. Put it in an inspector beside a read-mode Document; the Document then drops its own outline. No children. " + ITEM_EVENTS_NOTE + " A row is a heading: {text, level, active, index}; pressing one jumps to it.",
    slots: {
      title: 'Its heading ("On this page")',
      item: "One heading inside its jump button, drawn per heading ($item: {text, level, active, index}; active is the one being read)",
      empty: "No page open, or a page with no headings",
    },
  },
  PropertiesCard: {
    group: "rux",
    props: z.object({
      fields: z.array(z.string().min(1).max(40)).max(20).optional().describe('Which frontmatter keys, in order (default all, then the file); add "file" for the path'),
      items: z.array(propItem).max(20).optional().describe("Fixed rows instead of the page's frontmatter"),
    }),
    description: "A page's PROPERTIES: the Document on screen's frontmatter (project, tags, agents and their permissions, the file) as a key/value card with chips, or the items you give. A write-mode Document already shows one above the page; use this block in an inspector or for fixed facts. No children.",
    slots: {
      item: "One property, drawn per row across both columns ($item: {label, value, kind}; value is a string or a list)",
      empty: "No page open, or no frontmatter",
    },
  },
  SuggestedEdit: {
    group: "rux",
    props: z.object({
      thread,
      path: filePath("The page it changes"),
      section: z.string().max(80).optional().describe('Where on the page ("Breakpoints")'),
      before: z.string().min(1).max(4000).describe("The exact text it replaces (must be on the page)"),
      after: z.string().max(4000).describe("The text it writes instead"),
      reason: z.string().max(300).optional().describe("Why, in the agent's words (\"PR #97 changed the tv row height, so this page is out of date.\")"),
      from: z.string().max(60).optional().describe('Who suggests it ("r-x", the project agent); default "Your agent"'),
      by: z.string().max(60).optional().describe('The thread it comes from ("splitview")'),
      consequence: z.string().max(120).optional().describe('What writing it does (default "Leaves an uncommitted change in the workspace")'),
    }),
    description: "An agent's SUGGESTED EDIT to a page: a Decision card with the diff (old struck, new in mint) in its body; 1 writes it to the file (uncommitted, nothing merges), 0 dismisses. Place it under or beside the Document it changes. No children. Its slots and option events are the Decision's (/event/item the option {key, label, detail, suggested, decline}).",
    slots: {
      header: 'The "Decision · source" line',
      question: "The reason",
      body: "Between the reason and the options (default: the diff)",
      option: "One option inside its button ($item: {key, label, detail, suggested, decline}); 1 writes, 0 dismisses",
      answered: "Replaces the options once answered ($item: {text})",
      footer: "The footnote under the options",
    },
  },
  CodeEditor: {
    group: "rux",
    props: z.object({
      thread,
      path: filePath("A file to open").optional(),
      presence: z.union([
        z.boolean(),
        z.object({
          agent: name.optional().describe('Who ("splitview"); default the file\'s thread'),
          lines: z.array(z.number().int().min(1).max(100000)).max(200).optional().describe("Lines it changed (1-based): a mint marker and wash"),
          cursor: z.object({ line: z.number().int().min(1).max(100000), col: z.number().int().min(0).max(10000).optional() }).optional().describe("Where its caret is"),
          state: z.enum(["editing", "reading", "waiting"]).optional(),
        }),
      ]).optional().describe("The agents in the file: true (default) shows a working thread's edits live (its changed lines and caret, \"splitview · editing\"); false hides them; an object fixes them"),
    }),
    description: "A code editor for files in the selected thread's workspace: tabs, syntax in the theme's colours, search, Cmd-S saves, and the agent working in the file (its changed lines and blinking caret). Wide panel; pair it with FileExplorer for an IDE and a Terminal or RunLog under it.",
    slots: {
      tabs: "Replaces the open files' tab strip",
      toolbar: "The bar under the tabs (path, status, Reload, Save); always shown when given",
      empty: "What it shows with no file open",
      footer: "A status line under the editor (none by default)",
    },
  },
  Terminal: {
    group: "rux",
    props: z.object({
      target: z.enum(["thread", "host"]).optional().describe("thread = a shell in the thread's guest (default); host = a shell on the host computer"),
      thread: z.string().optional().describe("thread id (target thread); omitted = the selected thread"),
      title: z.string().min(1).max(30).optional().describe('The header\'s name (default "Terminal")'),
    }),
    description: "A live terminal under an owner header (\"Terminal · ● splitview · zsh\": whose shell, where it runs): a shell inside a thread's guest, or on the host. Needs a wide or tall panel; under a CodeEditor in an IDE.",
    slots: {
      header: "Replaces the owner header line",
      actions: "The header's buttons (default: Switch to the selected thread, Reconnect)",
      empty: "What it shows with no thread to open a shell in",
      keys: "The touch key toolbar's buttons (on a touch screen)",
    },
  },
  RunLog: {
    group: "rux",
    props: z.object({
      thread: z.string().optional().describe("thread id whose run it is; omitted = the selected thread"),
      title: z.string().min(1).max(30).optional().describe('The header\'s name (default "Terminal")'),
      owner: name.optional().describe("Whose run (default the thread's title)"),
      shell: z.string().max(30).optional().describe('Where it runs (default "zsh")'),
      command: z.string().max(300).optional().describe('The command at the prompt ("pnpm test SplitView")'),
      steps: z.array(runStep).max(40).optional().describe("The steps; omitted = the thread's current step"),
    }),
    description: "An agent's RUN as structured steps under the terminal's owner header: the command, then ✓ done, the spinning arc on the running step, ✕ failed, each with muted context. Use it instead of a Terminal to show a test or build run readably. No children.",
    slots: {
      header: "Replaces the owner header line",
      command: "The command line at the prompt (shown when command is given)",
      step: "One step, drawn per step ($item: {text, status, detail}; status is done, running, failed, pending or waiting)",
      empty: "What it shows before anything has run",
    },
  },
} as const satisfies Record<string, BlockDef>;
