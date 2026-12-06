// Loading skeletons: the shapes a block will have, shimmering in the theme's surfaces until its
// data arrives (still when motion is reduced, ds/hig.css). Every navigation block draws one while
// its source loads (blocks/nav.tsx, threadList.tsx, files.tsx), and a workspace an agent is
// building draws a whole one (shell/BuildingWorkspace.tsx). A group with a label is a status for
// screen readers ("Loading projects"); without one it's hidden from them.

import type { CSSProperties } from "react";
import "./skeleton.css";

const spans = (n: number) => Array.from({ length: Math.max(1, n) }, (_, i) => <span key={i} className="skel" />);
const a11y = (label?: string) => (label ? { role: "status", "aria-label": label, "aria-busy": true } : { "aria-hidden": true });

/** Rows of a list (36px by default), narrowing as they go down. `tree` indents them like a file tree. */
export function SkeletonRows({ count = 4, height = 36, label, tree, className }: { count?: number; height?: number; label?: string; tree?: boolean; className?: string }) {
  return <div className={["skeleton", className].filter(Boolean).join(" ")} data-kind="rows" data-tree={tree || undefined} style={{ "--skel-h": `${height}px` } as CSSProperties} {...a11y(label)}>{spans(count)}</div>;
}

/** Glyph tiles or avatars, in a column (a rail) or a row (pins). `names` adds a caption under each. */
export function SkeletonTiles({ count = 4, size = 42, round, direction = "column", names, label }: {
  count?: number; size?: number; round?: boolean; direction?: "column" | "row"; names?: boolean; label?: string;
}) {
  return (
    <div className="skeleton" data-kind="tiles" data-dir={direction} data-round={round || undefined} style={{ "--skel-size": `${size}px` } as CSSProperties} {...a11y(label)}>
      {Array.from({ length: count }, (_, i) => <span key={i} className="skel-tile"><span className="skel" />{names && <span className="skel skel-caption" />}</span>)}
    </div>
  );
}

/** Short bars in a line: status items, crumbs, presence. */
export function SkeletonChips({ count = 3, width = 84, label }: { count?: number; width?: number; label?: string }) {
  return <span className="skeleton" data-kind="chips" style={{ "--skel-w": `${width}px` } as CSSProperties} {...a11y(label)}>{spans(count)}</span>;
}

/** One bar of text, inline: a title or a subtitle that's on its way. */
export function SkeletonLine({ width = 120, height = 14, label }: { width?: number | string; height?: number; label?: string }) {
  return <span className="skel skel-line" style={{ width: typeof width === "number" ? `${width}px` : width, height }} {...a11y(label)} />;
}
