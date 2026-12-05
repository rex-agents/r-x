// Registry group: how the catalogConversation.ts blocks render. Spread into the components in
// registry.tsx; every key of CONVERSATION_BLOCKS needs a renderer here (defineRegistry checks that the
// whole catalog is covered, so a missing one fails typecheck):
//
//   Name: ({ props, children, emit, bindings }) => <Component … />,
//
// json-render resolves $state expressions and visibility before props arrive; props are typed
// from the block's zod schema.

import type { Components } from "@json-render/react";
import type { catalog } from "./catalog";

export const CONVERSATION_COMPONENTS = {
} satisfies Partial<Components<typeof catalog>>;
