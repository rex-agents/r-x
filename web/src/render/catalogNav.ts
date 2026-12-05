// Catalog group: navigation and lists (stream B): WorkspaceHeader, Rail, Sidebar, PinnedStrip, TabStrip, StatusBar, AgentPath, OptionList.
// Empty until its stream fills it. Spread into BLOCKS in catalog.ts; each entry renders through
// registryNav.tsx (spread into registry.tsx), the server checks what its schema can't in
// internal/rux/next_validate_nav.go, and the terminal draws it in internal/rux/termui/blocks_nav.go.
//
// An entry is { group, props, description } (BlockDef in catalog.ts): group is the agent guide's
// section ("layout" | "content" | "controls" | "rux" | "tv"), props a zod object (.describe()
// every prop: it becomes the guide and guide.json's JSON Schema), description says when to use it.

import type { BlockDef } from "./catalog";

export const NAV_BLOCKS = {
} as const satisfies Record<string, BlockDef>;
