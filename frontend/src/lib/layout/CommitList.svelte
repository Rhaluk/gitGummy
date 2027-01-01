<script lang="ts">
  import { GitService } from "../../../bindings/gitgummy";
  import type { Ref, WorkingStatus } from "../../../bindings/gitgummy/internal/git/models";
  import { theme } from "../theme.svelte";
  import {
    authorAvatarKey,
    authorIdenticon,
    EDGE_CONVERGE,
    EDGE_FORK,
    EDGE_STRIDE,
    layoutGraph,
    WIP_COLOR,
    type GraphCommit,
  } from "../graph";
  import { relativeTime } from "../format";
  import { buildSearchIndex, findMatches, highlight } from "../search";
  import { tooltip } from "../tooltip";
  import { tick, untrack } from "svelte";
  import IconSearch from "~icons/lucide/search";
  import IconUp from "~icons/lucide/chevron-up";
  import IconDown from "~icons/lucide/chevron-down";
  import IconX from "~icons/lucide/x";
  import IconCheck from "~icons/lucide/check";
  import IconLaptop from "~icons/lucide/laptop";
  import IconPencil from "~icons/lucide/pencil";
  import IconTag from "~icons/lucide/tag";
  import IconCloud from "~icons/lucide/cloud";
  import IconFolderOpen from "~icons/lucide/folder-open";

  type AvatarRequest = { key: string; name: string; email: string; sampleHash: string };

  let {
    repoPath = "",
    commits,
    refsByHash,
    head,
    branch,
    work,
    loading,
    error,
    errorActionLabel = "",
    onErrorAction,
    onOpen,
    selected,
    onSelectWip,
    onSelectCommit,
    showAvatars = true,
    avatars = {},
    onNeedAvatars,
  }: {
    repoPath?: string;
    commits: GraphCommit[];
    refsByHash: Map<string, Ref[]>;
    head: string;
    branch: string;
    work: WorkingStatus | null;
    loading: boolean;
    error: string;
    /** Optional action shown inside the error band, e.g. "Pull & Resolve". */
    errorActionLabel?: string;
    onErrorAction?: () => void;
    onOpen: () => void;
    selected: string;
    onSelectWip: () => void;
    onSelectCommit: (hash: string) => void;
    showAvatars?: boolean;
    avatars?: Record<string, string>;
    onNeedAvatars?: (queries: AvatarRequest[]) => void;
  } = $props();

  const ROW_H = 36;
  const OVERSCAN = 12;
  const MAX_LANES = 24;
  const laneW = $derived(showAvatars ? 20 : 16);
  const padX = 14;

  let brokenAvatars = $state<Record<string, boolean>>({});
  let bodyPreviews = $state.raw<Record<string, string>>({});
  const inflightPreviews = new Set<string>();

  const PALETTE = $derived(theme.current.lanes);
  const isDark = $derived(theme.current.mode === "dark");

  const WIP = "wip";
  const hasWork = $derived((work?.total ?? 0) > 0);
  const workSummary = $derived(
    [
      work?.staged ? `${work.staged} staged` : "",
      work?.unstaged ? `${work.unstaged} modified` : "",
      work?.untracked ? `${work.untracked} untracked` : "",
    ]
      .filter(Boolean)
      .join(" · "),
  );

  // Uncommitted changes are laid out as a pseudo commit on top of HEAD.
  const showWip = $derived(hasWork && !!head);
  const rows = $derived<GraphCommit[]>(
    showWip ? [{ hash: WIP, parents: [head], time: 0, author: "", email: "", subject: "" }, ...commits] : commits,
  );
  const layout = $derived(layoutGraph(rows, showWip, head));

  const laneX = (l: number) => padX + laneW / 2 + Math.min(l, MAX_LANES - 1) * laneW;

  // Virtual scrolling: only rows in (and near) the viewport are rendered.
  let scrollTop = $state(0);
  let viewH = $state(0);
  const start = $derived(Math.max(0, Math.floor(scrollTop / ROW_H) - OVERSCAN));
  const end = $derived(Math.min(rows.length, Math.ceil((scrollTop + (viewH || 700)) / ROW_H) + OVERSCAN));
  const visible = $derived(Array.from({ length: Math.max(0, end - start) }, (_, k) => start + k));
  let scroller: HTMLDivElement | undefined = $state();

  // Request GitHub avatars for any visible regular commit authors not yet resolved.
  $effect(() => {
    if (!showAvatars || !onNeedAvatars) return;
    const vis = visible;
    const allRows = rows;
    const known = avatars;
    const missing: AvatarRequest[] = [];
    const seen = new Set<string>();
    for (const r of vis) {
      const c = allRows[r];
      if (!c || c.hash === WIP || c.parents.length > 1) continue;
      const key = authorAvatarKey(c.author, c.email);
      if (key in known || seen.has(key)) continue;
      seen.add(key);
      missing.push({ key, name: c.author, email: c.email, sampleHash: c.hash });
    }
    if (missing.length > 0) {
      untrack(() => onNeedAvatars(missing));
    }
  });

  // Lazily fetch first-line commit body previews for commits resting in the viewport.
  $effect(() => {
    const path = repoPath;
    if (!path) return;
    const vis = visible;
    const allRows = rows;
    const known = bodyPreviews;
    const timer = setTimeout(() => {
      const missing: string[] = [];
      for (const r of vis) {
        const c = allRows[r];
        if (!c || c.hash === WIP) continue;
        if (c.hash in known || inflightPreviews.has(c.hash)) continue;
        missing.push(c.hash);
        if (missing.length >= 60) break;
      }
      if (missing.length === 0) return;
      for (const h of missing) inflightPreviews.add(h);
      GitService.GetCommitBodyPreviews(path, missing)
        .then((res) => {
          if (path !== repoPath || !res) return;
          const patch: Record<string, string> = {};
          for (const h of missing) {
            patch[h] = res[h] ?? "";
          }
          bodyPreviews = { ...bodyPreviews, ...patch };
        })
        .catch(() => {})
        .finally(() => {
          for (const h of missing) inflightPreviews.delete(h);
        });
    }, 45);
    return () => clearTimeout(timer);
  });

  function scrollToRow(r: number) {
    if (!scroller) return;
    const top = r * ROW_H;
    if (top >= scroller.scrollTop + ROW_H && top + 2 * ROW_H <= scroller.scrollTop + viewH) return;
    scroller.scrollTop = Math.max(0, top - viewH / 2 + ROW_H / 2);
  }

  // ---- Search: subject, author and hash of every loaded commit. ----
  let searchOpen = $state(false);
  let query = $state("");
  let activeQuery = $state("");
  let current = $state(-1);
  let landed = false;
  let searchInput: HTMLInputElement | undefined = $state();

  /** Scroll a commit into view (e.g. picked from the sidebar). */
  export async function revealCommit(hash: string) {
    await tick();
    const i = commits.findIndex((c) => c.hash === hash);
    if (i !== -1) scrollToRow(i + (showWip ? 1 : 0));
  }

  /** Open the search bar (toolbar button, Cmd/Ctrl+F) or refocus it. */
  export async function openSearch() {
    searchOpen = true;
    await tick();
    searchInput?.focus();
    searchInput?.select();
  }

  function closeSearch() {
    searchOpen = false;
    landed = false;
    query = "";
    activeQuery = "";
    current = -1;
  }

  $effect(() => {
    const q = query;
    const t = setTimeout(() => (activeQuery = q.trim()), 60);
    return () => clearTimeout(t);
  });

  const index = $derived(searchOpen ? buildSearchIndex(commits) : null);
  const matches = $derived(index && activeQuery ? findMatches(index, activeQuery) : null);
  const isMatch = $derived.by(() => {
    if (!matches) return null;
    const mask = new Uint8Array(commits.length);
    for (const i of matches) mask[i] = 1;
    return mask;
  });
  const wipOffset = $derived(showWip ? 1 : 0);

  $effect(() => {
    const m = matches;
    untrack(() => {
      current = m && m.length > 0 ? 0 : -1;
      landed = false;
      if (current === 0) scrollToRow(m![0] + wipOffset);
    });
  });

  function step(dir: 1 | -1) {
    if (!matches || matches.length === 0) return;
    if (landed || current < 0) current = (current + dir + matches.length) % matches.length;
    landed = true;
    const i = matches[current];
    scrollToRow(i + wipOffset);
    onSelectCommit(commits[i].hash);
  }

  function onSearchKey(e: KeyboardEvent) {
    if (e.key === "Escape") {
      e.preventDefault();
      closeSearch();
    } else if (e.key === "Tab" && matches && matches.length > 0) {
      e.preventDefault();
      step(e.shiftKey ? -1 : 1);
    } else if (e.key === "Enter" || e.key === "ArrowDown") {
      e.preventDefault();
      if (query.trim() !== activeQuery) {
        activeQuery = query.trim();
        void tick().then(() => step(1));
      } else step(e.shiftKey ? -1 : 1);
    } else if (e.key === "ArrowUp") {
      e.preventDefault();
      step(-1);
    }
  }

  const lanesShown = $derived.by(() => {
    const { lane, edgeStart, edges } = layout;
    let max = 0;
    for (let r = start; r < end; r++) if (lane[r] > max) max = lane[r];
    const stop = edgeStart[Math.min(end + 1, rows.length + 1)] * EDGE_STRIDE;
    for (let i = edgeStart[start] * EDGE_STRIDE; i < stop; i += EDGE_STRIDE) {
      if (edges[i] > max) max = edges[i];
      if (edges[i + 1] > max) max = edges[i + 1];
    }
    return Math.min(MAX_LANES, Math.max(2, max + 1));
  });
  const graphW = $derived(Math.max(58, lanesShown * laneW + padX * 2));

  type RailSeg = { d: string; color: number };
  type ElbowItem = { from: number; to: number; color: number };

  /**
   * Builds orthogonal GitKraken-style metro rails for row `r` inside a clipped
   * `[0, ROW_H]` SVG:
   * - Continuing lanes run straight vertically.
   * - Converging branches arrive vertically from `y = 0` and round a 90° corner
   *   horizontally into row `r`'s node.
   * - Forking merge branches leave row `r`'s node horizontally and round a 90°
   *   corner vertically down toward `y = ROW_H`.
   * Multiple elbows sharing the same side of a node are subtly staggered around
   * `cy` so incoming and outgoing branches never overlap or cross.
   */
  function rowRails(r: number): { straight: RailSeg[]; curved: RailSeg[] } {
    const straight: RailSeg[] = [];
    const curved: RailSeg[] = [];
    const cy = ROW_H / 2;
    const nodeLane = layout.lane[r];
    const { edgeStart, edges } = layout;

    const topVert: { lane: number; color: number; matched?: boolean }[] = [];
    const botVert: { lane: number; color: number }[] = [];
    const inConverges: ElbowItem[] = [];
    const outForks: ElbowItem[] = [];

    for (let e = edgeStart[r]; e < edgeStart[r + 1]; e++) {
      const base = e * EDGE_STRIDE;
      const from = edges[base];
      const to = edges[base + 1];
      const col = edges[base + 2];
      const kind = edges[base + 3];
      if (from >= MAX_LANES && to >= MAX_LANES) continue;
      if (kind === EDGE_CONVERGE && from !== to) {
        inConverges.push({ from, to, color: col });
      } else {
        const l = kind === EDGE_FORK ? to : from;
        if (l < MAX_LANES) topVert.push({ lane: l, color: col });
      }
    }

    for (let e = edgeStart[r + 1]; e < edgeStart[r + 2]; e++) {
      const base = e * EDGE_STRIDE;
      const from = edges[base];
      const to = edges[base + 1];
      const col = edges[base + 2];
      const kind = edges[base + 3];
      if (from >= MAX_LANES && to >= MAX_LANES) continue;
      if (kind === EDGE_FORK && from !== to) {
        outForks.push({ from, to, color: col });
      } else if (from < MAX_LANES) {
        botVert.push({ lane: from, color: col });
      }
    }

    for (const b of botVert) {
      const match = topVert.find((t) => !t.matched && t.lane === b.lane && t.color === b.color);
      const x = laneX(b.lane);
      if (match) {
        match.matched = true;
        straight.push({ d: `M${x} 0V${ROW_H}`, color: b.color });
      } else {
        straight.push({ d: `M${x} ${cy}V${ROW_H}`, color: b.color });
      }
    }
    for (const t of topVert) {
      if (!t.matched) {
        const x = laneX(t.lane);
        straight.push({ d: `M${x} 0V${cy}`, color: t.color });
      }
    }

    const emitSide = (isRight: boolean) => {
      const sideIn = inConverges
        .filter((it) => (isRight ? it.from > nodeLane : it.from < nodeLane))
        .sort((a, b) => Math.abs(a.from - nodeLane) - Math.abs(b.from - nodeLane));
      const sideOut = outForks
        .filter((it) => (isRight ? it.to > nodeLane : it.to < nodeLane))
        .sort((a, b) => Math.abs(b.to - nodeLane) - Math.abs(a.to - nodeLane));

      const total = sideIn.length + sideOut.length;
      if (total === 0) return;

      const halfSpan = total === 1 ? 0 : Math.min(3.5, (total - 1) * 3);
      const slotY = (idx: number) => (total === 1 ? cy : cy - halfSpan + (2 * halfSpan * idx) / (total - 1));

      let slot = 0;
      for (const it of sideIn) {
        const yIn = slotY(slot++);
        const x0 = laneX(it.from);
        const x1 = laneX(it.to);
        const dir = x1 > x0 ? 1 : -1;
        const rad = Math.min(6, Math.abs(x1 - x0) / 2, Math.max(2, yIn - 1));
        curved.push({
          d: `M${x0} 0V${yIn - rad}Q${x0} ${yIn} ${x0 + dir * rad} ${yIn}H${x1}`,
          color: it.color,
        });
      }
      for (const it of sideOut) {
        const yOut = slotY(slot++);
        const x0 = laneX(it.from);
        const x1 = laneX(it.to);
        const dir = x1 > x0 ? 1 : -1;
        const rad = Math.min(6, Math.abs(x1 - x0) / 2, Math.max(2, ROW_H - yOut - 1));
        curved.push({
          d: `M${x0} ${yOut}H${x1 - dir * rad}Q${x1} ${yOut} ${x1} ${yOut + rad}V${ROW_H}`,
          color: it.color,
        });
      }
    };

    emitSide(true);
    emitSide(false);

    return { straight, curved };
  }

  type DisplayBadge = {
    key: string;
    label: string;
    kind: "head-branch" | "branch" | "remote" | "tag";
    syncedRemote: boolean;
    tooltip: string;
  };

  function buildBadges(hash: string): { primary: DisplayBadge | null; extraCount: number; allTooltip: string } {
    const raw = refsByHash.get(hash);
    if (!raw || raw.length === 0) return { primary: null, extraCount: 0, allTooltip: "" };

    const locals = raw.filter((r) => r.kind === "branch");
    const remotes = raw.filter((r) => r.kind === "remote");
    const tags = raw.filter((r) => r.kind === "tag");

    const consumedRemotes = new Set<string>();
    const list: DisplayBadge[] = [];

    const sortedLocals = [...locals].sort(
      (a, b) => Number(b.name === branch) - Number(a.name === branch) || a.name.localeCompare(b.name),
    );

    for (const loc of sortedLocals) {
      const matchingRemotes = remotes.filter((rem) => rem.name.endsWith("/" + loc.name));
      for (const mr of matchingRemotes) consumedRemotes.add(mr.name);
      const isCurrent = loc.name === branch && hash === head;
      list.push({
        key: `b:${loc.name}`,
        label: loc.name,
        kind: isCurrent ? "head-branch" : "branch",
        syncedRemote: matchingRemotes.length > 0,
        tooltip:
          matchingRemotes.length > 0
            ? `${loc.name} (synced with ${matchingRemotes.map((m) => m.name).join(", ")})`
            : loc.name,
      });
    }

    for (const tag of [...tags].sort((a, b) => b.name.localeCompare(a.name, undefined, { numeric: true }))) {
      list.push({
        key: `t:${tag.name}`,
        label: tag.name,
        kind: "tag",
        syncedRemote: false,
        tooltip: `Tag: ${tag.name}`,
      });
    }

    for (const rem of [...remotes].sort((a, b) => a.name.localeCompare(b.name))) {
      if (consumedRemotes.has(rem.name)) continue;
      list.push({
        key: `r:${rem.name}`,
        label: rem.name,
        kind: "remote",
        syncedRemote: false,
        tooltip: `Remote: ${rem.name}`,
      });
    }

    const tooltipLines = list.map((b) => b.tooltip);
    return {
      primary: list[0] ?? null,
      extraCount: Math.max(0, list.length - 1),
      allTooltip: tooltipLines.join(" · "),
    };
  }

  function commitTimeGroup(unixSec: number, nowSec: number): string {
    const age = Math.max(0, nowSec - unixSec);
    if (age < 86400) return "today";
    if (age < 172800) return "yesterday";
    if (age < 604800) return `${Math.floor(age / 86400)} days ago`;
    if (age < 2592000) {
      const w = Math.max(1, Math.round(age / 604800));
      return w === 1 ? "a week ago" : `${w} weeks ago`;
    }
    if (age < 31536000) {
      const m = Math.max(1, Math.round(age / 2592000));
      return m === 1 ? "a month ago" : `${m} months ago`;
    }
    const y = Math.max(1, Math.round(age / 31536000));
    return y === 1 ? "a year ago" : `${y} years ago`;
  }

  function timeDividerAt(r: number, nowSec: number): string {
    if (r <= wipOffset) return "";
    const cur = rows[r];
    const prev = rows[r - 1];
    if (!cur || !prev || cur.hash === WIP || prev.hash === WIP) return "";
    if (prev.time < cur.time) return "";
    const curGroup = commitTimeGroup(cur.time, nowSec);
    const prevGroup = commitTimeGroup(prev.time, nowSec);
    return curGroup !== prevGroup ? curGroup : "";
  }
</script>

<section class="@container flex min-w-0 flex-1 flex-col bg-app-bg">
  <div class="flex h-7 shrink-0 items-center border-b border-app-border/70 bg-app-bar/40 font-mono text-[10px] tracking-wider text-app-muted uppercase">
    <div class="w-44 shrink-0 truncate px-2.5 @max-md:w-32">BRANCH / TAG</div>
    <div class="shrink-0 truncate px-2" style="width: {graphW}px">GRAPH</div>
    <div class="min-w-0 flex-1 px-3">COMMIT MESSAGE</div>
  </div>

  {#if searchOpen}
    <div class="flex h-9 shrink-0 items-center gap-2 border-b border-app-border bg-app-panel px-3">
      <IconSearch class="size-3.5 shrink-0 text-app-muted" />
      <input
        bind:this={searchInput}
        bind:value={query}
        onkeydown={onSearchKey}
        class="min-w-0 flex-1 bg-transparent text-sm text-app-text outline-none placeholder:text-app-muted"
        placeholder="Search commits: message, author or hash"
        spellcheck="false"
        autocomplete="off"
      />
      <span class="shrink-0 text-xs text-app-muted tabular-nums">
        {#if matches}
          {matches.length === 0
            ? "No results"
            : `${(current + 1).toLocaleString()} of ${matches.length.toLocaleString()}`}
        {/if}
      </span>
      <button
        class="rounded-md p-1 text-app-muted hover:bg-app-hover hover:text-app-text disabled:opacity-40"
        title="Previous (Shift+Enter or Shift+Tab)"
        disabled={!matches?.length}
        onclick={() => step(-1)}
      >
        <IconUp class="size-3.5" />
      </button>
      <button
        class="rounded-md p-1 text-app-muted hover:bg-app-hover hover:text-app-text disabled:opacity-40"
        title="Next (Enter or Tab)"
        disabled={!matches?.length}
        onclick={() => step(1)}
      >
        <IconDown class="size-3.5" />
      </button>
      <button class="rounded-md p-1 text-app-muted hover:bg-app-hover hover:text-app-text" title="Close (Esc)" onclick={closeSearch}>
        <IconX class="size-3.5" />
      </button>
    </div>
  {/if}

  {#if error}
    <div class="m-3 flex items-center gap-3 rounded-md border border-red-900 bg-red-950/40 px-3 py-2 text-sm text-red-300">
      <span class="min-w-0 flex-1 break-words">{error}</span>
      {#if errorActionLabel && onErrorAction}
        <button
          class="shrink-0 rounded-md border border-red-800 bg-red-900/50 px-2.5 py-1 text-xs font-medium text-red-200 hover:bg-red-900"
          onclick={onErrorAction}
        >
          {errorActionLabel}
        </button>
      {/if}
    </div>
  {/if}

  {#if rows.length === 0 && !loading && !error}
    <div class="flex flex-1 flex-col items-center justify-center gap-3 text-app-muted">
      <IconFolderOpen class="size-10" />
      <p class="text-sm">Open a Git repository to get started</p>
      <button class="rounded-md bg-app-primary px-4 py-1.5 text-sm font-medium text-app-on-primary hover:brightness-110" onclick={onOpen}>
        Open Repository
      </button>
    </div>
  {:else}
    {@const nowSec = Math.floor(Date.now() / 1000)}
    <div
      class="min-h-0 flex-1 overflow-y-auto"
      bind:this={scroller}
      bind:clientHeight={viewH}
      onscroll={(e) => (scrollTop = e.currentTarget.scrollTop)}
    >
      <div class="relative" style="height: {rows.length * ROW_H}px">
        <div class="absolute inset-x-0" style="top: {start * ROW_H}px">
          {#each visible as r (rows[r].hash)}
            {@const c = rows[r]}
            {@const isWip = c.hash === WIP}
            {@const isHead = !isWip && c.hash === head}
            {@const isMerge = !isWip && c.parents.length > 1}
            {@const isSelected = selected === c.hash}
            {@const color = PALETTE[layout.color[r]]}
            {@const rails = rowRails(r)}
            {@const cx = laneX(layout.lane[r])}
            {@const cy = ROW_H / 2}
            {@const badgeInfo = isWip ? { primary: null, extraCount: 0, allTooltip: "" } : buildBadges(c.hash)}
            {@const hasRefLeader = !!badgeInfo.primary}
            {@const ci = r - wipOffset}
            {@const dimmed = isMatch !== null && (isWip || isMatch[ci] === 0)}
            {@const isCurrent = matches !== null && current >= 0 && matches[current] === ci && !isWip}
            {@const avatarKey = !isWip ? authorAvatarKey(c.author, c.email) : ""}
            {@const avatarUrl = !isWip && showAvatars ? avatars[avatarKey] : ""}
            {@const hasAvatar = !!avatarUrl && !brokenAvatars[avatarUrl]}
            {@const identicon = !isWip && !isMerge && showAvatars && !hasAvatar ? authorIdenticon(avatarKey) : null}
            {@const bodyPreview = !isWip ? (bodyPreviews[c.hash] ?? "") : ""}
            {@const timeDivider = timeDividerAt(r, nowSec)}
            {@const rowTip = isWip
              ? `${work?.total ?? 0} uncommitted changes${workSummary ? ` (${workSummary})` : ""}`
              : `${c.subject} — ${c.author} · ${c.hash.slice(0, 7)} · ${relativeTime(c.time)}`}

            <button
              class="group relative flex w-full items-stretch text-left text-[13px] transition-colors duration-75 {isSelected
                ? ''
                : 'hover:bg-app-hover/65'} {isCurrent ? 'outline outline-1 -outline-offset-1 outline-app-accent' : ''}"
              style="height: {ROW_H}px; {isSelected
                ? `background-color: color-mix(in srgb, ${isWip ? 'var(--color-app-accent)' : color} ${isDark ? '22%' : '16%'}, transparent);`
                : ''}"
              onclick={() => (isWip ? onSelectWip() : onSelectCommit(c.hash))}
            >
              {#if timeDivider}
                <div class="pointer-events-none absolute inset-x-0 top-0 z-10 h-px bg-app-border/85"></div>
                <span
                  class="pointer-events-none absolute top-0 right-3 z-20 -translate-y-1/2 rounded border border-app-border bg-app-panel px-2 py-0.5 text-[10.5px] leading-tight font-medium text-app-muted shadow-xs"
                >
                  {timeDivider}
                </span>
              {/if}

              <!-- Left Ref Gutter (BRANCH / TAG pills + horizontal leader line into commit node) -->
              <div class="relative flex h-full w-44 shrink-0 items-center pl-2.5 @max-md:w-32 {dimmed ? 'opacity-35' : ''}">
                {#if isWip}
                  <div class="relative z-10 inline-flex items-center gap-1 rounded-[4px] border border-dashed border-app-accent bg-app-panel px-2 py-0.5 text-[11px] font-medium text-app-accent">
                    <IconPencil class="size-3 shrink-0" />
                    <span>WIP</span>
                  </div>
                  <div
                    class="h-px flex-1"
                    style="background: repeating-linear-gradient(to right, var(--color-app-accent) 0 3px, transparent 3px 6px); opacity: 0.55;"
                  ></div>
                {:else if badgeInfo.primary}
                  {@const b = badgeInfo.primary}
                  <!-- Continuous horizontal leader line running behind opaque pills to the right edge of the ref gutter -->
                  <div
                    class="pointer-events-none absolute top-1/2 right-0 left-3 h-px -translate-y-1/2"
                    style="background-color: color-mix(in srgb, {color} 52%, transparent);"
                  ></div>

                  <div class="relative z-10 flex max-w-full min-w-0 items-center gap-1 pr-1.5" use:tooltip={badgeInfo.allTooltip}>
                    {#if b.kind === "head-branch"}
                      <span
                        class="inline-flex h-[22px] max-w-[126px] items-center gap-1 rounded-[4px] px-1.5 text-[11px] font-semibold text-app-text @max-md:max-w-[88px]"
                        style="background-color: color-mix(in srgb, {color} {isDark ? '28%' : '20%'}, var(--color-app-panel)); border: 1px solid color-mix(in srgb, {color} 62%, var(--color-app-border));"
                      >
                        <IconCheck class="size-3 shrink-0" style="color: {color}" />
                        <span class="truncate">{b.label}</span>
                        <IconLaptop class="size-3 shrink-0 opacity-80" />
                        {#if b.syncedRemote}
                          {#if hasAvatar}
                            <img src={avatarUrl} alt="" class="size-3 shrink-0 rounded-[2px] object-cover" referrerpolicy="no-referrer" />
                          {:else}
                            <IconCloud class="size-3 shrink-0 opacity-90" style="color: {color}" />
                          {/if}
                        {/if}
                      </span>
                    {:else if b.kind === "branch"}
                      <span
                        class="inline-flex h-[22px] max-w-[126px] items-center gap-1 rounded-[4px] px-1.5 text-[11px] font-medium text-app-text @max-md:max-w-[88px]"
                        style="background-color: color-mix(in srgb, {color} {isDark ? '18%' : '14%'}, var(--color-app-panel)); border: 1px solid color-mix(in srgb, {color} 46%, var(--color-app-border));"
                      >
                        <span class="truncate">{b.label}</span>
                        <IconLaptop class="size-3 shrink-0 opacity-75" />
                        {#if b.syncedRemote}
                          <IconCloud class="size-3 shrink-0 opacity-85" style="color: {color}" />
                        {/if}
                      </span>
                    {:else if b.kind === "tag"}
                      <span
                        class="inline-flex h-[22px] max-w-[126px] items-center gap-1.5 rounded-[4px] px-1.5 text-[11px] font-medium text-app-text @max-md:max-w-[88px]"
                        style="background-color: color-mix(in srgb, {color} {isDark ? '16%' : '12%'}, var(--color-app-panel)); border: 1px solid color-mix(in srgb, {color} 42%, var(--color-app-border));"
                      >
                        <span class="truncate">{b.label}</span>
                        <IconTag class="size-3 shrink-0 opacity-85" style="color: {color}" />
                      </span>
                    {:else}
                      <span
                        class="inline-flex h-[22px] max-w-[126px] items-center gap-1 rounded-[4px] px-1.5 text-[11px] font-medium text-app-muted @max-md:max-w-[88px]"
                        style="background-color: color-mix(in srgb, {color} {isDark ? '14%' : '10%'}, var(--color-app-panel)); border: 1px solid color-mix(in srgb, {color} 36%, var(--color-app-border));"
                      >
                        <IconCloud class="size-3 shrink-0" style="color: {color}" />
                        <span class="truncate">{b.label}</span>
                      </span>
                    {/if}

                    {#if badgeInfo.extraCount > 0}
                      <span
                        class="inline-flex h-[22px] shrink-0 items-center rounded-[4px] px-1.5 text-[10.5px] font-medium text-app-text/85 tabular-nums"
                        style="background-color: color-mix(in srgb, {color} {isDark ? '18%' : '12%'}, var(--color-app-panel)); border: 1px solid color-mix(in srgb, {color} 42%, var(--color-app-border));"
                      >
                        +{badgeInfo.extraCount}
                      </span>
                    {/if}
                  </div>
                {/if}
              </div>

              <!-- Center Graph Column (clipped per row so SVG rails never bleed over neighbor avatars) -->
              <div class="relative h-full shrink-0 overflow-hidden border-r border-app-border/35" style="width: {graphW}px">
                <svg class="block" width={graphW} height={ROW_H} aria-hidden="true">
                  <!-- Subtle horizontal swimlane band extending from the commit node across the graph column -->
                  {#if !isSelected && !isWip}
                    <rect
                      x={cx}
                      y="2"
                      width={Math.max(0, graphW - cx)}
                      height={ROW_H - 4}
                      fill={color}
                      fill-opacity={isDark ? 0.1 : 0.11}
                    />
                  {/if}

                  <!-- Leader line continuation from the left ref gutter straight into the commit node -->
                  {#if isWip}
                    <line
                      x1="0"
                      y1={cy}
                      x2={cx}
                      y2={cy}
                      stroke="var(--color-app-accent)"
                      stroke-opacity="0.55"
                      stroke-width="1"
                      stroke-dasharray="3 3"
                    />
                  {:else if hasRefLeader}
                    <line x1="0" y1={cy} x2={cx} y2={cy} stroke={color} stroke-opacity="0.52" stroke-width="1" />
                  {/if}

                  <!-- Straight vertical metro rails -->
                  {#each rails.straight as seg, k (`s:${k}`)}
                    <path
                      d={seg.d}
                      fill="none"
                      stroke={PALETTE[seg.color]}
                      stroke-width="2.15"
                      stroke-dasharray={seg.color === WIP_COLOR ? "3 3" : undefined}
                    />
                  {/each}

                  <!-- Orthogonal rounded-elbow fork & converge rails -->
                  {#each rails.curved as seg, k (`c:${k}`)}
                    <path d={seg.d} fill="none" stroke="var(--color-app-bg)" stroke-width="4.4" stroke-linejoin="round" />
                    <path
                      d={seg.d}
                      fill="none"
                      stroke={PALETTE[seg.color]}
                      stroke-width="2.15"
                      stroke-linejoin="round"
                      stroke-dasharray={seg.color === WIP_COLOR ? "3 3" : undefined}
                    />
                  {/each}

                  <!-- Commit / Merge / WIP Nodes -->
                  {#if isWip}
                    <circle cx={cx} cy={cy} r="9" fill="var(--color-app-bg)" />
                    <circle
                      cx={cx}
                      cy={cy}
                      r="7"
                      fill="var(--color-app-panel)"
                      stroke="var(--color-app-accent)"
                      stroke-width="2"
                      stroke-dasharray="3 2"
                    />
                    <circle cx={cx} cy={cy} r="2.2" fill="var(--color-app-accent)" />
                  {:else if isMerge}
                    <!-- Merge commits: compact solid filled dot in the branch rail color -->
                    <circle cx={cx} cy={cy} r="7" fill="var(--color-app-bg)" />
                    <circle cx={cx} cy={cy} r="5.2" fill={color} />
                    {#if isHead}
                      <circle cx={cx} cy={cy} r="7.2" fill="none" stroke={color} stroke-opacity="0.45" stroke-width="1.25" />
                    {/if}
                  {:else if !showAvatars}
                    <circle cx={cx} cy={cy} r="8" fill="var(--color-app-bg)" />
                    <circle cx={cx} cy={cy} r="5.75" fill="var(--color-app-bg)" stroke={color} stroke-width="2.4" />
                    {#if isHead}
                      <circle cx={cx} cy={cy} r="2.4" fill={color} />
                    {/if}
                  {/if}
                </svg>

                {#if !isWip && !isMerge && showAvatars}
                  {#if hasAvatar}
                    <img
                      src={avatarUrl}
                      alt=""
                      loading="lazy"
                      decoding="async"
                      referrerpolicy="no-referrer"
                      onerror={() => (brokenAvatars[avatarUrl] = true)}
                      class="pointer-events-none absolute top-1/2 size-[22px] -translate-x-1/2 -translate-y-1/2 rounded-full bg-app-bg object-cover"
                      style="left: {cx}px; border: 2.5px solid {color}; box-shadow: 0 0 0 1.5px var(--color-app-bg);"
                    />
                  {:else if identicon}
                    <div
                      class="pointer-events-none absolute top-1/2 size-[22px] -translate-x-1/2 -translate-y-1/2 overflow-hidden rounded-full"
                      style="left: {cx}px; background-color: {identicon.bg}; border: 2.5px solid {color}; box-shadow: 0 0 0 1.5px var(--color-app-bg);"
                    >
                      <svg class="block size-full" viewBox="-0.85 -0.85 6.7 6.7" aria-hidden="true">
                        <path d={identicon.path} fill={identicon.fg} shape-rendering="crispEdges" />
                      </svg>
                    </div>
                  {/if}
                {/if}
              </div>

              <!-- Right Commit Message Column (aligned subjects + inline muted body preview) -->
              <div class="flex min-w-0 flex-1 items-center px-3 {dimmed ? 'opacity-35' : ''}" use:tooltip={rowTip}>
                {#if isWip}
                  <span class="truncate text-app-muted italic">
                    {work?.total} uncommitted {work?.total === 1 ? "change" : "changes"}
                  </span>
                  {#if workSummary || work?.conflicted}
                    <span class="ml-2 truncate text-xs text-app-muted/80">
                      — {workSummary}{workSummary && work?.conflicted ? " · " : ""}{#if work?.conflicted}<span
                          class="font-medium text-amber-400">{work.conflicted} conflicted</span
                        >{/if}
                    </span>
                  {/if}
                {:else}
                  {@const hl = isMatch && !dimmed ? highlight(c.subject, activeQuery) : null}
                  <div class="min-w-0 flex-1 truncate">
                    <span
                      class="{isHead || isSelected
                        ? 'font-medium text-app-text'
                        : isMerge
                          ? 'text-app-text/85'
                          : 'text-app-text'}"
                    >
                      {#if hl}{hl[0]}<mark class="rounded-sm bg-amber-400/30 text-app-text">{hl[1]}</mark>{hl[2]}{:else}{c.subject}{/if}
                    </span>
                    {#if bodyPreview}
                      <span class="ml-2.5 text-app-muted/75">{bodyPreview}</span>
                    {/if}
                  </div>
                {/if}
              </div>
            </button>
          {/each}
        </div>
      </div>
    </div>
  {/if}
</section>
