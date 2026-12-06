// Reaching other agents from a conversation: the `rux ui` component Agents (a live roster of the
// lead's threads and their sub-agents) and the drill context that AgentLink and Agents press into.
//
// Inside the lead chat (shell/LeadCorner.tsx) a DrillProvider is above the conversation: pressing
// an agent opens its conversation right there, on a stack with a way back. Anywhere else (a
// workspace's Conversation) there's no provider, and pressing selects the thread as before, so the
// workspace's panels follow it. The roster's rules are pure (agentsModel.ts).

import "./agents.css";
import { createContext, useContext, useMemo, type ReactNode } from "react";
import { useProjects, useThreads, ago } from "../app/api";
import { uiState } from "../app/store";
import { StatusShape } from "../ds/signals";
import { STATUS_LOOK } from "../ds/signalsModel";
import { agentsRoster, type AgentsProps } from "./agentsModel";
import type { ListThread } from "./navModel";

/** Open agent thread `id` (title: what its crumb says until the threads list knows it). */
export type Drill = (id: string, title?: string) => void;
const DrillContext = createContext<Drill | null>(null);

/** Presses on agents below open them in place (the lead chat's drill stack). */
export function DrillProvider({ drill, children }: { drill: Drill; children: ReactNode }) {
  return <DrillContext.Provider value={drill}>{children}</DrillContext.Provider>;
}

/** How a press on an agent opens it here: in place under a DrillProvider, else by selecting it. */
export function useOpenAgent(): Drill {
  const drill = useContext(DrillContext);
  return drill ?? ((id) => uiState.set("/selection/thread", id));
}

/** The Agents component: the roster, each row an agent with its status and what it's doing. */
export function AgentsRoster({ p }: { p: AgentsProps & { title?: unknown } }) {
  const threads = useThreads().data as ListThread[] | undefined;
  const projects = useProjects().data;
  const names = useMemo(() => Object.fromEntries((projects ?? []).map((x) => [x.id, x.name || x.id])), [projects]);
  const rows = useMemo(() => agentsRoster(threads ?? [], p, names), [threads, names, p.project, p.thread, p.status, p.max]); // eslint-disable-line react-hooks/exhaustive-deps
  const open = useOpenAgent();
  const title = typeof p.title === "string" && p.title ? p.title : "";
  if (!threads) return <div className="tui-agents" aria-busy="true"><p className="tui-agents-empty">Loading agents…</p></div>;
  return (
    <div className="tui-agents" role="group" aria-label={title || "Agents"}>
      {title && <div className="tui-agents-h">{title}</div>}
      {rows.length ? (
        <ul>
          {rows.map((r) => (
            <li key={r.id} data-depth={r.depth || undefined}>
              <button type="button" className="tui-agent" onClick={() => open(r.id, r.title)}
                aria-label={`${r.title}, ${STATUS_LOOK[r.status].label.toLowerCase()}${r.doing ? `: ${r.doing}` : ""}. Open its conversation`}>
                <StatusShape status={r.status} size={12} />
                <span className="t">
                  <span className="title">{r.title}{r.level === "subagent" && <span className="kind"> · sub-agent</span>}</span>
                  {r.doing && <span className="doing">{r.doing}</span>}
                </span>
                <span className="meta">{[r.project, ago(r.updated)].filter(Boolean).join(" · ")}</span>
                <span className="go" aria-hidden="true">›</span>
              </button>
            </li>
          ))}
        </ul>
      ) : <p className="tui-agents-empty">No agents here right now.</p>}
    </div>
  );
}
