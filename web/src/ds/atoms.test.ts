import "../testing/browserGlobals";
import { test } from "node:test";
import assert from "node:assert/strict";
import { createElement as h, isValidElement, type ReactNode } from "react";
import { Chip, CountBadge, GlyphTile, KeyHints, Region, SectionHeader, Surface } from "./atoms";

// A tiny static renderer: the atoms have no hooks, so function components are just called.
type Props = Record<string, unknown> & { children?: ReactNode };
const css = (o: Record<string, unknown>) => Object.entries(o).map(([k, v]) => `${k}:${v}`).join(";");
function html(node: ReactNode): string {
  if (node === null || node === undefined || typeof node === "boolean") return "";
  if (typeof node === "string" || typeof node === "number") return String(node);
  if (Array.isArray(node)) return node.map(html).join("");
  if (!isValidElement<Props>(node)) return "";
  if (typeof node.type === "function") return html((node.type as (p: Props) => ReactNode)(node.props));
  const attrs = Object.entries(node.props).filter(([k, v]) => k !== "children" && (typeof v === "string" || typeof v === "number" || v === true || (k === "style" && !!v)))
    .map(([k, v]) => ` ${k === "className" ? "class" : k}="${k === "style" ? css(v as Record<string, unknown>) : v}"`).join("");
  return `<${node.type as string}${attrs}>${html(node.props.children)}</${node.type as string}>`;
}

test("GlyphTile: two letters, sized, a variant, decorative unless named", () => {
  const t = html(h(GlyphTile, { glyph: "rxz", size: 42, variant: "manager" }));
  assert.match(t, />rx</);
  assert.match(t, /--tile:42px/);
  assert.match(t, /data-variant="manager"/);
  assert.match(t, /aria-hidden="true"/);
  const named = html(h(GlyphTile, { glyph: "rx", label: "r-x", status: "waiting", badge: h(CountBadge, { count: 2 }) }));
  assert.match(named, /role="img" aria-label="r-x, waiting for you"/);
  assert.match(named, /atom-tile-badge/);
  assert.match(html(h(GlyphTile, { variant: "tinted", tint: 3 })), /data-tint="3"/);
  assert.doesNotMatch(html(h(GlyphTile, { variant: "new" })), /atom-tile-glyph/);
});

test("CountBadge: a count or a dot, named for screen readers, pinging on request", () => {
  assert.match(html(h(CountBadge, { count: 2, ping: true })), /class="atom-count m-ping"[^>]*aria-label="2 waiting">2</);
  assert.match(html(h(CountBadge, { count: 120, tone: "failed" })), /data-tone="failed"[^>]*>99\+</);
  assert.match(html(h(CountBadge, {})), /data-dot="true"/);
});

test("Chip: tag, thread (shape + hidden word), pr, source, mention; links and buttons", () => {
  assert.match(html(h(Chip, { kind: "tag", label: "design" })), /data-kind="tag"/);
  const th = html(h(Chip, { kind: "thread", label: "splitview", status: "working" }));
  assert.match(th, /sr-only/);
  assert.match(html(h(Chip, { kind: "pr", label: "#97", href: "https://github.com/x/y/pull/97" })), /<a class="atom-chip-link" href="https:\/\/github.com\/x\/y\/pull\/97" target="_blank"/);
  assert.match(html(h(Chip, { kind: "source", source: "service", label: "github", health: "ok" })), /source-chip/);
  assert.match(html(h(Chip, { kind: "mention", label: "@lead" })), /agent-mention/);
  assert.match(html(h(Chip, { kind: "tag", label: "x", onPress: () => undefined })), /<button type="button"/);
});

test("KeyHints, Surface, SectionHeader and Region", () => {
  const k = html(h(KeyHints, { hints: [{ keys: ["↑", "↓"], label: "move" }, { keys: ["esc"], label: "close" }] }));
  assert.equal((k.match(/<kbd/g) ?? []).length, 3);
  assert.match(k, /aria-label="Keyboard shortcuts"/);
  const s = html(h(Surface, { material: "popover", ring: "lead", radius: "pill", role: "dialog", "aria-label": "Lead" }, "hi"));
  assert.match(s, /role="dialog"/);
  assert.match(s, /data-material="popover" data-ring="lead"/);
  assert.match(s, /--surface-radius:var\(--radius-pill\)/);
  assert.match(html(h(SectionHeader, { text: "Projects", count: 3 })), /<h3 class="atom-eyebrow">Projects<span class="atom-section-count"> 3/);
  assert.match(html(h(Region, { region: "sidebar" }, "x")), /data-region="sidebar"/);
});
