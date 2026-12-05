// The Document block for the catalog (src/blocks/doc.tsx): a markdown file in a thread's
// workspace, read as a wiki page or written in a plain text editor. It's the page of the
// homescreen canvas's Wiki workspace and the editor of its Notebook. Spread into BLOCKS in
// catalog.ts; the server checks its structure in internal/rux/next_validate_doc.go.

import { z } from "zod";

/** Whether a path stays inside the workspace: relative, without ".." segments or backslashes. The server checks the same. */
export const docPathOK = (p: string) => !!p && !p.startsWith("/") && !p.includes("\\") && !p.split("/").includes("..");

export const DOC_BLOCKS = {
  Document: {
    group: "rux",
    props: z.object({
      thread: z.string().optional().describe("thread id whose workspace holds the file; omitted = the selected thread"),
      path: z.string().min(1).max(400).optional()
        .describe('The file, relative to the workspace ("docs/workspaces.md"); omitted = the file last opened in a FileExplorer'),
      mode: z.enum(["read", "write"]).optional()
        .describe("read (default): the markdown rendered as a page with an On this page outline; write: a plain text editor with a word count and Save (Cmd-S), a Preview toggle"),
      outline: z.boolean().optional().describe("Show the On this page outline beside a wide page (default true)"),
    }),
    description: "A DOCUMENT: a markdown (or text) file in a thread's workspace. mode read is a wiki page (headings, lists, tables, code, an On this page outline); mode write is a calm writing editor for notes. Pair it with a FileExplorer in a sidebar: opening a file there shows it here. Fills its panel; takes no children.",
  },
} as const;
