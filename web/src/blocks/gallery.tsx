// The gallery's HIG sections: foundations (color roles, text styles, materials) and every HIG
// component, shown live in the current theme. A size-class switcher forces compact, regular or
// desktop for the previews (each framed at that class's width), or follows the panel (Auto).

import { useState, type ReactNode } from "react";
import { Badge, Button, Card, Eyebrow, Grid, Heading, Row, Stack, TextBlock, TextField } from "../ds/components";
import {
  Alert, Collection, ConfirmationDialog, ContextMenu, DatePicker, DisclosureGroup, Gauge, Label, ListRow, ListSection,
  NavigationStack, PageView, Picker, Progress, SearchField, SegmentedControl, Sheet, Stepper, TabView, Toggle, Toolbar,
} from "../ds/hig";
import { MenuButton } from "../ds/components";
import { SizeClassScope, useSizeClass, type SizeClass } from "../ds/sizeClass";
import { TEXT_STYLES } from "../ds/theme";
import { TVAlert, TVButtonRow, TVCard, TVChart, TVList, TVScreen, TVSection, TVShelf, TVStatTile, TVTabBar } from "../ds/tv";
import "./gallery.css";

const FRAME: Record<SizeClass, number> = { compact: 390, regular: 834, desktop: 1280, tv: 1920 };

/** The size-class switcher and a frame that forces the chosen class on everything inside. */
export function SizeClassGallery({ children }: { children: ReactNode }) {
  const [pick, setPick] = useState<"auto" | SizeClass>("auto");
  const [ref, live] = useSizeClass<HTMLDivElement>();
  return (
    <div ref={ref} className="gal-root">
      <div className="gal-switch">
        <SegmentedControl label="Preview size class" value={pick} onChange={(v) => setPick(v as "auto" | SizeClass)}
          options={[{ id: "auto", label: "Auto" }, { id: "compact", label: "Compact" }, { id: "regular", label: "Regular" }, { id: "desktop", label: "Desktop" }, { id: "tv", label: "TV" }]} />
        <span className="ds-help" role="status">{pick === "auto" ? `This panel is ${live}` : `Forced ${pick} · ${FRAME[pick]}px frame`}</span>
      </div>
      {pick === "auto" ? children : (
        <div className="gal-frame-scroll">
          <SizeClassScope force={pick}>
            <div className="gal-frame" style={{ width: FRAME[pick] }} data-size-class={pick}>{children}</div>
          </SizeClassScope>
        </div>
      )}
    </div>
  );
}

function Section({ title, note, children }: { title: string; note?: string; children: ReactNode }) {
  return (
    <Card title={title}>
      <Stack gap={3}>
        <Stack gap={0.5}><Heading level={3}>{title}</Heading>{note && <TextBlock size="sm" tone="muted">{note}</TextBlock>}</Stack>
        {children}
      </Stack>
    </Card>
  );
}

const ROLES = [
  ["--label", "Label"], ["--label-secondary", "Secondary label"], ["--label-tertiary", "Tertiary label"], ["--label-quaternary", "Quaternary label"],
  ["--fill", "Fill"], ["--fill-secondary", "Secondary fill"], ["--fill-tertiary", "Tertiary fill"], ["--fill-quaternary", "Quaternary fill"],
  ["--separator", "Separator"], ["--bg-grouped", "Grouped background"], ["--bg-grouped-cell", "Grouped cell"], ["--bg-elevated", "Elevated background"],
  ["--tint", "Tint"], ["--destructive", "Destructive"], ["--success", "Success"], ["--warning", "Warning"],
] as const;

function Foundations() {
  return (<>
    <Section title="Color roles" note="Semantic roles derived from the theme's seeds; they follow light, dark and increased contrast.">
      <div className="gal-swatches">
        {ROLES.map(([v, name]) => (
          <div key={v} className="gal-swatch"><span style={{ background: `var(${v})` }} aria-hidden="true" /><span><strong>{name}</strong><code>{v}</code></span></div>
        ))}
      </div>
    </Section>
    <Section title="Text styles" note="Eleven styles in rem, proportional to the theme's body size, so they grow with the person's preferred text size.">
      <div className="gal-type">
        {TEXT_STYLES.map(([n]) => <div key={n} className={`ts-${n}`}>{n.replace("-", " ").replace(/^./, (c) => c.toUpperCase())}</div>)}
      </div>
    </Section>
    <Section title="Materials" note="Ultra-thin to thick, and chrome for bars. Solid under reduced transparency or a flat theme.">
      <div className="gal-materials">
        <div className="gal-materials-art" aria-hidden="true" />
        {["ultrathin", "thin", "regular", "thick", "chrome"].map((m) => <div key={m} className={`gal-material material-${m}`}>{m}</div>)}
      </div>
    </Section>
  </>);
}

function Phone({ children, height = 380 }: { children: ReactNode; height?: number }) {
  return <div className="gal-device" style={{ height }}>{children}</div>;
}

const SETTINGS = (onToggle: (v: boolean) => void, on: boolean) => (
  <Stack gap={5}>
    <ListSection header="Agents" footer="New threads start in their own guest.">
      <ListRow icon="bolt" title="Working" value="3" accessory="disclosure" onPress={() => undefined} />
      <ListRow icon="bell" iconTone="danger" title="Waiting for you" accessory="badge" badge={2} onPress={() => undefined} />
      <ListRow icon="clock" iconTone="default" title="Asleep" value="8" accessory="disclosure" onPress={() => undefined} />
    </ListSection>
    <ListSection header="Notifications">
      <div className="gal-row-pad"><Toggle label="Allow notifications" value={on} onChange={onToggle} style="switch" /></div>
      <ListRow icon="star" iconTone="warning" title="Sounds" subtitle="Chime when an agent finishes" accessory="disclosure" onPress={() => undefined} />
    </ListSection>
  </Stack>
);

function Navigation() {
  const [on, setOn] = useState(true);
  const [q, setQ] = useState("");
  return (<>
    <Section title="TabView" note="Compact: a bottom tab bar. Regular: a floating tab bar at the top. Desktop: a sidebar. Each tab here is a NavigationStack with a large title.">
      <Phone height={460}>
        <TabView label="Sections" tabs={[
          { id: "home", label: "Home", icon: "house", content: (
            <NavigationStack title="Home" actions={[{ icon: "plus", label: "New thread", onPress: () => undefined, shortcut: "mod+shift+n" }]} search={{ value: q, onChange: setQ, placeholder: "Search threads" }}>
              {SETTINGS(setOn, on)}
            </NavigationStack>
          ) },
          { id: "inbox", label: "Inbox", icon: "tray", badge: 2, content: <NavigationStack title="Inbox" titleDisplay="inline"><Stack padding={4}><TextBlock tone="muted">Inline title: the bar shows it from the start.</TextBlock></Stack></NavigationStack> },
          { id: "photos", label: "Library", icon: "photo", content: <NavigationStack title="Library"><LibraryGrid /></NavigationStack> },
          { id: "settings", label: "Settings", icon: "gear", content: <NavigationStack title="Settings" back={{ label: "Home", onPress: () => undefined }}><Stack padding={4}><TextBlock tone="muted">A pushed screen: the back button names where it goes.</TextBlock></Stack></NavigationStack> },
        ]} />
      </Phone>
    </Section>
    <Section title="Toolbar" note="Top on tablets and desktop (a window toolbar); a bottom bar on phones, with extra items in a More menu. Arrow keys move between items.">
      <Phone height={220}>
        <Toolbar label="Editing" items={[
          { icon: "undo", label: "Undo", onPress: () => undefined, shortcut: "mod+z" }, { icon: "redo", label: "Redo", onPress: () => undefined },
          { icon: "share", label: "Share", onPress: () => undefined }, { icon: "bookmark", label: "Bookmark", onPress: () => undefined },
          { icon: "trash", label: "Delete", onPress: () => undefined }, { icon: "send", label: "Send", prominent: true, onPress: () => undefined },
        ]}>
          <Stack padding={4}><TextBlock tone="muted">Content the toolbar acts on.</TextBlock></Stack>
        </Toolbar>
      </Phone>
    </Section>
  </>);
}

function LibraryGrid() {
  const [sel, setSel] = useState<string[]>(["b"]);
  return <Collection label="Library" selectionMode="multiple" selected={sel} onSelectionChange={setSel} items={[
    { id: "a", title: "Midnight", subtitle: "Theme", icon: "moon" }, { id: "b", title: "Insights", subtitle: "Workspace", icon: "activity", tone: "success" },
    { id: "c", title: "Fleet", subtitle: "Workspace", icon: "server", tone: "info" }, { id: "d", title: "Alerts", subtitle: "Rule", icon: "bell", tone: "warning" },
    { id: "e", title: "Archive", subtitle: "Folder", icon: "folder", tone: "default" }, { id: "f", title: "Favorites", subtitle: "Folder", icon: "heart", tone: "danger" },
  ]} />;
}

function Modality() {
  const [said, setSaid] = useState("");
  return (
    <Section title="Modality" note="Sheets: detents on phones, a form sheet on tablets, a popover on desktop. Alerts and action sheets with cancel and destructive roles. Right-click or long-press the card for a context menu.">
      <Row gap={2}>
        <Sheet trigger={{ children: "Sheet", icon: "layout" }} title="New thread">
          <Stack gap={3}><TextField label="Prompt" value="" onChange={() => undefined} placeholder="Describe the task" /><Button variant="primary">Start</Button></Stack>
        </Sheet>
        <Sheet trigger={{ children: "Full screen", variant: "tinted" }} title="Focus" presentation="fullScreen"><TextBlock>A full-screen cover for immersive tasks.</TextBlock></Sheet>
        <Alert trigger={{ children: "Alert", variant: "danger", icon: "trash" }} title="Delete this thread?" message="Its guest and checkout are removed. This can't be undone."
          actions={[{ label: "Cancel", role: "cancel" }, { label: "Delete", role: "destructive", onPress: () => setSaid("Deleted (demo)") }]} />
        <ConfirmationDialog trigger={{ children: "Action sheet", icon: "dots" }} title="Archive or delete?" actions={[
          { label: "Archive", onPress: () => setSaid("Archived (demo)") }, { label: "Delete", role: "destructive", onPress: () => setSaid("Deleted (demo)") },
        ]} />
        <MenuButton label="Sort" title="Sort by" items={[{ id: "n", label: "Name", shortcut: "mod+1" }, { id: "d", label: "Date", shortcut: "mod+2" }, { id: "x", label: "Clear", tone: "danger", separatorBefore: true }]} onAction={(id) => setSaid(`Sort: ${id}`)} />
      </Row>
      <ContextMenu label="Thread" items={[{ label: "Open", icon: "chat", shortcut: "mod+o", onPress: () => setSaid("Open") }, { label: "Rename", icon: "pencil" }, { label: "Delete", icon: "trash", tone: "danger", separatorBefore: true, onPress: () => setSaid("Delete") }]}>
        <div className="gal-context" tabIndex={0}>Right-click, long-press, or focus and press Shift+F10</div>
      </ContextMenu>
      <span role="status" className="ds-help">{said}</span>
    </Section>
  );
}

function Lists() {
  const [pick, setPick] = useState("week");
  const [said, setSaid] = useState("");
  return (
    <Section title="Lists" note="Inset grouped, plain and sidebar styles; 1px separators inset past icons; disclosure, value, badge and checkmark accessories. Swipe a row left on touch; hover or focus shows its actions; they're also in its context menu.">
      <div className="gal-grouped">
        <Stack gap={5}>
          <ListSection header="Threads" footer={said || "Swipe, hover or right-click a row."}>
            <ListRow icon="chat" title="Fix the login bug" subtitle="r-x · fix/login" value="2m" swipeActions={[{ label: "Archive", icon: "tray", tone: "accent", onPress: () => setSaid("Archived") }, { label: "Delete", icon: "trash", tone: "danger", onPress: () => setSaid("Deleted") }]} onPress={() => undefined} />
            <ListRow icon="chat" iconTone="success" title="Write the release notes" subtitle="r-x · docs" value="1h" swipeActions={[{ label: "Delete", icon: "trash", tone: "danger", onPress: () => setSaid("Deleted") }]} onPress={() => undefined} />
          </ListSection>
          <ListSection header="Range">
            {[["day", "Today"], ["week", "This week"], ["month", "This month"]].map(([id, t]) => <ListRow key={id} title={t} accessory="checkmark" selected={pick === id} onPress={() => setPick(id)} />)}
          </ListSection>
        </Stack>
      </div>
      <Grid minWidth={220}>
        <ListSection header="Plain" style="plain"><ListRow title="Inbox" value="12" /><ListRow title="Sent" /></ListSection>
        <ListSection header="Sidebar" style="sidebar"><ListRow icon="tray" title="Inbox" accessory="badge" badge={3} selected onPress={() => undefined} /><ListRow icon="folder" title="Projects" onPress={() => undefined} /></ListSection>
      </Grid>
    </Section>
  );
}

function Controls() {
  const [seg, setSeg] = useState("list");
  const [sw, setSw] = useState(true);
  const [cb, setCb] = useState(false);
  const [n, setN] = useState(3);
  const [pk, setPk] = useState("claude");
  const [wh, setWh] = useState("15");
  const [date, setDate] = useState("2026-12-05");
  const [q, setQ] = useState("");
  const models = [{ id: "claude", label: "Claude" }, { id: "codex", label: "Codex" }, { id: "gemini", label: "Gemini" }];
  return (
    <Section title="Controls" note="Toggles are switches on phones and tablets and checkboxes on desktop (automatic). Steppers, pickers in three styles, date pickers, search.">
      <Grid minWidth={260} gap={5}>
        <Stack gap={4}>
          <SegmentedControl label="View" value={seg} onChange={setSeg} options={[{ id: "list", label: "List" }, { id: "board", label: "Board" }, { id: "map", label: "Map" }]} />
          <Toggle label="Auto-archive" description="Archive threads when they merge" value={sw} onChange={setSw} />
          <Toggle label="Show finished" value={cb} onChange={setCb} style="checkbox" />
          <Stepper label="Max agents" value={n} onChange={setN} min={1} max={8} />
          <SearchField label="Search" value={q} onChange={setQ} placeholder="Search threads" />
        </Stack>
        <Stack gap={4}>
          <Picker label="Engine (menu)" options={models} value={pk} onChange={setPk} />
          <Picker label="Engine" options={models} value={pk} onChange={setPk} style="inline" />
        </Stack>
        <Stack gap={4}>
          <Picker label="Interval (wheel)" options={["5", "10", "15", "30", "45", "60"].map((x) => ({ id: x, label: `${x} min` }))} value={wh} onChange={setWh} style="wheel" />
          <DatePicker label="Due (compact)" value={date} onChange={setDate} />
        </Stack>
        <DatePicker label="Due (graphical)" value={date} onChange={setDate} style="graphical" />
      </Grid>
    </Section>
  );
}

function Indicators() {
  return (
    <Section title="Buttons, progress, gauges and labels" note="Prominent, bordered, tinted, borderless and destructive buttons in three sizes; determinate and indeterminate progress; gauges; labels.">
      <Row gap={2}>
        <Button variant="primary" size="lg">Large prominent</Button><Button variant="primary">Prominent</Button><Button>Bordered</Button>
        <Button variant="tinted">Tinted</Button><Button variant="ghost">Borderless</Button><Button role="destructive" variant="tinted" icon="trash">Delete</Button>
        <Button size="sm" role="cancel">Cancel</Button><Button variant="primary" icon="save" shortcut="mod+s">Save</Button>
      </Row>
      <Grid minWidth={200} gap={4}>
        <Stack gap={3}>
          <Progress label="Uploading" value={0.62} />
          <Progress label="Waking the guest" />
          <Row gap={4}><Progress label="62%" value={0.62} style="circular" /><Progress label="Loading" style="activity" /></Row>
        </Stack>
        <Row gap={4} justify="center">
          <Gauge label="CPU" value={42} unit="%" tone="success" />
          <Gauge label="Memory" value={81} unit="%" tone="warning" />
        </Row>
        <Stack gap={3}>
          <Gauge label="Disk" value={68} unit="%" style="linear" />
          <Row gap={3}><Label title="Working" icon="bolt" tone="success" /><Label title="Waiting" icon="clock" tone="warning" /><Badge tone="danger" dot>Failed</Badge></Row>
        </Stack>
      </Grid>
    </Section>
  );
}

function Disclosure() {
  return (
    <Section title="Disclosure and pages" note="A disclosure group, and swipeable pages with a page control (arrow keys on the dots).">
      <Grid minWidth={260} gap={4}>
        <Stack gap={0}>
          <DisclosureGroup title="Advanced" defaultExpanded><TextBlock size="sm" tone="muted">Guest size, network access and budgets.</TextBlock></DisclosureGroup>
          <DisclosureGroup title="Diagnostics"><TextBlock size="sm" tone="muted">Logs and traces.</TextBlock></DisclosureGroup>
        </Stack>
        <PageView label="Highlights" pages={["Plan", "Build", "Ship"].map((t, i) => (
          <div key={t} className="gal-page" data-i={i}><Eyebrow>Step {i + 1}</Eyebrow><Heading level={3}>{t}</Heading></div>
        ))} />
      </Grid>
    </Section>
  );
}

/** The TV set (catalog group "tv"): a 16:9 preview of a TVScreen. Click it, then use the arrow keys, Enter and Escape as a remote. */
function TvComponents() {
  const cards = [
    { title: "Fix the login bug", subtitle: "r-x · fix/login", status: "Working", tone: "success" as const, icon: "bolt", progress: 0.6 },
    { title: "Review host phase 2", subtitle: "r-x · feat/review", status: "Working", tone: "success" as const, icon: "bolt" },
    { title: "Upgrade the Go toolchain", subtitle: "r-x · chore/go", status: "Waiting", tone: "warning" as const, icon: "bell", badge: "2" },
    { title: "Tart runner address", subtitle: "r-x · fix/tart", status: "Asleep", tone: "default" as const, icon: "moon" },
    { title: "Docs pass", subtitle: "docs · main", status: "Done", tone: "accent" as const, icon: "check" },
  ];
  const overview = (
    <TVSection>
      <TVSection columns={4}>
        <TVStatTile label="Working" value={6} icon="bolt" tone="success" trend={[2, 3, 3, 5, 4, 6]} />
        <TVStatTile label="Waiting" value={2} icon="bell" tone="warning" />
        <TVStatTile label="Threads" value={14} icon="threads" tone="accent" />
        <TVStatTile label="Guests" value={9} icon="server" tone="info" />
      </TVSection>
      <TVShelf title="Working now">{cards.map((c) => <TVCard key={c.title} {...c} />)}</TVShelf>
      <TVSection title="Activity" columns={2}>
        <TVChart title="Turns per day" labels={["Mon", "Tue", "Wed", "Thu", "Fri", "Sat", "Sun"]} data={[40, 62, 55, 80, 71, 30, 92]} />
        <TVList items={[{ id: "a", title: "jarvis", subtitle: "9 guests", value: "41%", icon: "server", tone: "success" }, { id: "b", title: "friday", subtitle: "3 guests", value: "12%", icon: "server" }]} />
      </TVSection>
      <TVSection title="Actions">
        <TVButtonRow label="Actions" buttons={[{ label: "Open map", icon: "layout", role: "primary" }, { label: "Refresh", icon: "refresh" }]} />
        <TVAlert triggerLabel="Show an alert" title="Stop all agents?" message="Six agents are working. They'll stop after their current step."
          actions={[{ label: "Stop all", role: "destructive" }, { label: "Cancel", role: "cancel" }]} />
      </TVSection>
    </TVSection>
  );
  return (
    <Section title="TV components" note="For TV designs (adapt.tv). Focus is the cursor: arrow keys move it spatially, Enter selects, Escape is Back (to the tab bar, or out of an alert). Focused cards lift, cast a shadow and tilt; with reduce motion they highlight instead. Sized on a 1920×1080 canvas with overscan-safe insets, so this preview is a scaled TV.">
      <TVScreen label="TV preview">
        <TVTabBar label="Preview" tabs={[
          { id: "o", label: "Overview", icon: "house", content: overview },
          { id: "l", label: "Threads", icon: "threads", content: <TVList title="Threads" items={cards.map((c) => ({ id: c.title, title: c.title, subtitle: c.subtitle, value: c.status, icon: c.icon, tone: c.tone }))} /> },
        ]} />
      </TVScreen>
    </Section>
  );
}

/** Every HIG section, for the BlockGallery. */
export function HigSections() {
  return (<>
    <Foundations />
    <Navigation />
    <Modality />
    <Lists />
    <Controls />
    <Indicators />
    <Disclosure />
    <TvComponents />
  </>);
}
