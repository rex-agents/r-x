// The review queue's data (GET /api/threads/{id}/reviews; internal/rux/review.go) and how the
// Reviews block (reviews.tsx) lays it out: pure, so it's tested without a browser.

export type ReviewLink = { id: string; review: string; name: string; created: string; expires: string; max_devices: number; devices: number; state: "open" | "claimed" | "used" | "expired" | "revoked" | string };
export type ReviewInfo = {
  id: string; thread: string; title?: string; port: number; path: string; kind: string; device_name?: string; placement: string;
  round: number; created: string; stopped?: boolean; url?: string; url_error?: string; links: ReviewLink[]; counts: Record<string, number>;
};
export type ReviewNote = {
  id: string; review: string; kind: "pin" | "drawing" | "note" | string; comment: string; url: string; title?: string;
  point?: { x: number; y: number };
  element?: { selector?: string; tag?: string; text?: string; components?: string[]; source?: string };
  reviewer?: { kind?: string; name?: string };
  at: string; status?: string; round?: number; shot?: string; shot_note?: string;
  sim?: { name?: string; app?: string; app_name?: string; element?: { role?: string; label?: string } };
};
export type ReviewQueue = { reviews: ReviewInfo[]; notes: ReviewNote[]; public?: string; shots_off?: string };

/** The queue a Reviews block shows: one review's, when it names one, else every review of the thread. */
export function scope(q: ReviewQueue, review?: string): ReviewQueue {
  if (!review) return q;
  return { ...q, reviews: q.reviews.filter((r) => r.id === review), notes: q.notes.filter((n) => n.review === review) };
}

export const isOpen = (n: ReviewNote) => (n.status ?? "new") === "new";

/** Reviews, live ones first, newest first. */
export const sortReviews = (rs: ReviewInfo[]) =>
  rs.slice().sort((a, b) => (Number(!!a.stopped) - Number(!!b.stopped)) || (Date.parse(b.created) - Date.parse(a.created)));

export const kindIcon = (k: string) => ({ pin: "📍", drawing: "✏️", note: "📝" } as Record<string, string>)[k] ?? "•";

/** Who left a note, and how sure we are: a tailnet login is verified, a reviewer link isn't. */
export function reviewer(n: ReviewNote): { name: string; badge: string; verified: boolean } {
  const k = n.reviewer?.kind;
  return { name: n.reviewer?.name || "a reviewer", badge: k === "tailnet" ? "verified" : k === "link" ? "via link" : k ?? "", verified: k === "tailnet" };
}

const pathOf = (u: string) => { try { const x = new URL(u); return x.pathname + x.search; } catch { return u || ""; } };

/** Where a note was left: the page and element, or the simulator, app, element and point. */
export function whereOf(n: ReviewNote): string {
  if (n.sim) {
    const se = n.sim.element;
    return [n.sim.name || "simulator", n.sim.app_name || n.sim.app, se ? (se.role ?? "") + (se.label ? ` “${se.label}”` : "") : "",
      n.point ? `${Math.round(n.point.x)},${Math.round(n.point.y)} px` : ""].filter(Boolean).join(" · ");
  }
  return [pathOf(n.url), n.element?.selector].filter(Boolean).join(" · ");
}

/** The React components around a pinned element and its source, from a development build. */
export function reactOf(n: ReviewNote): string {
  const comps = n.element?.components ?? [];
  if (!comps.length && !n.element?.source) return "";
  return [comps.map((c) => `<${c}>`).join(" in "), n.element?.source].filter(Boolean).join(" · ");
}

/** A review's one-line state: its round and what it reviews, or that it stopped. */
export function reviewLine(r: ReviewInfo): string {
  if (r.stopped) return "stopped";
  const what = r.kind === "sim" ? `📱 ${r.device_name || "iOS simulator"}` : `port ${r.port}`;
  return `round ${r.round + 1} · ${what}${r.placement === "host" ? " on this host" : ""}`;
}

export function countsLine(r: ReviewInfo): string {
  const c = r.counts ?? {};
  return `${c.new ?? 0} new · ${c.sent ?? 0} sent · ${c.done ?? 0} done · ${c.dismissed ?? 0} dismissed`;
}

/** Links that still let someone in. */
export const liveLinks = (r: ReviewInfo) => (r.links ?? []).filter((l) => l.state === "open" || l.state === "claimed");

export type RoundGroup = { key: string; heading?: string; notes: ReviewNote[] };

/**
 * Notes under a heading per review round (rux review again starts one), newest round first. One
 * review in its first round needs no headings.
 */
export function byRound(notes: ReviewNote[], reviews: ReviewInfo[]): RoundGroup[] {
  const groups = new Map<string, ReviewNote[]>();
  for (const n of notes) {
    const k = `${n.review}\n${n.round ?? 0}`;
    groups.set(k, [...(groups.get(k) ?? []), n]);
  }
  const rv = (id: string) => reviews.find((r) => r.id === id);
  const keys = [...groups.keys()].sort((a, b) => {
    const [ra, na] = a.split("\n"), [rb, nb] = b.split("\n");
    return (+nb - +na) || (Date.parse(rv(rb)?.created ?? "") || 0) - (Date.parse(rv(ra)?.created ?? "") || 0);
  });
  const plain = keys.length <= 1 && reviews.length <= 1 && !(reviews[0]?.round > 0);
  return keys.map((k) => {
    const [id, round] = k.split("\n"), r = rv(id);
    const heading = plain ? undefined : [`Round ${+round + 1}`,
      r && !r.stopped && r.round === +round ? "now" : r && r.round > +round ? "before the agent's changes" : "",
      reviews.length > 1 && r ? r.title || r.id : ""].filter(Boolean).join(" · ");
    return { key: k, heading, notes: groups.get(k)! };
  });
}

/** What the send button says. */
export const sendLabel = (picked: number) => (picked ? `Send ${picked} to the agent` : "Pick notes to send");
