// The registry: how each catalog entry renders, using the design system. json-render resolves
// $state expressions and visibility before props arrive here.

import { type ReactNode } from "react";
import { defineRegistry, type Components } from "@json-render/react";
import { catalog } from "./catalog";
import {
  Badge, Button, Divider, Eyebrow, Grid, Heading, Row, Stack,
} from "../ds/components";
import { Markdown } from "../blocks/md";
import { NewThread, ThreadInfo } from "../blocks/threads";
import { AskUI, BlockGallery, ThemeStudio } from "../blocks/studio";
import { blockActions } from "./actions";
import { ChartBlock } from "../blocks/insights";
import { GraphBlock, type GraphProps } from "../blocks/tree";
import { Access } from "../blocks/ide";
import { WorkspaceHistory } from "../blocks/history";
import { SplitPaneBlock, SplitViewBlock } from "../blocks/split";
import * as Hig from "../blocks/hig";
import * as Content from "../blocks/content";
import * as Tv from "../blocks/tv";
import { ThreadRecap } from "../blocks/recap";
import * as Signals from "../blocks/signals";
import { NAV_COMPONENTS } from "./registryNav";
import { CONVERSATION_COMPONENTS } from "./registryConversation";
import { DATA_COMPONENTS } from "./registryData";
import { SYSTEM_COMPONENTS } from "./registrySystem";
import { DOC_COMPONENTS } from "./registryDocs";
import { withHost, type HostCtx } from "./gestures";
import { PRIMITIVE_COMPONENTS } from "./registryPrimitives";
import type { PRIMITIVE_BLOCKS } from "./catalogPrimitives";

const n = <T,>(v: T | null | undefined) => (v === null ? undefined : v);

/** Every block through the host (gestures.tsx): its slots in context, and any gesture it binds. */
function hosted<T extends Record<string, unknown>>(components: T): T {
  return Object.fromEntries(Object.entries(components).map(([type, fn]) => [type, withHost(type, fn as (c: HostCtx) => ReactNode)])) as T;
}

const components: Components<typeof catalog> = {
    Stack: ({ props, children }) => <Stack gap={n(props.gap) ?? 3} padding={n(props.padding)} align={n(props.align)} scroll={n(props.scroll)} grow={props.scroll ?? undefined}>{children}</Stack>,
    Row: ({ props, children }) => <Row gap={n(props.gap) ?? 2} justify={n(props.justify)} wrap={props.wrap ?? true}>{children}</Row>,
    Grid: ({ props, children }) => <Grid minWidth={n(props.minWidth) ?? 220} gap={n(props.gap) ?? 3}>{children}</Grid>,
    Card: ({ props, children }) => <Content.CardBlock props={props}>{children}</Content.CardBlock>,
    Tabs: ({ props, children, emit, on }) => <Content.TabsBlock props={props} events={{ emit, on }}>{children}</Content.TabsBlock>,
    Divider: () => <Divider />,
    SplitView: ({ props, children }) => <SplitViewBlock id={n(props.id)} label={n(props.label)} contentMinWidth={n(props.contentMinWidth)} stackBelow={n(props.stackBelow)}>{children}</SplitViewBlock>,
    SplitPane: ({ props, children }) => <SplitPaneBlock {...props}>{children}</SplitPaneBlock>,
    Heading: ({ props }) => <Heading level={props.level ?? 2}>{props.text}</Heading>,
    Text: ({ props }) => props.truncate
      ? <div className="ds-text prim-truncate" data-tone={props.tone ?? "default"} data-size={props.size ?? "md"} data-weight={props.weight ?? undefined} data-mono={props.mono || undefined} data-align={props.align ?? undefined} title={String(props.text ?? "")}>{String(props.text ?? "")}</div>
      : <div className="ds-text" data-tone={props.tone ?? "default"} data-size={props.size ?? "md"} data-weight={props.weight ?? undefined} data-mono={props.mono || undefined} data-align={props.align ?? undefined}><Markdown text={String(props.text ?? "")} /></div>,
    Eyebrow: ({ props }) => <Eyebrow>{props.text}</Eyebrow>,
    Badge: ({ props }) => <Badge tone={n(props.tone)} dot={n(props.dot)}>{props.text}</Badge>,
    Metric: ({ props }) => <Content.MetricBlock props={props} />,
    Callout: ({ props }) => <Content.CalloutBlock props={props} />,
    KeyValue: ({ props }) => <Content.KeyValueBlock props={props} />,
    Button: ({ props, emit }) => {
      // A round button is icon-only: its label is the accessible name (and tooltip).
      const round = props.shape === "round" && !!props.icon;
      return <Button variant={n(props.variant)} shape={n(props.shape)} icon={n(props.icon)} size={n(props.size)} role={n(props.role)} shortcut={n(props.shortcut)} label={round ? props.label : undefined} onPress={() => emit("press")}>{round ? undefined : props.label}</Button>;
    },
    // ThreadList, TreeList and FileExplorer: registryNav.tsx. Chat, LeadChat and AgentSession: registryConversation.tsx.
    ThreadInfo: ({ props }) => <ThreadInfo threadId={n(props.threadId)} />,
    NewThread: ({ props }) => <NewThread project={n(props.project)} />,
    ThemeStudio: () => <ThemeStudio />,
    AskUI: ({ props }) => <AskUI placeholder={n(props.placeholder)} />,
    BlockGallery: () => <BlockGallery />,
    Graph: ({ props, emit, on }) => <GraphBlock {...(Object.fromEntries(Object.entries(props).filter(([, v]) => v !== null)) as unknown as GraphProps)} events={{ emit, on }} />,
    Access: ({ emit, on }) => <Access events={{ emit, on }} />,
    WorkspaceHistory: ({ emit, on }) => <WorkspaceHistory events={{ emit, on }} />,
    Chart: ({ props }) => <ChartBlock kind={n(props.kind)} title={n(props.title)} subtitle={n(props.subtitle)} rows={n(props.rows)} x={n(props.x)} y={n(props.y)}
      labels={n(props.labels)} series={n(props.series)} unit={n(props.unit)} max={n(props.max)} height={n(props.height)} />,
    // ----- HIG components (blocks/hig.tsx) -----
    TabView: (c) => <Hig.TabViewBlock props={c.props as Record<string, unknown>} emit={c.emit} on={c.on} bindings={c.bindings}>{c.children}</Hig.TabViewBlock>,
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
    Collection: (c) => <Hig.CollectionBlock props={c.props as Record<string, unknown>} emit={c.emit} on={c.on} bindings={c.bindings}>{c.children}</Hig.CollectionBlock>,
    SegmentedControl: (c) => <Hig.SegmentedControlBlock props={c.props as Record<string, unknown>} emit={c.emit} on={c.on} bindings={c.bindings}>{c.children}</Hig.SegmentedControlBlock>,
    Toggle: (c) => <Hig.ToggleBlock props={c.props as Record<string, unknown>} emit={c.emit} bindings={c.bindings}>{c.children}</Hig.ToggleBlock>,
    Slider: (c) => <Hig.SliderBlock props={c.props as Record<string, unknown>} emit={c.emit} bindings={c.bindings}>{c.children}</Hig.SliderBlock>,
    Stepper: (c) => <Hig.StepperBlock props={c.props as Record<string, unknown>} emit={c.emit} bindings={c.bindings}>{c.children}</Hig.StepperBlock>,
    Picker: (c) => <Hig.PickerBlock props={c.props as Record<string, unknown>} emit={c.emit} on={c.on} bindings={c.bindings}>{c.children}</Hig.PickerBlock>,
    DatePicker: (c) => <Hig.DatePickerBlock props={c.props as Record<string, unknown>} emit={c.emit} bindings={c.bindings}>{c.children}</Hig.DatePickerBlock>,
    TextField: (c) => <Hig.TextFieldBlock props={c.props as Record<string, unknown>} emit={c.emit} bindings={c.bindings}>{c.children}</Hig.TextFieldBlock>,
    SearchField: (c) => <Hig.SearchFieldBlock props={c.props as Record<string, unknown>} emit={c.emit} bindings={c.bindings}>{c.children}</Hig.SearchFieldBlock>,
    MenuButton: (c) => <Hig.MenuButtonBlock props={c.props as Record<string, unknown>} emit={c.emit} on={c.on} bindings={c.bindings}>{c.children}</Hig.MenuButtonBlock>,
    Progress: (c) => <Hig.ProgressBlock props={c.props as Record<string, unknown>} emit={c.emit} bindings={c.bindings}>{c.children}</Hig.ProgressBlock>,
    Gauge: (c) => <Hig.GaugeBlock props={c.props as Record<string, unknown>} emit={c.emit} bindings={c.bindings}>{c.children}</Hig.GaugeBlock>,
    Label: (c) => <Hig.LabelBlock props={c.props as Record<string, unknown>} emit={c.emit} bindings={c.bindings}>{c.children}</Hig.LabelBlock>,
    // ----- TV components (blocks/tv.tsx) -----
    TVScreen: (c) => <Tv.TVScreenBlock props={c.props as Record<string, unknown>} emit={c.emit} bindings={c.bindings}>{c.children}</Tv.TVScreenBlock>,
    TVTabBar: (c) => <Tv.TVTabBarBlock props={c.props as Record<string, unknown>} emit={c.emit} bindings={c.bindings} events={{ emit: c.emit, on: c.on }}>{c.children}</Tv.TVTabBarBlock>,
    TVSection: (c) => <Tv.TVSectionBlock props={c.props as Record<string, unknown>} emit={c.emit} bindings={c.bindings}>{c.children}</Tv.TVSectionBlock>,
    TVShelf: (c) => <Tv.TVShelfBlock props={c.props as Record<string, unknown>} emit={c.emit} bindings={c.bindings} events={{ emit: c.emit, on: c.on }}>{c.children}</Tv.TVShelfBlock>,
    TVCard: (c) => <Tv.TVCardBlock props={c.props as Record<string, unknown>} emit={c.emit} bindings={c.bindings}>{c.children}</Tv.TVCardBlock>,
    TVStatTile: (c) => <Tv.TVStatTileBlock props={c.props as Record<string, unknown>} emit={c.emit} bindings={c.bindings}>{c.children}</Tv.TVStatTileBlock>,
    TVChart: (c) => <Tv.TVChartBlock props={c.props as Record<string, unknown>} emit={c.emit} bindings={c.bindings}>{c.children}</Tv.TVChartBlock>,
    TVList: (c) => <Tv.TVListBlock props={c.props as Record<string, unknown>} emit={c.emit} bindings={c.bindings} events={{ emit: c.emit, on: c.on }}>{c.children}</Tv.TVListBlock>,
    TVButtonRow: (c) => <Tv.TVButtonRowBlock props={c.props as Record<string, unknown>} emit={c.emit} bindings={c.bindings}>{c.children}</Tv.TVButtonRowBlock>,
    TVButton: (c) => <Tv.TVButtonBlock props={c.props as Record<string, unknown>} emit={c.emit} bindings={c.bindings} />,
    TVAlert: (c) => <Tv.TVAlertBlock props={c.props as Record<string, unknown>} emit={c.emit} bindings={c.bindings}>{c.children}</Tv.TVAlertBlock>,
    TVHero: (c) => <Tv.TVHeroBlock props={c.props as Record<string, unknown>} emit={c.emit} bindings={c.bindings}>{c.children}</Tv.TVHeroBlock>,
    TVVoiceHint: (c) => <Tv.TVVoiceHintBlock props={c.props as Record<string, unknown>} emit={c.emit} bindings={c.bindings} />,
    // ----- The daily brief (blocks/recap.tsx) -----
    ThreadRecap: ({ props, emit, on }) => <ThreadRecap days={n(props.days)} project={n(props.project)} showFinished={n(props.showFinished)} events={{ emit, on }} />,
    // ----- Signals (blocks/signals.tsx) -----
    AgentMark: (c) => <Signals.AgentMarkBlock props={c.props as Record<string, unknown>} emit={c.emit} />,
    StatusBadge: (c) => <Signals.StatusBadgeBlock props={c.props as Record<string, unknown>} emit={c.emit} />,
    Decision: (c) => <Signals.DecisionBlock props={c.props as Record<string, unknown>} emit={c.emit} events={{ emit: c.emit, on: c.on }} />,
    // ----- The design library's groups, one file per stream -----
    ...NAV_COMPONENTS,
    ...CONVERSATION_COMPONENTS,
    ...DATA_COMPONENTS,
    ...SYSTEM_COMPONENTS,
    ...DOC_COMPONENTS,      // documents and code (registryDocs.tsx)
    ...(PRIMITIVE_COMPONENTS as unknown as Pick<Components<typeof catalog>, keyof typeof PRIMITIVE_BLOCKS>), // the primitives (registryPrimitives.tsx)
};

export const { registry, handlers } = defineRegistry(catalog, { components: hosted(components), actions: blockActions });
