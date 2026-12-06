// Registry group: how the catalogSystem.ts blocks render (blocks/system.tsx). Spread into the
// components in registry.tsx; every key of SYSTEM_BLOCKS needs a renderer here (defineRegistry
// checks that the whole catalog is covered, so a missing one fails typecheck).
//
// json-render resolves $state expressions and visibility before props arrive; props are typed
// from the block's zod schema.

import type { Components } from "@json-render/react";
import type { catalog } from "./catalog";
import * as Sys from "../blocks/system";

type P = Record<string, unknown>;

export const SYSTEM_COMPONENTS = {
  Backdrop: (c) => <Sys.BackdropBlock props={c.props as P} emit={c.emit} />,
  Notification: (c) => <Sys.NotificationBlock props={c.props as P} emit={c.emit} />,
  Help: (c) => <Sys.HelpBlock props={c.props as P} emit={c.emit} />,
  Form: (c) => <Sys.FormBlock props={c.props as P} emit={c.emit} />,
  PresenceStack: (c) => <Sys.PresenceStackBlock props={c.props as P} emit={c.emit} />,
  SourceChip: (c) => <Sys.SourceChipBlock props={c.props as P} emit={c.emit} />,
  AgentCursor: (c) => <Sys.AgentCursorBlock props={c.props as P} emit={c.emit} />,
} satisfies Partial<Components<typeof catalog>>;
