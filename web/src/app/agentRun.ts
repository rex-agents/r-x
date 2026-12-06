// One UI-agent run at a time, shared by every place that can start one (the setup screen, the
// command bar, AskUI blocks), so they all show the same progress and result.
//
// The composer runs on the authority (the design conversation API, docs/rux/tui-next.md): the
// server writes the prompt, asks the agent, repairs the answer, applies it within its scope and
// commits it as a new version. The browser sends the request, polls the conversation, and then
// fetches the workspace. Follow-ups go to the same conversation until newConversation().
import { useSyncExternalStore } from "react";
import type { ScopeChoice } from "../shell/compose";
import { getDesign, startDesign, type DesignTurn } from "./api";
import { getDevice } from "./device";
import { getApp, syncNow } from "./store";
import { beginLocalBuild, newWorkspaceName, wantsNewWorkspace } from "../shell/building";

export type AgentRun = {
  status: "idle" | "composing" | "repairing" | "done" | "error";
  prompt?: string; error?: string; problems: string[]; summary?: string; startedAt?: number;
  scope?: "workspace" | "all" | "bar"; // what the last change applied to
  choice?: ScopeChoice; // what the person asked for, for Retry
  conversation?: string; // the design conversation follow-ups go to
  turns: number; // requests in that conversation so far
};

const KEY = "rux.next.design";
let run: AgentRun = { status: "idle", problems: [], turns: 0, conversation: (() => { try { return localStorage.getItem(KEY) || undefined; } catch { return undefined; } })() };
const subs = new Set<() => void>();
const set = (r: Partial<AgentRun>) => {
  run = { ...run, ...r };
  if ("conversation" in r) { try { if (r.conversation) localStorage.setItem(KEY, r.conversation); else localStorage.removeItem(KEY); } catch { /* private mode */ } }
  subs.forEach((f) => f());
};

export const useAgentRun = () => useSyncExternalStore((f) => { subs.add(f); return () => subs.delete(f); }, () => run);
export const agentBusy = () => run.status === "composing" || run.status === "repairing";

/** Start a new design conversation: the next request doesn't carry the earlier ones. */
export function newConversation() {
  if (agentBusy()) return;
  set({ conversation: undefined, turns: 0, status: "idle", error: undefined, problems: [], summary: undefined });
}

/** The words the server reads: the request, plus a chosen scope or "from scratch" as an instruction. */
function withScope(prompt: string, fresh: boolean, scope: ScopeChoice): string {
  if (fresh) return `Design my whole interface from scratch (scope "all"), replacing what's there.\n\n${prompt}`;
  if (scope === "workspace") return `(Scope chosen: "workspace": change only the workspace I'm looking at.)\n\n${prompt}`;
  if (scope === "all") return `(Scope chosen: "all": you may change every workspace and the app theme.)\n\n${prompt}`;
  if (scope === "bar") return `(Scope chosen: "bar": change only the top bar's theme; "workspaces": [].)\n\n${prompt}`;
  return prompt;
}

const sleep = (ms: number) => new Promise((r) => setTimeout(r, ms));

/**
 * Ask the connected agent for an interface. With `fresh`, it designs everything from scratch;
 * otherwise the change applies to the workspace on screen unless the person asked for more
 * (in words, or with `scope`). Resolves to whether a new version was made.
 */
export async function runAgent(prompt: string, opts: { fresh?: boolean; scope?: ScopeChoice; newWorkspace?: boolean | string } = {}): Promise<boolean> {
  const agent = getApp().agent;
  if (!agent) { set({ status: "error", error: "No agent is connected. Connect one in setup first.", prompt }); return false; }
  if (agentBusy()) return false;
  set({ status: "composing", prompt, choice: opts.scope, error: undefined, problems: [], summary: undefined, startedAt: Date.now() });
  // A new workspace: the screen goes to it now and shows its skeleton until the answer lands
  // (shell/building.ts). Not on the first run, where the setup screen shows the progress.
  const named = typeof opts.newWorkspace === "string" ? opts.newWorkspace : undefined;
  const building = !opts.fresh && getApp().workspaces.length > 0 && (opts.newWorkspace || wantsNewWorkspace(prompt))
    ? beginLocalBuild(named ?? newWorkspaceName(prompt) ?? "New workspace") : undefined;
  try {
    await syncNow(); // the server applies onto its copy: send any local change first
    const app = getApp();
    const fresh = !!opts.fresh || !app.workspaces.length;
    const active = app.workspaces.find((w) => w.id === app.active) ?? app.workspaces[0];
    const req = { prompt: withScope(prompt, fresh && app.workspaces.length > 0, opts.scope ?? "auto"), workspace: fresh ? undefined : active?.id, agent, client: { kind: "web" as const, device: getDevice().device } };
    let id: string;
    try {
      id = await startDesign({ ...req, conversation: fresh ? undefined : run.conversation });
    } catch (e) {
      if (!run.conversation || !/no conversation/i.test((e as Error).message)) throw e;
      id = await startDesign(req); // it was pruned on the server: start a new one
    }
    set({ conversation: id });
    let turn: DesignTurn | undefined;
    for (let wait = 700; ; wait = Math.min(wait * 1.3, 2500)) {
      await sleep(wait);
      const c = await getDesign(id);
      if (c.status === "idle") {
        turn = [...c.turns].reverse().find((t) => t.role === "agent");
        set({ turns: c.turns.filter((t) => t.role === "user").length });
        break;
      }
      set({ status: c.phase === "repairing" ? "repairing" : "composing" });
    }
    if (!turn) throw new Error("The composer didn't answer.");
    if (turn.error) throw new Error(turn.error);
    if (turn.version) await syncNow();
    set({ status: "done", problems: turn.problems ?? [], summary: turn.text, scope: turn.scope ?? "workspace" });
    return !!turn.version;
  } catch (e) {
    set({ status: "error", error: (e as Error).message });
    return false;
  } finally {
    building?.(); // the workspace is in (and opens), or it failed (and the screen goes back)
  }
}

export const dismissRun = () => set({ status: "idle", error: undefined, problems: [], summary: undefined });
