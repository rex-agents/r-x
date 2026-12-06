// A workspace an agent is building (shell/building.ts): its loading skeleton, in the shape of a
// library workspace (a header, a sidebar of rows, content and a status bar), with who's building
// it and for how long. It gives way to the real workspace when that arrives; Back returns to the
// one that was on screen.

import { useEffect, useState } from "react";
import { Button } from "../ds/components";
import { Region } from "../ds/atoms";
import { SkeletonChips, SkeletonLine, SkeletonRows, SkeletonTiles } from "../ds/skeleton";
import type { Device } from "./setup";
import { closeBuild, type Build } from "./building";
import "./building.css";

const clock = (ms: number) => { const s = Math.max(0, Math.floor(ms / 1000)); return `${Math.floor(s / 60)}:${String(s % 60).padStart(2, "0")}`; };

export function BuildingWorkspace({ build, device }: { build: Build; device: Device }) {
  const [now, setNow] = useState(() => Date.now());
  useEffect(() => { const t = setInterval(() => setNow(Date.now()), 1000); return () => clearInterval(t); }, []);
  const who = build.by === "lead" ? "Your lead" : build.by === "you" ? "You" : "The composer";
  const since = Date.parse(build.since) || now;
  const narrow = device === "phone";
  return (
    <div className="ws-main building" id="main" aria-label={`${build.name}, being built`} aria-busy="true" data-device={device}>
      <Region region="chrome" as="header" className="building-head">
        <SkeletonTiles count={1} size={26} />
        <strong className="building-name">{build.name}</strong>
        <span className="building-status" role="status" aria-live="polite">
          <span className="building-orb" aria-hidden="true" />
          {who} is building it<span className="building-clock" aria-hidden="true"> · {clock(now - since)}</span>
        </span>
        <Button size="sm" variant="ghost" icon="chevronLeft" onPress={closeBuild}>Back</Button>
      </Region>
      <div className="building-body">
        {!narrow && (
          <Region region="sidebar" className="building-side">
            <SkeletonLine width="55%" height={18} />
            <SkeletonRows count={7} height={30} />
          </Region>
        )}
        <section className="building-main" aria-hidden="true">
          <SkeletonLine width="38%" height={24} />
          <SkeletonRows count={2} height={12} />
          <div className="building-cards">
            {Array.from({ length: narrow ? 2 : 3 }, (_, i) => <div key={i} className="building-card"><SkeletonLine width="50%" height={12} /><SkeletonLine width="70%" height={28} /></div>)}
          </div>
          <SkeletonRows count={5} height={narrow ? 44 : 36} />
        </section>
      </div>
      <Region region="chrome" as="footer" className="building-foot"><SkeletonChips count={3} /></Region>
    </div>
  );
}
