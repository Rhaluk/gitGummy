// Commit search over the loaded graph: subject, author and hash.
//
// The index is one lowercased string per commit, built once when search
// opens; a query is then a single substring scan, which stays in the low
// milliseconds even for 100k+ commits, so no request goes to git per keystroke.

import type { GraphCommit } from "./graph";

export type SearchIndex = { text: string[] };

// Fields are joined with a character that cannot be typed into the search
// box, so a query never matches across two fields.
const SEP = "\u0001";

export function buildSearchIndex(commits: GraphCommit[]): SearchIndex {
  const text = new Array<string>(commits.length);
  for (let i = 0; i < commits.length; i++) {
    const c = commits[i];
    text[i] = (c.subject + SEP + c.author + SEP + c.hash).toLowerCase();
  }
  return { text };
}

/**
 * Indexes of the commits matching query, in list order. Every
 * whitespace-separated word must occur (in any field), so "fix sync" finds
 * "fix(sync): ..." and "Baran fix" finds Baran's fixes.
 */
export function findMatches(index: SearchIndex, query: string): Int32Array {
  const words = query.toLowerCase().split(/\s+/).filter(Boolean);
  const { text } = index;
  if (words.length === 0) return new Int32Array(0);

  const out = new Int32Array(text.length);
  let n = 0;
  if (words.length === 1) {
    const w = words[0];
    for (let i = 0; i < text.length; i++) if (text[i].includes(w)) out[n++] = i;
  } else {
    outer: for (let i = 0; i < text.length; i++) {
      const t = text[i];
      for (const w of words) if (!t.includes(w)) continue outer;
      out[n++] = i;
    }
  }
  return out.slice(0, n);
}

/** Split text around the first case-insensitive occurrence of any query word, for highlighting. */
export function highlight(text: string, query: string): [string, string, string] | null {
  const lower = text.toLowerCase();
  let best = -1;
  let len = 0;
  for (const w of query.toLowerCase().split(/\s+/)) {
    if (!w) continue;
    const i = lower.indexOf(w);
    if (i !== -1 && (best === -1 || i < best)) {
      best = i;
      len = w.length;
    }
  }
  if (best === -1) return null;
  return [text.slice(0, best), text.slice(best, best + len), text.slice(best + len)];
}
