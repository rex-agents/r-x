// The gestures any element may bind in "on", whatever its type (render/gestures.tsx draws them on
// the web; internal/rux/termui maps the ones a terminal has). Each fires its actions after writing
// what happened to /event, so params can read it: {"$state": "/event/item/id"}.
// Pure data: the catalog, the guide and the server read it.

export type GestureDef = { description: string; keys?: string; web?: boolean };

export const GESTURES: Record<string, GestureDef> = {
  press: { description: "A click, tap or Enter/Space. Blocks that are buttons already fire it.", keys: "Enter, Space" },
  doubleClick: { description: "A double click or double tap.", keys: "Enter on an element that has no press" },
  longPress: { description: "Holding a pointer down for half a second without moving.", keys: "Shift+F10 when contextMenu isn't bound" },
  contextMenu: { description: "A right click (or Ctrl-click); the browser's menu is suppressed.", keys: "Shift+F10, the Menu key" },
  hoverStart: { description: "A mouse or pen pointer moves onto it.", keys: "Keyboard focus moving onto it" },
  hoverEnd: { description: "The pointer leaves it.", keys: "Keyboard focus leaving it" },
  focus: { description: "Focus moves into it." },
  blur: { description: "Focus leaves it." },
  dragStart: { description: "A pointer pressed on it moves 6px: a drag begins. /event/item is what is dragged.", web: true },
  drag: { description: "The drag moves (x, y, dx, dy since the start).", web: true },
  dragEnd: { description: "The drag ends, dropped anywhere.", web: true },
  drop: { description: "Something dragged is dropped on it: /event/drag is the dragged row, /event/item this one.", web: true },
  pinch: { description: "Two fingers pinch (touch or trackpad): /event/scale since it began (2 = twice as big).", web: true },
  zoom: { description: "Any zoom: a pinch, Ctrl/Cmd+wheel, or + - 0 keys while focus is inside. /event/scale per step.", keys: "+, -, 0" },
  swipeLeft: { description: "A quick horizontal swipe to the left (touch or pen).", web: true },
  swipeRight: { description: "A quick horizontal swipe to the right.", web: true },
  swipeUp: { description: "A quick swipe up.", web: true },
  swipeDown: { description: "A quick swipe down.", web: true },
};

export const GESTURE_NAMES = Object.keys(GESTURES);

/** What /event holds while a gesture's actions run. */
export const EVENT_FIELDS =
  "type, x, y (pointer, in the page), dx, dy (drags and swipes), scale (pinch, zoom), key (keys), pointer (mouse|touch|pen|keyboard), item and index (the row when the element is drawn per row: a repeat or a template slot), drag (the row being dragged, for drop)";
