// Commit graph: parsing the packed log from GitService.GetCommitLog and laying
// commits out into lanes. Everything here is plain data so it can run on
// 100k+ commits in a few tens of milliseconds.

export type GraphCommit = {
  hash: string;
  parents: string[];
  /** Author time, unix seconds. */
  time: number;
  author: string;
  email: string;
  subject: string;
};

/** Consistent cache key for an author across commits in a repository. */
export function authorAvatarKey(author: string, email: string): string {
  return `${email.trim().toLowerCase()}|${author.trim().toLowerCase()}`;
}

/** Parse GetCommitLog output: "hash\tparents\ttime\tauthor\temail\tsubject\n" per commit. */
export function parseCommitLog(text: string): GraphCommit[] {
  const out: GraphCommit[] = [];
  let pos = 0;
  const len = text.length;
  while (pos < len) {
    let end = text.indexOf("\n", pos);
    if (end === -1) end = len;
    const t1 = text.indexOf("\t", pos);
    const t2 = text.indexOf("\t", t1 + 1);
    const t3 = text.indexOf("\t", t2 + 1);
    const t4 = text.indexOf("\t", t3 + 1);
    const t5 = text.indexOf("\t", t4 + 1);
    if (t1 !== -1 && t5 !== -1 && t5 < end) {
      const p = text.slice(t1 + 1, t2);
      out.push({
        hash: text.slice(pos, t1),
        parents: p ? p.split(" ") : [],
        time: Number(text.slice(t2 + 1, t3)),
        author: text.slice(t3 + 1, t4),
        email: text.slice(t4 + 1, t5),
        subject: text.slice(t5 + 1, end),
      });
    }
    pos = end + 1;
  }
  return out;
}

export const GRAPH_COLORS = 8;
/** Color index of the uncommitted-changes lane (see `wipFirst`). */
export const WIP_COLOR = GRAPH_COLORS;

/**
 * Lane layout of a commit list ordered children-before-parents.
 *
 * Row r's node sits in lane `lane[r]`. The lines drawn between row r-1 and
 * row r ("incoming" edges of r) are triples (fromLane, toLane, color) in
 * `edges`, from index `edgeStart[r] * 3` to `edgeStart[r + 1] * 3`. Row n (one
 * past the last commit) holds the lines that continue below the last loaded
 * row, toward parents that are not loaded (yet).
 */
export type GraphLayout = {
  lane: Int16Array;
  color: Uint8Array;
  edgeStart: Uint32Array;
  edges: Int16Array;
  /** Highest lane index used anywhere. */
  maxLane: number;
};

/**
 * When `wipFirst` is set, row 0 is the uncommitted-changes pseudo commit: its
 * lane gets WIP_COLOR and does not use up a branch color, so branch colors stay
 * the same whether or not there are uncommitted changes.
 */
export function layoutGraph(commits: { hash: string; parents: string[] }[], wipFirst = false): GraphLayout {
  const n = commits.length;
  const lane = new Int16Array(n);
  const color = new Uint8Array(n);
  const edgeStart = new Uint32Array(n + 2);
  let edges = new Int16Array(Math.max(64, n * 6));
  let edgeCount = 0;

  // Per open lane: the commit it leads to, its color and the lane it leaves
  // the previous row from (differs from its own index right after a fork).
  const laneHash: (string | null)[] = [];
  const laneColor: number[] = [];
  const laneFrom: number[] = [];
  // Merge lines from a node into a lane that already leads to that parent.
  let pending: number[] = [];
  let nextColor = 0;
  let maxLane = 0;

  const push = (from: number, to: number, c: number) => {
    if ((edgeCount + 1) * 3 > edges.length) {
      const grown = new Int16Array(edges.length * 2);
      grown.set(edges);
      edges = grown;
    }
    const i = edgeCount * 3;
    edges[i] = from;
    edges[i + 1] = to;
    edges[i + 2] = c;
    edgeCount++;
  };
  const freeLane = () => {
    const i = laneHash.indexOf(null);
    if (i !== -1) return i;
    laneHash.push(null);
    laneColor.push(0);
    laneFrom.push(laneHash.length - 1);
    return laneHash.length - 1;
  };

  for (let r = 0; r <= n; r++) {
    edgeStart[r] = edgeCount;
    const h = r < n ? commits[r].hash : null;

    let c = h === null ? -1 : laneHash.indexOf(h);
    const isTip = h !== null && c === -1;
    if (isTip) c = freeLane();

    // Incoming edges: open lanes continue straight down or bend into this node.
    for (let j = 0; j < laneHash.length; j++) {
      const lh = laneHash[j];
      if (lh !== null) push(laneFrom[j], lh === h ? c : j, laneColor[j]);
    }
    for (let k = 0; k < pending.length; k += 3) {
      const d = pending[k + 1];
      push(pending[k], laneHash[d] === h ? c : d, pending[k + 2]);
    }
    pending = [];
    if (h === null) break;

    let nodeColor: number;
    if (r === 0 && wipFirst) nodeColor = WIP_COLOR;
    else if (isTip || laneColor[c] === WIP_COLOR) nodeColor = nextColor++ % GRAPH_COLORS;
    else nodeColor = laneColor[c];
    for (let j = 0; j < laneHash.length; j++) {
      if (laneHash[j] === h) laneHash[j] = null;
      laneFrom[j] = j;
    }

    const parents = commits[r].parents;
    if (parents.length > 0) {
      laneHash[c] = parents[0];
      laneColor[c] = nodeColor;
    }
    for (let k = 1; k < parents.length; k++) {
      const d = laneHash.indexOf(parents[k]);
      if (d !== -1) {
        pending.push(c, d, laneColor[d]);
      } else {
        const e = freeLane();
        laneHash[e] = parents[k];
        laneColor[e] = nextColor++ % GRAPH_COLORS;
        laneFrom[e] = c;
      }
    }
    while (laneHash.length > 0 && laneHash[laneHash.length - 1] === null) {
      laneHash.pop();
      laneColor.pop();
      laneFrom.pop();
    }

    lane[r] = c;
    color[r] = nodeColor;
    if (c > maxLane) maxLane = c;
    if (laneHash.length - 1 > maxLane) maxLane = laneHash.length - 1;
  }
  edgeStart[n + 1] = edgeCount;

  return { lane, color, edgeStart, edges: edges.subarray(0, edgeCount * 3), maxLane };
}
