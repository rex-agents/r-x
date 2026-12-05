// Asking the agent for an interface. The system prompt is written from the catalog and the theme
// schema, so the agent only knows bricks that exist. Whatever comes back is parsed, validated and
// repaired: unknown blocks are dropped, bad props are removed, missing panels are fixed up, and
// one retry sends the agent its own errors. The person never sees a broken screen.

import { autoFixSpec, validateSpec, type Spec } from "@json-render/core";
import { z } from "zod";
import { composeWithAgent } from "../app/api";
import { FONTS } from "../ds/fonts";
import { ICON_NAMES } from "../ds/icons";
import { BLOCKS, describeCatalog, type BlockDef } from "../render/catalog";
import { NOT_ON_TV, TV_BLOCK_NAMES } from "../render/catalogTv";
import { DEVICES, drawsOwnChrome, layoutPanels, setupSchema, STARTERS, type LayoutNode, type Scope, type Setup, type Variant } from "./setup";
import { repairRoutes, ROUTES_GUIDE } from "./routes";
import { checkDataRefs, repairSources } from "../data/validate";
import { expandLegacy, hasExpression } from "../data/presets";
import { dataGuide } from "../data/guide";
import type { SourceDef } from "../data/eval";

export function systemPrompt(): string {
  const fonts = FONTS.map((f) => `- ${f.family} [${f.roles.join(", ")}]: ${f.note}`).join("\n");
  // The example is a workspace composed from the library (chrome "none"), so that's the look the agent copies.
  const lib = STARTERS.find((s) => s.id === "homescreen")?.setup.workspaces.find((w) => w.name === "Code") ?? STARTERS[0].setup.workspaces[0];
  const example = JSON.stringify({ ...lib, adapt: undefined }, null, 1).replace(/"(\w+)-\d+"/g, '"$1"');
  return `You design the interface of rux, a workspace for running many AI coding agents on many hosts and VMs.
The person describes the setup they want; you answer with ONE JSON object that defines their whole interface: a theme and one or more workspaces, each an app screen composed from a design library of blocks. You never write code, HTML or CSS: only the JSON below. The app renders it with a design system that already handles accessibility, focus, keyboard and touch, so concentrate on layout, content and taste.

OUTPUT: a single JSON object, no prose, no code fences:
{
  "summary": "one or two sentences, addressed to the person, describing what you built and why",
  "scope": "workspace" | "all" | "bar",
  "theme": { ...ThemeSpec... },
  "workspaces": [ { "name": "...", "chrome": "none", "layout": LayoutNode, "panels": { "<panelId>": { "title": "...", "icon": "<icon>", "spec": { "root": "<elementKey>", "elements": { "<elementKey>": { "type": "<Block>", "props": { ... }, "children": ["<elementKey>", ...] } } } } },
                    "sources"?: { "<name>": Source, live data its specs draw (see DATA) },
                    "theme"?: { ...ThemeSpec, this workspace's own look... },
                    "adapt"?: { "phone"?: Variant, "tablet"?: Variant, "desktop"?: Variant, "tv"?: Variant, "terminal"?: Variant } } ]
}

SCOPE (what your answer changes; the person must ask explicitly for anything wider than one workspace):
- "workspace" (THE DEFAULT): change only the workspace the person is looking at (named in the request). Return just that workspace in "workspaces", with its full content. Branding, colors, fonts and mood go in that workspace's own "theme" (or the top-level "theme", which then applies to this workspace only). The top bar and the other workspaces stay as they are. Adding a new workspace is fine here: return it alongside.
- "all": only when they explicitly ask to change every workspace, the whole app or everything ("redesign all my workspaces", "make the whole app dark"). Return every workspace; the top-level "theme" becomes the app theme, and workspace themes you don't return are dropped.
- "bar": only when they explicitly ask about the top bar / app chrome ("make the top bar purple"). Return the top-level "theme" for the bar and "workspaces": []; every workspace keeps its look.

ADAPTIVE DESIGN (different designs for different screens; the app is responsive on its own, so only adapt when it helps or the person asks):
The app knows which kind of screen it's on: "phone" (narrow, touch), "tablet" (touch, mid-size), "desktop" (mouse) or "tv" (big screen read from across the room, driven by a remote's arrow keys). A workspace's "adapt" gives a Variant for a screen: { "layout"?: LayoutNode, "panels"?: { "<panelId>": Panel }, "theme"?: ThemeSpec }.
- "layout": that screen's own arrangement. It may use the workspace's panels and the variant's extra "panels"; only the panels it names show on that screen. Without it, the base layout is used (plus variant panels as tabs).
- "panels": extra panels for that screen, or replacements for base panels with the same id (e.g. a compact ThreadList on phones).
- "theme": tweaks on top of the workspace's theme for that screen only (e.g. bigger type and comfortable density on tv; tighter density on desktop).
Good adaptations: phones show 2-4 essential panels as a tab bar in layout order (Chat first, a compact list second); tablets use 2 columns; desktops can be dense. TVs already get bigger type by default.
DESIGNING FOR TV (when the person mentions a TV, a big screen across the room, a wall display or a remote): give the workspace an "adapt": { "tv": { "layout": "tv", "panels": { "tv": { "title": ..., "icon": ..., "spec": <root TVScreen> } } } }. A TV design that is ONE panel whose root is a TVScreen fills the TV with no app chrome and is driven by the remote (arrow keys move focus between items, Select activates, Back returns to the tab bar). Build it only from the TV BLOCKS: a TVTabBar of 2-5 tabs at the top; per tab a TVSection (columns 1) stacking rows: a TVSection with columns 3-4 of TVStatTiles (live where possible), TVShelf rows of cards (source "threads" for live agents), a TVSection with 2 TVCharts, a TVList, a TVButtonRow or TVAlert; a TVHero to open a tab. For a home tab about your agents, the library has two looks (the theme's tvFocus picks lift or ring; TVScreen focusStyle overrides): tvOS (lift): TVScreen with title (the place), subtitle (the host) and backdrop "orbit", a glass TVTabBar, then one TVSection gap "tight" of a TVHero variant "focus" (it shows whichever agent card is focused), a TVShelf source "threads" (agent cards), a TVShelf source "projects" (project pills) and a TVVoiceHint; Fire TV (ring): a TVTabBar variant "bar" with avatar and a settings action, then a TVHero banner (eyebrow, title, source "brief", pages) holding a TVButtonRow (Listen with waveform, Review), a TVShelf source "projects" cardStyle "project-tile" with create and a caption, a TVVoiceHint placement "inline", and a TVShelf source "threads" cardSize "small" with a caption. The lead's TV bar joins the header on its own; never add one. Keep it glanceable: big numbers, few words, 3-5 rows per tab. Never use TV blocks outside adapt.tv (they're dropped), and never put text fields, toggles, sliders, steppers, pickers, menus, Chat, editors or terminals in a TVScreen.
TERMINAL: "adapt.terminal" is the design rux tui-next (the terminal UI) uses; the web app ignores it. Every block draws as text there, so add one when the person asks about the terminal, and keep it simple:
- prefer ThreadList, Chat, ThreadInfo, Metric, KeyValue, Chart and Text (plus Stack, Heading, Badge, Button);
- the IDE blocks (FileExplorer, CodeEditor, Terminal) work there for a thread's files and shell; Access and BlockGallery show only as a card pointing to the web app; the TV blocks don't belong there;
- keep every panel at least 28 columns wide (a split narrower than that becomes tabs): 2-3 panels side by side at most, sizes in round percentages;
- fonts and type sizes don't apply there; colors, density, radius and borders do.

CHROME AND THE DESIGN LIBRARY (THE DEFAULT LOOK; follow it unless the person asks otherwise): a workspace is an app screen in the library's language, not a grid of boxes. There is no app top bar: every workspace fills the screen and draws its own chrome, so set "chrome": "none" on every workspace. Make it ONE panel (its "layout" is that panel's id) whose root is a Stack with gap 0 holding, top to bottom:
- a WorkspaceHeader: the workspace's name and a glyph (or switcher "projects"), presence, and 1-3 actions; variant "wordmark" with a search pill suits reading spaces;
- the body: usually a SplitView whose SplitPanes hold a navigator (a Sidebar with SidebarSections, a ThreadList, a TreeList or a FileExplorer, width 220-300), the content (Conversation or Chat, Document, CodeEditor, a dashboard Stack) and optionally an inspector (ThreadInfo, Outline, a ThreadList of the project's threads);
- optionally a StatusBar at the foot.
Put a Rail with source "workspaces" at the far left (as the first SplitPane or beside the Stack) when there are several workspaces, so switching stays one click away; ⌘K, the hot corner (the void, versions, undo) and the keys stay global either way. When the person asks for a tiling grid of separate panels (people drag, split and pop them out), that works too, still with "chrome": "none" and no bar above it.

LAYOUT (tiling, like an IDE; people can drag, split, float and pop out panels afterwards):
LayoutNode is one of:
- "panelId"                                   a single panel
- { "tabs": ["panelA", "panelB"] }            panels stacked as tabs in one group
- { "split": "row" | "column", "sizes": [30, 70], "children": [LayoutNode, ...] }   side by side (row) or top to bottom (column); sizes are percentages
Every panel id in a layout must exist in that workspace's "panels", and every panel must appear in the layout.
On phones the app shows each workspace's panels as a tab bar, in layout order, so put the most important panel first.

SLOTS: the initial look of every block is a suggestion. A block that lists "slots" lets you replace that part with your own elements: "slots": {"header": ["myHeader"], "item": ["row"]} beside "children" (keys of elements in the same map). Slots marked "per row" are drawn once per row with that row as $item ({"$item": "title"}, {"$template": "\${title} · \${status}"}), so you design each row, node, card or message from primitives (Row, Stack, Text, Icon, StatusShape, GlyphTile, CountBadge, Badge, Pressable, HoverCard...). Leave a slot out to keep the default. Bind any GESTURE on any element, e.g. a node template's "on": {"doubleClick": {"action": "navigate", "params": {"to": {"$template": "/t/\${id}"}}}}.

PANELS: each panel's "spec" is a flat json-render element map. "root" names the top element; children reference element keys. Element keys are short unique strings like "list" or "hdr". Live blocks (ThreadList, Chat, a Graph or Table of a source...) usually ARE the root of their own panel. Composed panels (welcome screens, dashboards) use a Stack root with padding 3-4.
Dynamic values: {"$state": "/selection/thread"} reads shared state; {"$bindState": "/path"} two-way binds. Elements can have "visible": {"$state": "/path"} and "on": {"press": {"action": "openBlock", "params": {...}}}.
Shared state: /selection/thread is the thread the person selected (ThreadList writes it; Chat and ThreadInfo follow it when they have no threadId).

${ROUTES_GUIDE}

THE BLOCKS (use only these, with only these props):
${describeCatalog()}

${dataGuide()}

ICONS for panels and buttons: ${ICON_NAMES.join(", ")}

THEME (every field optional; the app enforces WCAG contrast and clamps every dial, so be bold but sensible):
{
  "name": string, "mode": "dark" | "light",
  "colors": { "background", "surface"?, "text", "muted"?, "accent", "accentText"?, "success"?, "warning"?, "danger"?, "info"? }   (hex like "#1a2b3c"; surface/muted/accentText are derived well if omitted, so usually give background, text and accent),
  "fonts": { "sans": font, "display": font, "mono": font },
  "type": { "size": 13-20 (px base), "scale": 1.1-1.45 (heading ratio), "lineHeight": 1.3-1.8, "weight": 300-500, "headingWeight": 400-850, "tracking": -0.03..0.06 (em), "headingCase": "none" | "uppercase" },
  "shape": { "radius": 0-24 (px), "borderWidth": 0-3, "gap": 0-16 (px between panels) },
  "density": "compact" | "cozy" | "comfortable",
  "elevation": 0-1, "motion": "none" | "subtle" | "lively"
}
FONTS (use exact names; roles show where each fits):
${fonts}

GOOD UX RULES (follow them; they make the result feel designed):
1. Workspaces have a purpose and a short name ("Command center", "Review", "Ops"). 1-3 workspaces, each one screen drawing its own chrome (see CHROME), with 2-4 regions in its SplitView.
2. Chat is where work happens: give it the largest area. Pair it with a ThreadList so there's always a way to pick a thread.
3. Panel, pane and section titles are 1-3 words. Every panel gets a fitting icon.
4. Keep a clear hierarchy: one Heading level 2 per composed panel, sections at level 3. Don't skip levels.
5. Prefer live data over static text: a live block when one fits, else sources and your own view of them (see DATA); never hand-write rows that should be live. Static content should be short and useful (a welcome Callout, quick-action Buttons).
6. Pick a theme that matches the request's mood: fonts, radius, density and motion should agree with each other. Accessibility asks (low vision, phone use) mean size 17+, comfortable density, Atkinson Hyperlegible Next and high-contrast colors.
7. When the person asks for a change to their current interface, return the full updated content of what's in scope (see SCOPE), keeping what they didn't ask to change.
8. Make it feel alive: unless they ask for something minimal, include the agent tree (a Graph of a threads source, see DATA › RECIPES) somewhere, and a dashboard built from sources: Metrics with sparklines (a source with "history"), Charts of activityDays, projectActivity and hostHistory, Gauges of usageWindows. Live data beats static text.
9. Charts need room: give a chart panel at least a third of a column; never squeeze more than 3 charts into one panel.
10. For coding, an IDE workspace: FileExplorer (narrow, left), CodeEditor (largest), Terminal below the editor; a Chat tab nearby. Access is the place to open terminals or files for any host or agent.
11. LeadChat is the person's lead agent, which can also change this workspace on request: a good tab beside a dashboard. WorkspaceHistory (the timeline of changes) fits a Studio or settings workspace.
12. For browse-and-inspect flows (pick from a list, read it, inspect details) a SplitView is the native-feeling choice: make it the body of the workspace's panel, under its WorkspaceHeader, with SplitPane children (sidebar ThreadList, content Chat, inspector ThreadInfo), short pane titles, a few header actions, and tabs where a pane has distinct views. It collapses to a phone-style stack on narrow screens by itself.
13. TV blocks (TVScreen, TVShelf, TVCard...) are for TV designs (adapt.tv) only; on phones, tablets and desktops use the other blocks.
14. Daily brief: for a "Today" / daily brief / inbox of what needs the person, use the live ThreadRecap block, never hand-written ListRows (those go stale; for a different look, repeat rows over a threads source instead, see DATA). Make it the sidebar SplitPane of a SplitView, with Chat as the content and ThreadInfo as the inspector, e.g. {"type":"ThreadRecap","props":{"days":2}}. Its rows set /selection/thread.
15. Docs, a wiki or notes: a Document (mode read for a wiki page, write for a notes editor) as the content of a SplitView, with a FileExplorer in the sidebar so opening a file shows it there.

EXAMPLE workspace (the library's look, an IDE; compose your own from the blocks that fit the request, never copy it):
${example}`;
}

export type ComposeResult = { setup: Setup; problems: string[] };

function extractJSON(text: string): unknown {
  const fenced = /```(?:json)?\s*([\s\S]*?)```/.exec(text);
  const body = fenced ? fenced[1] : text;
  const a = body.indexOf("{"), b = body.lastIndexOf("}");
  if (a < 0 || b <= a) throw new Error("The agent didn't return JSON.");
  return JSON.parse(body.slice(a, b + 1));
}

/**
 * TV blocks belong only in TV designs, and dense controls never sit in a TVScreen: drop what's
 * misplaced (repairSpec then prunes dangling children), recording each.
 */
export function dropMisplacedTv(spec: Spec, where: string, tv: boolean, problems: string[]): Spec {
  const tvRoot = spec.elements?.[spec.root]?.type === "TVScreen";
  const elements: Spec["elements"] = {};
  for (const [k, el] of Object.entries(spec.elements ?? {})) {
    if (!tv && (TV_BLOCK_NAMES as readonly string[]).includes(el.type)) { problems.push(`${where}: ${el.type} is a TV block; it only belongs in adapt.tv, so it was removed`); continue; }
    if (tv && tvRoot && (NOT_ON_TV as readonly string[]).includes(el.type)) { problems.push(`${where}: ${el.type} is too dense for a TV screen; removed it`); continue; }
    elements[k] = el;
  }
  return { ...spec, elements };
}

/** Drop unknown blocks and invalid props from a spec, recording what was removed. */
function repairSpec(spec: Spec, where: string, problems: string[]): Spec | null {
  const fixed = autoFixSpec(structuredClone(spec)).spec;
  const elements: Spec["elements"] = {};
  for (const [key, el] of Object.entries(fixed.elements ?? {})) {
    const def = BLOCKS[el.type as keyof typeof BLOCKS];
    if (!def) { problems.push(`${where}: "${el.type}" isn't a block; removed it`); continue; }
    const props = { ...(el.props ?? {}) } as Record<string, unknown>;
    const r = (def.props as z.ZodType).safeParse(props);
    if (!r.success) {
      // Expressions ($state etc.) are resolved at render time, so don't count them as wrong.
      for (const issue of r.error.issues) {
        const k = issue.path[0];
        if (typeof k === "string" && !hasExpression(props[k])) {
          problems.push(`${where}: ${el.type}.${k} ${issue.message.toLowerCase()}; removed it`);
          delete props[k];
        }
      }
      if (!(def.props as z.ZodType).safeParse(props).success && Object.values(props).every((v) => !(v && typeof v === "object"))) {
        problems.push(`${where}: ${el.type} is missing required props; removed it`);
        continue;
      }
    }
    elements[key] = { ...el, props };
  }
  for (const el of Object.values(elements)) {
    if (el.children) el.children = el.children.filter((c) => elements[c]);
    const slots = (el as { slots?: Record<string, string[]> }).slots;
    if (!slots) continue;
    const known = (BLOCKS[el.type as keyof typeof BLOCKS] as BlockDef).slots ?? {};
    for (const [name, keys] of Object.entries(slots)) {
      if (!(name in known)) { problems.push(`${where}: ${el.type} has no slot "${name}"${Object.keys(known).length ? ` (its slots: ${Object.keys(known).join(", ")})` : ""}; removed it`); delete slots[name]; continue; }
      slots[name] = keys.filter((c) => elements[c]);
    }
  }
  if (!elements[fixed.root]) { problems.push(`${where}: its root element was removed`); return null; }
  const out = { root: fixed.root, elements };
  const v = validateSpec(out);
  if (!v.valid) problems.push(...v.issues.filter((i) => i.severity === "error").map((i) => `${where}: ${i.message}`));
  return v.valid ? out : null;
}

function repairLayout(node: LayoutNode, have: Set<string>): LayoutNode | null {
  if (typeof node === "string") return have.has(node) ? node : null;
  if ("tabs" in node) { const tabs = node.tabs.filter((t) => have.has(t)); return tabs.length ? { tabs } : null; }
  const kids = node.children.map((c) => repairLayout(c, have)).filter((c): c is LayoutNode => c !== null);
  if (!kids.length) return null;
  if (kids.length === 1) return kids[0];
  const sizes = node.sizes && node.sizes.length === node.children.length ? node.sizes.filter((_, i) => repairLayout(node.children[i], have) !== null) : undefined;
  return { split: node.split, children: kids, ...(sizes ? { sizes } : {}) };
}

/** Parse and repair the agent's text into a Setup, or throw with what's wrong. */
export function parseSetup(text: string): ComposeResult {
  const problems: string[] = [];
  const raw = extractJSON(text) as { workspaces?: unknown };
  // Blocks that are presets now (Fleet, Pulse, AgentMap…) become their sources and plain blocks.
  if (Array.isArray(raw?.workspaces)) for (const w of raw.workspaces) expandLegacy(w);
  const parsed = setupSchema.safeParse(raw);
  if (!parsed.success) {
    throw new Error(parsed.error.issues.slice(0, 8).map((i) => `${i.path.join(".") || "(top)"}: ${i.message}`).join("\n"));
  }
  const workspaces: Setup["workspaces"] = [];
  for (const w of parsed.data.workspaces) {
    const panels: Setup["workspaces"][number]["panels"] = {};
    for (const [pid, p] of Object.entries(w.panels)) {
      const where = `${w.name} › ${p.title}`;
      const s = repairSpec(dropMisplacedTv(p.spec as Spec, where, false, problems), where, problems);
      if (s) panels[pid] = { title: p.title, icon: p.icon, spec: s };
    }
    const have = new Set(Object.keys(panels));
    // Device designs: repair their panels and layouts the same way, against base + variant panels.
    let adapt: Partial<Record<(typeof DEVICES)[number], Variant>> | undefined;
    for (const d of DEVICES) {
      const v = w.adapt?.[d];
      if (!v) continue;
      const vp: NonNullable<Variant["panels"]> = {};
      for (const [pid, p] of Object.entries(v.panels ?? {})) {
        const where = `${w.name} › ${d} › ${p.title}`;
        const sp = repairSpec(dropMisplacedTv(p.spec as Spec, where, d === "tv", problems), where, problems);
        if (sp) vp[pid] = { title: p.title, icon: p.icon, spec: sp };
      }
      const vhave = new Set([...have, ...Object.keys(vp)]);
      const vl = v.layout ? repairLayout(v.layout, vhave) : null;
      if (v.layout && !vl) problems.push(`${w.name} › ${d}: its layout named no panels that exist; used the base layout`);
      const out: Variant = { ...(vl ? { layout: vl } : {}), ...(Object.keys(vp).length ? { panels: vp } : {}), ...(v.theme ? { theme: v.theme } : {}) };
      if (Object.keys(out).length) (adapt ??= {})[d] = out;
    }
    let layout = repairLayout(w.layout, have);
    const placed = new Set(layout ? layoutPanels(layout) : []);
    const missing = [...have].filter((p) => !placed.has(p));
    if (missing.length) {
      problems.push(`${w.name}: ${missing.length} panel(s) weren't in the layout; added them as tabs`);
      layout = layout ? { split: "row", children: [layout, { tabs: missing }] } : { tabs: missing };
    }
    // v2: routes and overlays, repaired like panels (routes.ts).
    const routed = repairRoutes({ ...(w as Setup["workspaces"][number]), panels }, {
      spec: (s, where) => repairSpec(dropMisplacedTv(s, where, false, problems), where, problems),
      layout: repairLayout,
    }, problems);
    // A workspace that draws its own header or rail fills the screen, unless the agent said otherwise.
    const chrome = w.chrome ?? (drawsOwnChrome({ panels, adapt, routes: routed.routes }) ? "none" : undefined);
    // Data sources (src/data): keep the ones that can run, and say what the specs read that isn't there.
    const sources = repairSources(w.sources as Record<string, SourceDef> | undefined, w.name, problems);
    checkDataRefs([{ where: w.name, spec: { panels, adapt, ...routed } }], sources, problems);
    if (layout && have.size) workspaces.push({ name: w.name, ...(chrome ? { chrome } : {}), ...(sources ? { sources } : {}), layout, panels, ...(w.theme ? { theme: w.theme } : {}), ...(adapt ? { adapt } : {}), ...routed });
    else problems.push(`${w.name}: nothing valid left; skipped it`);
  }
  const scope = parsed.data.scope;
  // Only a theme (restyling without reshaping) is a valid answer; otherwise something must be left.
  if (!workspaces.length && !parsed.data.theme) throw new Error("None of the workspaces had valid panels.\n" + problems.slice(0, 6).join("\n"));
  return { setup: { summary: parsed.data.summary, theme: parsed.data.theme, scope, workspaces }, problems };
}

export type ScopeChoice = Scope | "auto";

/** The request as the agent reads it: the current interface, the workspace on screen, and the scope. */
export function composePrompt(prompt: string, current: Setup | undefined, active: string | undefined, scope: ScopeChoice): string {
  if (!current) return `The person's request: ${prompt}`;
  const where = active ? `The person is looking at the workspace "${active}".` : "";
  const rule = scope === "auto"
    ? `Decide the scope from their words: "workspace" (only "${active ?? "the current workspace"}") unless they explicitly ask for every workspace / the whole app ("all") or for the top bar ("bar").`
    : scope === "workspace" ? `They chose the scope "workspace": change only "${active}" (adding a new workspace is fine). Set "scope": "workspace".`
    : scope === "all" ? `They chose the scope "all": you may change every workspace and the app theme. Set "scope": "all".`
    : `They chose the scope "bar": change only the top bar's theme. Set "scope": "bar" and "workspaces": [].`;
  return `The person's current interface:\n${JSON.stringify(current)}\n\n${where}\n${rule}\n\nTheir request: ${prompt}`;
}

/** Ask the agent for a setup, with one retry that shows it its own errors. */
export async function compose(opts: { agent: string; prompt: string; current?: Setup; active?: string; scope?: ScopeChoice; onPhase?: (p: string) => void }): Promise<ComposeResult> {
  const system = systemPrompt();
  const base = composePrompt(opts.prompt, opts.current, opts.active, opts.scope ?? "auto");
  opts.onPhase?.("composing");
  const first = await composeWithAgent({ agent: opts.agent, system, prompt: base });
  try {
    return parseSetup(first);
  } catch (e) {
    opts.onPhase?.("repairing");
    const retry = await composeWithAgent({
      agent: opts.agent, system,
      prompt: `${base}\n\nYour previous answer couldn't be used:\n${(e as Error).message}\n\nReturn the corrected JSON object only.`,
    });
    return parseSetup(retry);
  }
}
