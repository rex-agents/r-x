// Catalog group: conversation (stream A): Conversation, Composer, ConversationHeader, AttachmentCard, ThreadInspector, Checklist, StatusPill.
// Empty until its stream fills it. Spread into BLOCKS in catalog.ts; each entry renders through
// registryConversation.tsx (spread into registry.tsx), the server checks what its schema can't in
// internal/rux/next_validate_conversation.go, and the terminal draws it in internal/rux/termui/blocks_content.go and blocks_session.go.
//
// An entry is { group, props, description } (BlockDef in catalog.ts): group is the agent guide's
// section ("layout" | "content" | "controls" | "rux" | "tv"), props a zod object (.describe()
// every prop: it becomes the guide and guide.json's JSON Schema), description says when to use it.

import type { BlockDef } from "./catalog";

export const CONVERSATION_BLOCKS = {
} as const satisfies Record<string, BlockDef>;
