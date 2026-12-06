// Atoms: the design library's primitives (INVENTORY.md §2.1), shared by every block. Presentational
// only, styled from theme tokens (theme.ts, signalTokens.ts, libraryTokens.ts) in atoms.css, with
// motion from motion.css.
//
//   <GlyphTile glyph="rx" size={42} variant="manager" status="working" />   a project/workspace tile
//   <CountBadge count={2} ping />                                          amber count with a ping
//   <Chip kind="pr" label="#97" href="…" />                                tag | thread | pr | source | mention
//   <KeyHints hints={[{ keys: ["↵"], label: "open" }, { keys: ["esc"], label: "close" }]} />
//   <Surface material="popover" ring="lead">…</Surface>                     glass | popover | card | scrim
//   <SectionHeader text="Projects" count={3} action={<Button …/>} />        an eyebrow with a count/action
//   <Region region="sidebar">…</Region>                                    a part painted in a region's tones
//
// Buttons are ds/components.tsx Button (variant inverted|needs, shape pill|round|control).

import type { CSSProperties, ElementType, ReactNode } from "react";
import { Kbd } from "./components";
import { Icon } from "./icons";
import { AgentMention, SourceChip } from "./presence";
import { StatusShape, type SignalStatus } from "./signals";
import { STATUS_LOOK } from "./signalsModel";
import type { Region as RegionName } from "./libraryTokens";
import "./motion.css";
import "./atoms.css";

// ---------- GlyphTile ----------

export type GlyphTileVariant = "workspace" | "manager" | "new" | "tinted";

export type GlyphTileProps = {
  /** One or two letters ("rx", "TM"); more are cut to two. Ignored by variant "new" (a +). */
  glyph?: string;
  /** Edge in px (16-72; the artboards use 16, 20, 28, 32, 42, 58, 72). Radius is 0.3 × size. */
  size?: number;
  /** workspace (default): a plain tile; manager: a project's agent, agentRing border; new: dashed
   *  with a +; tinted: filled with --tint-N (TV project tiles). */
  variant?: GlyphTileVariant;
  /** For tinted: which tile tint, 1-4 (green, amber, blue, purple). */
  tint?: 1 | 2 | 3 | 4;
  /** Selected/current: accent border and tint. */
  active?: boolean;
  /** A status shape in the bottom-right corner (a project's or thread's state). */
  status?: SignalStatus;
  /** Anything in the top-right corner, usually a CountBadge. */
  badge?: ReactNode;
  /** The accessible name. Without it the tile is decorative (aria-hidden): name it beside it. */
  label?: string;
};

/** A project or workspace as a glyph tile: two mono letters in a rounded square. */
export function GlyphTile({ glyph = "", size = 28, variant = "workspace", tint, active, status, badge, label }: GlyphTileProps) {
  const s = Math.max(12, Math.min(96, size));
  const a11y = label ? { role: "img" as const, "aria-label": status ? `${label}, ${STATUS_LOOK[status].label.toLowerCase()}` : label } : { "aria-hidden": true as const };
  return (
    <span className="atom-tile" data-variant={variant} data-tint={variant === "tinted" ? tint ?? 1 : undefined} data-active={active || undefined}
      style={{ "--tile": `${s}px` } as CSSProperties} {...a11y}>
      {variant === "new" ? <Icon name="plus" width={s * 0.42} height={s * 0.42} /> : <span className="atom-tile-glyph">{glyph.slice(0, 2)}</span>}
      {status && <span className="atom-tile-status"><StatusShape status={status} size={Math.max(8, Math.round(s * 0.34))} /></span>}
      {badge && <span className="atom-tile-badge">{badge}</span>}
    </span>
  );
}

// ---------- CountBadge ----------

export type CountBadgeProps = {
  /** The count; omitted (or 0 with `dot`) shows a dot only. Over 99 shows 99+. */
  count?: number;
  /** needs (default, amber) or failed (red). */
  tone?: "needs" | "failed";
  /** A pinging ring (unread, waiting). Stops under reduced motion. */
  ping?: boolean;
  /** Accessible text ("2 waiting"); defaults to "<count> waiting" / "<count> failed". */
  label?: string;
};

/** A small count on an amber (or red) fill, optionally pinging: "2 waiting" on a project tile. */
export function CountBadge({ count, tone = "needs", ping, label }: CountBadgeProps) {
  const word = tone === "failed" ? "failed" : "waiting";
  const name = label ?? (count ? `${count} ${word}` : word);
  return (
    <span className={`atom-count${ping ? " m-ping" : ""}`} data-tone={tone} data-dot={!count || undefined} role="img" aria-label={name}>
      {count ? (count > 99 ? "99+" : count) : null}
    </span>
  );
}

// ---------- Chip ----------

export type ChipKind = "tag" | "thread" | "pr" | "source" | "mention";

export type ChipProps = {
  /** tag: a pill; thread: status shape + name; pr: a pull request ("#97"); source: a folder, file
   *  or service with a health dot (SourceChip); mention: "@lead" (AgentMention). */
  kind: ChipKind;
  label: ReactNode;
  /** thread: the thread's status (its shape is drawn; the word goes to screen readers). */
  status?: SignalStatus;
  /** source: what it is. */
  source?: "folder" | "file" | "service";
  /** source: health dot (ok, needs, off). */
  health?: "ok" | "needs" | "off";
  /** Makes it a link. */
  href?: string;
  /** Makes it a button (when no href). */
  onPress?: () => void;
};

/** A small inline object: tag, thread, PR, source or mention. */
export function Chip({ kind, label, status, source = "folder", health, href, onPress }: ChipProps) {
  let body: ReactNode;
  switch (kind) {
    case "source": body = <SourceChip kind={source} health={health}>{label}</SourceChip>; break;
    case "mention": body = <AgentMention>{label}</AgentMention>; break;
    default:
      body = (
        <span className="atom-chip" data-kind={kind}>
          {kind === "thread" && status && <StatusShape status={status} size={10} />}
          {kind === "pr" && <Icon name="pr" width={12} height={12} />}
          <span className="atom-chip-label">{label}</span>
          {kind === "thread" && status && <span className="sr-only"> ({STATUS_LOOK[status].label})</span>}
        </span>
      );
  }
  if (href) return <a className="atom-chip-link" href={href} target={/^https?:/.test(href) ? "_blank" : undefined} rel="noopener noreferrer">{body}</a>;
  if (onPress) return <button type="button" className="atom-chip-link" onClick={onPress}>{body}</button>;
  return body;
}

// ---------- KeyHints ----------

export type KeyHint = { keys: string[]; label: string };

/** A row of key hints: mono key caps and a muted label each ("↑↓ move · ↵ open · esc close"). */
export function KeyHints({ hints, label = "Keyboard shortcuts" }: { hints: KeyHint[]; label?: string }) {
  return (
    <ul className="atom-keyhints" aria-label={label}>
      {hints.map((h, i) => (
        <li key={i}>{h.keys.map((k) => <Kbd key={k}>{k}</Kbd>)}<span>{h.label}</span></li>
      ))}
    </ul>
  );
}

// ---------- Surface ----------

export type SurfaceMaterial = "glass" | "popover" | "card" | "scrim";

export type SurfaceProps = {
  /** glass: translucent blurred pill/bar (status pill, prompt bar); popover: ≈94% opaque with
   *  blur and the popover shadow (pickers, the lead popup, toasts); card: a solid surface with a
   *  1px border (everything in panes); scrim: the dimmed, blurred layer behind a dialog or sheet. */
  material: SurfaceMaterial;
  /** sm | md (default) | lg (the theme radii), pill, bubble, or px. */
  radius?: "sm" | "md" | "lg" | "pill" | "bubble" | number;
  /** lead: the faint mint ring that marks lead-owned surfaces. */
  ring?: "lead";
  as?: ElementType;
  className?: string;
  style?: CSSProperties;
  children?: ReactNode;
} & Record<`aria-${string}` | `data-${string}`, string | boolean | undefined> & { role?: string; id?: string };

const RADIUS: Record<string, string> = { sm: "var(--radius-sm)", md: "var(--radius)", lg: "var(--radius-lg)", pill: "var(--radius-pill)", bubble: "var(--radius-bubble)" };

/** A material wrapper for floating things (panes stay flat: use card there). */
export function Surface({ material, radius = "md", ring, as: Tag = "div", className, style, children, ...rest }: SurfaceProps) {
  const r = typeof radius === "number" ? `${radius}px` : RADIUS[radius];
  return (
    <Tag {...rest} className={`atom-surface${className ? " " + className : ""}`} data-material={material} data-ring={ring}
      style={{ "--surface-radius": r, ...style } as CSSProperties}>
      {children}
    </Tag>
  );
}

// ---------- SectionHeader ----------

/** An eyebrow section header (uppercase, tracked, muted) with an optional count and trailing action. */
export function SectionHeader({ text, count, action, as: Tag = "h3" }: { text: string; count?: number; action?: ReactNode; as?: ElementType }) {
  return (
    <div className="atom-section">
      <Tag className="atom-eyebrow">{text}{count !== undefined && <span className="atom-section-count"> {count}</span>}</Tag>
      {action && <span className="atom-section-action">{action}</span>}
    </div>
  );
}

// ---------- Region ----------

/** A part of a workspace painted in a theme region's tones (colors.sidebar, rail, chrome): inside
 *  it --bg, --text, --muted, --border, --agent and --sel-* are the region's (atoms.css), so the
 *  blocks in it need no changes. Paints its own background. */
export function Region({ region, as: Tag = "div", className, style, children, ...rest }: {
  region: RegionName; as?: ElementType; className?: string; style?: CSSProperties; children?: ReactNode; "aria-label"?: string; role?: string;
}) {
  return <Tag {...rest} className={className} style={style} data-region={region}>{children}</Tag>;
}
