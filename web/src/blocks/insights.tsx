// Insight blocks: charts of what the agents and hosts are doing, from the server's sampled
// history (/api/next/metrics) and live samples taken in this browser.

import { useMemo } from "react";
import { useLive, useMetrics, useThreads } from "../app/api";
import { BarChart, HeatStrip, LineChart, RankBars, Ring, Sparkline, type Series } from "../ds/charts";
import { Empty, Row, Spinner, Stack } from "../ds/components";
import { Ticker } from "../ds/motion";

function Loading() { return <Row justify="center" style={{ padding: 24 }}><Spinner label="Loading chart" /></Row>; }

export function ActivityChart({ range = "14d", kind = "bar" }: { range?: "14d" | "24h"; kind?: "bar" | "area" | "heat" }) {
  const { data, error } = useMetrics();
  if (error) return <Empty>Couldn't load activity: {error}</Empty>;
  if (!data) return <Loading />;
  const pts = range === "24h" ? data.hours : data.days;
  const labels = pts.map((p) => p.label);
  const series: Series[] = [{ name: "Agent turns", data: pts.map((p) => p.turns) }];
  const total = series[0].data.reduce((a, b) => a + b, 0);
  const title = range === "24h" ? "Turns, last 24 hours" : "Turns per day";
  const subtitle = `${total} turns ${range === "24h" ? "today and overnight" : "in two weeks"}`;
  return (
    <Stack padding={3} gap={2} grow scroll>
      {kind === "heat" ? <HeatStrip labels={labels} data={series[0].data} title={title} subtitle={subtitle} />
        : kind === "area" ? <LineChart labels={labels} series={series} area title={title} subtitle={subtitle} />
        : <BarChart labels={labels} series={series} title={title} subtitle={subtitle} highlightLast />}
    </Stack>
  );
}

export function ProjectActivity() {
  const { data, error } = useMetrics();
  if (error) return <Empty>Couldn't load activity: {error}</Empty>;
  if (!data) return <Loading />;
  return (
    <Stack padding={3} gap={2} grow scroll>
      <RankBars title="Turns by project" subtitle="all time" items={data.projects.map((p) => ({ label: p.project.replace(/^jhuggett-|^[^/]+\//, ""), value: p.turns }))} />
    </Stack>
  );
}

export function HostCharts({ host }: { host?: string | null }) {
  const { data, error } = useMetrics();
  if (error) return <Empty>Couldn't load host history: {error}</Empty>;
  if (!data) return <Loading />;
  const hs = (host ? data.hosts.filter((h) => h.host === host) : data.hosts);
  if (!hs.length) return <Empty>No host history yet. Samples arrive every 30 seconds.</Empty>;
  return (
    <Stack padding={3} gap={4} grow scroll>
      {hs.map((h) => (
        <Stack key={h.host} gap={3}>
          <LineChart title={`${h.host}: load and memory`} subtitle={h.samples < 4 ? "filling in as samples arrive" : "last 6 hours"} labels={h.labels} unit="%" max={100} area
            series={[{ name: "CPU load", data: h.load }, { name: "Memory", data: h.mem }]} />
          <LineChart title="Guests running" subtitle="last 6 hours" labels={h.labels} series={[{ name: "Guests", data: h.guests }]} height={110} area />
        </Stack>
      ))}
    </Stack>
  );
}

export function SubscriptionUsage() {
  const { data, error } = useMetrics();
  if (error) return <Empty>Couldn't load usage: {error}</Empty>;
  if (!data) return <Loading />;
  const ws = data.usage.windows;
  if (!ws.length) return (
    <Stack padding={3} gap={2}>
      <div className="callout" data-tone="info" role="note">
        <strong>Subscription limits aren't available</strong>
        <p className="md-p ds-text" data-size="sm">{/403|scope/i.test(data.usage.note ?? "") ? "The Claude token rux uses can run models but isn't allowed to read usage. A token from claude login (with the user:profile scope) can." : data.usage.note || "API keys have no subscription limits."}</p>
      </div>
    </Stack>
  );
  const label = (n: string) => ({ five_hour: "5-hour window", seven_day: "This week", seven_day_opus: "Opus this week", seven_day_sonnet: "Sonnet this week" } as Record<string, string>)[n] ?? n.replace(/_/g, " ");
  const until = (iso: string) => { const ms = Date.parse(iso) - Date.now(); if (!(ms > 0)) return ""; const h = Math.round(ms / 3600000); return h >= 24 ? `resets in ${Math.round(h / 24)}d` : `resets in ${h}h`; };
  return (
    <Stack padding={3} gap={3} grow scroll>
      <div className="ring-row">{ws.map((w) => <Ring key={w.name} value={w.pct} label={label(w.name)} sub={until(w.resets)} />)}</div>
    </Stack>
  );
}

/** Stat tiles with live sparklines: the room's pulse. */
export function Pulse() {
  const live = useLive();
  const threads = useThreads().data ?? [];
  const spend = useMemo(() => threads.reduce((a, t) => a + (t.cost ?? 0), 0), [threads]);
  const last = live[live.length - 1];
  const tiles: { label: string; value: number; data: number[]; fmt?: (n: number) => string }[] = [
    { label: "Agents working", value: last?.working ?? 0, data: live.map((p) => p.working) },
    { label: "Waiting for you", value: last?.waiting ?? 0, data: live.map((p) => p.waiting) },
    { label: "Host load", value: last?.load ?? 0, data: live.map((p) => p.load), fmt: (n) => n.toFixed(1) },
    { label: "Guests running", value: last?.guests ?? 0, data: live.map((p) => p.guests) },
  ];
  return (
    <Stack padding={3} gap={3} grow scroll>
      <div className="pulse-grid">
        {tiles.map((t) => (
          <div key={t.label} className="pulse-tile" role="group" aria-label={`${t.label}: ${t.fmt ? t.fmt(t.value) : t.value}`}>
            <div className="pulse-label">{t.label}</div>
            <div className="pulse-value"><Ticker value={t.value} format={t.fmt} /></div>
            {t.data.length >= 3 ? <Sparkline data={t.data} /> : <div className="pulse-wait" aria-hidden="true">gathering…</div>}
          </div>
        ))}
      </div>
      <div className="pulse-foot">Live since you opened rux · {live.length} samples · ${spend.toFixed(2)} spent across threads</div>
    </Stack>
  );
}

/** A chart from data the agent (or state) provides. */
export function ChartBlock({ kind = "line", title, subtitle, labels, series, unit, height }: {
  kind?: "line" | "area" | "bar" | "rank" | "heat"; title?: string; subtitle?: string; labels: string[]; series: Series[]; unit?: string; height?: number;
}) {
  if (!labels?.length || !series?.length) return <Empty>No data for this chart.</Empty>;
  const body = kind === "bar" ? <BarChart labels={labels} series={series.slice(0, 1)} unit={unit} title={title} subtitle={subtitle} height={height} />
    : kind === "rank" ? <RankBars items={labels.map((l, i) => ({ label: l, value: series[0].data[i] ?? 0 }))} unit={unit} title={title} subtitle={subtitle} />
    : kind === "heat" ? <HeatStrip labels={labels} data={series[0].data} unit={unit} title={title} subtitle={subtitle} />
    : <LineChart labels={labels} series={series.slice(0, 8)} unit={unit} area={kind === "area"} title={title} subtitle={subtitle} height={height} />;
  return <div className="chart-block">{body}</div>;
}
