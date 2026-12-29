<script lang="ts">
  import type { Ref, WorkingStatus } from "../../../bindings/gitgummy/internal/git/models";
  import { authorAvatarKey, layoutGraph, WIP_COLOR, type GraphCommit } from "../graph";
  import { relativeTime } from "../format";
  import { buildSearchIndex, findMatches, highlight } from "../search";
  import { tick, untrack } from "svelte";
  import IconSearch from "~icons/lucide/search";
  import IconUp from "~icons/lucide/chevron-up";
  import IconDown from "~icons/lucide/chevron-down";
  import IconX from "~icons/lucide/x";
  import IconCheck from "~icons/lucide/check";
  import IconBranch from "~icons/lucide/git-branch";
  import IconMerge from "~icons/lucide/git-merge";
  import IconPencil from "~icons/lucide/pencil";
  import IconTag from "~icons/lucide/tag";
  import IconCloud from "~icons/lucide/cloud";
  import IconFolderOpen from "~icons/lucide/folder-open";

  type AvatarRequest = { key: string; name: string; email: string; sampleHash: string };

  let {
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
    showAvatars = false,
    avatars = {},
    onNeedAvatars,
  }: {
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

  const ROW_H = 44;
  const OVERSCAN = 12;
  const MAX_LANES = 24;
  const laneW = $derived(showAvatars ? 22 : 16);
  const padX = 10;
  let brokenAvatars = $state<Record<string, boolean>>({});
  const PALETTE = ["#3aa0d8", "#e5534b", "#57ab5a", "#d29922", "#b083f0", "#39c5cf", "#f47067", "#e275ad", "#3aa0d8"];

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
  const layout = $derived(layoutGraph(rows, showWip));

  const laneX = (l: number) => padX + laneW / 2 + Math.min(l, MAX_LANES - 1) * laneW;

  // Virtual scrolling: only rows in (and near) the viewport are rendered.
  let scrollTop = $state(0);
  let viewH = $state(0);
  const start = $derived(Math.max(0, Math.floor(scrollTop / ROW_H) - OVERSCAN));
  const end = $derived(Math.min(rows.length, Math.ceil((scrollTop + (viewH || 700)) / ROW_H) + OVERSCAN));
  const visible = $derived(Array.from({ length: Math.max(0, end - start) }, (_, k) => start + k));
  let scroller: HTMLDivElement | undefined = $state();

  // Request GitHub avatars for any visible commit authors not yet resolved.
  $effect(() => {
    if (!showAvatars || !onNeedAvatars) return;
    const vis = visible;
    const allRows = rows;
    const known = avatars;
    const missing: AvatarRequest[] = [];
    const seen = new Set<string>();
    for (const r of vis) {
      const c = allRows[r];
      if (!c || c.hash === WIP) continue;
      const key = authorAvatarKey(c.author, c.email);
      if (key in known || seen.has(key)) continue;
      seen.add(key);
      missing.push({ key, name: c.author, email: c.email, sampleHash: c.hash });
    }
    if (missing.length > 0) {
      untrack(() => onNeedAvatars(missing));
    }
  });

  function scrollToRow(r: number) {
    if (!scroller) return;
    const top = r * ROW_H;
    // Leave the row where it is if it is already comfortably in view.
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

  // Built once per loaded history while search is open (~20 ms for 100k commits).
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
    for (let i = edgeStart[start] * 3; i < edgeStart[Math.min(end + 1, rows.length + 1)] * 3; i += 3) {
      if (edges[i] > max) max = edges[i];
      if (edges[i + 1] > max) max = edges[i + 1];
    }
    return Math.min(MAX_LANES, Math.max(2, Math.ceil((max + 1) / 2) * 2));
  });
  const graphW = $derived(Math.max(64, lanesShown * laneW + padX * 2));

  type RailSeg = { d: string; color: number; curved: boolean };

  /**
   * Metro-rail curve between (x0, y0) and (x1, y1) where y1 - y0 = ROW_H.
   * Each row renders both incoming [-ROW_H/2 .. ROW_H/2] and outgoing
   * [ROW_H/2 .. 3*ROW_H/2] halves inside a clipped [0, ROW_H] SVG underneath
   * its own node/avatar, so lines never paint on top of neighbor nodes.
   */
  function metroPath(x0: number, x1: number, y0: number, y1: number): string {
    if (x0 === x1) return `M${x0} ${y0}V${y1}`;
    const ym = (y0 + y1) / 2;
    const bend = 11;
    return `M${x0} ${y0}L${x0} ${ym - bend}C${x0} ${ym} ${x1} ${ym} ${x1} ${ym + bend}L${x1} ${y1}`;
  }

  function rowRails(r: number): { straight: RailSeg[]; curved: RailSeg[] } {
    const straight: RailSeg[] = [];
    const curved: RailSeg[] = [];
    const pushSeg = (from: number, to: number, color: number, y0: number, y1: number) => {
      if (from >= MAX_LANES && to >= MAX_LANES) return;
      const x0 = laneX(from);
      const x1 = laneX(to);
      const isCurved = x0 !== x1;
      const seg: RailSeg = { d: metroPath(x0, x1, y0, y1), color, curved: isCurved };
      if (isCurved) curved.push(seg);
      else straight.push(seg);
    };

    const { edgeStart, edges } = layout;
    for (let e = edgeStart[r]; e < edgeStart[r + 1]; e++) {
      pushSeg(edges[e * 3], edges[e * 3 + 1], edges[e * 3 + 2], -ROW_H / 2, ROW_H / 2);
    }
    for (let e = edgeStart[r + 1]; e < edgeStart[r + 2]; e++) {
      pushSeg(edges[e * 3], edges[e * 3 + 1], edges[e * 3 + 2], ROW_H / 2, (3 * ROW_H) / 2);
    }
    return { straight, curved };
  }

  type DisplayBadge = {
    key: string;
    label: string;
    kind: "head-branch" | "branch" | "remote" | "tag";
    syncedRemote: boolean;
    tooltip: string;
  };

  function buildBadges(hash: string): { shown: DisplayBadge[]; extraCount: number; allTooltip: string } {
    const raw = refsByHash.get(hash);
    if (!raw || raw.length === 0) return { shown: [], extraCount: 0, allTooltip: "" };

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

    return {
      shown: list.slice(0, 3),
      extraCount: Math.max(0, list.length - 3),
      allTooltip: raw.map((r) => r.name).join("\n"),
    };
  }
</script>

<section class="@container flex min-w-0 flex-1 flex-col bg-app-bg">
  <div class="flex h-8 shrink-0 items-center border-b border-app-border font-mono text-[11px] tracking-wide text-app-muted">
    <div class="shrink-0 truncate border-r border-app-border px-3" style="width: {graphW}px">GRAPH</div>
    <div class="min-w-0 flex-1 px-3">COMMIT MESSAGE</div>
    <div class="w-40 shrink-0 border-l border-app-border px-3 @max-lg:hidden">AUTHOR</div>
    <div class="w-24 shrink-0 border-l border-app-border px-3 @max-md:hidden">SHA</div>
    <div class="w-28 shrink-0 border-l border-app-border px-3 text-right @max-xl:hidden">DATE</div>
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
        class="rounded p-1 text-app-muted hover:bg-app-hover hover:text-app-text disabled:opacity-40"
        title="Previous (Shift+Enter or Shift+Tab)"
        disabled={!matches?.length}
        onclick={() => step(-1)}
      >
        <IconUp class="size-3.5" />
      </button>
      <button
        class="rounded p-1 text-app-muted hover:bg-app-hover hover:text-app-text disabled:opacity-40"
        title="Next (Enter or Tab)"
        disabled={!matches?.length}
        onclick={() => step(1)}
      >
        <IconDown class="size-3.5" />
      </button>
      <button class="rounded p-1 text-app-muted hover:bg-app-hover hover:text-app-text" title="Close (Esc)" onclick={closeSearch}>
        <IconX class="size-3.5" />
      </button>
    </div>
  {/if}

  {#if error}
    <div class="m-3 flex items-center gap-3 rounded border border-red-900 bg-red-950/40 px-3 py-2 text-sm text-red-300">
      <span class="min-w-0 flex-1 break-words">{error}</span>
      {#if errorActionLabel && onErrorAction}
        <button
          class="shrink-0 rounded border border-red-800 bg-red-900/50 px-2.5 py-1 text-xs font-medium text-red-200 hover:bg-red-900"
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
      <button class="rounded bg-app-accent px-4 py-1.5 text-sm font-medium text-white hover:brightness-110" onclick={onOpen}>
        Open Repository
      </button>
    </div>
  {:else}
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
            {@const badgeInfo = isWip ? { shown: [], extraCount: 0, allTooltip: "" } : buildBadges(c.hash)}
            {@const ci = r - wipOffset}
            {@const dimmed = isMatch !== null && (isWip || isMatch[ci] === 0)}
            {@const isCurrent = matches !== null && current >= 0 && matches[current] === ci && !isWip}
            {@const avatarUrl = !isWip && showAvatars ? avatars[authorAvatarKey(c.author, c.email)] : ""}
            {@const hasAvatar = !!avatarUrl && !brokenAvatars[avatarUrl]}

            <button
              class="relative flex w-full items-stretch border-b border-app-border/40 text-left text-sm hover:bg-app-hover {isSelected
                ? 'bg-app-accent/15'
                : ''} {isCurrent ? 'outline outline-1 -outline-offset-1 outline-app-accent' : ''}"
              style="height: {ROW_H}px"
              onclick={() => (isWip ? onSelectWip() : onSelectCommit(c.hash))}
            >
              <!-- Graph Rail Column (clipped per row so lines never paint over neighbor nodes or avatars) -->
              <div class="relative h-full shrink-0 overflow-hidden border-r border-app-border/50" style="width: {graphW}px">
                <svg class="block" width={graphW} height={ROW_H} aria-hidden="true">
                  {#each rails.straight as seg, k (`s:${k}`)}
                    <path
                      d={seg.d}
                      fill="none"
                      stroke={PALETTE[seg.color]}
                      stroke-width="2"
                      stroke-linecap="round"
                      stroke-dasharray={seg.color === WIP_COLOR ? "3 3" : undefined}
                    />
                  {/each}

                  {#each rails.curved as seg, k (`c:${k}`)}
                    <path d={seg.d} fill="none" stroke="var(--color-app-bg)" stroke-width="5" stroke-linecap="round" />
                    <path
                      d={seg.d}
                      fill="none"
                      stroke={PALETTE[seg.color]}
                      stroke-width="2"
                      stroke-linecap="round"
                      stroke-dasharray={seg.color === WIP_COLOR ? "3 3" : undefined}
                    />
                  {/each}

                  {#if isWip}
                    <circle cx={cx} cy={cy} r="7.5" fill="var(--color-app-bg)" />
                    <circle
                      cx={cx}
                      cy={cy}
                      r="5.5"
                      fill="var(--color-app-bg)"
                      stroke={PALETTE[WIP_COLOR]}
                      stroke-width="2"
                      stroke-dasharray="2.5 2"
                    />
                  {:else if !hasAvatar}
                    <circle cx={cx} cy={cy} r={isHead ? 8 : 6.5} fill="var(--color-app-bg)" />
                    {#if isHead}
                      <circle cx={cx} cy={cy} r="6.25" fill="var(--color-app-bg)" stroke={color} stroke-width="2.25" />
                      <circle cx={cx} cy={cy} r="2.75" fill="var(--color-app-text)" />
                    {:else if isMerge}
                      <circle cx={cx} cy={cy} r="5.25" fill="var(--color-app-bg)" stroke={color} stroke-width="2" />
                      <circle cx={cx} cy={cy} r="2" fill={color} />
                    {:else}
                      <circle cx={cx} cy={cy} r="4.5" fill="var(--color-app-bg)" stroke={color} stroke-width="2.25" />
                    {/if}
                  {/if}
                </svg>

                {#if hasAvatar}
                  <img
                    src={avatarUrl}
                    alt=""
                    loading="lazy"
                    decoding="async"
                    referrerpolicy="no-referrer"
                    onerror={() => (brokenAvatars[avatarUrl] = true)}
                    class="pointer-events-none absolute top-1/2 size-[22px] -translate-x-1/2 -translate-y-1/2 rounded-full bg-app-bg object-cover"
                    style="left: {cx}px; border: 2px solid {color}; box-shadow: 0 0 0 1.5px {isHead
                      ? 'var(--color-app-text)'
                      : 'var(--color-app-bg)'};"
                  />
                {/if}
              </div>

              <!-- Inline Ref Badges + Commit Subject -->
              <div class="flex min-w-0 flex-1 items-center gap-2 px-3 {dimmed ? 'opacity-35' : ''}">
                {#if isWip}
                  <span class="inline-flex shrink-0 items-center gap-1 rounded border border-dashed border-app-accent px-2 py-0.5 text-xs font-medium text-app-accent">
                    <IconPencil class="size-3" />WIP
                  </span>
                  <span class="truncate text-app-muted italic">
                    {work?.total} uncommitted {work?.total === 1 ? "change" : "changes"}
                  </span>
                  {#if workSummary || work?.conflicted}
                    <span class="truncate text-xs text-app-muted">
                      — {workSummary}{workSummary && work?.conflicted ? " · " : ""}{#if work?.conflicted}<span
                          class="font-medium text-amber-400">{work.conflicted} conflicted</span
                        >{/if}
                    </span>
                  {/if}
                {:else}
                  {#if badgeInfo.shown.length > 0}
                    <div class="flex shrink-0 items-center gap-1.5" title={badgeInfo.allTooltip}>
                      {#each badgeInfo.shown as b (b.key)}
                        {#if b.kind === "head-branch"}
                          <span
                            class="inline-flex max-w-44 items-center gap-1 rounded px-2 py-0.5 text-xs font-medium text-white"
                            style="background: {color}dd"
                            title={b.tooltip}
                          >
                            <IconCheck class="size-3 shrink-0" />
                            <span class="truncate">{b.label}</span>
                            {#if b.syncedRemote}
                              <IconCloud class="size-3 shrink-0 opacity-85" />
                            {/if}
                          </span>
                        {:else if b.kind === "branch"}
                          <span
                            class="inline-flex max-w-40 items-center gap-1 rounded border bg-app-panel px-2 py-0.5 text-xs font-medium text-app-text"
                            style="border-color: {color}99"
                            title={b.tooltip}
                          >
                            <IconBranch class="size-3 shrink-0" style="color: {color}" />
                            <span class="truncate">{b.label}</span>
                            {#if b.syncedRemote}
                              <IconCloud class="size-3 shrink-0 text-app-muted" />
                            {/if}
                          </span>
                        {:else if b.kind === "tag"}
                          <span
                            class="inline-flex max-w-36 items-center gap-1 rounded border px-2 py-0.5 text-xs font-medium"
                            style="border-color: #d2992288; color: #d29922"
                            title={b.tooltip}
                          >
                            <IconTag class="size-3 shrink-0" />
                            <span class="truncate">{b.label}</span>
                          </span>
                        {:else}
                          <span
                            class="inline-flex max-w-36 items-center gap-1 rounded border bg-app-panel/60 px-2 py-0.5 text-xs text-app-muted"
                            style="border-color: {color}66"
                            title={b.tooltip}
                          >
                            <IconCloud class="size-3 shrink-0" style="color: {color}" />
                            <span class="truncate">{b.label}</span>
                          </span>
                        {/if}
                      {/each}
                      {#if badgeInfo.extraCount > 0}
                        <span class="rounded border border-app-border bg-app-panel px-1.5 py-0.5 text-[11px] text-app-muted">
                          +{badgeInfo.extraCount}
                        </span>
                      {/if}
                    </div>
                  {/if}

                  {#if isMerge}
                    <IconMerge class="size-3.5 shrink-0 text-app-muted/75" />
                  {/if}

                  {@const hl = isMatch && !dimmed ? highlight(c.subject, activeQuery) : null}
                  <span class="min-w-0 truncate {isHead ? 'font-medium text-app-text' : isMerge ? 'text-app-muted' : 'text-app-text'}">
                    {#if hl}{hl[0]}<mark class="rounded-sm bg-amber-400/30 text-app-text">{hl[1]}</mark>{hl[2]}{:else}{c.subject}{/if}
                  </span>
                {/if}
              </div>

              <!-- Author -->
              <div class="flex w-40 shrink-0 items-center border-l border-app-border/40 px-3 text-xs text-app-muted @max-lg:hidden {dimmed ? 'opacity-35' : ''}">
                <span class="truncate">{isWip ? "" : c.author}</span>
              </div>

              <!-- Short SHA -->
              <div class="flex w-24 shrink-0 items-center border-l border-app-border/40 px-3 font-mono text-xs text-app-muted @max-md:hidden {dimmed ? 'opacity-35' : ''}">
                {isWip ? "" : c.hash.slice(0, 7)}
              </div>

              <!-- Date -->
              <div class="flex w-28 shrink-0 items-center justify-end border-l border-app-border/40 px-3 text-xs text-app-muted @max-xl:hidden {dimmed ? 'opacity-35' : ''}">
                {isWip ? "now" : relativeTime(c.time)}
              </div>
            </button>
          {/each}
        </div>
      </div>
    </div>
  {/if}
</section>
