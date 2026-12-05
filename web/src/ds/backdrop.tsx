// The backdrop (INVENTORY.md S8): full-bleed art behind a surface, never interactive and hidden
// from assistive tech. The void (Main, Light) is `orbit`; a TV room can use `halo` + `fade`.
//
//   <Backdrop kind="orbit" glyphs={["MS", "TM", "CD"]} center="calc(18vh + 178px)" />
//   <Backdrop kind="halo" tone="needs" />
//
// Kinds:
//   orbit  the void: a dot grid, a breathing halo, a ring with a turning comet, and four orbits
//          carrying your workspaces' glyph tiles and agent dots, plus film grain
//   halo   just the breathing halo (and grain)
//   grid   just the dot grid (and grain)
//   fade   a fade from transparent to the background at the bottom (over art or a hero)
//   none   nothing
// Tone tints the halo: agent (mint, the default), needs (amber), calm (neutral), focus (accent).
// Colors come from the theme's --ambience-* tokens (the theme's ambience dial) and the signal
// tokens; the loops are motion.css's and stop under reduce motion.

import type { CSSProperties } from "react";
import "./motion.css";
import "./backdrop.css";

export type BackdropKind = "orbit" | "halo" | "grid" | "fade" | "none";
export const BACKDROP_KINDS = ["orbit", "halo", "grid", "fade", "none"] as const satisfies readonly BackdropKind[];
export type BackdropTone = "agent" | "needs" | "calm" | "focus";
export const BACKDROP_TONES = ["agent", "needs", "calm", "focus"] as const satisfies readonly BackdropTone[];

type Body = { angle: number; dot?: "accent" | "dim"; tile?: true };
/** The void's orbits (Main.dc.html): sizes, periods (s), direction, dash and what rides them. */
export const ORBITS: { size: number; dur: number; reverse: boolean; dashed: boolean; delay: number; bodies: Body[] }[] = [
  { size: 640, dur: 90, reverse: false, dashed: false, delay: -20, bodies: [{ angle: 40, dot: "accent" }, { angle: 215, dot: "dim" }] },
  { size: 960, dur: 150, reverse: true, dashed: true, delay: -60, bodies: [{ angle: 70, tile: true }, { angle: 190, tile: true }, { angle: 300, tile: true }] },
  { size: 1340, dur: 220, reverse: false, dashed: false, delay: -110, bodies: [{ angle: 20, tile: true }, { angle: 130, dot: "accent" }, { angle: 245, tile: true }, { angle: 330, tile: true }] },
  { size: 1800, dur: 320, reverse: true, dashed: false, delay: -40, bodies: [{ angle: 160, dot: "dim" }, { angle: 285, dot: "accent" }] },
];

/** How many glyph tiles the orbits carry; spare glyphs don't show, missing ones become dots. */
export const ORBIT_TILES = ORBITS.reduce((n, o) => n + o.bodies.filter((b) => b.tile).length, 0);

export type BackdropProps = {
  kind?: BackdropKind;
  tone?: BackdropTone;
  /** orbit: up to seven glyphs (two letters) for the tiles on the orbits, e.g. your workspaces'. */
  glyphs?: string[];
  /** Where the art centers, as a CSS top (default "50%"); the void centers it under its composer. */
  center?: string;
  /** Fill the nearest positioned ancestor (default) or the viewport. */
  fixed?: boolean;
  className?: string;
};

function Orbits({ glyphs }: { glyphs: string[] }) {
  let next = 0;
  return (
    <>
      {ORBITS.map((o, oi) => {
        const box = { left: -o.size / 2, top: -o.size / 2, width: o.size, height: o.size } as CSSProperties;
        const turn = { animationDuration: `${o.dur}s`, animationDelay: `${o.delay}s` };
        return (
          <div key={oi}>
            <div className="bd-orbit" data-dashed={o.dashed || undefined} style={box} />
            <div className="bd-spin" style={{ ...box, ...turn, animationDirection: o.reverse ? "reverse" : "normal" }}>
              {o.bodies.map((b, bi) => {
                const glyph = b.tile ? glyphs[next++] : undefined;
                return (
                  <div key={bi} className="bd-body" style={{ transform: `rotate(${b.angle}deg) translateY(-${o.size / 2}px)` }}>
                    <div style={{ transform: `rotate(${-b.angle}deg)` }}>
                      {/* Counter-rotates, so tiles stay upright as the orbit turns. */}
                      <div className="bd-spin bd-unspin" style={{ ...turn, animationDirection: o.reverse ? "normal" : "reverse" }}>
                        {glyph ? <div className="bd-tile" style={{ opacity: oi > 1 ? 0.7 : 0.9 }}>{glyph.slice(0, 2)}</div>
                          : <div className="bd-dot" data-accent={b.dot !== "dim" || undefined} />}
                      </div>
                    </div>
                  </div>
                );
              })}
            </div>
          </div>
        );
      })}
    </>
  );
}

function Grain() {
  return (
    <svg className="bd-grain">
      <filter id="bd-grain"><feTurbulence type="fractalNoise" baseFrequency="0.8" numOctaves="2" stitchTiles="stitch" /><feColorMatrix type="saturate" values="0" /></filter>
      <rect width="100%" height="100%" filter="url(#bd-grain)" />
    </svg>
  );
}

/** Decorative art behind a surface. */
export function Backdrop({ kind = "orbit", tone = "agent", glyphs = [], center = "50%", fixed, className }: BackdropProps) {
  if (kind === "none") return null;
  return (
    <div className={`bd${className ? " " + className : ""}`} data-kind={kind} data-tone={tone} data-fixed={fixed || undefined} aria-hidden="true"
      style={{ "--bd-center": center } as CSSProperties}>
      {(kind === "orbit" || kind === "grid") && <div className="bd-grid" />}
      {(kind === "orbit" || kind === "halo") && (
        <div className="bd-center">
          <div className="bd-halo" />
          {kind === "orbit" && <><div className="bd-ring" /><div className="bd-comet" /><Orbits glyphs={glyphs} /></>}
        </div>
      )}
      {kind === "fade" ? <div className="bd-fade" /> : <Grain />}
    </div>
  );
}
