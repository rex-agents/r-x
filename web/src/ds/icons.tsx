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
