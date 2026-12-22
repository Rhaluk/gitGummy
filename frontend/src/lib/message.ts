export type ParsedMessage = { subject: string; body: string; trailers: string };

const TRAILER = /^[A-Za-z][A-Za-z0-9-]*:\s+\S/;

/** Split a commit message into subject, description and trailers (Co-Authored-By, Signed-off-by, ...). */
export function parseMessage(message: string): ParsedMessage {
  const normalized = message.replace(/\r\n/g, "\n").trim();
  const nl = normalized.indexOf("\n");
  const subject = nl === -1 ? normalized : normalized.slice(0, nl).trim();
  let rest = nl === -1 ? "" : normalized.slice(nl + 1).trim();

  let trailers = "";
  const lastBreak = rest.lastIndexOf("\n\n");
  const lastPara = lastBreak === -1 ? rest : rest.slice(lastBreak + 2);
  const lines = lastPara.split("\n");
  // Continuation lines of a trailer start with whitespace.
  if (lastPara && lines.every((l) => TRAILER.test(l) || /^\s+\S/.test(l)) && TRAILER.test(lines[0])) {
    trailers = lastPara;
    rest = lastBreak === -1 ? "" : rest.slice(0, lastBreak).trim();
  }
  return { subject, body: rest, trailers };
}

export function composeMessage({ subject, body, trailers }: ParsedMessage): string {
  return [subject.trim(), body.trim(), trailers.trim()].filter(Boolean).join("\n\n");
}
