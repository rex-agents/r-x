// Signals for the catalog (src/ds/signals.tsx, rules in src/ds/signalsModel.ts): an agent's mark
// by level, a status badge and the Decision card. Spread into BLOCKS in catalog.ts. The server
// checks what a schema can't (internal/rux/next_validate_signals.go), and the terminal draws the
// same blocks (internal/rux/termui/signals.go).

import { z } from "zod";
import { AGENT_LEVELS, SIGNAL_STATUSES } from "../ds/signalsModel";
import { ITEM_EVENTS_NOTE } from "./itemEvents";

// The same list as ds/signals.tsx DECISION_VARIANTS (kept here so the catalog doesn't import React).
const DECISION_VARIANTS = ["card", "inline", "row", "permission", "tv"] as const;

// Kept local (not imported from catalog.ts) to avoid an import cycle; the same shape as there.
const SIGNAL_ACTIONS = ["selectThread", "openBlock", "applyThemePreset", "askAgent", "setState", "pushState", "removeState"] as const;
const binding = z.object({
  action: z.enum(SIGNAL_ACTIONS).describe("An action name"),
  params: z.record(z.string(), z.unknown()).optional().describe("The action's params"),
});
const status = z.enum(SIGNAL_STATUSES);
const thread = z.string().min(1).max(80);

export const SIGNAL_BLOCK_NAMES = ["AgentMark", "StatusBadge", "Decision"] as const;

export const SIGNAL_BLOCKS = {
  AgentMark: {
    group: "content",
    props: z.object({
      level: z.enum(AGENT_LEVELS).optional().describe("lead (filled dot), manager (outlined tile with the project's monogram), thread (its status shape), subagent (hollow). Taken from the thread when omitted"),
      status: status.optional().describe("For a thread or subagent: what it's doing"),
      label: z.string().min(1).max(60).optional().describe("The agent's name, shown beside the mark (a manager's project)"),
      detail: z.string().max(120).optional().describe("Muted text after the name: guest · branch · model · spend"),
      thread: thread.optional().describe('A thread id, or "selected": the mark, name and status of that live thread'),
    }),
    description: "An agent's mark by level, the same everywhere: ◉ lead, ◆ manager, ● thread, ◦ sub-agent, optionally with its name. Use in hand-built agent lists and headers; ThreadList already draws marks.",
  },
  StatusBadge: {
    group: "content",
    props: z.object({
      status: status.optional().describe("provisioning, working, idle, waiting (for you), failed, done. Give status or thread"),
      thread: thread.optional().describe('A thread id, or "selected": that live thread\'s status'),
      label: z.string().min(1).max(40).optional().describe('Replaces the word ("Waiting for you"); keep it a status word'),
      compact: z.boolean().optional().describe("Shape only (the word stays for screen readers)"),
    }),
    description: "A thread status as a shape and a word, never color alone: dashed ring provisioning, turning arc working, ring idle, amber dot waiting for you, ✕ failed, ✓ done. Use it instead of a Badge for agent and thread states.",
  },
  Decision: {
    group: "rux",
    props: z.object({
      thread: thread.optional().describe('Live: a thread id, "selected" (the default) or "next" (the oldest decision waiting anywhere; answer it and the next shows). Answering goes to the agent that asked'),
      question: z.string().min(1).max(300).optional().describe("Static: the question. With it, give options; leave thread out"),
      source: z.string().min(1).max(60).optional().describe('Static: who asks, e.g. "rox-macos manager"'),
      age: z.string().min(1).max(12).optional().describe('Static: how long it has waited, e.g. "3d"'),
      options: z.array(z.object({
        label: z.string().min(1).max(60),
        detail: z.string().max(120).optional(),
        action: binding.optional().describe("What choosing it does"),
      })).min(1).max(9).optional().describe("Static: 1-9 options, numbered in order; 0 always declines"),
      declineLabel: z.string().min(1).max(30).optional().describe('The 0 option\'s label (default "Not now"; "Deny" for permission)'),
      variant: z.enum(DECISION_VARIANTS).optional().describe('The frame: "card" (default; a standalone card), "inline" (a message in a conversation: a tailed bubble), "row" (a one-line amber notice with the suggested option as its button: lists, notices, the void), "permission" (a tool asking to run: give tool, args, risk; options default to 1 Allow once, 2 Always allow, 0 Deny), "tv" (the 10-foot "Decide now" card)'),
      tool: z.string().min(1).max(120).optional().describe('permission only: the tool asking to run, e.g. "proxmox.node.reboot". A static permission may omit question and options'),
      args: z.array(z.object({ name: z.string().min(1).max(40), value: z.string().max(200) })).max(8).optional().describe("permission only: the tool's arguments, in order"),
      risk: z.string().min(1).max(200).optional().describe('permission only: what running it does, in plain words ("This restarts a machine on your network.")'),
    }),
    description: "THE DECISION: anything waiting for the person, drawn one way everywhere: \"Decision · source · age\", the question, options numbered 1-9 (keys 1-9 answer, 0 declines). Live by default: the selected thread's waiting decision (request_decision), or with thread \"next\" an inbox of them, one at a time. Static with question and options (each option runs its action; 0 emits on.decline). variant picks the frame for where it sits: card on its own, inline inside a conversation, row in a list or notice area, permission for a tool asking to run, tv on a TV. Options may open a PR; nothing ever merges from a decision, so never offer a merge. Takes no children. " + ITEM_EVENTS_NOTE + " Its rows are the options, 0 included: {key, label, detail, suggested, decline}; choosing one (a press or its number key) is select and itemPress. Design them in the option slot.",
    slots: {
      header: 'The "Decision · source · age" line',
      question: "The question",
      body: "Between the question and the options (a SuggestedEdit's diff, context)",
      option: "One option inside its button, drawn per option and for 0 ($item: {key, label, detail, suggested, decline}); the button keeps the number key and the press. card, inline, permission and tv",
      answered: "Replaces the options once answered ($item: {text}, what the answer did)",
      footer: "The footnote under the options",
      empty: "Live, when nothing is waiting",
    },
  },
} as const;
