// Pure logic for the Document block (doc.tsx): the outline of a markdown page, its word count, the
// title a page shows, and which files it opens. Kept apart so it tests without a DOM.

export type Heading = { level: number; text: string; index: number };

/** The page's headings (# to ####) outside code fences, in order; index counts every heading. */
export function outline(text: string): Heading[] {
  const out: Heading[] = [];
  let fence = false;
  for (const line of text.replace(/\r\n/g, "\n").split("\n")) {
    if (/^```/.test(line)) { fence = !fence; continue; }
    if (fence) continue;
    const m = /^(#{1,4})\s+(.*?)\s*#*\s*$/.exec(line);
    if (m && m[2]) out.push({ level: m[1].length, text: m[2].replace(/[*_`]/g, ""), index: out.length });
  }
  return out;
}

/** Words in the text, markdown markers and code fences' fence lines aside. */
export function wordCount(text: string): number {
  const words = text.replace(/^```.*$/gm, " ").replace(/[#>*_`[\]()|-]+/g, " ").match(/[\p{L}\p{N}][\p{L}\p{N}'’.]*/gu);
  return words?.length ?? 0;
}

/** Files a Document shows as markdown; any other text file shows as plain text. */
export const isMarkdown = (path: string) => /\.(md|markdown|mdx|mdown)$/i.test(path);

/** Whether a Document takes a file the explorer opened: text it can show (not images, archives...). */
export function docTakes(path: string): boolean {
  return !/\.(png|jpe?g|gif|webp|avif|ico|pdf|zip|gz|tgz|tar|mp[34]|mov|wasm|woff2?|ttf|otf|bin|exe|dylib|so|o|a)$/i.test(path);
}

/** "docs/workspaces-dsl.md" -> "Workspaces dsl": the page title when the file has no # heading. */
export function titleFromPath(path: string): string {
  const base = path.slice(path.lastIndexOf("/") + 1).replace(/\.[^.]+$/, "").replace(/[-_]+/g, " ").trim();
  return base ? base[0].toUpperCase() + base.slice(1) : path;
}
