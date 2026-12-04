// Operations blocks: the fleet at a glance, the host and its guests, spend, and projects.
import { useMemo } from "react";
import { bytes, money, statusLabel, threadTone, useOverview, useProjects, useThreads } from "../app/api";
import { Badge, Card, Empty, Grid, Heading, List, Meter, Metric, Row, Spinner, Stack, TextBlock } from "../ds/components";
import { useSelectedThread } from "./threads";

export function Fleet({ title }: { title?: string | null }) {
  const { data } = useThreads();
  const counts = useMemo(() => {
    const c = { working: 0, waiting: 0, asleep: 0, failed: 0 };
    for (const t of data ?? []) {
      if (t.archived || t.status === "destroyed") continue;
      if (t.status === "running" || t.status === "working") c.working++;
      else if (t.status === "idle" && t.connected) c.waiting++;
      else if (t.status === "asleep" || t.status === "sleeping") c.asleep++;
      else if (t.status === "failed" || t.status === "lost") c.failed++;
    }
    return c;
  }, [data]);
  const [, setSel] = useSelectedThread();
  const live = (data ?? []).filter((t) => !t.archived && (t.status === "running" || (t.status === "idle" && t.connected)));
  return (
    <Stack gap={3} padding={3} scroll grow>
      {title && <Heading level={3}>{title}</Heading>}
      <Grid minWidth={110} gap={3}>
        <Metric label="Working" value={counts.working} />
        <Metric label="Waiting for you" value={counts.waiting} />
        <Metric label="Asleep" value={counts.asleep} />
        <Metric label="Failed" value={counts.failed} tone={counts.failed ? "danger" : undefined} />
      </Grid>
      {live.length > 0 && (
        <List label="Live threads" onAction={setSel} items={live.map((t) => ({
          id: t.id, textValue: t.title, primary: t.title,
          trailing: <Badge tone={threadTone(t)} dot pulse={t.status === "running"}>{statusLabel(t)}</Badge>,
        }))} />
      )}
    </Stack>
  );
}

export function HostMonitor({ showGuests = true }: { showGuests?: boolean }) {
  const { data, error } = useOverview();
  if (error) return <Empty>Couldn't reach the host: {error}</Empty>;
  if (!data) return <Row justify="center" style={{ padding: 24 }}><Spinner label="Loading host" /></Row>;
  const load = data.host.load?.[0] ?? 0;
  const loadPct = Math.min(100, (load / Math.max(1, data.host.cpus)) * 100);
  const running = data.guests.filter((g) => g.phase === "running");
  return (
    <Stack gap={3} padding={3} scroll grow>
      <Row justify="between"><Heading level={3}>{data.host.name}</Heading><Badge>{data.host.cpus} CPUs · {bytes(data.host.mem_bytes)}</Badge></Row>
      <Meter label={`Load ${load.toFixed(1)}`} value={loadPct} showValue={false} tone={loadPct > 90 ? "danger" : loadPct > 70 ? "warning" : "default"} />
      <Row gap={3}><Metric label="Guests running" value={running.length} /><Metric label="Guests total" value={data.guests.length} /></Row>
      {showGuests && (
        <List label="Guests" items={data.guests.map((g) => ({
          id: g.name, textValue: g.thread_title ?? g.name,
          primary: g.thread_title ?? g.name,
          secondary: `${g.name}${g.phase === "running" ? ` · ${Math.round(g.cpu)}% CPU · ${bytes(g.mem_bytes)}` : ""}`,
          trailing: <Badge tone={g.phase === "running" ? (g.streaming ? "accent" : "success") : "default"} dot pulse={g.streaming}>{g.phase}</Badge>,
        }))} />
      )}
    </Stack>
  );
}

export function Usage() {
  const { data } = useThreads();
  const { total, top, today } = useMemo(() => {
    const ts = (data ?? []).filter((t) => t.cost);
    const start = new Date(); start.setHours(0, 0, 0, 0);
    return {
      total: ts.reduce((a, t) => a + (t.cost ?? 0), 0),
      today: ts.filter((t) => Date.parse(t.updated ?? "") >= start.getTime()).reduce((a, t) => a + (t.cost ?? 0), 0),
      top: [...ts].sort((a, b) => (b.cost ?? 0) - (a.cost ?? 0)).slice(0, 6),
    };
  }, [data]);
  const max = top[0]?.cost ?? 1;
  return (
    <Stack gap={3} padding={3} scroll grow>
      <Row gap={5}><Metric label="All threads" value={money(total)} /><Metric label="Active today" value={money(today)} /></Row>
      <Stack gap={2}>
        {top.map((t) => <Meter key={t.id} label={t.title} value={t.cost ?? 0} max={max} showValue={false} />)}
      </Stack>
      <TextBlock size="sm" tone="muted">API-equivalent spend reported by each thread's agent.</TextBlock>
    </Stack>
  );
}

export function Projects() {
  const { data, loading } = useProjects();
  const threads = useThreads().data ?? [];
  if (loading && !data) return <Row justify="center" style={{ padding: 24 }}><Spinner /></Row>;
  return (
    <Stack gap={3} padding={3} scroll grow>
      {(data ?? []).length === 0 && <Empty>No projects yet.</Empty>}
      {(data ?? []).map((p) => {
        const ts = threads.filter((t) => t.project === p.id && !t.archived);
        return (
          <Card key={p.id} variant="flat" title={p.name}>
            <Stack gap={1.5}>
              <Row justify="between"><Heading level={4}>{p.name}</Heading><Badge>{ts.length} threads</Badge></Row>
              {p.repo && <TextBlock size="sm" tone="muted" mono>{p.repo.replace(/^https:\/\/github.com\//, "")}</TextBlock>}
            </Stack>
          </Card>
        );
      })}
    </Stack>
  );
}
