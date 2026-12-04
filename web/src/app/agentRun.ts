// One UI-agent run at a time, shared by every place that can start one (the setup screen, the
// command bar, AskUI blocks), so they all show the same progress and result.
import { useSyncExternalStore } from "react";
import { compose } from "../shell/compose";
import type { Setup } from "../shell/setup";
import { applySetup, currentSetup, getApp } from "./store";

export type AgentRun = {
  status: "idle" | "composing" | "repairing" | "done" | "error";
  prompt?: string; error?: string; problems: string[]; summary?: string; startedAt?: number;
};

let run: AgentRun = { status: "idle", problems: [] };
const subs = new Set<() => void>();
const set = (r: Partial<AgentRun>) => { run = { ...run, ...r }; subs.forEach((f) => f()); };

export const useAgentRun = () => useSyncExternalStore((f) => { subs.add(f); return () => subs.delete(f); }, () => run);
export const agentBusy = () => run.status === "composing" || run.status === "repairing";

/** Ask the connected agent for an interface. With `fresh`, it designs from scratch. */
export async function runAgent(prompt: string, opts: { fresh?: boolean } = {}): Promise<Setup | null> {
  const agent = getApp().agent;
  if (!agent) { set({ status: "error", error: "No agent is connected. Connect one in setup first.", prompt }); return null; }
  if (agentBusy()) return null;
  set({ status: "composing", prompt, error: undefined, problems: [], summary: undefined, startedAt: Date.now() });
  try {
    const current = opts.fresh || !getApp().workspaces.length ? undefined : currentSetup();
    const { setup, problems } = await compose({ agent, prompt, current, onPhase: (p) => set({ status: p === "repairing" ? "repairing" : "composing" }) });
    applySetup(setup, prompt);
    set({ status: "done", problems, summary: setup.summary });
    return setup;
  } catch (e) {
    set({ status: "error", error: (e as Error).message });
    return null;
  }
}

export const dismissRun = () => set({ status: "idle", error: undefined, problems: [], summary: undefined });
