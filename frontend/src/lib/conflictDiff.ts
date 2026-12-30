import { parseConflicts } from "./conflictBlocks";

export type AlignedLine = {
  num: number;
  text: string;
};

export type DiffSegment =
  | {
      kind: "equal";
      ours: AlignedLine[];
      theirs: AlignedLine[];
    }
  | {
      kind: "change";
      hunkId: number;
      ours: AlignedLine[];
      theirs: AlignedLine[];
    };

export type HunkChoice = "unset" | "ours" | "theirs" | "both-ot" | "both-to" | "none";

export interface SideBySideResult {
  segments: DiffSegment[];
  hunkCount: number;
}

function splitLines(content: string): string[] {
  if (!content) return [];
  const normalized = content.replace(/\r\n/g, "\n");
  const lines = normalized.split("\n");
  if (lines.length > 0 && lines[lines.length - 1] === "") {
    lines.pop();
  }
  return lines;
}

/**
 * Computes a line-aligned side-by-side diff between `oursContent` and `theirsContent`.
 * Trims common prefix/suffix first so typical source files align in a few milliseconds.
 */
export function buildSideBySide(oursContent: string, theirsContent: string): SideBySideResult {
  const oursRaw = splitLines(oursContent);
  const theirsRaw = splitLines(theirsContent);

  let prefix = 0;
  while (prefix < oursRaw.length && prefix < theirsRaw.length && oursRaw[prefix] === theirsRaw[prefix]) {
    prefix++;
  }

  let suffix = 0;
  while (
    suffix < oursRaw.length - prefix &&
    suffix < theirsRaw.length - prefix &&
    oursRaw[oursRaw.length - 1 - suffix] === theirsRaw[theirsRaw.length - 1 - suffix]
  ) {
    suffix++;
  }

  const segments: DiffSegment[] = [];
  let hunkId = 0;

  if (prefix > 0) {
    const eqOurs: AlignedLine[] = [];
    const eqTheirs: AlignedLine[] = [];
    for (let i = 0; i < prefix; i++) {
      eqOurs.push({ num: i + 1, text: oursRaw[i] });
      eqTheirs.push({ num: i + 1, text: theirsRaw[i] });
    }
    segments.push({ kind: "equal", ours: eqOurs, theirs: eqTheirs });
  }

  const midOurs = oursRaw.slice(prefix, oursRaw.length - suffix);
  const midTheirs = theirsRaw.slice(prefix, theirsRaw.length - suffix);

  if (midOurs.length > 0 || midTheirs.length > 0) {
    // Guard against O(N*M) blowup on giant generated files.
    if (midOurs.length * midTheirs.length > 900_000) {
      segments.push({
        kind: "change",
        hunkId: hunkId++,
        ours: midOurs.map((text, idx) => ({ num: prefix + idx + 1, text })),
        theirs: midTheirs.map((text, idx) => ({ num: prefix + idx + 1, text })),
      });
    } else {
      const m = midOurs.length;
      const n = midTheirs.length;
      const dp = new Int32Array((m + 1) * (n + 1));
      const stride = n + 1;

      for (let i = m - 1; i >= 0; i--) {
        const row = i * stride;
        const nextRow = (i + 1) * stride;
        for (let j = n - 1; j >= 0; j--) {
          if (midOurs[i] === midTheirs[j]) {
            dp[row + j] = dp[nextRow + j + 1] + 1;
          } else {
            const down = dp[nextRow + j];
            const right = dp[row + j + 1];
            dp[row + j] = down >= right ? down : right;
          }
        }
      }

      let i = 0;
      let j = 0;
      let eqOurs: AlignedLine[] = [];
      let eqTheirs: AlignedLine[] = [];
      let chOurs: AlignedLine[] = [];
      let chTheirs: AlignedLine[] = [];

      const flushEqual = () => {
        if (eqOurs.length > 0) {
          segments.push({ kind: "equal", ours: eqOurs, theirs: eqTheirs });
          eqOurs = [];
          eqTheirs = [];
        }
      };

      const flushChange = () => {
        if (chOurs.length > 0 || chTheirs.length > 0) {
          segments.push({ kind: "change", hunkId: hunkId++, ours: chOurs, theirs: chTheirs });
          chOurs = [];
          chTheirs = [];
        }
      };

      while (i < m && j < n) {
        if (midOurs[i] === midTheirs[j]) {
          flushChange();
          eqOurs.push({ num: prefix + i + 1, text: midOurs[i] });
          eqTheirs.push({ num: prefix + j + 1, text: midTheirs[j] });
          i++;
          j++;
        } else if (dp[(i + 1) * stride + j] >= dp[i * stride + (j + 1)]) {
          flushEqual();
          chOurs.push({ num: prefix + i + 1, text: midOurs[i] });
          i++;
        } else {
          flushEqual();
          chTheirs.push({ num: prefix + j + 1, text: midTheirs[j] });
          j++;
        }
      }

      while (i < m) {
        flushEqual();
        chOurs.push({ num: prefix + i + 1, text: midOurs[i] });
        i++;
      }
      while (j < n) {
        flushEqual();
        chTheirs.push({ num: prefix + j + 1, text: midTheirs[j] });
        j++;
      }

      flushChange();
      flushEqual();
    }
  }

  if (suffix > 0) {
    const eqOurs: AlignedLine[] = [];
    const eqTheirs: AlignedLine[] = [];
    const oursStart = oursRaw.length - suffix;
    const theirsStart = theirsRaw.length - suffix;
    for (let k = 0; k < suffix; k++) {
      eqOurs.push({ num: oursStart + k + 1, text: oursRaw[oursStart + k] });
      eqTheirs.push({ num: theirsStart + k + 1, text: theirsRaw[theirsStart + k] });
    }
    segments.push({ kind: "equal", ours: eqOurs, theirs: eqTheirs });
  }

  return { segments, hunkCount: hunkId };
}

/**
 * Splits a file with conflict markers into the same segments: git's own
 * conflicts are the changes, everything it merged is equal on both sides.
 */
export function sidesFromMarkers(content: string): SideBySideResult {
  const segments: DiffSegment[] = [];
  let hunkId = 0;
  let ours = 1;
  let theirs = 1;
  // The empty string after the last newline is not a line.
  for (const part of parseConflicts(content.replace(/\n$/, ""))) {
    const o = part.kind === "text" ? part.lines : part.ours;
    const t = part.kind === "text" ? part.lines : part.theirs;
    const sides = {
      ours: o.map((text) => ({ num: ours++, text })),
      theirs: t.map((text) => ({ num: theirs++, text })),
    };
    segments.push(part.kind === "text" ? { kind: "equal", ...sides } : { kind: "change", hunkId: hunkId++, ...sides });
  }
  return { segments, hunkCount: hunkId };
}

/**
 * Rebuilds the combined Result text from aligned diff segments and per-hunk user choices.
 */
export function composeResultFromChoices(
  segments: DiffSegment[],
  choices: Map<number, HunkChoice>,
  oursLabel = "HEAD",
  theirsLabel = "incoming",
): string {
  const out: string[] = [];
  for (const seg of segments) {
    if (seg.kind === "equal") {
      for (const l of seg.ours) out.push(l.text);
      continue;
    }
    const choice = choices.get(seg.hunkId) ?? "unset";
    const oLines = seg.ours.map((l) => l.text);
    const tLines = seg.theirs.map((l) => l.text);
    switch (choice) {
      case "ours":
        out.push(...oLines);
        break;
      case "theirs":
        out.push(...tLines);
        break;
      case "both-ot":
        out.push(...oLines, ...tLines);
        break;
      case "both-to":
        out.push(...tLines, ...oLines);
        break;
      case "none":
        break;
      case "unset":
      default:
        out.push(`<<<<<<< ${oursLabel}`);
        out.push(...oLines);
        out.push("=======");
        out.push(...tLines);
        out.push(`>>>>>>> ${theirsLabel}`);
        break;
    }
  }
  return out.length > 0 ? out.join("\n") + "\n" : "";
}
