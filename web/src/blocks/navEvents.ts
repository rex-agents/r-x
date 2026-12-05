// How the nav blocks' rows fire the per-row events (render/itemEvents.ts). itemProps covers the
// double click, context menu, long press and hover; these cover the press, which each block
// already handles its own way (a button's click, a ListBox's action or selection).

import type { KeyboardEvent, MouseEvent } from "react";
import type { FireItem } from "../render/itemEvents";

type At = { pageX?: number; pageY?: number };

/** A row pressed: itemPress, then select (pressing it picks it). A double click's second click
 *  isn't another press. */
export function pressRow(fire: FireItem, row: unknown, e?: At & { detail?: number }, selects = true) {
  if (e?.detail !== undefined && e.detail > 1) return;
  fire("itemPress", row, e);
  if (selects) fire("select", row, e);
}

/** For a list whose rows carry data-key and whose press is a selection change (ThreadList): a
 *  click or Enter on a row is itemPress, caught on the way down (the rows' own press handling
 *  stops the event from bubbling). */
export function keyedPress(fire: FireItem, rowOf: (key: string) => unknown) {
  const at = (t: EventTarget | null) => {
    const k = (t as Element | null)?.closest?.("[data-key]")?.getAttribute("data-key");
    return k == null ? undefined : rowOf(k);
  };
  return {
    onClickCapture: (e: MouseEvent) => {
      if (e.detail > 1) return;
      const r = at(e.target);
      if (r !== undefined) fire("itemPress", r, e);
    },
    onKeyDownCapture: (e: KeyboardEvent) => {
      if (e.key !== "Enter") return;
      const r = at(e.target);
      if (r !== undefined) fire("itemPress", r);
    },
  };
}
