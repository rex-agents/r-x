// Overlay frames (INVENTORY.md S6; MessagesNew and Routes artboards): the one look every dialog,
// sheet and drawer shares. A blurred scrim (--scrim, --scrim-blur), a 20px-radius frame on the
// popover material with the sheet shadow, a mono route tag ("Messages /new · sheet"), a round
// close button, a title with an optional subtitle, the content, and a footer bar: a mono hint on
// the left ("/new · linkable") and the actions on the right.
//
//   <ModalOverlay className="ov-scrim"> <Modal className="ov-frame" data-kind="sheet"> <Dialog>
//     <OverlayFrame title="New thread" routeTag="Messages /new · sheet" hint="/new · linkable" onClose={…}>
//       …content…
//     </OverlayFrame>
//
// Content can fill the frame's slots without knowing it's in one: <FrameSubtitle> puts a line
// under the title and <FrameActions> puts buttons in the footer bar. Outside a frame they render
// in place, so the same block works in a panel too.

import { createContext, useContext, useState, type ReactNode } from "react";
import { createPortal } from "react-dom";
import { Button as AriaButton, Heading as AriaHeading } from "react-aria-components";
import "./overlay.css";

type Slots = { subtitle: HTMLElement | null; actions: HTMLElement | null };
const FrameSlots = createContext<Slots | null>(null);

/** A line under the frame's title (in place when not in a frame). */
export function FrameSubtitle({ children }: { children: ReactNode }) {
  const slots = useContext(FrameSlots);
  if (slots?.subtitle) return createPortal(children, slots.subtitle);
  return slots ? null : <p className="ov-subtitle ov-subtitle-inline">{children}</p>;
}

/** Buttons for the frame's footer bar (in place, right-aligned, when not in a frame). */
export function FrameActions({ children }: { children: ReactNode }) {
  const slots = useContext(FrameSlots);
  if (slots?.actions) return createPortal(children, slots.actions);
  return slots ? null : <div className="ov-actions ov-actions-inline">{children}</div>;
}

/** Whether a block is inside an overlay frame (it can then leave its own title to the frame). */
export const useInFrame = () => useContext(FrameSlots) !== null;

export function OverlayFrame({ title, routeTag, hint, onClose, footer = true, children }: {
  title: string;
  /** Mono tag above the title: the workspace, the route and the overlay kind. */
  routeTag?: string;
  /** Mono hint on the footer's left: "/new · linkable", "esc closes". */
  hint?: string;
  onClose: () => void;
  /** The footer bar (default on). Off: content only (a decision has its own keys). */
  footer?: boolean;
  children: ReactNode;
}) {
  const [subtitle, setSubtitle] = useState<HTMLElement | null>(null);
  const [actions, setActions] = useState<HTMLElement | null>(null);
  return (
    <FrameSlots.Provider value={{ subtitle, actions }}>
      {frameLayout({ title, routeTag, hint, onClose, footer, children, setSubtitle, setActions })}
    </FrameSlots.Provider>
  );
}

/** The frame's markup, with no hooks (tests render it); OverlayFrame owns the slots. */
export function frameLayout({ title, routeTag, hint, onClose, footer = true, children, setSubtitle, setActions }: {
  title: string; routeTag?: string; hint?: string; onClose: () => void; footer?: boolean; children: ReactNode;
  setSubtitle?: (el: HTMLElement | null) => void; setActions?: (el: HTMLElement | null) => void;
}) {
  return (
    <>
      <header className="ov-head">
        <div className="ov-head-text">
          {routeTag && <span className="ov-tag">{routeTag}</span>}
          <AriaHeading slot="title" level={2} className="ov-title">{title}</AriaHeading>
          <p className="ov-subtitle" ref={setSubtitle} />
        </div>
        <AriaButton className="ov-close" aria-label="Close" onPress={onClose}>
          <svg width="12" height="12" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2.4" strokeLinecap="round" aria-hidden="true"><path d="M6 6l12 12M18 6L6 18" /></svg>
        </AriaButton>
      </header>
      <div className="ov-body">{children}</div>
      {footer && (
        <footer className="ov-foot">
          {hint && <span className="ov-hint">{hint}</span>}
          <div className="ov-actions" ref={setActions} />
        </footer>
      )}
    </>
  );
}

/** The route tag for an overlay: workspace, path and kind ("Messages /new · sheet"). */
export function routeTag(workspace: string, path: string, kind: string): string {
  return path === "/" ? `${workspace} · ${kind}` : `${workspace} ${path} · ${kind}`;
}
