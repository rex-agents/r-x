// The daily brief block for the catalog (src/blocks/recap.tsx, rules in recapModel.ts). Spread into
// BLOCKS in catalog.ts. Workspace specs can't bind ListRows to live threads, so a daily brief built
// by hand goes stale; ThreadRecap renders the same insetGrouped ListSection/ListRow design from
// real threads and keeps it current.

import { z } from "zod";
import { ITEM_EVENTS_NOTE } from "./itemEvents";

export const RECAP_BLOCKS = {
  ThreadRecap: {
    group: "rux",
    props: z.object({
      days: z.number().int().min(1).max(14).optional()
        .describe("Day sections to show, today included (default 2: Today and Yesterday)"),
      project: z.string().min(1).max(80).optional().describe("Only this project's threads (project id or name)"),
      showFinished: z.boolean().optional()
        .describe("Include threads that are done, asleep or archived (default true); false shows only threads still at work, plus Needs you"),
    }),
    description: "THE DAILY BRIEF: a live, Settings-style list (insetGrouped sections) of real threads on every authority. \"Needs you\" (questions and decisions waiting, failed threads, threads stuck starting), \"Today\" (working threads first, with a running indicator) and one section per earlier day (\"Yesterday · Dec 4\"). Each row: a status icon and tone, the title, the project and the agent's latest message, the PR number or status, and a disclosure chevron. Tapping a row sets /selection/thread, so Chat and ThreadInfo follow it. Use it instead of hand-written ListRows for any daily brief, inbox or \"what's going on\" list. Fills its panel; a natural SplitView sidebar beside Chat. " + ITEM_EVENTS_NOTE,
    slots: {
      group: "A section's header, drawn per section ($item: {id, header, total, more})",
      item: "One thread's row, drawn per row inside the row's button, which keeps selection ($item: {id, title, subtitle, value, icon, tone, state, running})",
      empty: "What an empty Today shows",
      footer: "A section's \"N more\" row, inside its button ($item: the section, as group's)",
    },
  },
} as const;
