// AgentSession: a whole agent session in one block (the main panel of a Claude-Code-style app).
// It's the conversation with one agent: the lead, a project's manager, a thread, or a new thread
// that starts with the first message. It draws the library's Conversation (conversation.tsx) in
// the density that suits the agent (the lead byline, a project's channel, a thread's bubbles)
// unless told otherwise. The terminal (rux tui-next) draws the same block.

import { useRef, useState } from "react";
import { createThread, useProjects, useThreads, type Thread } from "../app/api";
import { Empty, Row, Spinner } from "../ds/components";
import { LeadChat, leadOf } from "./history";
import { Conversation, useConvSlots } from "./conversation";
import type { BlockEvents } from "../render/itemEvents";
import { Composer, ConversationHeaderView } from "./conversationParts";
import type { ComposerVariant, Density, HeaderVariant } from "./conversationModel";

/** What the agent is told about answering with widgets, from the block's `widgets` prop. */
export function widgetsBrief(widgets: boolean | string | undefined): string {
  if (!widgets) return "";
  const which = typeof widgets === "string" && widgets.trim() ? ` Use these blocks: ${widgets.trim()}.` : " Use the blocks from `rux workspace --catalog`.";
  return `(This conversation is shown in a rux AgentSession that draws widgets. Besides text, you may answer with json-render specs in a fenced \`\`\`json-render block ({"root", "elements"}); they draw inline in the conversation.${which} A button's press comes back to you as a message.)`;
}

/** The density an agent's session takes when the block doesn't say: the lead's byline, a
 *  project's channel, a thread's bubbles. */
export function sessionDensity(agent: string): Density {
  if (agent === "lead") return "byline";
  if (agent.startsWith("project/")) return "channel";
  return "bubbles";
}

/** The manager thread of a project, matched by the project's id or name. */
function managerOf(threads: Thread[] | undefined, project: string, projects: { id: string; name: string }[] | undefined): Thread | undefined {
  const ids = new Set([project, ...(projects ?? []).filter((p) => p.name === project || p.id === project).map((p) => p.id)]);
  return (threads ?? []).filter((t) => t.kind === "manager" && t.status !== "destroyed" && t.project && ids.has(t.project))
    .sort((a, b) => Date.parse(b.updated ?? "0") - Date.parse(a.updated ?? "0"))[0];
}

export type AgentSessionProps = {
  agent: string; prompt?: string; model?: string; project?: string; widgets?: boolean | string;
  density?: Density; header?: HeaderVariant | "auto" | "none"; composer?: ComposerVariant | "auto" | "none"; showTools?: boolean;
  /** The element's events, for the per-row ones the conversation's messages fire. */
  events?: BlockEvents;
};

export function AgentSession({ agent, prompt, model, project, widgets, density, header = "auto", composer = "auto", showTools = true, events }: AgentSessionProps) {
  const threads = useThreads();
  const projects = useProjects();
  const [started, setStarted] = useState<string>();
  // The widgets brief goes with the first message this block sends.
  const briefed = useRef(false);
  const brief = widgetsBrief(widgets);
  const beforeSend = brief ? (text: string) => { if (briefed.current) return text; briefed.current = true; return `${text}\n\n${brief}`; } : undefined;
  const d = density ?? sessionDensity(agent);

  if (agent === "new" && !started) return <NewSession prompt={prompt} model={model} project={project} brief={brief} composer={composer} onStarted={(id) => { briefed.current = true; setStarted(id); }} />;
  let id = started;
  if (!id && agent.startsWith("thread/")) id = agent.slice("thread/".length);
  if (!id && (agent === "lead" || agent.startsWith("project/"))) {
    if (threads.error && !threads.data) return <Empty>Couldn't load threads: {threads.error}</Empty>;
    if (!threads.data) return <Row justify="center" style={{ padding: 24 }}><Spinner label="Finding the agent" /></Row>;
    if (agent === "lead") {
      const lead = leadOf(threads.data);
      if (!lead) return <LeadChat density={d} header={header} composer={composer} showTools={showTools} events={events} />; // it starts today's lead with the first message
      id = lead.id;
    } else {
      const name = agent.slice("project/".length);
      const m = managerOf(threads.data, name, projects.data);
      if (!m) return <Empty>The project “{name}” has no manager running yet.</Empty>;
      id = m.id;
    }
  }
  if (!id) return <Empty>Not an agent: “{agent}”. Use lead, project/NAME, thread/ID or new.</Empty>;
  return <Conversation threadId={id} density={d} header={header} composer={composer} showTools={showTools} beforeSend={beforeSend} events={events} />;
}

/** The composer of a session that doesn't exist yet: the first message starts the thread. The
 *  workspace's header, empty (the body), composer and footer slots replace its parts. */
function NewSession({ prompt, model, project, brief, composer, onStarted }: {
  prompt?: string; model?: string; project?: string; brief: string; composer: ComposerVariant | "auto" | "none"; onStarted: (id: string) => void;
}) {
  const go = async (t: string) => {
    const r = await createThread({ prompt: brief ? `${t}\n\n${brief}` : t, project: project || undefined, model: model || undefined, title: t.split("\n")[0].slice(0, 80) });
    if (!r.id) throw new Error("The thread didn't start.");
    onStarted(r.id);
  };
  const cv = composer === "auto" || composer === "none" ? "panel" : composer;
  const S = useConvSlots();
  return (
    <div className="conv" data-density="byline">
      {S.header !== undefined ? S.header : <ConversationHeaderView variant="inspector" title="New session" status="provisioning" meta={[project, model].filter(Boolean).join(" · ") || "a new thread"} />}
      <div className="conv-log ds-scroll">
        <div className="conv-col">
          {S.empty !== undefined ? S.empty : <p className="conv-lead-text">Your first message starts a new agent{project ? ` in ${project}` : ""}{model ? ` on ${model}` : ""}. Describe the work; it gets its own guest and branch.</p>}
        </div>
      </div>
      <div className="conv-foot" data-variant={cv}>{S.composer !== undefined ? S.composer : <Composer variant={cv} initial={prompt} placeholder="Describe the task…" label="What should the agent do?" onSend={go} autoFocus />}{S.footer}</div>
    </div>
  );
}
