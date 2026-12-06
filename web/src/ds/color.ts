// Color math for the theme engine: parse hex, move through OKLCH (perceptual, so a lightness
// nudge keeps the hue), and measure WCAG 2 contrast. Everything the agent proposes passes
// through here before it reaches the page.

export type RGB = { r: number; g: number; b: number }; // 0..1, sRGB
export type OKLCH = { l: number; c: number; h: number };

const clamp01 = (x: number) => Math.min(1, Math.max(0, x));

export function parseHex(input: string): RGB | null {
  let s = input.trim().replace(/^#/, "");
  if (/^[0-9a-f]{3}$/i.test(s)) s = s.split("").map((ch) => ch + ch).join("");
  if (!/^[0-9a-f]{6}$/i.test(s)) return null;
  const n = parseInt(s, 16);
  return { r: ((n >> 16) & 255) / 255, g: ((n >> 8) & 255) / 255, b: (n & 255) / 255 };
}

export function toHex({ r, g, b }: RGB): string {
  const h = (x: number) => Math.round(clamp01(x) * 255).toString(16).padStart(2, "0");
  return `#${h(r)}${h(g)}${h(b)}`;
}

const toLinear = (c: number) => (c <= 0.04045 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4);
const fromLinear = (c: number) => (c <= 0.0031308 ? 12.92 * c : 1.055 * c ** (1 / 2.4) - 0.055);

export function luminance(c: RGB): number {
  return 0.2126 * toLinear(c.r) + 0.7152 * toLinear(c.g) + 0.0722 * toLinear(c.b);
}

/** WCAG 2.x contrast ratio, 1..21. */
export function contrast(a: RGB, b: RGB): number {
  const la = luminance(a), lb = luminance(b);
  return (Math.max(la, lb) + 0.05) / (Math.min(la, lb) + 0.05);
}

export function toOklch(c: RGB): OKLCH {
  const r = toLinear(c.r), g = toLinear(c.g), b = toLinear(c.b);
  const l_ = Math.cbrt(0.4122214708 * r + 0.5363325363 * g + 0.0514459929 * b);
  const m_ = Math.cbrt(0.2119034982 * r + 0.6806995451 * g + 0.1073969566 * b);
  const s_ = Math.cbrt(0.0883024619 * r + 0.2817188376 * g + 0.6299787005 * b);
  const L = 0.2104542553 * l_ + 0.793617785 * m_ - 0.0040720468 * s_;
  const A = 1.9779984951 * l_ - 2.428592205 * m_ + 0.4505937099 * s_;
  const B = 0.0259040371 * l_ + 0.7827717662 * m_ - 0.808675766 * s_;
  return { l: L, c: Math.hypot(A, B), h: ((Math.atan2(B, A) * 180) / Math.PI + 360) % 360 };
}

export function fromOklch({ l, c, h }: OKLCH): RGB {
  const A = c * Math.cos((h * Math.PI) / 180), B = c * Math.sin((h * Math.PI) / 180);
  const l_ = (l + 0.3963377774 * A + 0.2158037573 * B) ** 3;
  const m_ = (l - 0.1055613458 * A - 0.0638541728 * B) ** 3;
  const s_ = (l - 0.0894841775 * A - 1.291485548 * B) ** 3;
  return {
    r: clamp01(fromLinear(4.0767416621 * l_ - 3.3077115913 * m_ + 0.2309699292 * s_)),
    g: clamp01(fromLinear(-1.2684380046 * l_ + 2.6097574011 * m_ - 0.3413193965 * s_)),
    b: clamp01(fromLinear(-0.0041960863 * l_ - 0.7034186147 * m_ + 1.707614701 * s_)),
  };
}

/** Mix a toward b by t (0..1) in OKLCH lightness and chroma, keeping a's hue. */
export function mix(a: RGB, b: RGB, t: number): RGB {
  const x = toOklch(a), y = toOklch(b);
  return fromOklch({ l: x.l + (y.l - x.l) * t, c: x.c + (y.c - x.c) * t, h: x.c < 0.02 ? y.h : x.h });
}

export function withLightness(c: RGB, l: number): RGB {
  const o = toOklch(c);
  return fromOklch({ ...o, l: clamp01(l) });
}

/**
 * Nudge fg's lightness away from bg until the pair reaches `min` contrast, keeping hue and as
 * much chroma as the gamut allows. Returns fg unchanged when it already passes.
 */
export function ensureContrast(fg: RGB, bg: RGB, min: number): RGB {
  if (contrast(fg, bg) >= min) return fg;
  const o = toOklch(fg);
  const towardLight = luminance(bg) < 0.18;
  // Try the natural direction first, then the other, in small perceptual steps.
  for (const dir of towardLight ? [1, -1] : [-1, 1]) {
    for (let i = 1; i <= 50; i++) {
      const l = clamp01(o.l + dir * i * 0.02);
      const cand = fromOklch({ ...o, l, c: o.c * (1 - i / 80) });
      if (contrast(cand, bg) >= min) return cand;
      if (l === 0 || l === 1) break;
    }
  }
  return towardLight ? { r: 1, g: 1, b: 1 } : { r: 0, g: 0, b: 0 };
}

export function rgba(c: RGB, a: number): string {
  return `rgb(${Math.round(c.r * 255)} ${Math.round(c.g * 255)} ${Math.round(c.b * 255)} / ${a})`;
}
