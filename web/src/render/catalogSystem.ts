// Catalog group: the system layer and overlays (stream D): Backdrop, Notification, Help, Form,
// PresenceStack, SourceChip, AgentCursor. Spread into BLOCKS in catalog.ts; each entry renders
// through registrySystem.tsx (blocks/system.tsx), the server checks what its schema can't in
// internal/rux/next_validate_system.go, and the terminal draws it in
// internal/rux/termui/blocks_system.go. (The Decision block and its variants are catalogSignals.ts;
// the ⌘K palette and the lead's corner are the shell's, global, never placed by a workspace.)
//
// An entry is { group, props, description } (BlockDef in catalog.ts): group is the agent guide's
// section ("layout" | "content" | "controls" | "rux" | "tv"), props a zod object (.describe()
// every prop: it becomes the guide and guide.json's JSON Schema), description says when to use it.

import { z } from "zod";
import type { BlockDef } from "./catalog";
import { SIGNAL_STATUSES } from "../ds/signalsModel";

// Kept local (not imported from catalog.ts) to avoid an import cycle; the same names as there.
const ACTIONS = ["selectThread", "openBlock", "applyThemePreset", "askAgent", "navigate", "openOverlay", "closeOverlay", "setState", "pushState", "removeState"] as const;
const binding = z.object({
  action: z.enum(ACTIONS).describe("An action name"),
  params: z.record(z.string(), z.unknown()).optional().describe("The action's params"),
});

export const BACKDROP_KINDS = ["orbit", "halo", "grid", "fade", "none"] as const;
export const BACKDROP_TONES = ["agent", "needs", "calm", "focus"] as const;
export const PRESENCE_STATES = ["ready", "listening", "thinking", "working", "needs", "asleep"] as const;
export const FORM_FIELD_KINDS = ["text", "textarea", "segmented", "select", "toggle", "readonly"] as const;

export const SYSTEM_BLOCK_NAMES = ["Backdrop", "Notification", "Help", "Form", "PresenceStack", "SourceChip", "AgentCursor"] as const;

export const SYSTEM_BLOCKS = {
  Backdrop: {
    group: "layout",
    props: z.object({
      kind: z.enum(BACKDROP_KINDS).optional().describe("orbit (default: the void's art: dot grid, breathing halo, a ring with a turning comet, orbits carrying workspace tiles and agent dots), halo (just the halo), grid (just the dot grid), fade (a fade to the background at the bottom, over a TV hero), none"),
      tone: z.enum(BACKDROP_TONES).optional().describe("What tints the halo and the agent dots: agent (mint, default), needs (amber: something waits), calm (neutral), focus (the accent)"),
      glyphs: z.array(z.string().min(1).max(2)).max(8).optional().describe("orbit: two-letter tiles on the orbits (default: your workspaces')"),
    }),
    description: "Decorative art behind a route: put it in a route's \"backdrop\" spec (not in a panel). Never interactive, hidden from screen readers, still under reduce motion. The void uses orbit; a TV room can use halo with tone, or fade. Takes no children.",
  },
  Notification: {
    group: "content",
    props: z.object({
      variant: z.enum(["toast", "notification"]).optional().describe("notification (default): the large glass card with a 20px headline; toast: the compact corner card"),
      from: z.string().min(1).max(40).optional().describe('Who says it (default "Your agent"); a project or thread name'),
      when: z.string().min(1).max(20).optional().describe('When, e.g. "Just now"'),
      title: z.string().min(1).max(140).describe("The news, one sentence: \"Changelog draft is ready for review.\""),
      body: z.string().max(400).optional().describe("A line or two more, muted"),
      status: z.enum(SIGNAL_STATUSES).optional().describe("A thread's status: its shape replaces the lead's dot in the byline (done, failed, waiting…)"),
      actions: z.array(z.object({
        label: z.string().min(1).max(30),
        key: z.string().length(1).regex(/^[a-z]$/i, "one letter").optional().describe("A letter that presses it while the notification shows (m, o…)"),
        action: binding.optional().describe("What pressing it does"),
      })).max(3).optional().describe("Up to 3 pill buttons; the first is the primary. esc dismisses"),
      ttl: z.number().int().min(0).max(60).optional().describe("toast: seconds until it goes away (default 6; 0 stays)"),
    }),
    slots: {
      header: "In place of the byline: an AgentMark and Text, a SourceChip",
      title: "In place of the title: Text, HighlightText",
      body: "In place of the body: Markdown, a KeyValue, an Image",
      actions: "In place of the action buttons: Buttons",
      accessory: "The top-right corner, in place of the dismiss button: a Kbd, a StatusShape, a MenuButton",
    },
    description: "What an agent tells you: a byline (the lead's dot, or a thread's status shape), a headline, optional body and action buttons with letter keys. Use variant notification for the one thing a workspace is announcing (top of a document, Release Room), toast inside a route's toast overlay. Takes no children.",
  },
  Help: {
    group: "content",
    props: z.object({
      title: z.string().min(1).max(40).optional().describe('The overlay\'s name (default "Keys")'),
      groups: z.array(z.object({
        title: z.string().min(1).max(30),
        keys: z.array(z.object({
          keys: z.string().min(1).max(20).describe('As shown: "⌘K", "1–9", "esc"'),
          label: z.string().min(1).max(40),
        })).min(1).max(12),
      })).max(6).optional().describe("Groups of keys in columns (default: the shell's: global, decisions, workspace, lists)"),
    }),
    slots: {
      header: "Above the groups, the box's width: Text, a SearchField",
      group: "Each group's column; $item is the group ({title, keys: [{keys, label}]})",
    },
    description: "The keys overlay: groups of mono key caps with what they do, in columns. Put it in a dialog overlay (the shell's ? already opens the default one); give groups for a workspace's own keys. Takes no children.",
  },
  Form: {
    group: "controls",
    props: z.object({
      title: z.string().min(1).max(60).optional().describe("A heading (leave it out in a sheet or dialog: the overlay has the title)"),
      fields: z.array(z.object({
        label: z.string().min(1).max(30),
        kind: z.enum(FORM_FIELD_KINDS).describe("text, textarea (its label goes above), segmented (2-4 options), select (a popover list of options), toggle (a checkbox; its detail is the checkbox's words), readonly (a mono value)"),
        bind: z.string().regex(/^\/[A-Za-z0-9_/-]+$/, 'a state path like "/form/model"').optional().describe("The state path the value lives at (read it with $state)"),
        options: z.array(z.object({
          value: z.string().min(1).max(40),
          label: z.string().min(1).max(40).optional(),
          detail: z.string().max(60).optional().describe("Muted mono text after it in the list (\"4 CPU · jarvis\")"),
        })).max(8).optional().describe("segmented and select: the choices"),
        placeholder: z.string().max(80).optional(),
        value: z.string().max(200).optional().describe("The starting value; readonly: the value shown"),
        detail: z.string().max(80).optional().describe("Muted text after the control; toggle: the checkbox's words"),
      })).min(1).max(10).describe("The rows, in order: a 110px label column and the control"),
      submit: z.object({ label: z.string().min(1).max(30), action: binding.optional() }).optional().describe("The primary button (⌘⏎ presses it); in an overlay it sits in the footer bar"),
      cancel: z.string().min(1).max(20).optional().describe("A Cancel button's label; in an overlay it closes it"),
    }),
    slots: {
      header: "In place of the title: a Heading with a SourceChip",
      item: "Each row's label cell (the control stays the form's); $item is the field ({label, kind, bind, value, detail, options …}) with value its current value",
      actions: "In place of Cancel and the submit button (in an overlay: its footer bar): Buttons",
      footer: "Under the form: a note, a Callout",
    },
    description: "Labelled form rows (the New thread sheet): text, textarea, segmented, select popovers, toggles, read-only values, each bound to state, with Cancel and a primary ⌘⏎ button that go to the overlay's footer when it's in a sheet or dialog. For starting a thread use NewThread (it is this form, live). Takes no children.",
  },
  PresenceStack: {
    group: "content",
    props: z.object({
      state: z.enum(PRESENCE_STATES).optional().describe("The lead's state (default: live, from the lead thread)"),
      helpers: z.array(z.string().min(1).max(40)).max(6).optional().describe("Helpers' names, hollow mint (default: live: the working threads, up to 3)"),
      you: z.string().min(1).max(2).optional().describe("Your initial, in periwinkle"),
    }),
    description: "Who's here: the lead (filled mint, its state), its helpers (hollow, overlapping) and you. Put it at the trailing end of a header. Takes no children.",
  },
  SourceChip: {
    group: "content",
    props: z.object({
      kind: z.enum(["folder", "file", "service"]).describe("What it is (its icon)"),
      label: z.string().min(1).max(80).describe('The path or service, mono: "~/Developer/r-x", "github"'),
      health: z.enum(["ok", "needs", "off"]).optional().describe("A dot: ok mint (watched/connected), needs amber (sign in), off grey (unreachable)"),
      href: z.string().max(400).optional().describe("Makes it a link"),
    }),
    description: "Where something came from: a folder, a file or a connected service with its health dot. Every answer, row and card should say its source; put chips in headers and under messages. Takes no children.",
  },
  AgentCursor: {
    group: "content",
    props: z.object({
      kind: z.enum(["lead", "helper", "you"]).optional().describe("lead (filled mint, default), helper (outlined mint), you (periwinkle)"),
      label: z.string().min(1).max(40).describe('Its name tag: "your agent · writing", "researcher"'),
    }),
    description: "A pointer with a name tag showing where an agent (or you) is working, inline where it sits (beside a heading, in a hand-built document). Takes no children.",
  },
} as const satisfies Record<string, BlockDef>;
