// The Chart block: any data as a line, area, bar, rank or heat chart. Give it rows (usually a data
// source) and name the fields (x, y), or give labels and series yourself (data/chartModel.ts).

import { useMemo } from "react";
import { BarChart, ChartSlots, HeatStrip, LineChart, RankBars, type Series } from "../ds/charts";
import { Empty } from "../ds/components";
import { useSlot } from "../render/slots";
import { chartData, type ChartY } from "./chartModel";

/** A chart from data the agent (or state) provides. The plot is the chart's; the workspace may give
 *  its header, actions (beside the Data toggle), footer and empty state as slots. */
export function ChartBlock({ kind = "line", title, subtitle, rows, x, y, unit, max, height, ...given }: {
  kind?: "line" | "area" | "bar" | "rank" | "heat"; title?: string; subtitle?: string; rows?: unknown; x?: string; y?: ChartY;
  labels?: string[]; series?: Series[]; unit?: string; max?: number; height?: number;
}) {
  const { labels, series } = chartData({ rows, x, y, labels: given.labels, series: given.series });
  const header = useSlot("header"), actions = useSlot("actions"), footer = useSlot("footer"), empty = useSlot("empty");
  const slots = useMemo(() => ({ header, actions, footer }), [header, actions, footer]);
  if (!labels.length || !series.length) return empty !== undefined ? <>{empty}</> : <Empty>No data for this chart yet.</Empty>;
  const body = kind === "bar" ? <BarChart labels={labels} series={series.slice(0, 1)} unit={unit} title={title} subtitle={subtitle} height={height} />
    : kind === "rank" ? <RankBars items={labels.map((l, i) => ({ label: l, value: series[0].data[i] ?? 0 }))} unit={unit} title={title} subtitle={subtitle} />
    : kind === "heat" ? <HeatStrip labels={labels} data={series[0].data} unit={unit} title={title} subtitle={subtitle} />
    : <LineChart labels={labels} series={series.slice(0, 8)} unit={unit} max={max} area={kind === "area"} title={title} subtitle={subtitle} height={height} />;
  return <div className="chart-block"><ChartSlots.Provider value={slots}>{body}</ChartSlots.Provider></div>;
}
