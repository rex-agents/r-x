// Registry group: how the catalogConversation.ts blocks render. Spread into the components in
// registry.tsx after its own entries, so Chat, LeadChat and AgentSession here replace the older
// renderers there; every key of CONVERSATION_BLOCKS needs a renderer here (defineRegistry checks
// that the whole catalog is covered, so a missing one fails typecheck).
//
// json-render resolves $state expressions and visibility before props arrive; props are typed
// from the block's zod schema.

import type { Components } from "@json-render/react";
import type { catalog } from "./catalog";
import { Chat } from "../blocks/conversation";
import { LeadChat } from "../blocks/history";
import { AgentSession } from "../blocks/session";
import {
  AttachmentCardBlock, ChecklistBlock, ComposerBlock, ConversationBlock, ConversationHeaderBlock, StatusPillBlock,
  ThreadInspectorBlock, type BlockCtx,
} from "../blocks/conversationBlocks";

const n = <T,>(v: T | null | undefined) => (v === null ? undefined : v);
type Raw = { props: unknown; emit: (e: string) => void; on: (e: string) => { emit: () => void; bound: boolean; shouldPreventDefault: boolean } };
// events: the element's {emit, on}, for the per-row events (itemEvents.ts) a block's rows fire.
const ctx = (c: Raw): BlockCtx =>
  ({ props: c.props as Record<string, unknown>, emit: c.emit, on: c.on, events: { emit: c.emit, on: c.on } });

export const CONVERSATION_COMPONENTS = {
  Conversation: (c) => <ConversationBlock {...ctx(c)} />,
  Chat: ({ props, emit, on }) => <Chat threadId={n(props.threadId)} showTools={props.showTools ?? true} density={n(props.density)} header={n(props.header)} composer={n(props.composer)} events={{ emit, on }} />,
  LeadChat: ({ props, emit, on }) => <LeadChat density={n(props.density)} header={n(props.header)} composer={n(props.composer)} showTools={n(props.showTools)} events={{ emit, on }} />,
  AgentSession: ({ props, emit, on }) => (
    <AgentSession agent={props.agent} prompt={n(props.prompt)} model={n(props.model)} project={n(props.project)} widgets={n(props.widgets)}
      density={n(props.density)} header={n(props.header)} composer={n(props.composer)} showTools={n(props.showTools)} events={{ emit, on }} />
  ),
  Composer: (c) => <ComposerBlock {...ctx(c)} />,
  ConversationHeader: (c) => <ConversationHeaderBlock {...ctx(c)} />,
  AttachmentCard: (c) => <AttachmentCardBlock {...ctx(c)} />,
  ThreadInspector: (c) => <ThreadInspectorBlock {...ctx(c)} />,
  Checklist: (c) => <ChecklistBlock {...ctx(c)} />,
  StatusPill: (c) => <StatusPillBlock {...ctx(c)} />,
} satisfies Partial<Components<typeof catalog>>;
