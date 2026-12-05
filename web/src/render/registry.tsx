// The registry: how each catalog entry renders, using the design system. json-render resolves
// $state expressions and visibility before props arrive here.

import { Children, type ReactNode } from "react";
import { defineRegistry } from "@json-render/react";
import { catalog } from "./catalog";
import {
  Badge, Button, Card, Divider, Eyebrow, Grid, Heading, Metric, Row, Stack, Tabs,
} from "../ds/components";
import { Markdown } from "../blocks/md";
import { Chat, NewThread, ThreadInfo } from "../blocks/threads";
import { Fleet, HostMonitor, Projects, Usage } from "../blocks/ops";
import { AskUI, BlockGallery, ThemeStudio } from "../blocks/studio";
import { blockActions } from "./actions";
import { ActivityChart, ChartBlock, HostCharts, ProjectActivity, Pulse, SubscriptionUsage } from "../blocks/insights";
import { AgentMap, ThreadTree } from "../blocks/tree";
import { Access, CodeEditor, Terminal } from "../blocks/ide";
import { LeadChat, WorkspaceHistory } from "../blocks/history";
import { SplitPaneBlock, SplitViewBlock } from "../blocks/split";
import { AgentSession } from "../blocks/session";
import * as Hig from "../blocks/hig";
import * as Tv from "../blocks/tv";
import { ThreadRecap } from "../blocks/recap";
import { DocumentBlock } from "../blocks/doc";
import * as Signals from "../blocks/signals";
import { NAV_COMPONENTS } from "./registryNav";
import { CONVERSATION_COMPONENTS } from "./registryConversation";
import { DATA_COMPONENTS } from "./registryData";
import { SYSTEM_COMPONENTS } from "./registrySystem";

const n = <T,>(v: T | null | undefined) => (v === null ? undefined : v);

export const { registry, handlers } = defineRegistry(catalog, {
  components: {
    Stack: ({ props, children }) => <Stack gap={n(props.gap) ?? 3} padding={n(props.padding)} align={n(props.align)} scroll={n(props.scroll)} grow={props.scroll ?? undefined}>{children}</Stack>,
    Row: ({ props, children }) => <Row gap={n(props.gap) ?? 2} justify={n(props.justify)} wrap={props.wrap ?? true}>{children}</Row>,
    Grid: ({ props, children }) => <Grid minWidth={n(props.minWidth) ?? 220} gap={n(props.gap) ?? 3}>{children}</Grid>,
    Card: ({ props, children }) => <Card variant={n(props.variant)} title={n(props.title)} padding={n(props.padding)}>{children}</Card>,
    Tabs: ({ props, children }) => {
      const kids = Children.toArray(children as ReactNode);
      return <Tabs label={props.label} tabs={props.labels.map((l, i) => ({ id: String(i), label: l, content: <div style={{ paddingTop: 12 }}>{kids[i]}</div> }))} />;
    },
    Divider: () => <Divider />,
    SplitView: ({ props, children }) => <SplitViewBlock id={n(props.id)} label={n(props.label)} contentMinWidth={n(props.contentMinWidth)} stackBelow={n(props.stackBelow)}>{children}</SplitViewBlock>,
    SplitPane: ({ props, children }) => <SplitPaneBlock {...props}>{children}</SplitPaneBlock>,
    Heading: ({ props }) => <Heading level={props.level ?? 2}>{props.text}</Heading>,
    Text: ({ props }) => <div className="ds-text" data-tone={props.tone ?? "default"} data-size={props.size ?? "md"}><Markdown text={String(props.text ?? "")} /></div>,
    Eyebrow: ({ props }) => <Eyebrow>{props.text}</Eyebrow>,
    Badge: ({ props }) => <Badge tone={n(props.tone)} dot={n(props.dot)}>{props.text}</Badge>,
    Metric: ({ props }) => <Metric label={props.label} value={props.value} delta={n(props.delta)} tone={n(props.tone)} />,
    Callout: ({ props }) => (
      <div className="callout" data-tone={props.tone ?? "info"} role="note">
        {props.title && <strong>{props.title}</strong>}
        <Markdown text={props.text} />
      </div>
    ),
    KeyValue: ({ props }) => <dl className="kv">{props.items.map((it, i) => <div key={i}><dt>{it.label}</dt><dd>{it.value}</dd></div>)}</dl>,
    Button: ({ props, emit }) => {
      // A round button is icon-only: its label is the accessible name (and tooltip).
      const round = props.shape === "round" && !!props.icon;
      return <Button variant={n(props.variant)} shape={n(props.shape)} icon={n(props.icon)} size={n(props.size)} role={n(props.role)} shortcut={n(props.shortcut)} label={round ? props.label : undefined} onPress={() => emit("press")}>{round ? undefined : props.label}</Button>;
    },
    // ThreadList, TreeList and FileExplorer: registryNav.tsx.
    Chat: ({ props }) => <Chat threadId={n(props.threadId)} showTools={props.showTools ?? true} />,
    ThreadInfo: ({ props }) => <ThreadInfo threadId={n(props.threadId)} />,
    NewThread: ({ props }) => <NewThread project={n(props.project)} />,
    Fleet: ({ props }) => <Fleet title={n(props.title)} />,
    HostMonitor: ({ props }) => <HostMonitor showGuests={props.showGuests ?? true} />,
    Usage: () => <Usage />,
    Projects: () => <Projects />,
    ThemeStudio: () => <ThemeStudio />,
    AskUI: ({ props }) => <AskUI placeholder={n(props.placeholder)} />,
    BlockGallery: () => <BlockGallery />,
    AgentMap: ({ props }) => <AgentMap showFinished={props.showFinished ?? false} />,
    ThreadTree: ({ props }) => <ThreadTree showFinished={props.showFinished ?? false} />,
    Pulse: () => <Pulse />,
    ActivityChart: ({ props }) => <ActivityChart range={n(props.range)} kind={n(props.kind)} />,
    ProjectActivity: () => <ProjectActivity />,
    HostCharts: ({ props }) => <HostCharts host={n(props.host)} />,
    SubscriptionUsage: () => <SubscriptionUsage />,
    CodeEditor: ({ props }) => <CodeEditor thread={props.thread} path={props.path} />,
    Terminal: ({ props }) => <Terminal target={props.target ?? "thread"} />,
    Access: () => <Access />,
    WorkspaceHistory: () => <WorkspaceHistory />,
    LeadChat: () => <LeadChat />,
    AgentSession: ({ props }) => <AgentSession agent={props.agent} prompt={n(props.prompt)} model={n(props.model)} project={n(props.project)} widgets={n(props.widgets)} />,
    Chart: ({ props }) => <ChartBlock kind={n(props.kind)} title={n(props.title)} subtitle={n(props.subtitle)} labels={props.labels} series={props.series} unit={n(props.unit)} height={n(props.height)} />,
    // ----- HIG components (blocks/hig.tsx) -----
    TabView: (c) => <Hig.TabViewBlock props={c.props as Record<string, unknown>} emit={c.emit} bindings={c.bindings}>{c.children}</Hig.TabViewBlock>,
    NavigationStack: (c) => <Hig.NavigationStackBlock props={c.props as Record<string, unknown>} emit={c.emit} bindings={c.bindings}>{c.children}</Hig.NavigationStackBlock>,
    Toolbar: (c) => <Hig.ToolbarBlock props={c.props as Record<string, unknown>} emit={c.emit} bindings={c.bindings}>{c.children}</Hig.ToolbarBlock>,
    Sheet: (c) => <Hig.SheetBlock props={c.props as Record<string, unknown>} emit={c.emit} bindings={c.bindings}>{c.children}</Hig.SheetBlock>,
    Alert: (c) => <Hig.AlertBlock props={c.props as Record<string, unknown>} emit={c.emit} bindings={c.bindings}>{c.children}</Hig.AlertBlock>,
    ConfirmationDialog: (c) => <Hig.ConfirmationDialogBlock props={c.props as Record<string, unknown>} emit={c.emit} bindings={c.bindings}>{c.children}</Hig.ConfirmationDialogBlock>,
    ContextMenu: (c) => <Hig.ContextMenuBlock props={c.props as Record<string, unknown>} emit={c.emit} bindings={c.bindings}>{c.children}</Hig.ContextMenuBlock>,
    DisclosureGroup: (c) => <Hig.DisclosureGroupBlock props={c.props as Record<string, unknown>} emit={c.emit} bindings={c.bindings}>{c.children}</Hig.DisclosureGroupBlock>,
    PageView: (c) => <Hig.PageViewBlock props={c.props as Record<string, unknown>} emit={c.emit} bindings={c.bindings}>{c.children}</Hig.PageViewBlock>,
    ListSection: (c) => <Hig.ListSectionBlock props={c.props as Record<string, unknown>} emit={c.emit} bindings={c.bindings}>{c.children}</Hig.ListSectionBlock>,
    ListRow: (c) => <Hig.ListRowBlock props={c.props as Record<string, unknown>} emit={c.emit} bindings={c.bindings}>{c.children}</Hig.ListRowBlock>,
    Collection: (c) => <Hig.CollectionBlock props={c.props as Record<string, unknown>} emit={c.emit} bindings={c.bindings}>{c.children}</Hig.CollectionBlock>,
    SegmentedControl: (c) => <Hig.SegmentedControlBlock props={c.props as Record<string, unknown>} emit={c.emit} bindings={c.bindings}>{c.children}</Hig.SegmentedControlBlock>,
    Toggle: (c) => <Hig.ToggleBlock props={c.props as Record<string, unknown>} emit={c.emit} bindings={c.bindings}>{c.children}</Hig.ToggleBlock>,
    Slider: (c) => <Hig.SliderBlock props={c.props as Record<string, unknown>} emit={c.emit} bindings={c.bindings}>{c.children}</Hig.SliderBlock>,
    Stepper: (c) => <Hig.StepperBlock props={c.props as Record<string, unknown>} emit={c.emit} bindings={c.bindings}>{c.children}</Hig.StepperBlock>,
    Picker: (c) => <Hig.PickerBlock props={c.props as Record<string, unknown>} emit={c.emit} bindings={c.bindings}>{c.children}</Hig.PickerBlock>,
    DatePicker: (c) => <Hig.DatePickerBlock props={c.props as Record<string, unknown>} emit={c.emit} bindings={c.bindings}>{c.children}</Hig.DatePickerBlock>,
    TextField: (c) => <Hig.TextFieldBlock props={c.props as Record<string, unknown>} emit={c.emit} bindings={c.bindings}>{c.children}</Hig.TextFieldBlock>,
    SearchField: (c) => <Hig.SearchFieldBlock props={c.props as Record<string, unknown>} emit={c.emit} bindings={c.bindings}>{c.children}</Hig.SearchFieldBlock>,
    MenuButton: (c) => <Hig.MenuButtonBlock props={c.props as Record<string, unknown>} emit={c.emit} bindings={c.bindings}>{c.children}</Hig.MenuButtonBlock>,
    Progress: (c) => <Hig.ProgressBlock props={c.props as Record<string, unknown>} emit={c.emit} bindings={c.bindings}>{c.children}</Hig.ProgressBlock>,
    Gauge: (c) => <Hig.GaugeBlock props={c.props as Record<string, unknown>} emit={c.emit} bindings={c.bindings}>{c.children}</Hig.GaugeBlock>,
    Label: (c) => <Hig.LabelBlock props={c.props as Record<string, unknown>} emit={c.emit} bindings={c.bindings}>{c.children}</Hig.LabelBlock>,
    // ----- TV components (blocks/tv.tsx) -----
    TVScreen: (c) => <Tv.TVScreenBlock props={c.props as Record<string, unknown>} emit={c.emit} bindings={c.bindings}>{c.children}</Tv.TVScreenBlock>,
    TVTabBar: (c) => <Tv.TVTabBarBlock props={c.props as Record<string, unknown>} emit={c.emit} bindings={c.bindings}>{c.children}</Tv.TVTabBarBlock>,
    TVSection: (c) => <Tv.TVSectionBlock props={c.props as Record<string, unknown>} emit={c.emit} bindings={c.bindings}>{c.children}</Tv.TVSectionBlock>,
    TVShelf: (c) => <Tv.TVShelfBlock props={c.props as Record<string, unknown>} emit={c.emit} bindings={c.bindings}>{c.children}</Tv.TVShelfBlock>,
    TVCard: (c) => <Tv.TVCardBlock props={c.props as Record<string, unknown>} emit={c.emit} bindings={c.bindings}>{c.children}</Tv.TVCardBlock>,
    TVStatTile: (c) => <Tv.TVStatTileBlock props={c.props as Record<string, unknown>} emit={c.emit} bindings={c.bindings}>{c.children}</Tv.TVStatTileBlock>,
    TVChart: (c) => <Tv.TVChartBlock props={c.props as Record<string, unknown>} emit={c.emit} bindings={c.bindings}>{c.children}</Tv.TVChartBlock>,
    TVList: (c) => <Tv.TVListBlock props={c.props as Record<string, unknown>} emit={c.emit} bindings={c.bindings}>{c.children}</Tv.TVListBlock>,
    TVButtonRow: (c) => <Tv.TVButtonRowBlock props={c.props as Record<string, unknown>} emit={c.emit} bindings={c.bindings}>{c.children}</Tv.TVButtonRowBlock>,
    TVAlert: (c) => <Tv.TVAlertBlock props={c.props as Record<string, unknown>} emit={c.emit} bindings={c.bindings}>{c.children}</Tv.TVAlertBlock>,
    TVHero: (c) => <Tv.TVHeroBlock props={c.props as Record<string, unknown>} emit={c.emit} bindings={c.bindings}>{c.children}</Tv.TVHeroBlock>,
    TVVoiceHint: (c) => <Tv.TVVoiceHintBlock props={c.props as Record<string, unknown>} emit={c.emit} bindings={c.bindings} />,
    // ----- The daily brief (blocks/recap.tsx) -----
    ThreadRecap: ({ props }) => <ThreadRecap days={n(props.days)} project={n(props.project)} showFinished={n(props.showFinished)} />,
    // ----- Documents (blocks/doc.tsx) -----
    Document: ({ props }) => <DocumentBlock thread={n(props.thread)} path={n(props.path)} mode={n(props.mode)} outline={n(props.outline)} />,
    // ----- Signals (blocks/signals.tsx) -----
    AgentMark: (c) => <Signals.AgentMarkBlock props={c.props as Record<string, unknown>} emit={c.emit} />,
    StatusBadge: (c) => <Signals.StatusBadgeBlock props={c.props as Record<string, unknown>} emit={c.emit} />,
    Decision: (c) => <Signals.DecisionBlock props={c.props as Record<string, unknown>} emit={c.emit} />,
    // ----- The design library's groups, one file per stream -----
    ...NAV_COMPONENTS,
    ...CONVERSATION_COMPONENTS,
    ...DATA_COMPONENTS,
    ...SYSTEM_COMPONENTS,
  },
  actions: blockActions,
});
