// The rows the HIG and content blocks' per-row slots see as $item (and per-row events as
// /event/item), kept pure so the terminal's twins (termui tabRow, optionRow) can be held to them.

/** A TabView tab: its label, icon and badge, its index, and whether it's showing. */
export const tabRow = (t: { label: string; icon?: string; badge?: string | number | null }, i: number, selected: boolean) =>
  ({ label: t.label, icon: t.icon ?? null, badge: t.badge ?? null, index: i, selected });

/** A Tabs tab: its label, its index and whether it's showing. */
export const tabsRow = (label: string, index: number, selected: boolean) => ({ label, index, selected });

/** A SegmentedControl or Picker option: its id and label, and whether it's the chosen one. */
export const optionRow = (o: { id: string; label: string }, selected: boolean) => ({ id: o.id, label: o.label, selected });
