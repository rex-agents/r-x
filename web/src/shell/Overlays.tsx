// A route's overlay layer: what the workspace (or the route) designs to draw over its surface.
// Dialogs, sheets, popovers, drawers, toasts and menus, each a catalog-block spec, plus a route
// that is presented over the one under it (/new as a sheet, /t/97/info as a dialog). Each kind
// adapts by device (routes.ts presentationFor): on phones a dialog is a centered card, sheets and
// popovers come up from the bottom, a drawer is a full-height sheet, a toast is a top banner and a
// menu is an action sheet. Dialogs, sheets and drawers share one frame (ds/overlay.tsx: blurred
// scrim, radius 20, a mono route tag, a footer bar with the route's hint and the content's
// actions); toasts are the Notification (ds/system.tsx). React Aria handles focus, Escape and
// dismissal. Only the lead is global; its system layer lives elsewhere and receives the
// decisions that aren't this workspace's (router.ts presentDecision).

import { useEffect, useMemo, useRef, type ReactNode } from "react";
import { Button as AriaButton, Dialog, Heading as AriaHeading, Modal, ModalOverlay, Popover } from "react-aria-components";
import { Renderer } from "@json-render/react";
import type { Spec } from "@json-render/core";
import { registry } from "../render/registry";
import { useThreads } from "../app/api";
import { ThreadDecision, type DecisionThread } from "../blocks/signals";
import { Button, Empty } from "../ds/components";
import { OverlayFrame, routeTag } from "../ds/overlay";
import { Notification } from "../ds/system";
import { PanelContext } from "./panelContext";
import { useAreaTheme } from "./workspaceTheme";
import { closeOverlay, navigate, useRouter, type DecisionRequest, type OpenOverlay } from "./router";
import { presentationFor, type Resolved } from "./routes";
import type { Device, OverlayDef, OverlayKind, Present, WorkspaceDef } from "./setup";
import "./routes.css";

const PRESENT_KIND: Record<Exclude<Present, "page">, OverlayKind> = { dialog: "dialog", sheet: "sheet", drawer: "drawer", popover: "popover" };

function SpecBody({ spec, place }: { spec: Spec; place: { workspaceId: string; panelId: string } }) {
  return (
    <PanelContext.Provider value={place}>
      <Renderer spec={spec} registry={registry} fallback={({ element }) => <Empty>Unknown block “{element.type}”</Empty>} />
    </PanelContext.Provider>
  );
}

/** A popover or menu next to what was pressed (an invisible fixed anchor at its rectangle). */
function Anchored({ anchor, title, menu, style, onClose, children }: {
  anchor: NonNullable<OpenOverlay["anchor"]>; title: string; menu: boolean; style?: Record<string, string>; onClose: () => void; children: ReactNode;
}) {
  const ref = useRef<HTMLSpanElement>(null);
  return (
    <>
      <span ref={ref} className="route-anchor" aria-hidden="true" style={{ left: anchor.x, top: anchor.y, width: anchor.width, height: anchor.height }} />
      <Popover triggerRef={ref} isOpen onOpenChange={(o) => { if (!o) onClose(); }} placement="bottom end" offset={6}
        className={menu ? "route-menu" : "route-popover"} style={style}>
        <Dialog className="route-popover-dialog" aria-label={title}>
          {!menu && (
            <div className="route-popover-head">
              <AriaHeading slot="title" level={2} className="route-popover-title">{title}</AriaHeading>
              <Button size="sm" variant="ghost" shape="round" icon="close" label="Close" onPress={onClose} />
            </div>
          )}
          <div className={menu ? "route-menu-body" : "route-popover-body"} onClick={menu ? () => setTimeout(onClose, 0) : undefined}>{children}</div>
        </Dialog>
      </Popover>
    </>
  );
}

/** Workspace news: the Notification as a toast, bottom left (phones: a top banner); gone after 6s. */
function Toast({ title, from, banner, onClose, children }: { title: string; from: string; banner: boolean; onClose: () => void; children: ReactNode }) {
  const close = useRef(onClose);
  close.current = onClose;
  useEffect(() => { const t = setTimeout(() => close.current(), 6000); return () => clearTimeout(t); }, []);
  return (
    <div className={banner ? "route-toast route-banner" : "route-toast"}>
      <Notification variant="toast" from={from} title={title} body={children} onDismiss={onClose} />
    </div>
  );
}

/** One overlay, in the presentation its kind gets on this device. `tag` and `hint` label its frame. */
export function OverlayView({ def, device, anchor, onClose, place, tag, hint, from = "This workspace" }: {
  def: OverlayDef; device: Device; anchor?: OpenOverlay["anchor"]; onClose: () => void; place: { workspaceId: string; panelId: string };
  tag?: string; hint?: string; from?: string;
}) {
  const area = useAreaTheme();
  const style = area?.vars;
  const pres = presentationFor(def.kind, device);
  const body = <SpecBody spec={def.spec} place={place} />;
  const dismiss = (open: boolean) => { if (!open) onClose(); };
  if (pres === "toast" || pres === "banner") return <Toast title={def.title} from={from} banner={pres === "banner"} onClose={onClose}>{body}</Toast>;
  if ((pres === "popover" || pres === "menu") && anchor) return <Anchored anchor={anchor} title={def.title} menu={pres === "menu"} style={style} onClose={onClose}>{body}</Anchored>;
  if (pres === "drawer") {
    return (
      <ModalOverlay className="route-drawer-overlay" isOpen onOpenChange={dismiss} isDismissable style={style}>
        <Modal className="route-drawer" data-anchor={def.anchor === "start" ? "start" : "end"} data-size={def.size}>
          <Dialog className="route-frame-dialog" aria-label={def.title}>
            <OverlayFrame title={def.title} routeTag={tag} hint={hint} onClose={onClose}>{body}</OverlayFrame>
          </Dialog>
        </Modal>
      </ModalOverlay>
    );
  }
  if (pres === "actionSheet") {
    return (
      <ModalOverlay className="hig-modal-overlay" data-kind="actionSheet" isOpen onOpenChange={dismiss} isDismissable style={style}>
        <Modal className="hig-action-sheet">
          <Dialog className="hig-action-dialog" aria-label={def.title}>
            <div className="hig-action-group material-thick route-action-group" onClick={() => setTimeout(onClose, 0)}>
              <div className="hig-action-head"><AriaHeading slot="title" level={2} className="hig-action-title">{def.title}</AriaHeading></div>
              {body}
            </div>
            <AriaButton className="hig-action-button hig-action-cancel material-thick" data-role="cancel" onPress={onClose}>Cancel</AriaButton>
          </Dialog>
        </Modal>
      </ModalOverlay>
    );
  }
  // Dialogs, sheets, and popovers or menus with nothing to point at: the shared frame.
  const full = def.size === "full" || pres === "fullSheet";
  const bottom = pres === "bottomSheet";
  const size = def.size ?? (def.kind === "dialog" || def.kind === "menu" || def.kind === "popover" ? "fit" : undefined);
  return (
    <ModalOverlay className="ov-scrim" data-kind={bottom ? "bottom" : undefined} data-place={pres === "card" ? "center" : undefined}
      isOpen onOpenChange={dismiss} isDismissable={!full} style={style}>
      <Modal className="ov-frame route-modal" data-size={full ? "full" : size} data-presentation={pres}>
        <Dialog className="route-frame-dialog" aria-label={def.title}>
          <OverlayFrame title={def.title} routeTag={tag} hint={hint} onClose={onClose}>{body}</OverlayFrame>
        </Dialog>
      </Modal>
    </ModalOverlay>
  );
}

/**
 * A decision from a thread this route is about that the route doesn't already draw, as the
 * workspace's own dialog: the shared Decision card (numbered options, 0 declines;
 * ds/signals.tsx). Whether a decision is shown inline, here, or by the lead's system layer is
 * routes.ts decisionOwner.
 */
function DecisionDialog({ d, tag }: { d: DecisionRequest; tag: string }) {
  const area = useAreaTheme();
  const { data } = useThreads();
  const thread = (data as DecisionThread[] | undefined)?.find((t) => t.id === d.threadId);
  // Answered (or gone): the card says what happened, then the dialog closes itself.
  const live = thread?.decision?.id === d.decisionId;
  useEffect(() => { if (live) return; const t = setTimeout(() => closeOverlay("decision"), 2500); return () => clearTimeout(t); }, [live]);
  return (
    <ModalOverlay className="ov-scrim" data-place="center" isOpen onOpenChange={(o) => { if (!o) closeOverlay("decision"); }} isDismissable style={area?.vars}>
      <Modal className="ov-frame route-modal" data-size="fit">
        <Dialog className="route-frame-dialog" aria-label="Decision">
          <OverlayFrame title={thread?.title || "Decision"} routeTag={tag} hint="1–9 answer · 0 decline · esc later" onClose={() => closeOverlay("decision")}>
            {thread?.decision ? <ThreadDecision thread={thread} globalKeys /> : <Empty>Answered.</Empty>}
          </OverlayFrame>
        </Dialog>
      </Modal>
    </ModalOverlay>
  );
}

/** Everything over a route: its presented content (a route that is a dialog or sheet), the open overlays, a workspace decision. */
export function OverlayLayer({ ws, r, device }: { ws: WorkspaceDef; r: Resolved; device: Device }) {
  const open = useRouter((s) => s.open);
  const decision = useRouter((s) => s.decision);
  const presented = useMemo<OverlayDef | null>(() => (r.content && r.present !== "page" ? { kind: PRESENT_KIND[r.present], title: r.content.title, spec: r.content.spec } : null), [r]);
  return (
    <>
      {presented && (
        <OverlayView key={"route:" + r.pattern} def={presented} device={device} onClose={() => navigate("..")} place={{ workspaceId: ws.id, panelId: "route:" + r.pattern }}
          tag={routeTag(ws.name, r.path, presented.kind)} hint={`${r.path} · linkable`} from={ws.name} />
      )}
      {open.map((o) => {
        const def = r.overlays[o.id];
        return def ? (
          <OverlayView key={o.id} def={def} device={device} anchor={o.anchor} onClose={() => closeOverlay(o.id)} place={{ workspaceId: ws.id, panelId: "overlay:" + o.id }}
            tag={routeTag(ws.name, r.path, def.kind)} hint="esc closes" from={ws.name} />
        ) : null;
      })}
      {decision && <DecisionDialog d={decision} tag={routeTag(ws.name, r.path, "decision")} />}
    </>
  );
}
