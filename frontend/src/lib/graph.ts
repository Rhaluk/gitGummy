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

/** Edge stays in the same vertical lane between row r-1 and row r. */
export const EDGE_STRAIGHT = 0;
/** Edge leaves row r-1's node horizontally and rounds 90° down into `to`. */
export const EDGE_FORK = 1;
/** Edge arrives vertically in `from` and rounds 90° horizontally into row r's node `to`. */
export const EDGE_CONVERGE = 2;
/** Elements per edge in `GraphLayout.edges`: (fromLane, toLane, color, kind). */
export const EDGE_STRIDE = 4;

/**
 * Lane layout of a commit list ordered children-before-parents.
 *
 * Row r's node sits in lane `lane[r]`. The lines drawn between row r-1 and
 * row r ("incoming" edges of r) are 4-tuples (fromLane, toLane, color, kind) in
 * `edges`, from index `edgeStart[r] * 4` to `edgeStart[r + 1] * 4`. Row n (one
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
 *
 * When `headHash` is present in `commits`, lane 0 and color 0 are reserved for
 * the checked-out HEAD trunk so unmerged branches ahead of HEAD sit to the
 * right and converge cleanly into lane 0.
 */
export function layoutGraph(
  commits: { hash: string; parents: string[] }[],
  wipFirst = false,
  headHash = "",
): GraphLayout {
  const n = commits.length;
  const lane = new Int16Array(n);
  const color = new Uint8Array(n);
  const edgeStart = new Uint32Array(n + 2);
  let edges = new Int16Array(Math.max(128, n * 8));
  let edgeCount = 0;

  let reserveMain = !!headHash && commits.some((cm) => cm.hash === headHash);

  // Per open lane: the commit it leads to, its color and the lane it leaves
  // the previous row from (differs from its own index right after a fork).
  const laneHash: (string | null)[] = [];
  const laneColor: number[] = [];
  const laneFrom: number[] = [];
  if (reserveMain && !wipFirst) {
    laneHash.push(null);
    laneColor.push(0);
    laneFrom.push(0);
  }

  // Merge lines from a node into a lane that already leads to that parent.
  let pending: number[] = [];
  let nextColor = reserveMain ? 1 : 0;
  let maxLane = 0;

  const push = (from: number, to: number, c: number, kind: number) => {
    if ((edgeCount + 1) * EDGE_STRIDE > edges.length) {
      const grown = new Int16Array(edges.length * 2);
      grown.set(edges);
      edges = grown;
    }
    const i = edgeCount * EDGE_STRIDE;
    edges[i] = from;
    edges[i + 1] = to;
    edges[i + 2] = c;
    edges[i + 3] = from === to ? EDGE_STRAIGHT : kind;
    edgeCount++;
  };
  const freeLane = (allowZero = false) => {
    const minIdx = reserveMain && !allowZero ? 1 : 0;
    const i = laneHash.indexOf(null, minIdx);
    if (i !== -1) return i;
    laneHash.push(null);
    laneColor.push(0);
    laneFrom.push(laneHash.length - 1);
    return laneHash.length - 1;
  };

  for (let r = 0; r <= n; r++) {
    edgeStart[r] = edgeCount;
    const h = r < n ? commits[r].hash : null;
    const isWipRow = r === 0 && wipFirst;
    const isHeadRow = reserveMain && h !== null && h === headHash;

    let c: number;
    let isTip = false;
    if (h === null) {
      c = -1;
    } else if (isHeadRow) {
      c = 0;
      isTip = laneHash[0] !== h;
      reserveMain = false;
    } else {
      c = laneHash.indexOf(h);
      isTip = c === -1;
      if (isTip) c = freeLane(isWipRow);
    }

    // Incoming edges: open lanes continue straight down, fork from r-1, or converge into c.
    for (let j = 0; j < laneHash.length; j++) {
      const lh = laneHash[j];
      if (lh !== null) {
        const from = laneFrom[j];
        const to = lh === h ? c : j;
        const kind = from !== j ? EDGE_FORK : to !== j ? EDGE_CONVERGE : EDGE_STRAIGHT;
        push(from, to, laneColor[j], kind);
      }
    }
    for (let k = 0; k < pending.length; k += 3) {
      const from = pending[k];
      const d = pending[k + 1];
      const to = laneHash[d] === h ? c : d;
      push(from, to, pending[k + 2], from === to ? EDGE_STRAIGHT : EDGE_FORK);
    }
    pending = [];
    if (h === null) break;

    let nodeColor: number;
    if (isWipRow) nodeColor = WIP_COLOR;
    else if (isHeadRow) nodeColor = 0;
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
    const minKeep = reserveMain ? 1 : 0;
    while (laneHash.length > minKeep && laneHash[laneHash.length - 1] === null) {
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

  return { lane, color, edgeStart, edges: edges.subarray(0, edgeCount * EDGE_STRIDE), maxLane };
}

export type Identicon = {
  fg: string;
  bg: string;
  path: string;
};

const IDENTICON_FGS = [
  "#66c97f",
  "#5aa9e6",
  "#9b7ede",
  "#e8876b",
  "#48bfb2",
  "#df769b",
  "#6e9ecf",
  "#84c966",
];

const identiconCache = new Map<string, Identicon>();

/**
 * Deterministic 5x5 horizontally symmetric GitHub-style pixel identicon for
 * commit nodes when no external GitHub avatar image is available.
 */
export function authorIdenticon(key: string): Identicon {
  const cached = identiconCache.get(key);
  if (cached) return cached;

  let h1 = 0x811c9dc5;
  let h2 = 0x01000193;
  for (let i = 0; i < key.length; i++) {
    const ch = key.charCodeAt(i);
    h1 ^= ch;
    h1 = Math.imul(h1, 0x01000193);
    h2 ^= ch + i * 17;
    h2 = Math.imul(h2, 0x85ebca6b);
  }
  const bits = ((h1 >>> 0) ^ ((h2 >>> 0) << 7)) >>> 0;
  const fg = IDENTICON_FGS[(h2 >>> 0) % IDENTICON_FGS.length];

  // 3 columns (0, 1, 2) x 5 rows = 15 bits; columns 0 and 1 mirror to 4 and 3.
  const grid = new Uint8Array(15);
  let active = 0;
  for (let i = 0; i < 15; i++) {
    const on = (bits >>> i) & 1;
    grid[i] = on;
    if (on) active += i < 10 ? 2 : 1;
  }
  // Keep density balanced so an identicon is never blank or a solid square.
  if (active < 6) {
    grid[10] = 1;
    grid[12] = 1;
    grid[14] = 1;
    grid[2] = 1;
  } else if (active > 21) {
    grid[11] = 0;
    grid[13] = 0;
    grid[1] = 0;
    grid[3] = 0;
  }

  let path = "";
  for (let col = 0; col < 3; col++) {
    for (let row = 0; row < 5; row++) {
      if (!grid[col * 5 + row]) continue;
      path += `M${col} ${row}h1v1h-1z`;
      if (col < 2) {
        path += `M${4 - col} ${row}h1v1h-1z`;
      }
    }
  }

  if (identiconCache.size >= 2048) identiconCache.clear();
  const res: Identicon = { fg, bg: "#eef3f7", path };
  identiconCache.set(key, res);
  return res;
}
