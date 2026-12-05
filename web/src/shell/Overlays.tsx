// A route's overlay layer: what the workspace (or the route) designs to draw over its surface.
// Dialogs, sheets, popovers, drawers, toasts and menus, each a catalog-block spec, plus a route
// that is presented over the one under it (/new as a sheet, /t/97/info as a dialog). Each kind
// adapts by device (routes.ts presentationFor): on phones a dialog is a centered card, sheets and
// popovers come up from the bottom, a drawer is a full-height sheet, a toast is a top banner and a
// menu is an action sheet. They use the HIG layer's modal styles (src/ds/hig.css) and React Aria
// for focus, Escape and dismissal. Only the lead is global; its system layer lives elsewhere and
// receives the decisions that aren't this workspace's (router.ts presentDecision).

import { useEffect, useMemo, useRef, type ReactNode } from "react";
import { Button as AriaButton, Dialog, Heading as AriaHeading, Modal, ModalOverlay, Popover } from "react-aria-components";
import { Renderer } from "@json-render/react";
import type { Spec } from "@json-render/core";
import { registry } from "../render/registry";
import { Button, Empty } from "../ds/components";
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

function Header({ title, onClose }: { title: string; onClose: () => void }) {
  return (
    <div className="hig-sheet-header">
      <AriaHeading slot="title" level={2} className="hig-sheet-title">{title}</AriaHeading>
      <Button size="sm" variant="ghost" icon="close" label="Close" onPress={onClose} />
    </div>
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
        className={menu ? "ds-popover route-menu material-thick" : "hig-popover material-thick"} style={style}>
        <Dialog className="hig-popover-dialog" aria-label={title}>
          {!menu && <Header title={title} onClose={onClose} />}
          <div className={menu ? "route-menu-body" : "hig-sheet-content"} onClick={menu ? () => setTimeout(onClose, 0) : undefined}>{children}</div>
        </Dialog>
      </Popover>
    </>
  );
}

function Toast({ title, banner, onClose, children }: { title: string; banner: boolean; onClose: () => void; children: ReactNode }) {
  const close = useRef(onClose);
  close.current = onClose;
  useEffect(() => { const t = setTimeout(() => close.current(), 6000); return () => clearTimeout(t); }, []);
  return (
    <div className={banner ? "toast route-banner" : "toast route-toast"} role="status" aria-live="polite">
      <div className="toast-body"><strong>{title}</strong>{children}</div>
      <Button size="sm" variant="ghost" icon="close" label="Dismiss" onPress={onClose} />
    </div>
  );
}

/** One overlay, in the presentation its kind gets on this device. */
export function OverlayView({ def, device, anchor, onClose, place }: {
  def: OverlayDef; device: Device; anchor?: OpenOverlay["anchor"]; onClose: () => void; place: { workspaceId: string; panelId: string };
}) {
  const area = useAreaTheme();
  const style = area?.vars;
  const pres = presentationFor(def.kind, device);
  const body = <SpecBody spec={def.spec} place={place} />;
  const dismiss = (open: boolean) => { if (!open) onClose(); };
  if (pres === "toast" || pres === "banner") return <Toast title={def.title} banner={pres === "banner"} onClose={onClose}>{body}</Toast>;
  if ((pres === "popover" || pres === "menu") && anchor) return <Anchored anchor={anchor} title={def.title} menu={pres === "menu"} style={style} onClose={onClose}>{body}</Anchored>;
  if (pres === "drawer") {
    return (
      <ModalOverlay className="route-drawer-overlay" isOpen onOpenChange={dismiss} isDismissable style={style}>
        <Modal className="route-drawer" data-anchor={def.anchor === "start" ? "start" : "end"} data-size={def.size}>
          <Dialog className="hig-modal-dialog" aria-label={def.title}>
            <Header title={def.title} onClose={onClose} />
            <div className="hig-sheet-content">{body}</div>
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
  // Dialogs, sheets, and popovers or menus with nothing to point at.
  const full = def.size === "full" || pres === "fullSheet";
  const kind = full ? "fullScreen" : pres === "bottomSheet" ? "sheet" : "formSheet";
  return (
    <ModalOverlay className="hig-modal-overlay" data-kind={kind} isOpen onOpenChange={dismiss} isDismissable={!full} style={style}>
      <Modal className="hig-modal route-modal" data-kind={kind} data-presentation={pres} data-size={def.size ?? (def.kind === "dialog" || def.kind === "menu" || def.kind === "popover" ? "fit" : "wide")}>
        <Dialog className="hig-modal-dialog" aria-label={def.title}>
          <Header title={def.title} onClose={onClose} />
          <div className="hig-sheet-content">{body}</div>
        </Dialog>
      </Modal>
    </ModalOverlay>
  );
}

/**
 * A decision from a thread this route is about, as the workspace's own dialog: the question and
 * numbered options (1-9 picks, 0 declines). The Decision component (owned elsewhere) can replace
 * the body; the routing (this workspace or the lead's system layer) is router.ts presentDecision.
 */
function DecisionDialog({ d }: { d: DecisionRequest }) {
  const area = useAreaTheme();
  const answer = (opt: string | null) => { closeOverlay("decision"); d.onAnswer(opt); };
  return (
    <ModalOverlay className="hig-modal-overlay" data-kind="alert" isOpen onOpenChange={(o) => { if (!o) closeOverlay("decision"); }} isDismissable style={area?.vars}>
      <Modal className="hig-alert material-thick route-decision">
        <Dialog role="alertdialog" className="hig-alert-dialog" aria-label="Decision">
          <div onKeyDown={(e) => {
            const n = Number(e.key);
            if (e.key === "0") answer(null);
            else if (n >= 1 && n <= d.options.length) answer(d.options[n - 1].id);
          }}>
          <div className="hig-alert-text">
            <AriaHeading slot="title" level={2} className="hig-alert-title">Decision</AriaHeading>
            <p className="hig-alert-message">{d.question}</p>
          </div>
          <div className="hig-alert-actions" data-stacked>
            {d.options.slice(0, 9).map((o, i) => (
              <AriaButton key={o.id} className="hig-alert-button" data-role="default" autoFocus={i === 0} onPress={() => answer(o.id)}><kbd className="route-key">{i + 1}</kbd> {o.label}</AriaButton>
            ))}
            <AriaButton className="hig-alert-button" data-role="cancel" onPress={() => answer(null)}><kbd className="route-key">0</kbd> Not now</AriaButton>
          </div>
          </div>
        </Dialog>
      </Modal>
    </ModalOverlay>
  );
}

/** Everything over a route: its presented content (a route that is a dialog or sheet), the open overlays, a workspace decision. */
export function OverlayLayer({ ws, r, device }: { ws: WorkspaceDef; r: Resolved; device: Device }) {
  const open = useRouter((s) => s.open);
  const decision = useRouter((s) => s.decision);
  const presented = useMemo<OverlayDef | null>(() => (r.content && r.present !== "page" ? { kind: PRESENT_KIND[r.present], title: r.content.title, spec: r.content.spec, size: r.present === "sheet" ? "wide" : undefined } : null), [r]);
  return (
    <>
      {presented && (
        <OverlayView key={"route:" + r.pattern} def={presented} device={device} onClose={() => navigate("..")} place={{ workspaceId: ws.id, panelId: "route:" + r.pattern }} />
      )}
      {open.map((o) => {
        const def = r.overlays[o.id];
        return def ? <OverlayView key={o.id} def={def} device={device} anchor={o.anchor} onClose={() => closeOverlay(o.id)} place={{ workspaceId: ws.id, panelId: "overlay:" + o.id }} /> : null;
      })}
      {decision && <DecisionDialog d={decision} />}
    </>
  );
}
