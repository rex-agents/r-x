// Agents using your screen (app/drive.ts), made visible: each agent's cursor (the design system's
// AgentCursor, in the lead's mint or a helper's own colour) glides over the real UI, dips and
// ripples when it clicks, and shows what it's typing in a bubble. A pill says how many are driving,
// with Stop; a polite live region says what each did ("impl-claude clicked Archive"). The layer
// sits above everything and never takes the pointer, except the pill.

import { useEffect, useMemo, useState, type CSSProperties } from "react";
import { resolveTheme } from "../ds/theme";
import { useApp } from "../app/store";
import { useDevice } from "../app/device";
import { useHome } from "./homeState";
import { effectiveTheme } from "./workspaceTheme";
import { AgentCursor } from "../ds/presence";
import { cursorColor, drivingLabel } from "../app/driveModel";
import { useAnnouncement, useCursors, useDrivingCount, type Cursor } from "../app/driveCursors";
import { stopDriving } from "../app/drive";
import "./agentCursors.css";

const TAG_ROOM = 170; // past this close to the right edge, the name tag goes on the left
const BELOW_ROOM = 96; // past this close to the bottom, the tag and bubble go above the arrow
const PILL_ZONE = 150; // a cursor working this close to the bottom sends the pill to the top

/** The look of what's on screen (the active workspace's theme, or the app's at home), so the
 *  cursors and pill match it: the variables and data-mode, without the area's background. */
function useScreenTheme(): { style: CSSProperties; mode: string } {
  const app = useApp((s) => s.theme);
  const ws = useApp((s) => s.workspaces.find((w) => w.id === s.active) ?? s.workspaces[0]);
  const home = useHome();
  const device = useDevice().device;
  return useMemo(() => {
    const r = resolveTheme(effectiveTheme(app, home ? undefined : ws, device), {
      moreContrast: matchMedia("(prefers-contrast: more)").matches, prefersDark: matchMedia("(prefers-color-scheme: dark)").matches,
    });
    return { style: r.vars as CSSProperties, mode: r.mode };
  }, [app, ws, home, device]);
}

function AgentPointer({ c }: { c: Cursor }) {
  const color = cursorColor(c.agent) ?? undefined;
  const flip = c.x > innerWidth - TAG_ROOM;
  const above = c.y > innerHeight - BELOW_ROOM;
  const typed = c.typing ?? "";
  return (
    <div className="agent-cursor-pos" style={{ transform: `translate3d(${c.x}px, ${c.y}px, 0)`, ...(color ? { ["--cursor-fill" as string]: color.fill, ["--cursor-ink" as string]: color.ink } : {}) }}
      data-kind={c.agent.kind} data-leaving={c.leaving || undefined} data-pressed={c.pressed || undefined} data-flip={flip || undefined} data-above={above || undefined}>
      {c.press > 0 && <span key={c.press} className="agent-cursor-ripple" data-kind={c.pressKind} />}
      <AgentCursor kind="lead" label={c.agent.name} color={color} />
      {c.typing !== undefined && (
        <span className="agent-cursor-bubble">
          <span>{typed.length > 34 ? "…" + typed.slice(-33) : typed}</span><i />
        </span>
      )}
    </div>
  );
}

export function AgentCursors() {
  const cursors = useCursors();
  const n = useDrivingCount();
  const said = useAnnouncement();
  const theme = useScreenTheme();
  const pillTop = cursors.some((c) => !c.leaving && c.y > innerHeight - PILL_ZONE);
  // The live region speaks a line once; clear it after so the same words can be said again.
  const [line, setLine] = useState("");
  useEffect(() => {
    if (!said.text) return;
    setLine(said.text);
    const t = setTimeout(() => setLine(""), 4000);
    return () => clearTimeout(t);
  }, [said]);
  return (
    <div className="agent-cursors" style={theme.style} data-mode={theme.mode}>
      <div aria-hidden="true">{cursors.map((c) => <AgentPointer key={c.agent.id} c={c} />)}</div>
      <div className="sr-only" role="status" aria-live="polite">{line}</div>
      {n > 0 && (
        <div className="drive-pill" data-top={pillTop || undefined} role="region" aria-label="Agents using your screen">
          <span className="drive-pill-dot" aria-hidden="true" />
          <span>{drivingLabel(n)}</span>
          <span className="drive-pill-sep" aria-hidden="true">·</span>
          <button type="button" onClick={stopDriving}>Stop</button>
        </div>
      )}
    </div>
  );
}
