// The files a message carries (the Composer's attachments): read from the picker, a paste or a drop,
// checked against the server's limits (internal/rux/attachments.go) before they're sent, and sent
// as { name, mime, data } (data base64) in a message's `files`.

/** At most this many per message, each at most MAX_FILE_BYTES, MAX_TOTAL_BYTES together. */
export const MAX_FILES = 10;
export const MAX_FILE_BYTES = 25 << 20;
export const MAX_TOTAL_BYTES = 50 << 20;

/** An attached file: what's sent, and how the strip shows it (preview: an object URL, images only). */
export type ComposerFile = { id: string; name: string; mime: string; size: number; data: string; preview?: string };
/** What a message sends for each file. */
export type OutgoingFile = { name: string; mime: string; data: string };

export const outgoing = (fs: ComposerFile[]): OutgoingFile[] => fs.map(({ name, mime, data }) => ({ name, mime, data }));

export function fmtBytes(n: number): string {
  if (n < 1024) return `${n} B`;
  if (n < 1 << 20) return `${Math.round(n / 1024)} KB`;
  return `${(n / (1 << 20)).toFixed(n < 10 << 20 ? 1 : 0)} MB`;
}

/** Which of `adding` fit with what's attached: the ones taken, and why any weren't. */
export function admit<T extends { name: string; size: number }>(have: { size: number }[], adding: T[]): { take: T[]; why?: string } {
  const take: T[] = [];
  let total = have.reduce((s, f) => s + f.size, 0), why: string | undefined;
  for (const f of adding) {
    if (have.length + take.length >= MAX_FILES) { why = `At most ${MAX_FILES} attachments per message.`; break; }
    if (f.size > MAX_FILE_BYTES) { why = `${f.name} is over ${fmtBytes(MAX_FILE_BYTES)}.`; continue; }
    if (total + f.size > MAX_TOTAL_BYTES) { why = `The attachments are over ${fmtBytes(MAX_TOTAL_BYTES)} together.`; continue; }
    take.push(f); total += f.size;
  }
  return { take, why };
}

/** A pasted image has no useful name ("image.png"): name it for when it was pasted. */
export function fileName(f: { name: string; type: string }, now = new Date()): string {
  if (f.name && f.name !== "image.png") return f.name;
  const ext = (f.type.split("/")[1] || "bin").replace("jpeg", "jpg").replace(/\+.*/, "");
  const p = (n: number) => String(n).padStart(2, "0");
  return `pasted-${now.getFullYear()}${p(now.getMonth() + 1)}${p(now.getDate())}-${p(now.getHours())}${p(now.getMinutes())}${p(now.getSeconds())}.${ext}`;
}

let seq = 0;
/** Reads a File as a ComposerFile (its bytes as base64). */
export function readFile(f: File): Promise<ComposerFile> {
  return new Promise((resolve, reject) => {
    const r = new FileReader();
    r.onerror = () => reject(new Error(`Couldn't read ${f.name || "the file"}`));
    r.onload = () => {
      const url = String(r.result), data = url.slice(url.indexOf(",") + 1);
      const mime = f.type || "application/octet-stream";
      resolve({ id: `f${++seq}`, name: fileName(f), mime, size: f.size, data, preview: mime.startsWith("image/") ? URL.createObjectURL(f) : undefined });
    };
    r.readAsDataURL(f);
  });
}
