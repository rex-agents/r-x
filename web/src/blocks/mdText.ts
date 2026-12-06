// Pure Markdown helpers (no DOM), for previews and tests.

/**
 * Markdown as one line of plain text, for previews that clip a message (the lead's corner note,
 * the palette's last word): cutting rendered Markdown mid-syntax would show stray markers.
 */
export function plainText(md: string): string {
  return md
    .replace(/\r\n/g, "\n")
    .replace(/```[^\n]*\n([\s\S]*?)```/g, "$1")      // fenced code: its text
    .replace(/^\s{0,3}#{1,6}\s+/gm, "")                // headings
    .replace(/^\s{0,3}>\s?/gm, "")                      // quotes
    .replace(/^\s*([-*+•]|\d+[.)])\s+(\[[ xX]\]\s+)?/gm, "") // list markers and task boxes
    .replace(/^\s*\|?\s*:?-{3,}.*$/gm, "")              // table rules
    .replace(/!\[([^\]]*)\]\([^)]*\)/g, "$1")             // images: their alt text
    .replace(/\[([^\]]+)\]\([^)]*\)/g, "$1")              // links: their text
    .replace(/\[\[([^\]|]+)(\|([^\]]+))?\]\]/g, (_m, a, _b, c) => c ?? a) // wikilinks
    .replace(/(\*\*|__|~~)(.+?)\1/g, "$2")               // bold, strike
    .replace(/(^|[^\w*])[*_]([^*_\n]+)[*_](?=[^\w*]|$)/g, "$1$2") // italics
    .replace(/`([^`]+)`/g, "$1")                          // inline code
    .replace(/\s*\|\s*/g, " ").replace(/\s+/g, " ")
    .trim();
}
