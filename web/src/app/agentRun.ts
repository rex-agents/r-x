// One UI-agent run at a time, shared by every place that can start one (the setup screen, the
// command bar, AskUI blocks), so they all show the same progress and result.
import { useSyncExternalStore } from "react";
import { compose, type ScopeChoice } from "../shell/compose";
import type { Setup } from "../shell/setup";
import { applyComposed, applySetup, currentSetup, getApp } from "./store";

export type AgentRun = {
  status: "idle" | "composing" | "repairing" | "done" | "error";
  prompt?: string; error?: string; problems: string[]; summary?: string; startedAt?: number;
  scope?: "workspace" | "all" | "bar"; // what the last change applied to
  choice?: ScopeChoice; // what the person asked for, for Retry
};

let run: AgentRun = { status: "idle", problems: [] };
const subs = new Set<() => void>();
const set = (r: Partial<AgentRun>) => { run = { ...run, ...r }; subs.forEach((f) => f()); };

export const useAgentRun = () => useSyncExternalStore((f) => { subs.add(f); return () => subs.delete(f); }, () => run);
export const agentBusy = () => run.status === "composing" || run.status === "repairing";

/**
 * Ask the connected agent for an interface. With `fresh`, it designs everything from scratch;
 * otherwise the change applies to the workspace on screen unless the person asked for more
 * (in words, or with `scope`).
 */
export async function runAgent(prompt: string, opts: { fresh?: boolean; scope?: ScopeChoice } = {}): Promise<Setup | null> {
  const agent = getApp().agent;
  if (!agent) { set({ status: "error", error: "No agent is connected. Connect one in setup first.", prompt }); return null; }
  if (agentBusy()) return null;
  set({ status: "composing", prompt, choice: opts.scope, error: undefined, problems: [], summary: undefined, startedAt: Date.now() });
  try {
    const app = getApp();
    const current = opts.fresh || !app.workspaces.length ? undefined : currentSetup();
    const active = (app.workspaces.find((w) => w.id === app.active) ?? app.workspaces[0])?.name;
    const choice = opts.scope ?? "auto";
    const { setup, problems } = await compose({ agent, prompt, current, active, scope: choice, onPhase: (p) => set({ status: p === "repairing" ? "repairing" : "composing" }) });
    // A chosen scope wins; in auto the agent's reading of the words decides, defaulting to this workspace.
    const scope = !current ? "all" : choice !== "auto" ? choice : setup.scope ?? "workspace";
    if (!current && !setup.workspaces.length) throw new Error("The agent didn't design any workspaces.");
    if (!current) applySetup(setup, prompt); else applyComposed(setup, scope, prompt);
    set({ status: "done", problems, summary: setup.summary, scope });
    return setup;
  } catch (e) {
    set({ status: "error", error: (e as Error).message });
    return null;
  }
}

export const dismissRun = () => set({ status: "idle", error: undefined, problems: [], summary: undefined });
