// Registry group: how the catalogDocs.ts blocks render (documents and code, stream C). Spread
// into the components in registry.tsx; every key of DOC_BLOCKS needs a renderer here.

import type { Components } from "@json-render/react";
import type { catalog } from "./catalog";
import { DocumentBlock, OutlineBlock, PropertiesCardBlock, SuggestedEdit, type PropItem } from "../blocks/doc";
import { CodeEditor, RunLog, Terminal, type EditorPresence } from "../blocks/ide";
import type { RunStep } from "../blocks/docModel";

/** json-render passes null for unset props: make it undefined. */
const n = <T,>(v: T | null | undefined) => (v === null ? undefined : v);

export const DOC_COMPONENTS = {
  Document: ({ props: p }) => (
    <DocumentBlock thread={n(p.thread)} path={n(p.path)} mode={n(p.mode)} outline={n(p.outline)} header={n(p.header)}
      byline={n(p.byline) ?? undefined} properties={n(p.properties)} ghost={n(p.ghost)} highlight={n(p.highlight)} />
  ),
  Outline: ({ props: p, emit, on }) => <OutlineBlock position={n(p.position)} title={n(p.title)} events={{ emit, on }} />,
  PropertiesCard: ({ props: p }) => <PropertiesCardBlock fields={n(p.fields)} items={n(p.items) as PropItem[] | undefined} />,
  SuggestedEdit: ({ props: p, emit, on }) => (
    <SuggestedEdit thread={n(p.thread)} path={p.path} section={n(p.section)} before={p.before} after={p.after}
      reason={n(p.reason)} from={n(p.from)} by={n(p.by)} consequence={n(p.consequence)} events={{ emit, on }} />
  ),
  CodeEditor: ({ props: p }) => <CodeEditor thread={n(p.thread)} path={n(p.path)} presence={n(p.presence) as boolean | EditorPresence | undefined} />,
  Terminal: ({ props: p }) => <Terminal target={n(p.target) ?? "thread"} thread={n(p.thread)} title={n(p.title)} />,
  RunLog: ({ props: p }) => (
    <RunLog thread={n(p.thread)} title={n(p.title)} owner={n(p.owner)} shell={n(p.shell)} command={n(p.command)} steps={n(p.steps) as RunStep[] | undefined} />
  ),
} satisfies Partial<Components<typeof catalog>>;
