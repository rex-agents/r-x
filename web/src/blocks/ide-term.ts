// xterm.js, loaded on demand by the Terminal block (a separate chunk). Colors come from the
// design system's CSS variables and follow theme changes.

import { Terminal } from "@xterm/xterm";
import { FitAddon } from "@xterm/addon-fit";
import { WebLinksAddon } from "@xterm/addon-web-links";
import "@xterm/xterm/css/xterm.css";

function themeFrom(el: HTMLElement) {
  const cs = getComputedStyle(el);
  const v = (name: string, fb: string) => cs.getPropertyValue(name).trim() || fb;
  // The terminal sits on the chrome tone (Code's graphite #131417), its ANSI colours the theme's
  // roles and syntax palette: green is the agents' mint, magenta the keyword purple.
  const bg = v("--chrome-bg", v("--bg", "#0f1115")), text = v("--text", "#e8eaf0"), muted = v("--muted", "#a1a7b3");
  const red = v("--danger", "#ff7a7a"), green = v("--agent-text", v("--success", "#5fd08a")), yellow = v("--syn-string", v("--warning", "#f0b955"));
  const blue = v("--accent", "#7aa2ff"), cyan = v("--syn-tag", v("--info", "#6cc4ff")), magenta = v("--syn-keyword", v("--series-6", "#c792ea"));
  return {
    background: bg, foreground: text, cursor: blue, cursorAccent: bg, selectionBackground: v("--accent-soft", "#7aa2ff44"),
    black: v("--surface-2", "#1e232b"), red, green, yellow, blue, magenta, cyan, white: muted,
    brightBlack: muted, brightRed: red, brightGreen: green, brightYellow: yellow, brightBlue: blue, brightMagenta: magenta, brightCyan: cyan, brightWhite: text,
  };
}

export type TermHandle = { write(data: Uint8Array | string): void; fit(): { cols: number; rows: number }; focus(): void; clear(): void; destroy(): void };

export function createTerminal(parent: HTMLElement, opts: { onData: (d: string) => void; onResize: (cols: number, rows: number) => void }): TermHandle {
  const cs = getComputedStyle(parent);
  const coarse = matchMedia("(pointer: coarse)").matches;
  const term = new Terminal({
    fontFamily: cs.getPropertyValue("--font-mono").trim() || "ui-monospace, monospace",
    fontSize: coarse ? 14 : 12.5, lineHeight: 1.5, cursorBlink: !matchMedia("(prefers-reduced-motion: reduce)").matches,
    allowProposedApi: false, scrollback: 5000, theme: themeFrom(parent), screenReaderMode: false,
  });
  const fit = new FitAddon();
  term.loadAddon(fit);
  term.loadAddon(new WebLinksAddon((_e, uri) => { if (/^https?:\/\//i.test(uri)) window.open(uri, "_blank", "noopener"); }));
  term.open(parent);
  term.onData(opts.onData);
  term.onResize(({ cols, rows }) => opts.onResize(cols, rows));
  const doFit = () => { try { fit.fit(); } catch { /* hidden */ } return { cols: term.cols, rows: term.rows }; };
  const ro = new ResizeObserver(() => doFit());
  ro.observe(parent);
  // Themes change by rewriting the root's style: follow them.
  const mo = new MutationObserver(() => { term.options.theme = themeFrom(parent); });
  mo.observe(document.documentElement, { attributes: true, attributeFilter: ["style", "class", "data-theme"] });
  return {
    write: (d) => term.write(d),
    fit: doFit,
    focus: () => term.focus(),
    clear: () => term.reset(),
    destroy: () => { ro.disconnect(); mo.disconnect(); term.dispose(); },
  };
}
