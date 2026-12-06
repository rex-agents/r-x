// A small stroke icon set, drawn on a 24px grid. Icons are decorative (aria-hidden); every
// control that uses one carries its own accessible name.
import type { SVGProps } from "react";

const paths: Record<string, string> = {
  plus: "M12 5v14M5 12h14",
  close: "M6 6l12 12M18 6L6 18",
  send: "M4 12l16-8-6 16-2.5-6.5L4 12z",
  sparkle: "M12 3l1.8 5.2L19 10l-5.2 1.8L12 17l-1.8-5.2L5 10l5.2-1.8L12 3zM19 15l.8 2.2L22 18l-2.2.8L19 21l-.8-2.2L16 18l2.2-.8L19 15z",
  layout: "M4 4h16v16H4zM10 4v16M10 12h10",
  palette: "M12 3a9 9 0 100 18c1 0 1.5-.8 1.5-1.5 0-.4-.2-.8-.4-1.1-.3-.3-.4-.7-.4-1.1 0-.8.7-1.5 1.5-1.5H16a5 5 0 005-5c0-4.4-4-7.8-9-7.8zM7.5 12a1 1 0 110-2 1 1 0 010 2zM10 8a1 1 0 110-2 1 1 0 010 2zM14 8a1 1 0 110-2 1 1 0 010 2z",
  threads: "M4 6h16M4 12h16M4 18h10",
  chat: "M4 5h16v11H9l-5 4V5z",
  server: "M4 4h16v6H4zM4 14h16v6H4zM8 7h.01M8 17h.01",
  folder: "M3 6h6l2 2h10v11H3z",
  activity: "M3 12h4l3-8 4 16 3-8h4",
  command: "M9 6a3 3 0 10-3 3h12a3 3 0 10-3-3v12a3 3 0 103-3H6a3 3 0 103 3V6z",
  search: "M11 18a7 7 0 100-14 7 7 0 000 14zM20 20l-3.5-3.5",
  chevronDown: "M6 9l6 6 6-6",
  chevronLeft: "M15 6l-6 6 6 6",
  chevronRight: "M9 6l6 6-6 6",
  sidebarLeft: "M4 5h16v14H4zM9.5 5v14M6 8.5h1.5M6 11h1.5",
  sidebarRight: "M4 5h16v14H4zM14.5 5v14M16.5 8.5H18M16.5 11H18",
  info: "M12 21a9 9 0 100-18 9 9 0 000 18zM12 11v5M12 8h.01",
  filter: "M4 5h16l-6 8v5l-4 2v-7z",
  check: "M5 12l5 5 9-11",
  undo: "M9 14L4 9l5-5M4 9h11a5 5 0 010 10h-3",
  grid: "M4 4h7v7H4zM13 4h7v7h-7zM4 13h7v7H4zM13 13h7v7h-7z",
  window: "M4 5h16v14H4zM4 9h16",
  popout: "M14 4h6v6M20 4l-8 8M18 14v6H4V6h6",
  dollar: "M12 3v18M16 7.5c0-1.9-1.8-3-4-3s-4 1.1-4 3 1.8 2.6 4 3 4 1.1 4 3-1.8 3-4 3-4-1.1-4-3",
  bolt: "M13 3L5 14h6l-1 7 8-11h-6l1-7z",
  stop: "M7 7h10v10H7z",
  moon: "M20 14.5A8 8 0 019.5 4 8 8 0 1020 14.5z",
  user: "M12 12a4 4 0 100-8 4 4 0 000 8zM4 21a8 8 0 0116 0",
  dots: "M5 12h.01M12 12h.01M19 12h.01",
  type: "M5 6V4h14v2M12 4v16M9 20h6",
  trash: "M4 7h16M9 7V4h6v3M6 7l1 13h10l1-13",
  save: "M5 4h11l3 3v13H5zM8 4v5h8M8 20v-6h8v6",
  terminal: "M4 5h16v14H4zM7 9l3 3-3 3M12 15h5",
  code: "M8 8l-4 4 4 4M16 8l4 4-4 4M14 5l-4 14",
  file: "M6 3h8l4 4v14H6zM14 3v4h4",
  history: "M3 12a9 9 0 103-6.7M3 4v4h4M12 7v5l3 2",
  redo: "M15 14l5-5-5-5M20 9H9a5 5 0 000 10h3",
  key: "M15 7a4 4 0 11-3.9 4.9L4 19v2h3v-2h2v-2h2l1.1-1.1A4 4 0 0115 7zM16 8h.01",
  image: "M4 5h16v14H4zM4 16l5-5 4 4 3-3 4 4M15 9h.01",
  crown: "M4 18h16M5 18L3 7l5 4 4-6 4 6 5-4-2 11",
  refresh: "M20 11a8 8 0 10-2.3 5.7M20 4v7h-7",
  gear: "M12 15a3 3 0 100-6 3 3 0 000 6zM12 2.5v3M12 18.5v3M2.5 12h3M18.5 12h3M5.3 5.3l2.1 2.1M16.6 16.6l2.1 2.1M5.3 18.7l2.1-2.1M16.6 7.4l2.1-2.1",
  bell: "M6 16V11a6 6 0 0112 0v5l1.5 2h-15L6 16zM10 20.5a2 2 0 004 0",
  share: "M12 3v12M8 7l4-4 4 4M6 11H5v10h14V11h-1",
  heart: "M12 20s-7.5-4.6-7.5-10A4.3 4.3 0 0112 7.6 4.3 4.3 0 0119.5 10c0 5.4-7.5 10-7.5 10z",
  star: "M12 3.5l2.6 5.3 5.9.9-4.3 4.1 1 5.8L12 16.9l-5.2 2.7 1-5.8L3.5 9.7l5.9-.9L12 3.5z",
  bookmark: "M7 3.5h10v17l-5-3.5-5 3.5z",
  pencil: "M4 20l1-4L16 5l3 3L8 19l-4 1zM14 7l3 3",
  calendar: "M4 6h16v14H4zM4 10h16M8 3.5v4M16 3.5v4",
  clock: "M12 21a9 9 0 100-18 9 9 0 000 18zM12 7v5l3.5 2",
  lock: "M6 11h12v9H6zM8.5 11V8a3.5 3.5 0 017 0v3",
  location: "M12 21s-6.5-6-6.5-11a6.5 6.5 0 0113 0c0 5-6.5 11-6.5 11zM12 12.5a2.5 2.5 0 100-5 2.5 2.5 0 000 5z",
  minus: "M5 12h14",
  ellipsisCircle: "M12 21a9 9 0 100-18 9 9 0 000 18zM8 12h.01M12 12h.01M16 12h.01",
  arrowUp: "M12 19V5M6 11l6-6 6 6",
  arrowDown: "M12 5v14M6 13l6 6 6-6",
  arrowLeft: "M19 12H5M11 6l-6 6 6 6",
  arrowRight: "M5 12h14M13 6l6 6-6 6",
  chevronUp: "M6 15l6-6 6 6",
  grabber: "M5 9h14M5 15h14",
  house: "M4 11l8-7 8 7M6 9.5V20h12V9.5",
  expand: "M14 4h6v6M10 20H4v-6M20 4l-7 7M4 20l7-7",
  collapse: "M20 10h-6V4M4 14h6v6M14 10l7-7M10 14l-7 7",
  photo: "M4 5h16v14H4zM8.5 10a1.5 1.5 0 100-3 1.5 1.5 0 000 3zM20 15l-5-5-8 9",
  tray: "M4 13l2.5-8h11L20 13v6H4zM4 13h4.5l1 2h5l1-2H20",
  // The design library's additions (INVENTORY.md §1.7): a pull request, a service plug, the mic
  // and the void's logo (two concentric circles).
  pr: "M6 3a2.5 2.5 0 110 5 2.5 2.5 0 010-5zM6 8v8M6 16a2.5 2.5 0 110 5 2.5 2.5 0 010-5zM18 16a2.5 2.5 0 110 5 2.5 2.5 0 010-5zM18 16V9a3 3 0 00-3-3h-4M13 3.5L10.5 6 13 8.5",
  plug: "M9 3v5M15 3v5M6 8h12v3a6 6 0 01-12 0zM12 17v4",
  mic: "M12 3a3 3 0 013 3v6a3 3 0 01-6 0V6a3 3 0 013-3zM5.5 11a6.5 6.5 0 0013 0M12 17.5V21",
  void: "M12 3a9 9 0 110 18 9 9 0 010-18zM12 8.5a3.5 3.5 0 110 7 3.5 3.5 0 010-7z",
};

export type IconName = keyof typeof paths;
export const ICON_NAMES = Object.keys(paths) as [IconName, ...IconName[]];

export function Icon({ name, ...rest }: { name: string } & SVGProps<SVGSVGElement>) {
  const d = paths[name] ?? paths.dots;
  return (
    <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth={1.8} strokeLinecap="round" strokeLinejoin="round" aria-hidden="true" focusable="false" {...rest}>
      <path d={d} />
    </svg>
  );
}
