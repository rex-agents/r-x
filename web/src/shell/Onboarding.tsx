// First run: connect an agent, then describe the setup you want (or pick a suggestion, or a
// starter if you'd rather not use an agent). The agent composes theme and workspaces from the
// catalog; the result applies live and can be undone.

import { useEffect, useState } from "react";
import { listAgents, type ComposeAgent } from "../app/api";
import { runAgent, useAgentRun } from "../app/agentRun";
import { applySetup, setApp, useApp } from "../app/store";
import { Badge, Button, Card, Eyebrow, Heading, Row, Spinner, Stack, TextBlock, TextField } from "../ds/components";
import { Icon } from "../ds/icons";
import { STARTERS, SUGGESTIONS } from "./setup";

function Elapsed({ since }: { since?: number }) {
  const [, tick] = useState(0);
  useEffect(() => { const t = setInterval(() => tick((x) => x + 1), 1000); return () => clearInterval(t); }, []);
  if (!since) return null;
  return <span className="ds-help">{Math.floor((Date.now() - since) / 1000)}s</span>;
}

export function Onboarding({ onDone }: { onDone?: () => void }) {
  const agent = useApp((s) => s.agent);
  const [agents, setAgents] = useState<ComposeAgent[] | null>(null);
  const [agentErr, setAgentErr] = useState<string>();
  const [step, setStep] = useState<"connect" | "describe">(agent ? "describe" : "connect");
  const [prompt, setPrompt] = useState("");
  const run = useAgentRun();
  const busy = run.status === "composing" || run.status === "repairing";

  useEffect(() => { listAgents().then(setAgents).catch((e) => setAgentErr((e as Error).message)); }, []);

  const go = async (text: string) => {
    if (!text.trim() || busy) return;
    setPrompt(text);
    const ok = await runAgent(text.trim(), { fresh: true });
    if (ok) onDone?.();
  };

  return (
    <main className="onboarding" id="main">
      <div className="onboarding-inner">
        <Stack gap={1.5}>
          <Row gap={2}><span className="logo" aria-hidden="true">rux</span><Badge tone="accent">next</Badge></Row>
          <Heading level={1}>Build the workspace you want</Heading>
          <TextBlock tone="muted" size="lg">Connect an agent, describe your ideal setup, and it assembles your interface from rux's blocks: layout, panels, theme, fonts, all of it. Change anything later by asking.</TextBlock>
        </Stack>

        <ol className="steps" aria-label="Setup steps">
          <li data-active={step === "connect" || undefined} data-done={!!agent || undefined}><span>1</span>Connect an agent</li>
          <li data-active={step === "describe" || undefined}><span>2</span>Describe your setup</li>
        </ol>

        {step === "connect" && (
          <section aria-labelledby="connect-h">
            <Stack gap={3}>
              <Heading level={2} id="connect-h">Which agent should design it?</Heading>
              {agentErr && <TextBlock tone="danger">Couldn't ask the server for agents: {agentErr}</TextBlock>}
              {!agents && !agentErr && <Row gap={2}><Spinner label="Looking for agents" /><TextBlock tone="muted">Looking for agents on this machine…</TextBlock></Row>}
              <div className="agent-grid" role="list">
                {(agents ?? []).map((a) => (
                  <div role="listitem" key={a.id}>
                    <Card variant={agent === a.id ? "accent" : "raised"} title={a.name}>
                      <Stack gap={2}>
                        <Row justify="between"><Heading level={3}>{a.name}</Heading>{a.available ? <Badge tone="success" dot>installed</Badge> : <Badge>not installed</Badge>}</Row>
                        <TextBlock size="sm" tone="muted">{a.available ? "Runs on this machine with no tools: it only writes the interface." : `Install the ${a.id} CLI on this machine to use it.`}</TextBlock>
                        <Button variant={agent === a.id ? "primary" : "default"} isDisabled={!a.available} icon={agent === a.id ? "check" : undefined}
                          onPress={() => { setApp({ agent: a.id }); setStep("describe"); }}>{agent === a.id ? "Connected" : "Connect"}</Button>
                      </Stack>
                    </Card>
                  </div>
                ))}
              </div>
              <Stack gap={2}>
                <Eyebrow>Or skip the agent and start from a ready-made setup</Eyebrow>
                <Row gap={2}>
                  {STARTERS.map((s) => <Button key={s.id} onPress={() => { applySetup(s.setup, s.name); onDone?.(); }}>{s.name}</Button>)}
                </Row>
              </Stack>
            </Stack>
          </section>
        )}

        {step === "describe" && (
          <section aria-labelledby="describe-h">
            <Stack gap={3}>
              <Row justify="between"><Heading level={2} id="describe-h">Describe your setup</Heading><Button size="sm" variant="ghost" onPress={() => setStep("connect")}>Change agent</Button></Row>
              <form onSubmit={(e) => { e.preventDefault(); go(prompt); }}>
                <Stack gap={2.5}>
                  <TextField label="What should your workspace be like?" multiline autoFocus value={prompt} onChange={setPrompt} onSubmit={() => go(prompt)}
                    placeholder="e.g. A dark, dense command center for babysitting five agents at once, with big spend numbers…"
                    description="Mention the mood, what you'll do most, devices, and anything about readability." />
                  <Row justify="between">
                    <span role="status" aria-live="polite">
                      {busy && <Row gap={2}><Spinner label="" /><span>{run.status === "repairing" ? "Tidying up its answer…" : `${agent === "codex" ? "Codex" : "Claude"} is composing your workspace…`}</span><Elapsed since={run.startedAt} /></Row>}
                      {run.status === "error" && <span className="ds-error">{run.error}</span>}
                    </span>
                    <Button type="submit" variant="primary" icon="sparkle" isDisabled={!prompt.trim() || busy}>Compose</Button>
                  </Row>
                </Stack>
              </form>
              {busy && <div className="assembling" aria-hidden="true"><span /><span /><span /><span /></div>}
              <Stack gap={2}>
                <Eyebrow>Suggestions</Eyebrow>
                <div className="suggestions">
                  {SUGGESTIONS.map((s) => (
                    <button key={s} type="button" className="suggestion" disabled={busy} onClick={() => go(s)}>
                      <Icon name="sparkle" /><span>{s}</span>
                    </button>
                  ))}
                </div>
              </Stack>
            </Stack>
          </section>
        )}
      </div>
    </main>
  );
}
