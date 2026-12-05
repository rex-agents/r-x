// AgentSession: a whole agent session in one block (the main panel of a Claude-Code-style app).
// It's the conversation with one agent: the lead, a project's manager, a thread, or a new thread
// that starts with the first message. The terminal (rux tui-next) draws the same block.

import { useRef, useState } from "react";
import { createThread, useProjects, useThreads, type Thread } from "../app/api";
import { Button, Empty, Heading, Row, Spinner, Stack, TextBlock, TextField } from "../ds/components";
import { Icon } from "../ds/icons";
import { LeadChat, leadOf } from "./history";
import { Chat } from "./threads";

/** What the agent is told about answering with widgets, from the block's `widgets` prop. */
export function widgetsBrief(widgets: boolean | string | undefined): string {
  if (!widgets) return "";
  const which = typeof widgets === "string" && widgets.trim() ? ` Use these blocks: ${widgets.trim()}.` : " Use the blocks from `rux workspace --catalog`.";
  return `(This conversation is shown in a rux AgentSession that draws widgets. Besides text, you may answer with json-render specs in a fenced \`\`\`json-render block ({"root", "elements"}); they draw inline in the conversation.${which} A button's press comes back to you as a message.)`;
}

/** The manager thread of a project, matched by the project's id or name. */
function managerOf(threads: Thread[] | undefined, project: string, projects: { id: string; name: string }[] | undefined): Thread | undefined {
  const ids = new Set([project, ...(projects ?? []).filter((p) => p.name === project || p.id === project).map((p) => p.id)]);
  return (threads ?? []).filter((t) => t.kind === "manager" && t.status !== "destroyed" && t.project && ids.has(t.project))
    .sort((a, b) => Date.parse(b.updated ?? "0") - Date.parse(a.updated ?? "0"))[0];
}

export function AgentSession({ agent, prompt, model, project, widgets }: { agent: string; prompt?: string; model?: string; project?: string; widgets?: boolean | string }) {
  const threads = useThreads();
  const projects = useProjects();
  const [started, setStarted] = useState<string>();
  // The widgets brief goes with the first message this block sends.
  const briefed = useRef(false);
  const brief = widgetsBrief(widgets);
  const beforeSend = brief ? (text: string) => { if (briefed.current) return text; briefed.current = true; return `${text}\n\n${brief}`; } : undefined;

  if (agent === "new" && !started) return <NewSession prompt={prompt} model={model} project={project} brief={brief} onStarted={(id) => { briefed.current = true; setStarted(id); }} />;
  let id = started;
  if (!id && agent.startsWith("thread/")) id = agent.slice("thread/".length);
  if (!id && (agent === "lead" || agent.startsWith("project/"))) {
    if (threads.error && !threads.data) return <Empty>Couldn't load threads: {threads.error}</Empty>;
    if (!threads.data) return <Row justify="center" style={{ padding: 24 }}><Spinner label="Finding the agent" /></Row>;
    if (agent === "lead") {
      const lead = leadOf(threads.data);
      if (!lead) return <LeadChat />; // it starts today's lead with the first message
      id = lead.id;
    } else {
      const name = agent.slice("project/".length);
      const m = managerOf(threads.data, name, projects.data);
      if (!m) return <Empty>The project “{name}” has no manager running yet.</Empty>;
      id = m.id;
    }
  }
  if (!id) return <Empty>Not an agent: “{agent}”. Use lead, project/NAME, thread/ID or new.</Empty>;
  return <Chat threadId={id} beforeSend={beforeSend} />;
}

/** The composer of a session that doesn't exist yet: the first message starts the thread. */
function NewSession({ prompt, model, project, brief, onStarted }: { prompt?: string; model?: string; project?: string; brief: string; onStarted: (id: string) => void }) {
  const [text, setText] = useState(prompt ?? "");
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<string>();
  const go = async () => {
    const t = text.trim();
    if (!t || busy) return;
    setBusy(true); setErr(undefined);
    try {
      const r = await createThread({ prompt: brief ? `${t}\n\n${brief}` : t, project: project || undefined, model: model || undefined, title: t.split("\n")[0].slice(0, 80) });
      if (!r.id) throw new Error("The thread didn't start.");
      onStarted(r.id);
    } catch (e) { setErr((e as Error).message); setBusy(false); }
  };
  return (
    <Stack padding={4} gap={3} grow scroll>
      <Row gap={2}><Icon name="sparkle" width={20} height={20} /><Heading level={2}>New session</Heading></Row>
      <TextBlock tone="muted">Your first message starts a new agent{project ? ` in ${project}` : ""}{model ? ` on ${model}` : ""}.</TextBlock>
      <form onSubmit={(e) => { e.preventDefault(); go(); }}>
        <Stack gap={2}>
          <TextField label="What should the agent do?" multiline value={text} onChange={setText} onSubmit={go} placeholder="Describe the task…" errorMessage={err} />
          <Row justify="between">
            <span role="status" aria-live="polite">{busy ? <Row gap={2}><Spinner label="" /><span>Starting…</span></Row> : null}</span>
            <Button type="submit" variant="primary" icon="send" isDisabled={!text.trim() || busy}>Start</Button>
          </Row>
        </Stack>
      </form>
    </Stack>
  );
}
