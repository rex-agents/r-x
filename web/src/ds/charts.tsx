// Charts, drawn as SVG from the theme tokens and built to the dataviz method: thin marks (2px
// lines, 4px rounded bar ends on the baseline), recessive grid, one y axis, series colors from the
// validated palette in fixed order, a legend for 2+ series with direct labels for up to 4, a
// crosshair/tooltip on hover, touch and keyboard, and a table view for every chart.

import { createContext, useContext, useEffect, useId, useMemo, useRef, useState, type ReactNode } from "react";

export type Series = { name: string; data: number[] };

function useWidth<T extends HTMLElement>() {
  const ref = useRef<T>(null);
  const [w, setW] = useState(0);
  useEffect(() => {
    const el = ref.current;
    if (!el) return;
    const ro = new ResizeObserver(([e]) => setW(Math.round(e.contentRect.width)));
    ro.observe(el);
    return () => ro.disconnect();
  }, []);
  return [ref, w] as const;
}

/** A "nice" axis maximum and its ticks: 0, half, max. */
function niceMax(v: number): number {
  if (v <= 0) return 1;
  const p = 10 ** Math.floor(Math.log10(v));
  const n = v / p;
  return (n <= 1 ? 1 : n <= 2 ? 2 : n <= 2.5 ? 2.5 : n <= 5 ? 5 : 10) * p;
}

export function fmt(v: number, unit?: string): string {
  const s = Math.abs(v) >= 1000 ? `${(v / 1000).toFixed(v >= 10000 ? 0 : 1)}k` : Number.isInteger(v) ? String(v) : v.toFixed(1);
  return unit === "%" ? `${s}%` : unit === "$" ? `$${s}` : unit ? `${s} ${unit}` : s;
}

const color = (i: number, single: boolean) => (single ? "var(--accent)" : `var(--series-${(i % 8) + 1})`);

function Legend({ series }: { series: Series[] }) {
  if (series.length < 2) return null;
  return (
    <ul className="viz-legend" aria-label="Legend">
      {series.map((s, i) => <li key={s.name}><span className="sw" style={{ background: color(i, false) }} aria-hidden="true" />{s.name}</li>)}
    </ul>
  );
}

function DataTable({ labels, series, unit, caption }: { labels: string[]; series: Series[]; unit?: string; caption: string }) {
  return (
    <div className="viz-table ds-scroll" tabIndex={0} role="region" aria-label={`${caption} data`}>
      <table>
        <caption className="sr-only">{caption}</caption>
        <thead><tr><th scope="col">{""}</th>{series.map((s) => <th key={s.name} scope="col">{s.name}</th>)}</tr></thead>
        <tbody>{labels.map((l, i) => <tr key={i}><th scope="row">{l}</th>{series.map((s) => <td key={s.name}>{fmt(s.data[i] ?? 0, unit)}</td>)}</tr>)}</tbody>
      </table>
    </div>
  );
}

/** A Chart block's slots (blocks/insights.tsx): its own header, actions and footer for the frame.
 *  A context rather than props so every chart kind's frame gets them without threading. */
export const ChartSlots = createContext<{ header?: ReactNode; actions?: ReactNode; footer?: ReactNode }>({});

/** Frame shared by every chart: title, legend, the plot or its table, and a toggle between them. */
export function ChartFrame({ title, subtitle, labels, series, unit, children, actions }: {
  title?: string; subtitle?: string; labels: string[]; series: Series[]; unit?: string; children: ReactNode; actions?: ReactNode;
}) {
  const [table, setTable] = useState(false);
  const slots = useContext(ChartSlots);
  return (
    <figure className="viz" aria-label={title}>
      {(title || subtitle || slots.header !== undefined || slots.actions !== undefined) && (
        <figcaption className="viz-head">
          {slots.header !== undefined ? <div>{slots.header}</div> : <div>{title && <div className="viz-title">{title}</div>}{subtitle && <div className="viz-sub">{subtitle}</div>}</div>}
          <div className="viz-actions">
            {actions}
            {slots.actions}
            <button type="button" className="viz-toggle" aria-pressed={table} onClick={() => setTable((t) => !t)}>{table ? "Chart" : "Data"}</button>
          </div>
        </figcaption>
      )}
      <Legend series={series} />
      {table ? <DataTable labels={labels} series={series} unit={unit} caption={title ?? "Chart"} /> : children}
      {slots.footer}
    </figure>
  );
}

function Tooltip({ x, w, label, rows, unit }: { x: number; w: number; label: string; rows: { name: string; v: number; c: string }[]; unit?: string }) {
  const left = x > w * 0.62;
  return (
    <div className="viz-tip" style={left ? { right: w - x + 12 } : { left: x + 12 }} aria-hidden="true">
      <div className="viz-tip-label">{label}</div>
      {rows.map((r) => <div key={r.name} className="viz-tip-row"><span className="sw" style={{ background: r.c }} />{r.name}<b>{fmt(r.v, unit)}</b></div>)}
    </div>
  );
}

/** Line or area chart over a shared x axis. */
export function LineChart({ labels, series, height = 170, unit, max, area = false, title, subtitle, directLabels = true }: {
  labels: string[]; series: Series[]; height?: number; unit?: string; max?: number; area?: boolean; title?: string; subtitle?: string; directLabels?: boolean;
}) {
  const [ref, w] = useWidth<HTMLDivElement>();
  const [hover, setHover] = useState<number | null>(null);
  const gid = useId().replace(/:/g, "");
  const single = series.length === 1;
  const direct = directLabels && series.length >= 2 && series.length <= 4;
  const pad = { l: 34, r: direct ? 86 : 10, t: 10, b: 22 };
  const n = labels.length;
  const top = max ?? niceMax(Math.max(1, ...series.flatMap((s) => s.data)));
  const iw = Math.max(10, w - pad.l - pad.r), ih = height - pad.t - pad.b;
  const X = (i: number) => pad.l + (n <= 1 ? iw / 2 : (i / (n - 1)) * iw);
  const Y = (v: number) => pad.t + ih - (Math.min(v, top) / top) * ih;
  const ticks = [0, top / 2, top];
  const xEvery = Math.max(1, Math.ceil(n / Math.max(2, Math.floor(iw / 70))));
  const path = (d: number[]) => d.map((v, i) => `${i ? "L" : "M"}${X(i).toFixed(1)},${Y(v).toFixed(1)}`).join("");
  const pick = (clientX: number, el: Element) => {
    const r = el.getBoundingClientRect();
    const i = Math.round(((clientX - r.left - pad.l) / iw) * (n - 1));
    setHover(Math.max(0, Math.min(n - 1, i)));
  };
  const live = hover != null ? `${labels[hover]}: ${series.map((s) => `${s.name} ${fmt(s.data[hover] ?? 0, unit)}`).join(", ")}` : "";

  return (
    <ChartFrame title={title} subtitle={subtitle} labels={labels} series={series} unit={unit}>
      <div ref={ref} className="viz-plot" style={{ height }}
        tabIndex={0} role="group" aria-label={`${title ?? "Chart"}. Use left and right arrows to read values.`}
        onKeyDown={(e) => {
          if (e.key === "ArrowRight") { e.preventDefault(); setHover((h) => Math.min(n - 1, (h ?? -1) + 1)); }
          else if (e.key === "ArrowLeft") { e.preventDefault(); setHover((h) => Math.max(0, (h ?? n) - 1)); }
          else if (e.key === "Escape" || e.key === "Home") setHover(e.key === "Home" ? 0 : null);
          else if (e.key === "End") setHover(n - 1);
        }}
        onBlur={() => setHover(null)}
        onPointerMove={(e) => pick(e.clientX, e.currentTarget)} onPointerDown={(e) => pick(e.clientX, e.currentTarget)} onPointerLeave={() => setHover(null)}>
        {w > 0 && (
          <svg width={w} height={height} aria-hidden="true">
            <defs>{series.map((_, i) => (
              <linearGradient key={i} id={`${gid}-g${i}`} x1="0" x2="0" y1="0" y2="1">
                <stop offset="0" stopColor={color(i, single)} stopOpacity={single ? 0.28 : 0.16} />
                <stop offset="1" stopColor={color(i, single)} stopOpacity="0" />
              </linearGradient>))}
            </defs>
            {ticks.map((t) => (
              <g key={t}>
                <line x1={pad.l} x2={pad.l + iw} y1={Y(t)} y2={Y(t)} className="viz-grid" />
                <text x={pad.l - 6} y={Y(t)} className="viz-axis" textAnchor="end" dominantBaseline="middle">{fmt(t, unit)}</text>
              </g>
            ))}
            {labels.map((l, i) => (i % xEvery === 0 || i === n - 1) && (i === n - 1 || n - 1 - i >= xEvery / 2) ? (
              <text key={i} x={X(i)} y={height - 6} className="viz-axis" textAnchor={i === 0 ? "start" : i === n - 1 ? "end" : "middle"}>{l}</text>
            ) : null)}
            {area && series.map((s, i) => (
              <path key={"a" + s.name} d={`${path(s.data)}L${X(s.data.length - 1)},${Y(0)}L${X(0)},${Y(0)}Z`} fill={`url(#${gid}-g${i})`} className="viz-area" />
            ))}
            {series.map((s, i) => <path key={s.name} d={path(s.data)} fill="none" stroke={color(i, single)} className="viz-line" />)}
            {direct && (() => {
              // Direct labels at the line ends, nudged apart so they never collide.
              const ends = series.map((s, i) => ({ i, y: Y(s.data[s.data.length - 1] ?? 0), s })).sort((a, b) => a.y - b.y);
              for (let k = 1; k < ends.length; k++) if (ends[k].y - ends[k - 1].y < 14) ends[k].y = ends[k - 1].y + 14;
              return ends.map((e) => (
                <text key={e.s.name} x={pad.l + iw + 8} y={e.y} dominantBaseline="middle" className="viz-direct">
                  <tspan fill={color(e.i, single)}>●</tspan> {e.s.name}
                </text>
              ));
            })()}
            {hover != null && (
              <g>
                <line x1={X(hover)} x2={X(hover)} y1={pad.t} y2={pad.t + ih} className="viz-cross" />
                {series.map((s, i) => <circle key={s.name} cx={X(hover)} cy={Y(s.data[hover] ?? 0)} r={4.5} fill={color(i, single)} className="viz-dot" />)}
              </g>
            )}
          </svg>
        )}
        {hover != null && w > 0 && <Tooltip x={X(hover)} w={w} label={labels[hover]} unit={unit} rows={series.map((s, i) => ({ name: s.name, v: s.data[hover] ?? 0, c: color(i, single) }))} />}
        <span className="sr-only" aria-live="polite">{live}</span>
      </div>
    </ChartFrame>
  );
}

/** Vertical bars for one series over ordered labels (time). Rounded data-ends sit on the baseline. */
export function BarChart({ labels, series, height = 170, unit, title, subtitle, highlightLast }: {
  labels: string[]; series: Series[]; height?: number; unit?: string; title?: string; subtitle?: string; highlightLast?: boolean;
}) {
  const [ref, w] = useWidth<HTMLDivElement>();
  const [hover, setHover] = useState<number | null>(null);
  const data = series[0]?.data ?? [];
  const n = labels.length;
  const pad = { l: 34, r: 8, t: 10, b: 22 };
  const top = niceMax(Math.max(1, ...data));
  const iw = Math.max(10, w - pad.l - pad.r), ih = height - pad.t - pad.b;
  const band = iw / Math.max(1, n);
  const bw = Math.max(2, Math.min(36, band - 2));
  const Y = (v: number) => pad.t + ih - (v / top) * ih;
  const xEvery = Math.max(1, Math.ceil(n / Math.max(2, Math.floor(iw / 56))));
  const bar = (x: number, v: number) => {
    const h = Math.max(v > 0 ? 2 : 0, (v / top) * ih), y = pad.t + ih - h, r = Math.min(4, bw / 2, h);
    return `M${x},${pad.t + ih}V${y + r}Q${x},${y} ${x + r},${y}H${x + bw - r}Q${x + bw},${y} ${x + bw},${y + r}V${pad.t + ih}Z`;
  };
  return (
    <ChartFrame title={title} subtitle={subtitle} labels={labels} series={series} unit={unit}>
      <div ref={ref} className="viz-plot" style={{ height }} tabIndex={0} role="group"
        aria-label={`${title ?? "Bar chart"}. Use left and right arrows to read values.`}
        onKeyDown={(e) => {
          if (e.key === "ArrowRight") { e.preventDefault(); setHover((h) => Math.min(n - 1, (h ?? -1) + 1)); }
          else if (e.key === "ArrowLeft") { e.preventDefault(); setHover((h) => Math.max(0, (h ?? n) - 1)); }
          else if (e.key === "Escape") setHover(null);
        }}
        onBlur={() => setHover(null)} onPointerLeave={() => setHover(null)}>
        {w > 0 && (
          <svg width={w} height={height} aria-hidden="true">
            {[0, top / 2, top].map((t) => (
              <g key={t}>
                <line x1={pad.l} x2={pad.l + iw} y1={Y(t)} y2={Y(t)} className="viz-grid" />
                <text x={pad.l - 6} y={Y(t)} className="viz-axis" textAnchor="end" dominantBaseline="middle">{fmt(t, unit)}</text>
              </g>
            ))}
            {data.map((v, i) => {
              const x = pad.l + i * band + (band - bw) / 2;
              const dim = hover != null && hover !== i;
              const fill = highlightLast && i !== n - 1 ? "color-mix(in oklab, var(--accent) 55%, var(--surface))" : "var(--accent)";
              return (
                <g key={i} onPointerEnter={() => setHover(i)} onPointerDown={() => setHover(i)}>
                  <rect x={pad.l + i * band} y={pad.t} width={band} height={ih} fill="transparent" />
                  <path d={bar(x, v)} fill={fill} opacity={dim ? 0.45 : 1} className="viz-bar" />
                </g>
              );
            })}
            {labels.map((l, i) => (i % xEvery === 0 || i === n - 1) && (i === n - 1 || n - 1 - i >= xEvery / 2) ? (
              <text key={i} x={pad.l + i * band + band / 2} y={height - 6} className="viz-axis" textAnchor="middle">{l}</text>
            ) : null)}
          </svg>
        )}
        {hover != null && w > 0 && <Tooltip x={pad.l + hover * band + band / 2} w={w} label={labels[hover]} unit={unit} rows={[{ name: series[0]?.name ?? "", v: data[hover] ?? 0, c: "var(--accent)" }]} />}
        <span className="sr-only" aria-live="polite">{hover != null ? `${labels[hover]}: ${fmt(data[hover] ?? 0, unit)}` : ""}</span>
      </div>
    </ChartFrame>
  );
}

/** Horizontal bars for categories with long names (projects): label, bar, value. */
export function RankBars({ items, unit, title, subtitle, max = 8 }: { items: { label: string; value: number }[]; unit?: string; title?: string; subtitle?: string; max?: number }) {
  const sorted = useMemo(() => {
    const s = [...items].sort((a, b) => b.value - a.value);
    if (s.length <= max) return s;
    const rest = s.slice(max - 1).reduce((a, b) => a + b.value, 0);
    return [...s.slice(0, max - 1), { label: "Other", value: rest }];
  }, [items, max]);
  const top = Math.max(1, ...sorted.map((i) => i.value));
  return (
    <ChartFrame title={title} subtitle={subtitle} labels={sorted.map((i) => i.label)} series={[{ name: title ?? "value", data: sorted.map((i) => i.value) }]} unit={unit}>
      <ul className="viz-rank">
        {sorted.map((it) => (
          <li key={it.label}>
            <span className="viz-rank-label" title={it.label}>{it.label}</span>
            <span className="viz-rank-track"><span className="viz-rank-bar" style={{ width: `${(it.value / top) * 100}%` }} /></span>
            <span className="viz-rank-value">{fmt(it.value, unit)}</span>
          </li>
        ))}
      </ul>
    </ChartFrame>
  );
}

/** A tiny trend line for stat tiles. Decorative: the tile states the value in text. */
export function Sparkline({ data, height = 32, width }: { data: number[]; height?: number; width?: number }) {
  const [ref, w0] = useWidth<HTMLDivElement>();
  const gid = useId().replace(/:/g, "");
  const w = width ?? w0;
  if (data.length < 2) return <div ref={ref} style={{ height }} />;
  const top = Math.max(...data, 1), lo = Math.min(...data, 0);
  const X = (i: number) => 2 + (i / (data.length - 1)) * (w - 6);
  const Y = (v: number) => 3 + (height - 6) * (1 - (v - lo) / Math.max(1e-9, top - lo));
  const d = data.map((v, i) => `${i ? "L" : "M"}${X(i).toFixed(1)},${Y(v).toFixed(1)}`).join("");
  return (
    <div ref={ref} className="viz-spark" style={{ height }} aria-hidden="true">
      {w > 0 && (
        <svg width={w} height={height}>
          <defs><linearGradient id={gid} x1="0" x2="0" y1="0" y2="1"><stop offset="0" stopColor="var(--accent)" stopOpacity=".3" /><stop offset="1" stopColor="var(--accent)" stopOpacity="0" /></linearGradient></defs>
          <path d={`${d}L${X(data.length - 1)},${height}L${X(0)},${height}Z`} fill={`url(#${gid})`} />
          <path d={d} fill="none" stroke="var(--accent)" strokeWidth={2} strokeLinejoin="round" strokeLinecap="round" />
          <circle cx={X(data.length - 1)} cy={Y(data[data.length - 1])} r={3} fill="var(--accent)" stroke="var(--surface)" strokeWidth={2} />
        </svg>
      )}
    </div>
  );
}

/** One proportion as a ring with the number in the middle. Status color comes with a text label. */
export function Ring({ value, label, sub, size = 108 }: { value: number; label: string; sub?: string; size?: number }) {
  const r = size / 2 - 7, c = 2 * Math.PI * r, pct = Math.max(0, Math.min(100, value));
  const tone = pct >= 95 ? "danger" : pct >= 80 ? "warning" : "accent";
  const word = pct >= 95 ? "almost out" : pct >= 80 ? "running high" : "";
  return (
    <div className="viz-ring" role="img" aria-label={`${label}: ${Math.round(pct)}% used${word ? `, ${word}` : ""}${sub ? `, ${sub}` : ""}`}>
      <svg width={size} height={size} aria-hidden="true">
        <circle cx={size / 2} cy={size / 2} r={r} fill="none" stroke="var(--surface-2)" strokeWidth={8} />
        <circle cx={size / 2} cy={size / 2} r={r} fill="none" stroke={`var(--${tone})`} strokeWidth={8} strokeLinecap="round"
          strokeDasharray={`${(pct / 100) * c} ${c}`} transform={`rotate(-90 ${size / 2} ${size / 2})`} className="viz-ring-arc" />
        <text x="50%" y="50%" textAnchor="middle" dominantBaseline="central" className="viz-ring-value">{Math.round(pct)}%</text>
      </svg>
      <div className="viz-ring-label">{label}</div>
      {(sub || word) && <div className="viz-sub">{word ? <span data-tone={tone} className="ds-text">{word}</span> : null}{word && sub ? " · " : ""}{sub}</div>}
    </div>
  );
}

/** A strip of cells shaded by magnitude (one hue, light to dark): e.g. turns per hour. */
export function HeatStrip({ labels, data, title, subtitle, unit }: { labels: string[]; data: number[]; title?: string; subtitle?: string; unit?: string }) {
  const top = Math.max(1, ...data);
  const [hover, setHover] = useState<number | null>(null);
  return (
    <ChartFrame title={title} subtitle={subtitle} labels={labels} series={[{ name: title ?? "value", data }]} unit={unit}>
      <div className="viz-heat" role="group" aria-label={title} onPointerLeave={() => setHover(null)}>
        {data.map((v, i) => (
          <span key={i} className="viz-heat-cell" data-on={hover === i || undefined} onPointerEnter={() => setHover(i)}
            style={{ background: v ? `color-mix(in oklab, var(--accent) ${Math.round(18 + (v / top) * 82)}%, var(--surface-2))` : "var(--surface-2)" }}
            title={`${labels[i]}: ${fmt(v, unit)}`} />
        ))}
      </div>
      <div className="viz-heat-axis" aria-hidden="true"><span>{labels[0]}</span><span>{hover != null ? `${labels[hover]} · ${fmt(data[hover], unit)}` : ""}</span><span>{labels[labels.length - 1]}</span></div>
    </ChartFrame>
  );
}
