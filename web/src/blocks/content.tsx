// The core content and layout blocks that take slots: Card, Tabs, Metric, Callout and KeyValue
// (catalog.ts). Each draws a workspace's own elements in place of one of its parts and its
// default otherwise, so with no slots they look exactly as before. Tabs' tabs fire the per-row
// events (render/itemEvents.ts). The terminal's twins are in internal/rux/termui (blocks_layout.go,
// blocks_content.go).

import { Children, useState, type MouseEvent as ReactMouseEvent, type ReactNode } from "react";
import { Card, Metric, Tabs } from "../ds/components";
import { Sparkline } from "../ds/charts";
import { Markdown } from "./md";
import { tabsRow } from "./higRows";
import { useSlot, useTemplate } from "../render/slots";
import { anyItemEvent, itemProps, useItemEvents, type BlockEvents } from "../render/itemEvents";

const n = <T,>(v: T | null | undefined) => (v === null ? undefined : v);
type Tone = "default" | "muted" | "accent" | "success" | "warning" | "danger" | "info";

export function CardBlock({ props, children }: { props: { variant?: "raised" | "flat" | "outline" | "accent" | null; title?: string | null; padding?: number | null }; children?: ReactNode }) {
  return <Card variant={n(props.variant)} title={n(props.title)} padding={n(props.padding)}
    header={useSlot("header")} actions={useSlot("actions")} footer={useSlot("footer")}>{children}</Card>;
}

export function TabsBlock({ props, children, events }: { props: { labels: string[]; label: string }; children?: ReactNode; events?: BlockEvents }) {
  const kids = Children.toArray(children);
  const [cur, setCur] = useState("0");
  const tpl = useTemplate("tab");
  const fire = useItemEvents(events);
  const bound = anyItemEvent(events);
  const row = (i: number) => tabsRow(props.labels[i], i, String(i) === cur);
  return (
    <Tabs label={props.label} trailing={useSlot("trailing")}
      onChange={(id) => {
        // React Aria reports the first tab on mount too: only a change is a select.
        if (id === cur) return;
        setCur(id); const i = Number(id); if (props.labels[i] !== undefined) fire("select", tabsRow(props.labels[i], i, true));
      }}
      tabProps={bound ? (i) => ({ ...itemProps(fire, row(i)), onClick: (e: ReactMouseEvent) => fire("itemPress", row(i), e) }) : undefined}
      tabs={props.labels.map((l, i) => ({
        id: String(i), label: tpl ? tpl(row(i), i) : l, name: tpl ? l : undefined,
        content: <div style={{ paddingTop: 12 }}>{kids[i]}</div>,
      }))} />
  );
}

export function MetricBlock({ props }: { props: { label: string; value?: string | number | null; delta?: string | null; tone?: Tone | null; trend?: unknown[] | null } }) {
  const slots = { leading: useSlot("leading"), title: useSlot("title"), footer: useSlot("footer"), accessory: useSlot("accessory") };
  const any = Object.values(slots).some((s) => s !== undefined);
  const m = <Metric label={props.label} value={props.value ?? ""} delta={n(props.delta)} tone={n(props.tone)} slots={any ? slots : undefined} />;
  // The footer slot takes the trend's place too.
  const trend = Array.isArray(props.trend) && slots.footer === undefined ? props.trend.filter((v): v is number => typeof v === "number") : [];
  return trend.length >= 2 ? <div className="metric-trend">{m}<Sparkline data={trend} /></div> : m;
}

export function CalloutBlock({ props }: { props: { title?: string | null; text: string; tone?: string | null } }) {
  const leading = useSlot("leading"), title = useSlot("title"), body = useSlot("body"), actions = useSlot("actions");
  const main = (<>
    {title !== undefined ? <strong>{title}</strong> : props.title && <strong>{props.title}</strong>}
    {body !== undefined ? body : <Markdown text={props.text} />}
    {actions !== undefined && <div className="callout-actions">{actions}</div>}
  </>);
  return (
    <div className="callout" data-tone={props.tone ?? "info"} role="note" data-leading={leading !== undefined || undefined}>
      {leading !== undefined ? <><span className="callout-leading">{leading}</span><div className="callout-main">{main}</div></> : main}
    </div>
  );
}

/** A row as $item and /event/item: its label and value. */
export function KeyValueBlock({ props }: { props: { items: { label: string; value: string }[] } }) {
  const tpl = useTemplate("item");
  if (!tpl) return <dl className="kv">{props.items.map((it, i) => <div key={i}><dt>{it.label}</dt><dd>{it.value}</dd></div>)}</dl>;
  return <div className="kv-rows" role="list">{props.items.map((it, i) => <div key={i} role="listitem">{tpl({ label: it.label, value: it.value }, i)}</div>)}</div>;
}
