// Catalog group: data views (stream F): Table, Kanban, DiffView, LogStream, HealthPanel, ProcessMonitor, SourcesPanel.
// Empty until its stream fills it. Spread into BLOCKS in catalog.ts; each entry renders through
// registryData.tsx (spread into registry.tsx), the server checks what its schema can't in
// internal/rux/next_validate_data.go, and the terminal draws it in internal/rux/termui/blocks_data.go.
//
// An entry is { group, props, description } (BlockDef in catalog.ts): group is the agent guide's
// section ("layout" | "content" | "controls" | "rux" | "tv"), props a zod object (.describe()
// every prop: it becomes the guide and guide.json's JSON Schema), description says when to use it.

import type { BlockDef } from "./catalog";

export const DATA_BLOCKS = {
} as const satisfies Record<string, BlockDef>;
