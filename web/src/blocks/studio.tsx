// Studio blocks: the live theme editor, a prompt box for the UI agent, and a gallery of every
// design-system brick.

import { useEffect, useMemo, useState } from "react";
import { useSlot } from "../render/slots";
import { agentBusy, runAgent, useAgentRun } from "../app/agentRun";
import { setAppTheme, setWorkspaceTheme, undo, useApp } from "../app/store";
import { usePanelPlace } from "../shell/panelContext";
import { useDevice } from "../app/device";
import { effectiveTheme } from "../shell/workspaceTheme";
import {
  Badge, Button, Card, Divider, Eyebrow, Grid, Heading, List, Meter, Metric, Row, Select, Slider,
  Spinner, Stack, Switch, Tabs, TextBlock, TextField,
} from "../ds/components";
import { FONTS } from "../ds/fonts";
import { HigSections, SizeClassGallery } from "./gallery";
import { SplitPane, SplitView } from "../ds/splitview";
import type { SplitSaved } from "../ds/splitModel";
import { mergeTheme, resolveTheme, THEME_PRESETS, type ThemeSpec } from "../ds/theme";

function useMoreContrast() {
  const q = "(prefers-contrast: more)";
  const [more, setMore] = useState(() => matchMedia(q).matches);
  useEffect(() => { const m = matchMedia(q); const f = () => setMore(m.matches); m.addEventListener("change", f); return () => m.removeEventListener("change", f); }, []);
  return more;
}

function ColorField({ label, value, fallback, onChange }: { label: string; value?: string; fallback: string; onChange: (v: string | undefined) => void }) {
  const id = useMemo(() => "c" + Math.random().toString(36).slice(2, 8), []);
  return (
    <div className="color-field">
      <label htmlFor={id} className="ds-label">{label}</label>
      <div className="color-row">
        <input id={id} type="color" value={value ?? fallback} onChange={(e) => onChange(e.target.value)} />
        <code>{value ?? "auto"}</code>
        {value && <Button size="sm" variant="ghost" onPress={() => onChange(undefined)}>Auto</Button>}
      </div>
    </div>
  );
}

export function ThemeStudio() {
  // By default the studio styles the workspace it's in; the whole app (top bar and every
  // workspace) has to be chosen.
  const place = usePanelPlace();
  const ws = useApp((s) => s.workspaces.find((w) => w.id === (place?.workspaceId ?? s.active)) ?? s.workspaces[0]);
  const appTheme = useApp((s) => s.theme);
  const device = useDevice().device;
  const [target, setTarget] = useState<"workspace" | "app">("workspace");
  const onWs = target === "workspace" && !!ws;
  const theme = useMemo(() => (onWs ? mergeTheme(appTheme, ws!.theme) : appTheme), [onWs, appTheme, ws]);
  const shown = useMemo(() => (onWs ? effectiveTheme(appTheme, ws, device) : theme), [onWs, appTheme, ws, device, theme]);
  const more = useMoreContrast();
  const prefersDark = useMemo(() => matchMedia("(prefers-color-scheme: dark)").matches, []);
  const resolved = useMemo(() => resolveTheme(shown, { moreContrast: more, prefersDark }), [shown, more, prefersDark]);
  const setTheme = (t: ThemeSpec, record = false) => (onWs ? setWorkspaceTheme(ws!.id, t, record) : setAppTheme(t, record));
  const upd = (patch: (t: ThemeSpec) => ThemeSpec) => setTheme(patch(theme));
  const fonts = (role: "sans" | "display" | "mono") => FONTS.filter((f) => f.roles.includes(role)).map((f) => ({ id: f.family, label: f.family }));
  const failing = resolved.checks.filter((c) => c.ratio < c.min);
  // Slots (catalog.ts): header (the theme's name) and actions (Undo).
  const header = useSlot("header"), actions = useSlot("actions");

  return (
    <Stack gap={4} padding={3} scroll grow>
      <Row justify="between">
        {header !== undefined ? header : <Heading level={2}>{theme.name ?? "Theme"}</Heading>}
        <Row gap={1.5}>
          {actions !== undefined ? actions : <Button size="sm" variant="ghost" icon="undo" onPress={() => undo()}>Undo</Button>}
        </Row>
      </Row>
      <Stack gap={1.5}>
        <Select label="Applies to" value={target} onChange={(v) => setTarget(v)}
          options={[{ id: "workspace", label: ws ? `This workspace (${ws.name})` : "This workspace" }, { id: "app", label: "Whole app: top bar and every workspace" }]} />
        {onWs && ws!.theme && <Row gap={2}><TextBlock size="sm" tone="muted">{ws!.name} has its own theme.</TextBlock><Button size="sm" variant="ghost" onPress={() => setWorkspaceTheme(ws!.id, undefined, true)}>Use the app theme</Button></Row>}
        {!onWs && <TextBlock size="sm" tone="muted">Changes here replace the workspaces' own themes.</TextBlock>}
      </Stack>
      <Select label="Start from a preset" value={"" as string} onChange={(k) => setTheme(THEME_PRESETS[k], true)}
        options={Object.entries(THEME_PRESETS).map(([id, t]) => ({ id, label: t.name ?? id }))} />
      <Tabs label="Theme settings" tabs={[
        { id: "color", label: "Color", content: (
          <Stack gap={3} padding={1}>
            <Select label="Mode" value={theme.mode === "system" ? "system" : resolved.mode} onChange={(m) => upd((t) => ({ ...t, mode: m, colors: { ...t.colors, background: undefined, surface: undefined } }))}
              options={[{ id: "system", label: "Match the device" }, { id: "dark", label: "Dark" }, { id: "light", label: "Light" }]} />
            <Grid minWidth={150} gap={3}>
              {(["background", "surface", "text", "muted", "accent", "accentText"] as const).map((k) => (
                <ColorField key={k} label={k === "accentText" ? "Text on accent" : k[0].toUpperCase() + k.slice(1)} value={theme.colors?.[k]}
                  fallback={resolved.vars[{ background: "--bg", surface: "--surface", text: "--text", muted: "--muted", accent: "--accent", accentText: "--accent-text" }[k]]}
                  onChange={(v) => upd((t) => ({ ...t, colors: { ...t.colors, [k]: v } }))} />
              ))}
            </Grid>
          </Stack>
        ) },
        { id: "type", label: "Type", content: (
          <Stack gap={3} padding={1}>
            <Select label="Body font" value={resolved.vars["--font-sans"].match(/"([^"]+)"/)?.[1] ?? "System"} onChange={(f) => upd((t) => ({ ...t, fonts: { ...t.fonts, sans: f } }))} options={fonts("sans")} />
            <Select label="Heading font" value={resolved.vars["--font-display"].match(/"([^"]+)"/)?.[1] ?? "System"} onChange={(f) => upd((t) => ({ ...t, fonts: { ...t.fonts, display: f } }))} options={fonts("display")} />
            <Select label="Code font" value={resolved.vars["--font-mono"].match(/"([^"]+)"/)?.[1] ?? "System Mono"} onChange={(f) => upd((t) => ({ ...t, fonts: { ...t.fonts, mono: f } }))} options={fonts("mono")} />
            <Slider label="Text size" min={13} max={20} value={theme.type?.size ?? 15} format={(v) => `${v}px`} onChange={(v) => upd((t) => ({ ...t, type: { ...t.type, size: v } }))} />
            <Slider label="Heading scale" min={1.1} max={1.45} step={0.01} value={theme.type?.scale ?? 1.2} format={(v) => v.toFixed(2)} onChange={(v) => upd((t) => ({ ...t, type: { ...t.type, scale: v } }))} />
            <Slider label="Line height" min={1.3} max={1.8} step={0.05} value={parseFloat(resolved.vars["--line"])} format={(v) => v.toFixed(2)} onChange={(v) => upd((t) => ({ ...t, type: { ...t.type, lineHeight: v } }))} />
            <Slider label="Heading weight" min={400} max={850} step={50} value={parseFloat(resolved.vars["--weight-heading"])} onChange={(v) => upd((t) => ({ ...t, type: { ...t.type, headingWeight: v } }))} />
            <Switch label="Uppercase headings" isSelected={theme.type?.headingCase === "uppercase"} onChange={(on) => upd((t) => ({ ...t, type: { ...t.type, headingCase: on ? "uppercase" : "none" } }))} />
          </Stack>
        ) },
        { id: "shape", label: "Shape", content: (
          <Stack gap={3} padding={1}>
            <Slider label="Corner radius" min={0} max={24} value={parseFloat(resolved.vars["--radius"])} format={(v) => `${v}px`} onChange={(v) => upd((t) => ({ ...t, shape: { ...t.shape, radius: v } }))} />
            <Slider label="Border width" min={0} max={3} value={parseFloat(resolved.vars["--bw"])} format={(v) => `${v}px`} onChange={(v) => upd((t) => ({ ...t, shape: { ...t.shape, borderWidth: v } }))} />
            <Slider label="Panel gap" min={0} max={16} value={parseFloat(resolved.vars["--gap"])} format={(v) => `${v}px`} onChange={(v) => upd((t) => ({ ...t, shape: { ...t.shape, gap: v } }))} />
            <Slider label="Elevation" min={0} max={1} step={0.05} value={theme.elevation ?? 0.5} format={(v) => `${Math.round(v * 100)}%`} onChange={(v) => upd((t) => ({ ...t, elevation: v }))} />
            <Select label="Density" value={theme.density ?? "cozy"} onChange={(d) => upd((t) => ({ ...t, density: d }))}
              options={[{ id: "compact", label: "Compact" }, { id: "cozy", label: "Cozy" }, { id: "comfortable", label: "Comfortable" }]} />
            <Select label="Motion" value={theme.motion ?? "subtle"} onChange={(m) => upd((t) => ({ ...t, motion: m }))}
              options={[{ id: "none", label: "None" }, { id: "subtle", label: "Subtle" }, { id: "lively", label: "Lively" }]} />
          </Stack>
        ) },
        { id: "a11y", label: failing.length ? "Checks ⚠" : "Checks", content: (
          <Stack gap={3} padding={1}>
            <TextBlock size="sm" tone="muted">Every theme is held to WCAG contrast{more ? " (raised to 7:1 because your system asks for more contrast)" : ""}. Touch targets stay 44px on touch screens and motion stops when you've asked for reduced motion.</TextBlock>
            {resolved.fixes.length > 0 && (
              <Card variant="accent" title="Automatic fixes">
                <Stack gap={1.5}>
                  <Eyebrow>Adjusted for you</Eyebrow>
                  {resolved.fixes.map((f, i) => <TextBlock key={i} size="sm"><strong>{f.token}</strong>: {f.message}</TextBlock>)}
                </Stack>
              </Card>
            )}
            <List label="Contrast checks" items={resolved.checks.map((c, i) => ({
              id: String(i), textValue: c.pair, primary: c.pair,
              trailing: <Badge tone={c.ratio >= c.min ? "success" : "danger"}>{c.ratio.toFixed(1)}:1</Badge>,
            }))} />
          </Stack>
        ) },
      ]} />
    </Stack>
  );
}

export function AskUI({ placeholder }: { placeholder?: string }) {
  const [text, setText] = useState("");
  const run = useAgentRun();
  const agent = useApp((s) => s.agent);
  const busy = run.status === "composing" || run.status === "repairing";
  const go = () => { if (text.trim() && !agentBusy()) { runAgent(text.trim()); setText(""); } };
  // Slots (catalog.ts): header (above the field), footer (the status line's place), actions (the
  // Change it button's place).
  const header = useSlot("header"), footer = useSlot("footer"), actions = useSlot("actions");
  return (
    <Stack gap={2.5} padding={3}>
      {header}
      <TextField label="Ask the agent to change this interface" multiline value={text} onChange={setText} onSubmit={go}
        placeholder={placeholder ?? "e.g. “Add a spend panel and make everything a bit cozier”"}
        description={agent ? undefined : "Connect an agent in setup to use this."} />
      <Row justify="between">
        {footer !== undefined ? <span className="ds-help">{footer}</span>
          : <span role="status" className="ds-help">{busy ? <Row gap={2}><Spinner label="" />{run.status === "repairing" ? "Fixing its answer…" : "Composing…"}</Row> : run.status === "done" ? run.summary : run.status === "error" ? <span className="ds-error">{run.error}</span> : ""}</span>}
        {actions !== undefined ? actions : <Button variant="primary" icon="sparkle" onPress={go} isDisabled={!text.trim() || busy || !agent}>Change it</Button>}
      </Row>
    </Stack>
  );
}

/** A small SplitView with every header feature, for the gallery. Resizing stays in the gallery. */
function SplitDemo() {
  const [saved, setSaved] = useState<SplitSaved>({});
  const [pick, setPick] = useState("inbox");
  const items = [{ id: "inbox", primary: "Inbox", secondary: "12 threads" }, { id: "review", primary: "Review", secondary: "3 waiting" }, { id: "done", primary: "Done", secondary: "Archived" }];
  return (
    <div className="split-demo">
      <SplitView label="Split view example" saved={saved} onSave={(n) => setSaved(n)} contentMinWidth={200} stackBelow={420}>
        <SplitPane title="Library" width={180} minWidth={140} actions={[{ icon: "plus", label: "New folder", onPress: () => undefined }]}>
          <List label="Folders" items={items.map((i) => ({ ...i, textValue: i.primary }))} selected={pick} onSelect={setPick} />
        </SplitPane>
        <SplitPane title={items.find((i) => i.id === pick)?.primary} tabs={["List", "Board"]} padding={3}
          actions={[{ icon: "filter", label: "Filter", onPress: () => undefined }, { icon: "dots", label: "More", menu: [{ id: "r", label: "Refresh", icon: "refresh", onAction: () => undefined }, { id: "d", label: "Delete", icon: "trash", tone: "danger", separatorBefore: true, onAction: () => undefined }] }]}>
          <TextBlock tone="muted">Drag a divider, double-click it to reset, or focus it and use the arrow keys. Enter collapses.</TextBlock>
          <TextBlock tone="muted">A board view, switched by the segmented control.</TextBlock>
        </SplitPane>
        <SplitPane title="Inspector" width={200} minWidth={160} padding={3}>
          <Stack gap={2}><Badge tone="success" dot>Working</Badge><TextBlock size="sm" tone="muted">Details of the selection.</TextBlock></Stack>
        </SplitPane>
      </SplitView>
    </div>
  );
}

export function BlockGallery() {
  const [on, setOn] = useState(true);
  const [v, setV] = useState(40);
  const [name, setName] = useState("");
  return (
    <Stack gap={4} padding={4} scroll grow>
      <Stack gap={1}><Eyebrow>Design system</Eyebrow><Heading level={2}>The blocks</Heading><TextBlock tone="muted">Every brick the agent builds with, in the current theme, at each size class.</TextBlock></Stack>
      <SizeClassGallery><Stack gap={4}>
      <Card title="Buttons"><Row gap={2}><Button variant="primary" icon="sparkle">Primary</Button><Button>Default</Button><Button variant="ghost">Ghost</Button><Button variant="danger" icon="trash">Danger</Button><Button icon="plus" label="Add" /></Row></Card>
      <Card title="Status"><Row gap={2}><Badge>Default</Badge><Badge tone="accent">Accent</Badge><Badge tone="success" dot>Working</Badge><Badge tone="warning" dot>Waiting</Badge><Badge tone="danger" dot>Failed</Badge><Badge tone="info" dot pulse>Waking</Badge></Row></Card>
      <Grid minWidth={140}><Card variant="flat"><Metric label="Threads" value={12} delta="+3 today" tone="success" /></Card><Card variant="flat"><Metric label="Spend" value="$42.10" /></Card><Card variant="flat"><Metric label="Guests" value="5/8" /></Card></Grid>
      <Card title="Inputs">
        <Stack gap={3}>
          <TextField label="Name" value={name} onChange={setName} placeholder="Type here" description="Labels are always visible or announced." />
          <Switch label="Notifications" isSelected={on} onChange={setOn} />
          <Slider label="Volume" min={0} max={100} value={v} onChange={setV} />
          <Meter label="Memory" value={v} />
        </Stack>
      </Card>
      <Card title="Split view" padding={0}><SplitDemo /></Card>
      <Card title="Type">
        <Stack gap={2}><Heading level={1}>Heading one</Heading><Heading level={2}>Heading two</Heading><Heading level={3}>Heading three</Heading><TextBlock>Body text sets the rhythm. <code>inline code</code> follows the mono font.</TextBlock><TextBlock tone="muted" size="sm">Muted small text, still 4.5:1.</TextBlock></Stack>
      </Card>
      <Divider />
      <div className="callout" data-tone="accent" role="note"><strong>Tip</strong><p className="md-p">Open the command bar with ⌘K and describe a change. The agent rebuilds the interface from these blocks.</p></div>
      <HigSections />
      </Stack></SizeClassGallery>
    </Stack>
  );
}
