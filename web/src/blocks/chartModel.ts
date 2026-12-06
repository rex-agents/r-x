// The Chart block's data: rows with an x field and one or more y fields become labels and series;
// labels and series given directly pass through. Pure, for tests; the terminal's twin is
// termui/blocks_content.go chartData.

import { field } from "../data/eval";
import type { Series } from "../ds/charts";

export type ChartY = string | { field: string; name?: string }[];

const num = (v: unknown) => { const n = typeof v === "number" ? v : Number(v); return Number.isFinite(n) ? n : 0; };

export function chartData(o: { rows?: unknown; x?: string; y?: ChartY; labels?: unknown; series?: unknown }): { labels: string[]; series: Series[] } {
  if (Array.isArray(o.rows)) {
    const rows = o.rows;
    const ys = typeof o.y === "string" ? [{ field: o.y, name: o.y }] : Array.isArray(o.y) ? o.y : [];
    return {
      labels: rows.map((r, i) => (o.x ? String(field(r, o.x) ?? "") : String(i + 1))),
      series: ys.map((s) => ({ name: s.name || s.field, data: rows.map((r) => num(field(r, s.field))) })),
    };
  }
  const labels = Array.isArray(o.labels) ? o.labels.map((l) => String(l ?? "")) : [];
  const series = Array.isArray(o.series) ? o.series.filter((s) => s && typeof s === "object").map((s) => ({ name: String((s as Series).name ?? ""), data: Array.isArray((s as Series).data) ? (s as Series).data.map(num) : [] })) : [];
  return { labels, series };
}
