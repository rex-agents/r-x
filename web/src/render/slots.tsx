// Named slots: how a composite block lets a workspace replace any part of it with its own elements.
//
// An element may carry "slots": {"header": ["k1"], "item": ["row"]} beside "children". json-render
// renders each slot's elements and hands them to the block (ctx.slots); the registry's host
// (gestures.tsx) puts them in SlotsContext so any depth of the block's React tree can ask for one.
// A slot the workspace leaves out is undefined: the block draws its default (the suggestion).
//
// Template slots (item, node, cell, card, message …) are drawn once per row: the same elements
// under a RepeatScopeProvider, so {"$item": "title"}, {"$index": true} and $template's ${field}
// read that row, and an element's own "on" bindings (doubleClick, hoverStart …) resolve with it.
// The terminal draws them the same way (internal/rux/termui/slots.go).

import { createContext, Fragment, useContext, type ReactNode } from "react";
import { RepeatScopeProvider } from "@json-render/react";

export type Slots = Record<string, ReactNode> | undefined;

const SlotsContext = createContext<Slots>(undefined);

/** Set by the registry's host around each block: its own slots, never an ancestor's. */
export function SlotsProvider({ slots, children }: { slots: Slots; children: ReactNode }) {
  return <SlotsContext.Provider value={slots}>{children}</SlotsContext.Provider>;
}

/** Whether the block on screen was given this slot. */
export function useHasSlot(name: string): boolean {
  const s = useContext(SlotsContext);
  return !!s && s[name] !== undefined && s[name] !== null;
}

/** The slot's elements, or undefined for the block's default. */
export function useSlot(name: string): ReactNode | undefined {
  const s = useContext(SlotsContext);
  return s?.[name] ?? undefined;
}

/** <Slot name="header">default</Slot>: the workspace's elements for it, else the default. */
export function Slot({ name, children }: { name: string; children?: ReactNode }) {
  const s = useSlot(name);
  return <>{s !== undefined ? s : children}</>;
}

export type Template = (item: unknown, index: number, key?: string | number) => ReactNode;

/** A template slot as a function of a row, or undefined when the workspace didn't give it. */
export function useTemplate(name: string, basePath = ""): Template | undefined {
  const s = useSlot(name);
  if (s === undefined) return undefined;
  return templateOf(s, basePath);
}

/** Draws given slot content once for a row, with that row as $item. */
export function templateOf(content: ReactNode, basePath = ""): Template {
  return (item, index, key) => (
    <Fragment key={key ?? index}>
      <RepeatScopeProvider item={item} index={index} basePath={basePath ? `${basePath}/${index}` : ""}>{content}</RepeatScopeProvider>
    </Fragment>
  );
}
