// Catalog group: conversation (stream A, INVENTORY §2.4): Conversation, Composer,
// ConversationHeader, AttachmentCard, ThreadInspector, Checklist and StatusPill, plus the
// conversation props of Chat, LeadChat and AgentSession. Spread into BLOCKS in catalog.ts after
// its own entries, so the Chat, LeadChat and AgentSession here replace the older ones there
// (same names, the old props still valid; catalog.ts's copies can go when the streams merge).
// Each renders through registryConversation.tsx, the server checks what its schema can't in
// internal/rux/next_validate_conversation.go, and the terminal draws it in
// internal/rux/termui/blocks_conversation.go and blocks_session.go (with termui/kit's Chat).

import { z } from "zod";
import type { BlockDef } from "./catalog";
import { ATTACHMENT_KINDS, CHECK_STATES, COMPOSER_VARIANTS, DENSITIES, HEADER_VARIANTS, INSPECTOR_SECTIONS } from "../blocks/conversationModel";

const PRESENCE = ["ready", "listening", "thinking", "working", "needs", "asleep"] as const;

// The slots every conversation takes (Conversation, Chat, LeadChat, AgentSession: the last three
// draw a Conversation, and a workspace's slots on them reach it). Per-row ones see the row as $item.
const CONVERSATION_SLOTS = {
  header: "Replaces the header (the variant's ConversationHeader)",
  empty: "What shows before there is a conversation: no thread picked, the lead not started yet (its starters), a new session's hint",
  intro: "Above the stream, inside the scroll (a hint, a pinned note)",
  message: "One message, yours or the agent's ($item: {key, from: \"you\"|\"agent\", name, role, text, ts, time, pending, live, sources [{kind, label}], tools [{verb, target, state}], files [{name, url}]}); inside the row that fires the per-row events",
  tool: "One tool line in an agent's message ($item: {verb, target, state: done|running|failed}); folding stays",
  attachment: "A PR, agent link or shared file the agent sent ($item: {key, kind: pr|thread|ui|image|video|file, title, url, name, mime})",
  day: "A day separator ($item: {day, time})",
  note: "A note in the stream: asleep, waking, an error ($item: {text, tone})",
  turn: "A turn's summary after each agent turn, shown only when given ($item: {ms, cost})",
  working: "What the agent is doing now, while it works ($item: {step, name})",
  decision: "The agent's waiting decision, inline or pinned ($item: the decision {id, question, options …})",
  composer: "Replaces the composer (put a Composer block with a target here, or your own)",
  footer: "Under the composer (hints, a status line)",
  jump: "Inside the \"Latest\" button that scrolls back down",
};
const CONVERSATION_EVENTS = " Its messages fire itemPress, itemDoubleClick, itemContextMenu, itemLongPress, itemHoverStart and itemHoverEnd, with /event/item the message (the message slot's $item); in the terminal Shift+F10 is itemContextMenu on the latest message.";
const threadRef = z.string().min(1).max(80);
const density = z.enum(DENSITIES).optional().describe(
  "bubbles: iMessage (status avatars, tailed bubbles, yours in the accent; Messages, phones). channel: Slack (avatar column, bold name + mono role + time, unbubbled text; a project's channel). byline: \"● Your agent · Just now\" over bordered bubbles (a narrow lead or side panel)");
const header = z.union([z.enum(HEADER_VARIANTS), z.enum(["auto", "none"])]).optional().describe(
  "auto (the density's: bubbles centered, channel channel, byline lead), none, or a ConversationHeader variant");
const composer = z.union([z.enum(COMPOSER_VARIANTS), z.enum(["auto", "none"])]).optional().describe(
  "auto (the density's: bubbles pill, channel boxed, byline panel), none (read-only), or a Composer variant");
const showTools = z.boolean().optional().describe("Show the agent's tool calls as ToolLines (✓ read path), folded when there are many. Default false (the sources they used show as chips instead); Chat defaults to true");

export const CONVERSATION_BLOCKS = {
  Conversation: {
    group: "rux",
    props: z.object({
      thread: threadRef.optional().describe('Whose conversation: "selected" (default; follows /selection/thread), "lead", "project/NAME" (that project\'s manager) or a thread id'),
      density,
      header,
      composer,
      showTools,
      decision: z.enum(["inline", "pinned", "none"]).optional().describe("The agent's waiting decision: in the stream as a message (inline, default), pinned above the composer, or not shown (when a Decision block elsewhere shows it)"),
      limit: z.number().int().min(1).max(50).optional().describe("Show only the last N messages: a peek (a side column's latest message), not a full transcript"),
      placeholder: z.string().min(1).max(80).optional().describe("The composer's placeholder; derived from the agent when omitted"),
    }),
    description: "THE CONVERSATION with one agent, live: messages, ToolLines, PR/link AttachmentCards the agent sent, its waiting Decision inline, a WorkingLine with what it's doing now, and the sources each answer used, with a header and a composer. Pick the density for the room: bubbles (a messaging app, phones), channel (a team channel, a project's feed), byline (a narrow side panel next to a document). Fills its panel; give it the biggest area or a tall side column. Emits info and close from its header when bound. Design any part in its slots: the message slot draws every message your way, the densities stay the default." + CONVERSATION_EVENTS,
    slots: CONVERSATION_SLOTS,
  },
  Chat: {
    group: "rux",
    props: z.object({
      threadId: z.string().optional().describe("Omit to follow /selection/thread"),
      showTools,
      density,
      header,
      composer,
    }),
    description: "Live conversation with the selected (or given) thread, with a composer: the Conversation block with the older props. Prefer Conversation in new workspaces. Fills its panel; give it its own panel, usually the biggest. Takes Conversation's slots." + CONVERSATION_EVENTS,
    slots: CONVERSATION_SLOTS,
  },
  LeadChat: {
    group: "rux",
    props: z.object({
      density: density.describe("byline (default), bubbles or channel"),
      header: header.describe("lead (default), another ConversationHeader variant, or none"),
      composer: composer.describe("panel (default), another Composer variant, or none"),
      showTools: showTools.describe("Show the lead's tool calls (default false)"),
    }),
    description: "The conversation with your lead agent, which can also reconfigure this workspace when you ask it to: the lead's header (● Lead · working), byline messages, the panel composer; before today's lead exists, starters and a composer whose first message starts it (the empty slot replaces the starters). A side panel (320-420px) or a medium panel. Takes Conversation's slots." + CONVERSATION_EVENTS,
    slots: CONVERSATION_SLOTS,
  },
  AgentSession: {
    group: "rux",
    props: z.object({
      agent: z.string().regex(/^(lead|new|project\/[^/\s]+|thread\/[^/\s]+)$/).describe('Who to talk to: "lead", "project/NAME" (that project\'s manager), "thread/ID", or "new" (starts a thread with the first message)'),
      prompt: z.string().max(4000).optional().describe('For "new": the first message, prefilled in the composer'),
      model: z.string().max(80).optional().describe('For "new": the model to start it with'),
      project: z.string().max(80).optional().describe('For "new": the project (id) to start it in'),
      widgets: z.union([z.boolean(), z.string().max(400)]).optional().describe("true, or the blocks to use: the agent is told it may answer with json-render widgets, drawn inline"),
      density: density.describe("Defaults by agent: the lead byline, a project channel, a thread bubbles"),
      header,
      composer,
      showTools,
    }),
    description: "A full agent session (Claude Code style): the Conversation with one agent and a composer, or a new thread started by the first message. The main panel of an agent app; pair it with side panels (ThreadList, ThreadInspector, files). Fills its panel; give it the biggest area. Takes Conversation's slots (for \"new\", empty replaces the hint before the first message)." + CONVERSATION_EVENTS,
    slots: CONVERSATION_SLOTS,
  },
  Composer: {
    group: "rux",
    props: z.object({
      variant: z.enum(COMPOSER_VARIANTS).optional().describe("pill (default; Messages: round attach, 42px pill, round accent send), boxed (Team: a field over a toolbar with attach, @ and a square send), inline (a side panel's reply), panel (the lead panel, radius 24), compact (a popup, 40px), hero (a big glass prompt on an empty page)"),
      target: z.string().regex(/^(lead|selected|none|project\/[^/\s]+|thread\/[^/\s]+|[A-Za-z0-9._-]{1,80})$/).optional().describe('Who it sends to: "selected" (default), "lead" (starts today\'s lead if needed), "project/NAME", "thread/ID" or an id, or "none" (only emits send; the text is at /composer/last)'),
      placeholder: z.string().min(1).max(80).optional(),
      attach: z.boolean().optional().describe("Show the attach (+) button"),
      mention: z.boolean().optional().describe("Show the @ button (boxed)"),
      chip: z.string().min(1).max(30).optional().describe('A chip before the text naming where it goes, e.g. "Code"'),
    }),
    description: "A composer on its own: where you type to an agent, in the artboards' shapes. Enter sends, shift+enter is a new line; emits send. Conversation, LeadChat and ThreadInspector already have one; use this under hand-built layouts (a document with an ask box, a void-like page). Takes no children; design its parts in slots.",
    slots: {
      leading: "Replaces the attach (+) button, at the field's start",
      chip: "Replaces the chip before the text",
      actions: "Replaces the toolbar's buttons (the @ button)",
      send: "Inside the send button (it still sends)",
      footer: "Under the field, after any error (hints, a model picker)",
    },
  },
  ConversationHeader: {
    group: "rux",
    props: z.object({
      variant: z.enum(HEADER_VARIANTS).optional().describe("centered (default; the agent path ● Lead › ▢ project › ⟳ thread over source chips, info at the right), channel (a glyph tile, \"# project\", chips, who's here), project (tile, name, chips), inspector (status shape, title, mono \"thread · r-x · working\", close), lead (● Lead and its status word)"),
      subject: threadRef.optional().describe('Whose header: "selected" (default), "lead", "project/NAME" or a thread id'),
      title: z.string().min(1).max(80).optional().describe("Replaces the derived title"),
      meta: z.string().min(1).max(80).optional().describe("inspector/lead: replaces the mono status line"),
      glyph: z.string().min(1).max(2).optional().describe("channel/project: the tile's letters (derived from the project)"),
      sources: z.boolean().optional().describe("Show the source chips derived from the thread (folder, PR, branch · guest, model · spend); default true"),
      chips: z.array(z.object({
        kind: z.enum(["folder", "file", "service", "plain"]),
        label: z.string().min(1).max(60),
        health: z.enum(["ok", "needs", "off"]).optional(),
      })).max(8).optional().describe("Static chips instead of the derived ones"),
      presence: z.boolean().optional().describe("channel/project: show who's here (default true)"),
    }),
    description: "The top of a conversation on its own, for layouts that place the header apart from the stream (above a Conversation with header none, or over an inspector). Emits info (centered's ⓘ) and close (inspector) when bound: bind info to navigate to a details route or openOverlay. Takes no children; design its parts in slots.",
    slots: {
      leading: "Before the title: the glyph tile, status shape or avatar (centered: the empty left side)",
      title: "Replaces the title (centered: the path's last crumb)",
      subtitle: "Replaces the line under the title: the meta line (inspector, lead) or the chips row",
      path: "centered: replaces the agent path",
      chip: "One source chip ($item: {kind: folder|file|service|plain, label, health})",
      actions: "Replaces the buttons at the end (stop, info, close)",
      presence: "Replaces who's here (channel, project); others: before the buttons",
    },
  },
  AttachmentCard: {
    group: "content",
    props: z.object({
      kind: z.enum(ATTACHMENT_KINDS).optional().describe("pr, file, link, run or thread (default link)"),
      thread: threadRef.optional().describe('Live: "selected" or a thread id. With kind pr, that thread\'s pull request; with kind thread, the thread itself (pressing it selects it)'),
      title: z.string().min(1).max(80).optional().describe("Static (or replaces the live title)"),
      subtitle: z.string().max(120).optional(),
      footer: z.string().max(80).optional().describe('The footer\'s left side, e.g. "Stacked on #96"'),
      href: z.string().max(400).optional().describe("Opens it (https or an in-app #/ route)"),
      action: z.string().min(1).max(20).optional().describe('The action word at the footer\'s right (default "Open")'),
    }),
    description: "A thing an agent made or points at, as a card (radius 18, an icon tile, title, subtitle, a footer with Open): a PR, a file, a link, a run, another thread. Conversations draw these inline already; use this to pin one elsewhere (a thread's PR above its conversation, a run on a dashboard). Emits press when there's no href. Takes no children; design its parts in slots.",
    slots: {
      leading: "Inside the icon tile",
      title: "Replaces the title",
      subtitle: "Replaces the subtitle",
      body: "Between the head and the footer (checks, a summary)",
      footer: "The footer's left side",
      actions: "The footer's right side (the action word)",
    },
  },
  ThreadInspector: {
    group: "rux",
    props: z.object({
      thread: threadRef.optional().describe('"selected" (default) or a thread id'),
      sections: z.array(z.enum(INSPECTOR_SECTIONS)).min(1).max(5).optional().describe("Which parts, in a fixed order: started (who started it and why), plan (its Checklist), latest (its last message), details (project, branch, guest, model, spend), reply (an inline composer). Default started, plan, latest, reply"),
    }),
    description: "A thread beside the conversation it came from (Team's right column, 320-380px): its header with status and close, who started it and why, its plan, its latest message and a reply box. Pair it with a channel Conversation and a ThreadList. Emits close when bound. Fills its panel. A part shows when it's in sections or its slot is given.",
    slots: {
      header: "Replaces the header (status, title, meta, close)",
      empty: "What it shows with no thread",
      started: "Who started it and why ($item: {by, prompt})",
      plan: "Replaces the plan (put a Checklist here, or your own)",
      latest: "The agent's latest message ($item: {name, text, ts, time})",
      detail: "One detail row ($item: {label, value}: Project, Branch, Guest, Model, Spend)",
      composer: "Replaces the reply box",
      footer: "At the bottom, under the reply box",
    },
  },
  Checklist: {
    group: "content",
    props: z.object({
      source: z.enum(["items", "markdown", "plan"]).optional().describe("items (given), markdown (task lines \"- [ ]\", \"- [x]\", \"- [~]\" in progress, \"- [!]\" failed, \"@owner\" at the end), or plan (a live thread's sub-agents and step). Inferred from the props given"),
      items: z.array(z.object({
        label: z.string().min(1).max(160),
        state: z.enum(CHECK_STATES).describe("done ✓, active (working arc, bold), pending (hollow), failed ✕"),
        owner: z.string().min(1).max(40).optional().describe("The agent on it, shown as a thread chip"),
      })).min(1).max(30).optional(),
      markdown: z.string().max(4000).optional(),
      thread: threadRef.optional().describe('For plan: "selected" (default) or a thread id'),
      title: z.string().min(1).max(60).optional().describe('A heading ("Plan", "Before we ship")'),
      variant: z.enum(["card", "plain", "checkbox"]).optional().describe("card (default: a bordered card), plain (rows only), checkbox (44px rows with boxes you tick; emits toggle)"),
    }),
    description: "A plan or task list with each row's state: done ✓ in the agents' green, the active step with the working arc, pending hollow, failed ✕, optionally who's on it. For a thread's plan, a release checklist, a note's tasks. Takes no children. Its rows fire itemPress (a checkbox row's toggle), itemDoubleClick (also Enter), itemContextMenu (also Shift+F10), itemLongPress, itemHoverStart and itemHoverEnd, with /event/item the row (the item slot's $item).",
    slots: {
      header: "Replaces the title",
      item: "One step, inside its row ($item: {label, state: done|active|pending|failed, owner, detail, index}); checkbox: the label beside the box",
      empty: "What it shows with no steps",
      footer: "Under the rows",
    },
  },
  StatusPill: {
    group: "rux",
    props: z.object({
      agent: threadRef.optional().describe('"lead" (default), "selected" or a thread id: its presence and what it\'s doing'),
      title: z.string().min(1).max(40).optional().describe('Replaces "Your agent" / the agent\'s name'),
      caption: z.string().min(1).max(80).optional().describe("Replaces the live caption (the agent's step, or what it waits on)"),
      state: z.enum(PRESENCE).optional().describe("Replaces the live presence state"),
      align: z.enum(["start", "center", "end"]).optional().describe("Where it sits in its row (default center)"),
    }),
    description: "The lead's (or an agent's) floating status: a glass pill with its presence dot, name and what it's doing (\"● Your agent · Drafting release notes\"). Put one at the bottom of a document or above a prompt. Emits press when bound (open the lead). Takes no children; design its parts in slots.",
    slots: {
      leading: "Replaces the presence dot",
      title: "Replaces the name",
      caption: "Replaces what it's doing",
    },
  },
} as const satisfies Record<string, BlockDef>;
