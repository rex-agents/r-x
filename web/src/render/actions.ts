// Actions blocks can trigger. The shell registers what they do (it owns the workspaces and the
// agent), so blocks and agent-written specs stay plain data.
import { uiState } from "../app/store";
import { getApp, setAppTheme, setWorkspaceTheme } from "../app/store";
import { THEME_PRESETS } from "../ds/theme";

type ShellHandlers = {
  openBlock: (block: string, title?: string, props?: Record<string, unknown>) => void;
  askAgent: (prompt: string) => void;
};

let shell: ShellHandlers = { openBlock: () => {}, askAgent: () => {} };
export function setShellHandlers(h: ShellHandlers) { shell = h; }

export const blockActions = {
  selectThread: async (p?: { threadId: string }) => { if (p?.threadId) uiState.set("/selection/thread", p.threadId); },
  openBlock: async (p?: { block: string; title?: string; props?: Record<string, unknown> }) => { if (p?.block) shell.openBlock(p.block, p.title, p.props); },
  // A preset styles the workspace on screen unless the button asks for the whole app.
  applyThemePreset: async (p?: { preset: string; scope?: "workspace" | "app" }) => {
    const t = p && THEME_PRESETS[p.preset];
    if (!t) return;
    const ws = getApp().active ?? getApp().workspaces[0]?.id;
    if (p.scope === "app" || !ws) setAppTheme(t, true); else setWorkspaceTheme(ws, t, true);
  },
  askAgent: async (p?: { prompt: string }) => { if (p?.prompt) shell.askAgent(p.prompt); },
};
