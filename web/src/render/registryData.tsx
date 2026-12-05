// Registry group: how the catalogData.ts blocks render (blocks/data.tsx). Spread into the
// components in registry.tsx; every key of DATA_BLOCKS needs a renderer here (defineRegistry
// checks that the whole catalog is covered, so a missing one fails typecheck).
//
// json-render resolves $state expressions and visibility before props arrive; props are typed
// from the block's zod schema (null means unset).

import type { Components } from "@json-render/react";
import type { catalog } from "./catalog";
import { DiffViewBlock, KanbanBlock, LogStreamBlock, SourcesPanelBlock, TableBlock } from "../blocks/data";
import type { TableColumn } from "../blocks/dataModel";

const n = <T,>(v: T | null | undefined) => (v === null ? undefined : v);
/** Drop the nulls json-render leaves for unset props (deeply enough for our arrays of objects). */
const clean = <T,>(v: T): T => (Array.isArray(v) ? v.map(clean) : v && typeof v === "object" ? Object.fromEntries(Object.entries(v).filter(([, x]) => x !== null).map(([k, x]) => [k, typeof x === "object" ? clean(x) : x])) : v) as T;

export const DATA_COMPONENTS = {
  // Table, Kanban and DiffView take the element's events: their rows fire the per-row ones (itemEvents.ts).
  Table: ({ props, emit, on }) => (
    <TableBlock title={n(props.title)} rows={props.rows} columns={props.columns ? (clean(props.columns) as TableColumn[]) : undefined}
      sort={n(props.sort)} limit={n(props.limit)} select={n(props.select)} selectPath={n(props.selectPath)} events={{ emit, on }} />
  ),
  Kanban: ({ props, emit, on }) => (
    <KanbanBlock title={n(props.title)} groups={props.groups === null ? undefined : props.groups} laneOrder={n(props.laneOrder)} cardTitle={n(props.cardTitle)}
      cardSubtitle={n(props.cardSubtitle)} cardStatus={n(props.cardStatus)} cardId={n(props.cardId)} selectPath={n(props.selectPath)}
      lanes={props.lanes ? clean(props.lanes) as Parameters<typeof KanbanBlock>[0]["lanes"] : undefined} events={{ emit, on }} />
  ),
  DiffView: ({ props, emit, on }) => <DiffViewBlock title={n(props.title)} patch={n(props.patch)} src={n(props.src)} path={n(props.path)} mode={n(props.mode)} events={{ emit, on }} />,
  LogStream: ({ props }) => (
    <LogStreamBlock title={n(props.title)} source={n(props.source)} thread={n(props.thread)} levels={n(props.levels)} style={n(props.style)} follow={n(props.follow)}
      lines={props.lines ? clean(props.lines) as Parameters<typeof LogStreamBlock>[0]["lines"] : undefined} />
  ),
  SourcesPanel: ({ props }) => <SourcesPanelBlock title={n(props.title)} items={props.items ? clean(props.items) as Parameters<typeof SourcesPanelBlock>[0]["items"] : undefined} />,
} satisfies Partial<Components<typeof catalog>>;
