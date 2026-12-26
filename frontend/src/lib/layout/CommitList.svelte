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
    onOpen: () => void;
    selected: string;
    onSelectWip: () => void;
    onSelectCommit: (hash: string) => void;
    showAvatars?: boolean;
    avatars?: Record<string, string>;
    onNeedAvatars?: (queries: AvatarRequest[]) => void;
  } = $props();

  const ROW_H = 48;
  const OVERSCAN = 10;
  const MAX_LANES = 24;
  const NODE_R = 5;
  const laneW = $derived(showAvatars ? 22 : 14);
  const padX = $derived(showAvatars ? 6 : 5);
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
  const end = $derived(Math.min(rows.length, Math.ceil((scrollTop + viewH) / ROW_H) + OVERSCAN));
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
  let activeQuery = $state(""); // query after a short pause in typing
  let current = $state(-1); // position in `matches` of the highlighted result
  let landed = false; // whether `current` has been selected yet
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

  // A new query shows its first result without selecting it.
  $effect(() => {
    const m = matches;
    untrack(() => {
      current = m && m.length > 0 ? 0 : -1;
      landed = false;
      if (current === 0) scrollToRow(m![0] + wipOffset);
    });
  });

  /** Step through results; the result reached is selected, opening its details. */
  function step(dir: 1 | -1) {
    if (!matches || matches.length === 0) return;
    // The first step after a new query selects the result already shown.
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
      // Tab steps through results like Enter; with no results it moves focus as usual.
      e.preventDefault();
      step(e.shiftKey ? -1 : 1);
    } else if (e.key === "Enter" || e.key === "ArrowDown") {
      e.preventDefault();
      if (query.trim() !== activeQuery) {
        // Typed faster than the pause: search now, then land on the first result.
        activeQuery = query.trim();
        void tick().then(() => step(1));
      } else step(e.shiftKey ? -1 : 1);
    } else if (e.key === "ArrowUp") {
      e.preventDefault();
      step(-1);
    }
  }

  // The graph column fits the lanes in use around the viewport, not the widest
  // point of the whole history; steps of 4 lanes keep it from jittering.
  const lanesShown = $derived.by(() => {
    const { lane, edgeStart, edges } = layout;
    let max = 0;
    for (let r = start; r < end; r++) if (lane[r] > max) max = lane[r];
    for (let i = edgeStart[start] * 3; i < edgeStart[Math.min(end + 1, rows.length + 1)] * 3; i += 3) {
      if (edges[i] > max) max = edges[i];
      if (edges[i + 1] > max) max = edges[i + 1];
    }
    return Math.min(MAX_LANES, Math.ceil((max + 1) / 4) * 4);
  });
  const graphW = $derived(lanesShown * laneW + padX * 2);

  type Seg = { d: string; color: number };
  /** Lines from the previous row's center to this row's center (plus, on the last row, down to its bottom). */
  function segments(r: number): Seg[] {
    const out: Seg[] = [];
    const add = (from: number, to: number, color: number, y0: number, y1: number) => {
      if (from >= MAX_LANES && to >= MAX_LANES) return;
      const a = laneX(from);
      const b = laneX(to);
      const ym = (y0 + y1) / 2;
      out.push({ d: a === b ? `M${a} ${y0}V${y1}` : `M${a} ${y0}C${a} ${ym} ${b} ${ym} ${b} ${y1}`, color });
    };
    const { edgeStart, edges } = layout;
    for (let e = edgeStart[r]; e < edgeStart[r + 1]; e++) {
      add(edges[e * 3], edges[e * 3 + 1], edges[e * 3 + 2], -ROW_H / 2, ROW_H / 2);
    }
    if (r === rows.length - 1) {
      // Lines toward parents that are not loaded (yet) run off the bottom.
      for (let e = edgeStart[r + 1]; e < edgeStart[r + 2]; e++) {
        add(edges[e * 3], edges[e * 3 + 1], edges[e * 3 + 2], ROW_H / 2, ROW_H);
      }
    }
    return out;
  }

  const kindOrder: Record<string, number> = { branch: 0, tag: 1, remote: 2 };
  function badges(hash: string): Ref[] {
    const refs = refsByHash.get(hash);
    if (!refs) return [];
    return [...refs].sort((a, b) => {
      const cur = Number(b.kind === "branch" && b.name === branch) - Number(a.kind === "branch" && a.name === branch);
      return cur || kindOrder[a.kind] - kindOrder[b.kind] || a.name.localeCompare(b.name);
    });
  }
</script>

<section class="@container flex min-w-0 flex-1 flex-col bg-app-bg">
  <div class="flex h-8 shrink-0 items-center border-b border-app-border font-mono text-[11px] tracking-wide text-app-muted">
    <div class="w-44 @max-2xl:w-28 shrink-0 border-r border-app-border px-3">BRANCH / TAG</div>
    <div class="shrink-0 truncate border-r border-app-border px-2" style="width: {Math.max(graphW, 56)}px">GRAPH</div>
    <div class="flex-1 px-3">COMMIT MESSAGE / AUTHOR</div>
    <div class="w-32 shrink-0 @max-xl:hidden px-3">DATE</div>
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
    <div class="m-3 rounded border border-red-900 bg-red-950/40 px-3 py-2 text-sm text-red-300">{error}</div>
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
            {@const color = PALETTE[layout.color[r]]}
            {@const refs = isWip ? [] : badges(c.hash)}
            {@const ci = r - wipOffset}
            {@const dimmed = isMatch !== null && (isWip || isMatch[ci] === 0)}
            {@const isCurrent = matches !== null && current >= 0 && matches[current] === ci && !isWip}
            <button
              class="flex w-full items-center border-b border-app-border/40 text-left text-sm hover:bg-app-hover {selected === c.hash
                ? 'bg-app-accent/15'
                : ''} {isCurrent ? 'outline outline-1 -outline-offset-1 outline-app-accent' : ''}"
              style="height: {ROW_H}px"
              onclick={() => (isWip ? onSelectWip() : onSelectCommit(c.hash))}
            >
              <!-- Non-matches fade their text only: fading the graph would break its lines. -->
              <div class="flex w-44 @max-2xl:w-28 shrink-0 items-center gap-1 overflow-hidden px-2 {dimmed ? 'opacity-35' : ''}">
                {#if isWip}
                  <span class="inline-flex items-center gap-1 rounded border border-dashed border-app-accent px-2 py-0.5 text-xs font-medium text-app-accent">
                    <IconPencil class="size-3" />WIP
                  </span>
                {:else if refs.length > 0}
                  {@const ref = refs[0]}
                  <span
                    class="inline-flex min-w-0 items-center gap-1 truncate rounded px-1.5 py-0.5 text-xs font-medium {ref.kind === 'branch'
                      ? 'text-white'
                      : 'border'}"
                    style={ref.kind === "branch"
                      ? `background: ${color}cc`
                      : ref.kind === "tag"
                        ? "border-color: #d2992288; color: #d29922"
                        : `border-color: ${color}88; color: ${color}`}
                    title={refs.map((x) => x.name).join("\n")}
                  >
                    {#if ref.kind === "branch" && ref.name === branch && c.hash === head}
                      <IconCheck class="size-3 shrink-0" />
                    {:else if ref.kind === "tag"}
                      <IconTag class="size-3 shrink-0" />
                    {:else if ref.kind === "remote"}
                      <IconCloud class="size-3 shrink-0" />
                    {/if}
                    <span class="truncate">{ref.name}</span>
                  </span>
                  {#if refs.length > 1}
                    <span class="shrink-0 text-[11px] text-app-muted" title={refs.map((x) => x.name).join("\n")}>
                      +{refs.length - 1}
                    </span>
                  {/if}
                {/if}
              </div>

              <div class="relative h-full shrink-0" style="width: {Math.max(graphW, 56)}px">
                <svg class="absolute top-0 left-0 overflow-visible" width={graphW} height={ROW_H} aria-hidden="true">
                  {#each segments(r) as seg, k (k)}
                    <path
                      d={seg.d}
                      fill="none"
                      stroke={PALETTE[seg.color]}
                      stroke-width="2"
                      stroke-dasharray={seg.color === WIP_COLOR ? "3 3" : undefined}
                    />
                  {/each}
                  {#if isWip}
                    <circle
                      cx={laneX(layout.lane[r])}
                      cy={ROW_H / 2}
                      r={NODE_R}
                      fill="var(--color-app-bg)"
                      stroke={PALETTE[WIP_COLOR]}
                      stroke-width="2"
                      stroke-dasharray="2 2"
                    />
                  {:else}
                    <circle
                      cx={laneX(layout.lane[r])}
                      cy={ROW_H / 2}
                      r={c.parents.length > 1 ? NODE_R - 1.5 : NODE_R}
                      fill={color}
                      stroke={c.hash === head ? "var(--color-app-text)" : "var(--color-app-bg)"}
                      stroke-width={c.hash === head ? 2 : 1.5}
                    />
                  {/if}
                </svg>
                {#if !isWip && showAvatars}
                  {@const avatarUrl = avatars[authorAvatarKey(c.author, c.email)]}
                  {#if avatarUrl && !brokenAvatars[avatarUrl]}
                    <img
                      src={avatarUrl}
                      alt=""
                      loading="lazy"
                      decoding="async"
                      referrerpolicy="no-referrer"
                      onerror={() => (brokenAvatars[avatarUrl] = true)}
                      class="pointer-events-none absolute top-1/2 size-[22px] -translate-x-1/2 -translate-y-1/2 rounded-full bg-app-bg object-cover"
                      style="left: {laneX(layout.lane[r])}px; border: 2px solid {color}; box-shadow: 0 0 0 1.5px {c.hash === head
                        ? 'var(--color-app-text)'
                        : 'var(--color-app-bg)'};"
                    />
                  {/if}
                {/if}
              </div>

              <div class="min-w-0 flex-1 border-l-2 px-3 {isWip ? 'border-dashed' : ''} {dimmed ? 'opacity-35' : ''}" style="border-color: {color}99">
                {#if isWip}
                  <div class="truncate text-app-muted italic">
                    {work?.total} uncommitted {work?.total === 1 ? "change" : "changes"}
                  </div>
                  <div class="truncate text-xs text-app-muted">{workSummary}</div>
                {:else}
                  {@const hl = isMatch && !dimmed ? highlight(c.subject, activeQuery) : null}
                  <div class="truncate text-app-text">
                    {#if hl}{hl[0]}<mark class="rounded-sm bg-amber-400/30 text-app-text">{hl[1]}</mark>{hl[2]}{:else}{c.subject}{/if}
                  </div>
                  <div class="truncate text-xs text-app-muted">{c.author}</div>
                {/if}
              </div>
              <div class="w-32 shrink-0 @max-xl:hidden px-3 text-xs text-app-muted {dimmed ? 'opacity-35' : ''}">
                {isWip ? "now" : relativeTime(c.time)}
              </div>
            </button>
          {/each}
        </div>
      </div>
    </div>
  {/if}
</section>
