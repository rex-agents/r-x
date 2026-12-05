// Catalog group: the system layer and overlays (stream D): Backdrop, Notification, Help, PresenceStack, SourceChip, AgentCursor.
// Empty until its stream fills it. Spread into BLOCKS in catalog.ts; each entry renders through
// registrySystem.tsx (spread into registry.tsx), the server checks what its schema can't in
// internal/rux/next_validate_system.go, and the terminal draws it in internal/rux/termui/routes.go and signals.go.
//
// An entry is { group, props, description } (BlockDef in catalog.ts): group is the agent guide's
// section ("layout" | "content" | "controls" | "rux" | "tv"), props a zod object (.describe()
// every prop: it becomes the guide and guide.json's JSON Schema), description says when to use it.

import type { BlockDef } from "./catalog";

export const SYSTEM_BLOCKS = {
} as const satisfies Record<string, BlockDef>;
