/**
 * A conflicted file split at git's own conflict markers. Everything outside a
 * block was merged by git and is carried through byte for byte; only the blocks
 * need a decision.
 */
export type TextPart = { kind: "text"; lines: string[] };
export type ConflictPart = {
  kind: "conflict";
  id: number;
  ours: string[];
  theirs: string[];
};
export type FilePart = TextPart | ConflictPart;

// git writes exactly seven marker characters; longer runs are nested markers
// inside the base section of a diff3 conflict.
const isMarker = (line: string, char: string) => {
  const l = line.replace(/\r$/, "");
  return l.startsWith(char.repeat(7)) && (l.length === 7 || l[7] === " ");
};

export const usesCrlf = (text: string) => text.includes("\r\n");
export const toLf = (text: string) => text.replaceAll("\r\n", "\n");
export const toEol = (text: string, crlf: boolean) => (crlf ? toLf(text).replaceAll("\n", "\r\n") : text);

/** Splits file text into merged text and conflict blocks. A block that never closes is kept as text. */
export function parseConflicts(content: string): FilePart[] {
  const lines = content.split("\n");
  const parts: FilePart[] = [];
  let text: string[] = [];
  let id = 0;
  let i = 0;
  while (i < lines.length) {
    const block = isMarker(lines[i], "<") ? readBlock(lines, i) : null;
    if (!block) {
      text.push(lines[i++]);
      continue;
    }
    if (text.length > 0) parts.push({ kind: "text", lines: text });
    text = [];
    parts.push({ kind: "conflict", id: id++, ours: block.ours, theirs: block.theirs });
    i = block.end;
  }
  if (text.length > 0) parts.push({ kind: "text", lines: text });
  return parts;
}

function readBlock(lines: string[], start: number): { ours: string[]; theirs: string[]; end: number } | null {
  const ours: string[] = [];
  const theirs: string[] = [];
  let side: "ours" | "base" | "theirs" = "ours";
  for (let i = start + 1; i < lines.length; i++) {
    const line = lines[i];
    if (side === "theirs" && isMarker(line, ">")) return { ours, theirs, end: i + 1 };
    if (side === "ours" && isMarker(line, "|")) side = "base";
    else if (side !== "theirs" && line.replace(/\r$/, "") === "=======") side = "theirs";
    else if (side === "ours") ours.push(line);
    else if (side === "theirs") theirs.push(line);
  }
  return null;
}

export const countConflicts = (parts: FilePart[]) => parts.filter((p) => p.kind === "conflict").length;
