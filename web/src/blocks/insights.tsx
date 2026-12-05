// The Chart block: any data as a line, area, bar, rank or heat chart. Give it rows (usually a data
// source) and name the fields (x, y), or give labels and series yourself (data/chartModel.ts).

import { BarChart, HeatStrip, LineChart, RankBars, type Series } from "../ds/charts";
import { Empty } from "../ds/components";
import { chartData, type ChartY } from "./chartModel";

/** A chart from data the agent (or state) provides. */
export function ChartBlock({ kind = "line", title, subtitle, rows, x, y, unit, max, height, ...given }: {
  kind?: "line" | "area" | "bar" | "rank" | "heat"; title?: string; subtitle?: string; rows?: unknown; x?: string; y?: ChartY;
  labels?: string[]; series?: Series[]; unit?: string; max?: number; height?: number;
}) {
  const { labels, series } = chartData({ rows, x, y, labels: given.labels, series: given.series });
  if (!labels.length || !series.length) return <Empty>No data for this chart yet.</Empty>;
  const body = kind === "bar" ? <BarChart labels={labels} series={series.slice(0, 1)} unit={unit} title={title} subtitle={subtitle} height={height} />
    : kind === "rank" ? <RankBars items={labels.map((l, i) => ({ label: l, value: series[0].data[i] ?? 0 }))} unit={unit} title={title} subtitle={subtitle} />
    : kind === "heat" ? <HeatStrip labels={labels} data={series[0].data} unit={unit} title={title} subtitle={subtitle} />
    : <LineChart labels={labels} series={series.slice(0, 8)} unit={unit} max={max} area={kind === "area"} title={title} subtitle={subtitle} height={height} />;
  return <div className="chart-block">{body}</div>;
}
