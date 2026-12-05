// HIG blocks for the catalog: adaptive navigation, modality, lists and controls (src/ds/hig.tsx).
// Spread into BLOCKS in catalog.ts. Every control's `value` can be bound to state with
// {"$bindState": "/path"}, so agents can build forms and settings that other blocks read.

import { z } from "zod";
import { ICON_NAMES } from "../ds/icons";
import { ITEM_EVENTS_NOTE } from "./itemEvents";

// Kept local (not imported from catalog.ts) to avoid an import cycle; the same shape as there.
const HIG_ACTIONS = ["selectThread", "openBlock", "applyThemePreset", "askAgent", "setState", "pushState", "removeState"] as const;
const binding = z.object({
  action: z.enum(HIG_ACTIONS).describe("An action name"),
  params: z.record(z.string(), z.unknown()).optional().describe("The action's params"),
});
const icon = z.enum(ICON_NAMES);
const tone = z.enum(["default", "accent", "success", "warning", "danger", "info"]);
const label = (max = 60) => z.string().min(1).max(max);
const shortcut = z.string().regex(/^((mod|shift|alt)\+)*([a-z0-9]|enter|escape|backspace|delete|arrow(up|down|left|right)|f[1-9]|f1[0-2]|[,.\/;'\[\]=-])$/i, 'like "mod+s" or "mod+shift+n"')
  .optional().describe('Keyboard shortcut, e.g. "mod+n" (⌘ on Apple devices, Ctrl elsewhere)');
const menuItem = z.object({
  label: label(40), icon: icon.optional(), action: binding, tone: z.enum(["default", "danger"]).optional(),
  separatorBefore: z.boolean().optional(), shortcut,
});
const barAction = z.object({
  icon, label: label(40).describe("Accessible name and tooltip"),
  action: binding.optional().describe("What pressing it does (give action or menu)"),
  menu: z.array(menuItem).min(1).max(12).optional().describe("Makes it a menu button"),
  prominent: z.boolean().optional().describe("The one primary action: a filled button with its label"),
  shortcut,
});
const option = z.object({ id: z.string().min(1).max(40), label: label(40) });
const trigger = {
  triggerLabel: label(40).describe("The button that presents it"),
  triggerIcon: icon.optional(),
  triggerVariant: z.enum(["default", "primary", "tinted", "ghost", "danger"]).optional(),
};
// The slots every modal (Sheet, Alert, ConfirmationDialog) takes the same way.
const TRIGGER_SLOT = "What presents it, in place of the trigger button: an Icon, a Label, an Avatar (no buttons: it is pressed as one)";

const alertAction = z.object({
  label: label(30), role: z.enum(["default", "cancel", "destructive"]).optional().describe("cancel dismisses; destructive is red"),
  action: binding.optional(),
});

export const HIG_BLOCKS = {
  // ----- Navigation and structure -----
  TabView: {
    group: "layout",
    props: z.object({
      label: label().describe("Accessible name for the tab list"),
      tabs: z.array(z.object({ label: label(24), icon, badge: z.union([z.string().max(4), z.number()]).optional().describe("A count on the tab") })).min(2).max(6)
        .describe("One per child, in order; child N is tab N's content"),
      style: z.enum(["automatic", "tabBar", "sidebar"]).optional().describe("automatic: bottom tab bar on phones, a floating top tab bar on tablets, a sidebar on desktop"),
    }),
    slots: {
      tab: "Each tab's look inside the tab (it keeps selection and arrow keys); $item is {label, icon, badge, index, selected}",
      header: "Above the tabs in the sidebar layout (desktop): a title, an Avatar, a SearchField",
      footer: "Under the tabs in the sidebar layout: a Button, a PresenceStack",
    },
    description: "Top-level sections of a panel, adapting by size class: an iPhone-style bottom tab bar (icon over label), a floating tab bar on tablets, a source-list sidebar on desktop. Use 3-5 tabs. Children are the tabs' contents. " + ITEM_EVENTS_NOTE.replace("rows", "tabs").replace("the row", "the tab"),
  },
  NavigationStack: {
    group: "layout",
    props: z.object({
      title: label(),
      subtitle: z.string().max(80).optional(),
      titleDisplay: z.enum(["automatic", "large", "inline"]).optional().describe("automatic: a large title that collapses on scroll on phones and tablets; inline on desktop"),
      backLabel: z.string().max(30).optional().describe("Shows a back button with this label (where it goes back to); wire on.back"),
      actions: z.array(barAction).max(4).optional().describe("Trailing bar buttons"),
      searchPlaceholder: z.string().max(40).optional().describe("Adds a search field under the title; its text is written to searchState"),
      searchState: z.string().regex(/^\/[A-Za-z0-9_/-]{1,80}$/, "a state path like /search/threads").optional().describe("State path for the search text"),
      readable: z.boolean().optional().describe("Keep content in a readable column (about 70 characters)"),
    }),
    slots: {
      leading: "The bar's leading end, in place of the back button: a Button, an Avatar",
      title: "The title's content (large and inline; the title prop still names the region): a Label, Text with a Badge",
      actions: "The bar's trailing buttons, in place of actions: Buttons, a MenuButton, a PresenceStack",
      search: "In place of the search field: a SearchField bound to your own state, a SegmentedControl",
      header: "Under the title, above the search and content: a summary line, Chips, a SourceChip",
    },
    description: "A navigation bar over scrolling content, as in iPhone and iPad apps (large title that collapses into the bar as you scroll) and a Mac window toolbar on desktop. Optional back button, actions and search. Children are the content; make it the root of a panel.",
  },
  Toolbar: {
    group: "layout",
    props: z.object({
      label: label().describe("Accessible name"),
      items: z.array(barAction).min(1).max(10).optional().describe("The bar's buttons (with the actions slot: its More menu). Give items or the actions slot"),
      placement: z.enum(["automatic", "top", "bottom"]).optional().describe("automatic: a bottom bar on phones (extra items go in a More menu), top elsewhere"),
    }),
    slots: {
      leading: "The bar's leading end: a Label, an Avatar, a title",
      actions: "Your own buttons on the bar, in place of the items' (items then all go in its More menu); they join its arrow keys",
      trailing: "The bar's trailing end: a SearchField, a PresenceStack, a CountBadge",
    },
    description: "A bar of actions with arrow-key focus. A bottom toolbar on phones, a top/window toolbar on tablets and desktop. Children, if any, are the content it acts on.",
  },
  Sheet: {
    group: "layout",
    props: z.object({
      ...trigger,
      title: label(),
      presentation: z.enum(["automatic", "sheet", "formSheet", "popover", "fullScreen"]).optional().describe("automatic: a sheet with detents on phones, a centered form sheet on tablets, a popover on desktop"),
      detents: z.array(z.enum(["medium", "large"])).min(1).max(2).optional().describe("Sheet heights on phones (default both: drag the grabber between them)"),
    }),
    slots: {
      trigger: TRIGGER_SLOT,
      header: "The header's title, in place of the title text (title still names the dialog)",
      actions: "Buttons in the header beside Close: Done, Save",
      footer: "A bar under the content: Cancel and confirm Buttons, a note",
    },
    description: "A button that presents its children modally for a focused task: a bottom sheet with medium/large detents on phones, a form sheet on tablets, a popover on desktop, or full screen.",
  },
  Alert: {
    group: "content",
    props: z.object({
      ...trigger,
      title: label(80), message: z.string().max(300).optional(),
      actions: z.array(alertAction).min(1).max(3).describe("1-3 buttons; at most one cancel"),
    }),
    slots: {
      trigger: TRIGGER_SLOT,
      header: "In place of the title and message: an Icon over a Heading, Text",
      body: "Under the title and message: a KeyValue, a Progress, a SourceChip",
      actions: "Your own buttons in place of the actions' (pressing one runs its action and closes the alert); keep the cancel first and the default last",
      footer: "Under the buttons: a small note, a Toggle (\"Don't ask again\")",
    },
    description: "A button that shows an alert: important information that needs a decision. Short title, optional message, 1-3 buttons (cancel, destructive). Use sparingly.",
  },
  ConfirmationDialog: {
    group: "content",
    props: z.object({
      ...trigger,
      title: z.string().max(80).optional(), message: z.string().max(200).optional(),
      actions: z.array(alertAction).min(1).max(6).describe("The choices; a Cancel is always added"),
      cancelLabel: z.string().max(20).optional(),
    }),
    slots: {
      trigger: TRIGGER_SLOT,
      header: "In place of the title and message",
      body: "Under the title and message: what the choice affects",
      actions: "Your own choice buttons in place of the actions' (pressing one runs it and closes the sheet)",
      footer: "The Cancel button's place on phones, under the choices elsewhere: a Button (pressing it closes the sheet)",
    },
    description: "An action sheet: choices about something the person just started (e.g. delete or archive). A bottom sheet on phones, a popover on tablets and desktop.",
  },
  ContextMenu: {
    group: "layout",
    props: z.object({ label: label().describe("What the menu is for"), items: z.array(menuItem).min(1).max(12) }),
    slots: { menu: "The menu's content in place of items: ghost Buttons, a Text, a Divider (pressing a button closes it)" },
    description: "Wraps its children with a context menu (right-click, long-press, Shift+F10). Shortcuts only: make the same actions available elsewhere too.",
  },
  DisclosureGroup: {
    group: "layout",
    props: z.object({ title: label(), expanded: z.boolean().optional().describe("Start expanded") }),
    slots: {
      title: "The title's content inside the toggle (no buttons): Text with a CountBadge",
      leading: "Before the title, after the chevron (no buttons): an Icon, a StatusShape",
      trailing: "At the end of the header, outside the toggle: a Button, a Badge",
    },
    description: "A titled section that expands to show its children.",
  },
  PageView: {
    group: "layout",
    props: z.object({ label: label(), showControl: z.boolean().optional().describe("Show the page dots (default true)") }),
    description: "Swipeable pages with a page control (dots). Each child is a page; 2-10 pages.",
  },

  // ----- Lists and collections -----
  ListSection: {
    group: "layout",
    props: z.object({
      header: z.string().max(60).optional(), footer: z.string().max(200).optional(),
      style: z.enum(["insetGrouped", "plain", "sidebar"]).optional().describe("insetGrouped (default): rounded groups, like Settings"),
    }),
    slots: {
      header: "In place of the header text: a SectionHeader with actions, Text with a CountBadge",
      footer: "In place of the footer text: Text with a link, a SourceChip",
    },
    description: "A section of a list with a header and footer. Children are ListRow elements (or controls). Stack several in a Stack for a Settings-style screen.",
  },
  ListRow: {
    group: "content",
    props: z.object({
      title: label(80), subtitle: z.string().max(120).optional(),
      icon: icon.optional(), iconTone: tone.optional(),
      value: z.string().max(40).optional().describe("Trailing detail text"),
      accessory: z.enum(["none", "disclosure", "checkmark", "badge"]).optional().describe("disclosure for rows that navigate"),
      badge: z.union([z.string().max(4), z.number()]).optional(),
      selected: z.boolean().optional().describe("With accessory checkmark"),
      swipeActions: z.array(z.object({ label: label(20), icon: icon.optional(), tone: z.enum(["default", "danger", "accent", "warning"]).optional(), action: binding })).max(3).optional()
        .describe("Trailing swipe actions (also on hover and in the row's context menu)"),
    }),
    slots: {
      leading: "In place of the icon: an Avatar, a GlyphTile, a StatusShape",
      title: "The title's content (title still names the row): Text, HighlightText",
      subtitle: "In place of the subtitle: Text, Chips",
      trailing: "In place of the value: a Badge, a Sparkline, Text",
      accessory: "In place of the accessory: a CountBadge, an Icon, a Spinner",
      actions: "The swipe actions (drag left; hover or focus on desktop): Buttons",
    },
    description: "A list row: icon, title, subtitle, trailing value and accessory. Wire on.press. Put it in a ListSection.",
  },
  Collection: {
    group: "content",
    props: z.object({
      label: label(),
      items: z.array(z.object({ id: z.string().min(1).max(40), title: label(60), subtitle: z.string().max(80).optional(), icon: icon.optional(), tone: tone.optional() })).max(60),
      minItemWidth: z.number().min(100).max(400).optional(),
      selectionMode: z.enum(["none", "single", "multiple"]).optional(),
      value: z.array(z.string()).optional().describe("Selected ids; bind with $bindState"),
    }),
    slots: {
      item: "Each tile's content, inside the tile (it keeps arrow keys and selection); $item is the item with selected",
      empty: "Shown when there are no items: an Empty",
    },
    description: "A grid of tiles with two-dimensional arrow-key navigation and optional selection. " + ITEM_EVENTS_NOTE.replace("rows", "tiles").replace("the row", "the item (with selected)"),
  },

  // ----- Controls -----
  SegmentedControl: {
    group: "controls",
    props: z.object({ label: label(), options: z.array(option).min(2).max(5), value: z.string().optional().describe("Selected id; bind with $bindState"), fill: z.boolean().optional() }),
    slots: { option: "Each segment's content (no buttons): an Icon and Text, a CountBadge; $item is {id, label, selected}" },
    description: "2-5 mutually exclusive choices in a segmented control. " + ITEM_EVENTS_NOTE.replace("rows", "segments").replace("the row", "the option"),
  },
  Toggle: {
    group: "controls",
    props: z.object({ label: label(80), description: z.string().max(120).optional(), value: z.boolean().optional(), style: z.enum(["automatic", "switch", "checkbox"]).optional().describe("automatic: a checkbox on desktop, a switch elsewhere") }),
    description: "An on/off setting.",
  },
  Slider: {
    group: "controls",
    props: z.object({ label: label(), min: z.number(), max: z.number(), step: z.number().positive().optional(), value: z.number().optional(), unit: z.string().max(8).optional() }),
    description: "Choose a value in a continuous range.",
  },
  Stepper: {
    group: "controls",
    props: z.object({ label: label(), min: z.number().optional(), max: z.number().optional(), step: z.number().positive().optional(), value: z.number().optional() }),
    description: "Increase or decrease a value in small steps (− and +).",
  },
  Picker: {
    group: "controls",
    props: z.object({ label: label(), options: z.array(option).min(2).max(40), value: z.string().optional(), style: z.enum(["menu", "inline", "wheel"]).optional().describe("menu (default) is a pop-up button; inline a checked list; wheel a scrolling drum") }),
    slots: { option: "Each option's content in the list, wheel or pop-up menu (no buttons); $item is {id, label, selected}" },
    description: "Choose one of a set of options. " + ITEM_EVENTS_NOTE.replace("rows", "options").replace("the row", "the option"),
  },
  DatePicker: {
    group: "controls",
    props: z.object({
      label: label(), value: z.string().optional().describe('ISO date "2026-12-05" or date-time "2026-12-05T09:30"'),
      granularity: z.enum(["day", "minute"]).optional(), style: z.enum(["compact", "graphical"]).optional().describe("compact: a field with a calendar popover; graphical: an inline calendar"),
    }),
    description: "Pick a date (and time).",
  },
  TextField: {
    group: "controls",
    props: z.object({
      label: label(), placeholder: z.string().max(80).optional(), value: z.string().optional(), description: z.string().max(160).optional(),
      multiline: z.boolean().optional().describe("A text editor that grows with its text"), secure: z.boolean().optional().describe("Hide the text (passwords)"),
    }),
    description: "Enter text. Wire on.submit for Enter.",
  },
  SearchField: {
    group: "controls",
    props: z.object({ label: label(), placeholder: z.string().max(40).optional(), value: z.string().optional() }),
    description: "A search field with a clear button; Escape clears. Bind value and filter with it.",
  },
  MenuButton: {
    group: "controls",
    props: z.object({ title: z.string().max(30).optional().describe("A pull-down button with this title; omit for an icon button"), icon: icon.optional(), label: label(40), items: z.array(menuItem).min(1).max(16) }),
    slots: {
      trigger: "What opens the menu, in place of the button's look (no buttons): an Avatar, an Icon and Text",
      item: "Each menu item's content (no buttons); $item is the item as given ({label, icon, tone, shortcut, action})",
    },
    description: "A pull-down button (title and chevron) or an icon button that opens a menu of actions. Its items fire itemPress, itemHoverStart and itemHoverEnd, with /event/item the item.",
  },
  Progress: {
    group: "content",
    props: z.object({ label: label(), value: z.number().min(0).optional().describe("Omit for indeterminate"), total: z.number().positive().optional(), style: z.enum(["linear", "circular", "activity"]).optional() }),
    description: "Progress of a task: a bar or ring (determinate when value is given), or an activity spinner.",
  },
  Gauge: {
    group: "content",
    props: z.object({
      label: label(), value: z.number(), min: z.number().optional(), max: z.number().optional(), unit: z.string().max(6).optional(),
      style: z.enum(["circular", "linear"]).optional(), tone: tone.optional(), minLabel: z.string().max(8).optional(), maxLabel: z.string().max(8).optional(),
    }),
    description: "A value within a range, as a circular or linear gauge.",
  },
  Label: {
    group: "content",
    props: z.object({ title: label(80), icon: icon.optional(), tone: tone.optional(), style: z.enum(["titleAndIcon", "titleOnly", "iconOnly"]).optional() }),
    description: "An icon and a title.",
  },
} as const;
