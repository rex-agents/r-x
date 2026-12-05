// The fonts a theme may use. A short, curated list keeps every theme legible and every font
// loadable under the app's CSP (Google Fonts only); the agent picks from it by name.

export type FontRole = "sans" | "mono" | "display";

export type FontDef = {
  family: string;
  roles: FontRole[];
  google?: string; // css2 family spec; absent for system stacks
  fallback: string;
  note: string;
};

const SANS = `ui-sans-serif, system-ui, -apple-system, "Segoe UI", Roboto, sans-serif`;
const SERIF = `ui-serif, Georgia, "Times New Roman", serif`;
const MONO = `ui-monospace, "SF Mono", Menlo, Consolas, monospace`;

export const FONTS: FontDef[] = [
  { family: "System", roles: ["sans", "display"], fallback: SANS, note: "the platform's own UI font; fastest" },
  { family: "Inter", roles: ["sans", "display"], google: "Inter:wght@300..800", fallback: SANS, note: "neutral, very legible UI sans" },
  { family: "Atkinson Hyperlegible Next", roles: ["sans", "display"], google: "Atkinson+Hyperlegible+Next:wght@300..800", fallback: SANS, note: "designed for low vision; distinct letterforms" },
  { family: "IBM Plex Sans", roles: ["sans", "display"], google: "IBM+Plex+Sans:wght@300..700", fallback: SANS, note: "engineered, slightly technical" },
  { family: "Geist", roles: ["sans", "display"], google: "Geist:wght@300..800", fallback: SANS, note: "crisp, modern, developer-tool feel" },
  { family: "DM Sans", roles: ["sans", "display"], google: "DM+Sans:wght@300..800", fallback: SANS, note: "soft geometric, friendly" },
  { family: "Manrope", roles: ["sans", "display"], google: "Manrope:wght@300..800", fallback: SANS, note: "open, airy, rounded" },
  { family: "Lexend", roles: ["sans", "display"], google: "Lexend:wght@300..800", fallback: SANS, note: "wide, built for reading ease" },
  { family: "Plus Jakarta Sans", roles: ["sans", "display"], google: "Plus+Jakarta+Sans:wght@300..800", fallback: SANS, note: "warm, rounded geometric; big-screen friendly" },
  { family: "Space Grotesk", roles: ["sans", "display"], google: "Space+Grotesk:wght@300..700", fallback: SANS, note: "quirky grotesk with character" },
  { family: "Bricolage Grotesque", roles: ["display"], google: "Bricolage+Grotesque:wght@300..800", fallback: SANS, note: "expressive display grotesk" },
  { family: "Fraunces", roles: ["display"], google: "Fraunces:wght@300..800", fallback: SERIF, note: "warm, soft serif for headings" },
  { family: "Instrument Serif", roles: ["display"], google: "Instrument+Serif", fallback: SERIF, note: "elegant, editorial serif headings" },
  { family: "Newsreader", roles: ["display"], google: "Newsreader:opsz,wght@6..72,300..800", fallback: SERIF, note: "a reading serif for document titles" },
  { family: "Source Serif 4", roles: ["sans", "display"], google: "Source+Serif+4:wght@300..700", fallback: SERIF, note: "a serif that works for body text" },
  { family: "Literata", roles: ["sans", "display"], google: "Literata:wght@300..700", fallback: SERIF, note: "bookish serif for long reading" },
  { family: "JetBrains Mono", roles: ["mono", "sans"], google: "JetBrains+Mono:wght@300..700", fallback: MONO, note: "the coder's mono; also a bold UI choice" },
  { family: "IBM Plex Mono", roles: ["mono", "sans"], google: "IBM+Plex+Mono:wght@300..700", fallback: MONO, note: "typewriter-ish technical mono" },
  { family: "Geist Mono", roles: ["mono", "sans"], google: "Geist+Mono:wght@300..700", fallback: MONO, note: "clean mono to pair with Geist" },
  { family: "Space Mono", roles: ["mono", "display"], google: "Space+Mono:wght@400;700", fallback: MONO, note: "retro-futurist mono" },
  { family: "System Mono", roles: ["mono"], fallback: MONO, note: "the platform's monospace" },
];

export const FONT_NAMES = FONTS.map((f) => f.family) as [string, ...string[]];

export function fontDef(name: string | undefined, role: FontRole): FontDef {
  const f = FONTS.find((x) => x.family.toLowerCase() === (name ?? "").toLowerCase());
  if (f) return f; // roles are guidance; any listed font may fill any role
  return role === "mono" ? FONTS.find((x) => x.family === "JetBrains Mono")! : FONTS.find((x) => x.family === "Inter")!;
}

export function fontStack(f: FontDef): string {
  return f.google ? `"${f.family}", ${f.fallback}` : f.fallback;
}

/** Load the theme's Google fonts with one stylesheet link, replacing the previous one. */
export function loadFonts(defs: FontDef[]) {
  const families = [...new Set(defs.filter((d) => d.google).map((d) => d.google!))];
  const id = "rux-theme-fonts";
  const old = document.getElementById(id) as HTMLLinkElement | null;
  if (!families.length) { old?.remove(); return; }
  const href = `https://fonts.googleapis.com/css2?${families.map((f) => "family=" + f).join("&")}&display=swap`;
  if (old?.href === href) return;
  const link = document.createElement("link");
  link.id = id; link.rel = "stylesheet"; link.href = href;
  document.head.appendChild(link);
  old?.remove();
}
