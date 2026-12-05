// Registry group: how the catalogData.ts blocks render (blocks/data.tsx). Spread into the
// components in registry.tsx; every key of DATA_BLOCKS needs a renderer here (defineRegistry
// checks that the whole catalog is covered, so a missing one fails typecheck).
//
// json-render resolves $state expressions and visibility before props arrive; props are typed
// from the block's zod schema (null means unset).

import type { Components } from "@json-render/react";
import type { catalog } from "./catalog";
import { DiffViewBlock, HealthPanelBlock, KanbanBlock, LogStreamBlock, ProcessMonitorBlock, SourcesPanelBlock, TableBlock } from "../blocks/data";
import type { CellValue, TableColumn } from "../blocks/dataModel";

const n = <T,>(v: T | null | undefined) => (v === null ? undefined : v);
/** Drop the nulls json-render leaves for unset props (deeply enough for our arrays of objects). */
const clean = <T,>(v: T): T => (Array.isArray(v) ? v.map(clean) : v && typeof v === "object" ? Object.fromEntries(Object.entries(v).filter(([, x]) => x !== null).map(([k, x]) => [k, typeof x === "object" ? clean(x) : x])) : v) as T;

export const DATA_COMPONENTS = {
  Table: ({ props }) => (
    <TableBlock title={n(props.title)} source={n(props.source)} filter={n(props.filter)} project={n(props.project)} sort={n(props.sort)} limit={n(props.limit)}
      columns={props.columns ? (clean(props.columns) as TableColumn[]) : undefined} rows={props.rows ? (props.rows as Record<string, CellValue>[]) : undefined} />
  ),
  Kanban: ({ props }) => (
    <KanbanBlock title={n(props.title)} group={n(props.group)} source={n(props.source)} project={n(props.project)} showDone={n(props.showDone)}
      lanes={props.lanes ? clean(props.lanes) as Parameters<typeof KanbanBlock>[0]["lanes"] : undefined} />
  ),
  DiffView: ({ props }) => <DiffViewBlock title={n(props.title)} patch={n(props.patch)} src={n(props.src)} path={n(props.path)} mode={n(props.mode)} />,
  LogStream: ({ props }) => (
    <LogStreamBlock title={n(props.title)} source={n(props.source)} thread={n(props.thread)} levels={n(props.levels)} style={n(props.style)} follow={n(props.follow)}
      lines={props.lines ? clean(props.lines) as Parameters<typeof LogStreamBlock>[0]["lines"] : undefined} />
  ),
  HealthPanel: ({ props }) => (
    <HealthPanelBlock title={n(props.title)} stats={props.stats ? clean(props.stats) as Parameters<typeof HealthPanelBlock>[0]["stats"] : undefined}
      showHost={n(props.showHost)} showProjects={n(props.showProjects)} />
  ),
  ProcessMonitor: ({ props }) => <ProcessMonitorBlock title={n(props.title)} showAsleep={n(props.showAsleep)} />,
  SourcesPanel: ({ props }) => <SourcesPanelBlock title={n(props.title)} items={props.items ? clean(props.items) as Parameters<typeof SourcesPanelBlock>[0]["items"] : undefined} />,
} satisfies Partial<Components<typeof catalog>>;
