<script lang="ts">
  import ResizeHandle from "./ResizeHandle.svelte";
  import { panelWidth } from "../panelSize.svelte";
  import { untrack } from "svelte";
  import { GitService } from "../../../bindings/gitgummy";
  import type { CommitFile, StashEntry } from "../../../bindings/gitgummy/internal/git/models";
  import { relativeTime } from "../format";
  import FileStatusBadge from "./FileStatusBadge.svelte";
  import IconAlertCircle from "~icons/lucide/alert-circle";
  import IconArchive from "~icons/lucide/archive";
  import IconArchiveRestore from "~icons/lucide/archive-restore";
  import IconArrowDownToLine from "~icons/lucide/arrow-down-to-line";
  import IconChevronRight from "~icons/lucide/chevron-right";
  import IconClock from "~icons/lucide/clock";
  import IconFiles from "~icons/lucide/files";
  import IconPanelRightClose from "~icons/lucide/panel-right-close";
  import IconTrash from "~icons/lucide/trash-2";

  let {
    repoPath,
    stash,
    busy,
    activeKey,
    onOpenFile,
    onApply,
    onPop,
    onDrop,
    onClose,
  }: {
    repoPath: string;
    stash: StashEntry;
    busy: boolean;
    activeKey: string;
    onOpenFile: (path: string, untracked: boolean, status?: string) => void;
    onApply: () => void;
    onPop: () => void;
    onDrop: () => void;
    onClose: () => void;
  } = $props();

  let files = $state.raw<CommitFile[]>([]);
  let filesError = $state("");
  let filesLoading = $state(true);
  let confirmDrop = $state(false);

  const ROW_H = 32;
  const OVERSCAN = 15;
  const SKELETON_ROWS = [0, 1, 2];
  let scroller: HTMLDivElement | undefined = $state();
  let scrollTop = $state(0);
  let viewH = $state(0);
  const start = $derived(Math.max(0, Math.floor(scrollTop / ROW_H) - OVERSCAN));
  const end = $derived(Math.min(files.length, Math.ceil((scrollTop + (viewH || 600)) / ROW_H) + OVERSCAN));
  const visibleFiles = $derived(files.slice(start, end));

  $effect(() => {
    const path = repoPath;
    const hash = stash.hash;
    files = [];
    filesError = "";
    filesLoading = true;
    confirmDrop = false;
    scrollTop = 0;
    // The list unmounts while loading; do not make the loader depend on it.
    untrack(() => {
      if (scroller) scroller.scrollTop = 0;
    });
    GitService.GetStashFiles(path, hash)
      .then((list) => {
        if (hash === stash.hash) files = list ?? [];
      })
      .catch((err) => {
        if (hash === stash.hash) filesError = err instanceof Error ? err.message : String(err);
      })
      .finally(() => {
        if (hash === stash.hash) filesLoading = false;
      });
  });

  const baseName = (p: string) => p.slice(p.lastIndexOf("/") + 1);
  const dirName = (p: string) => (p.includes("/") ? p.slice(0, p.lastIndexOf("/")) : "");
  const totals = $derived.by(() => {
    let added = 0;
    let deleted = 0;
    for (const f of files) {
      if (!f.binary) {
        added += f.added || 0;
        deleted += f.deleted || 0;
      }
    }
    return { added, deleted };
  });
  const btn =
    "inline-flex h-8 flex-1 items-center justify-center gap-1.5 rounded-lg border border-app-border bg-app-bg px-2 text-xs font-medium text-app-text transition-colors hover:border-app-accent/35 hover:bg-app-hover disabled:opacity-50 disabled:hover:bg-app-bg";
</script>

<aside
  class="relative flex w-[min(29rem,35vw)] max-w-[46vw] min-w-72 shrink-0 flex-col border-l border-app-border bg-app-panel"
  style={panelWidth("details")}
>
  <ResizeHandle id="details" edge="left" label="details panel" min={288} keep={320} />
  <div class="flex h-11 shrink-0 items-center gap-2.5 border-b border-app-border bg-app-panel px-3">
    <span class="grid size-7 shrink-0 place-items-center rounded-lg bg-app-accent-wash text-app-accent">
      <IconArchive class="size-4" />
    </span>
    <h2 class="truncate text-[13px] font-semibold tracking-[-0.01em] text-app-text">Stash</h2>
    <span class="truncate rounded-md border border-app-border bg-app-bg px-1.5 py-0.5 font-mono text-[10.5px] text-app-muted">
      {stash.ref}
    </span>
    <div class="flex-1"></div>
    <button
      type="button"
      class="flex size-7 shrink-0 items-center justify-center rounded-md text-app-muted transition-colors hover:bg-app-hover hover:text-app-text"
      title="Close stash panel"
      aria-label="Close stash panel"
      onclick={onClose}
    >
      <IconPanelRightClose class="size-4" />
    </button>
  </div>

  <div class="shrink-0 space-y-3 border-b border-app-border px-3 py-3">
    <div class="rounded-lg border border-app-border bg-app-bg/60 p-3">
      <div class="text-[13px] leading-snug font-medium break-words text-app-text">{stash.message}</div>
      <div class="mt-2 flex flex-wrap items-center gap-x-2 gap-y-1 text-[11px] text-app-muted">
        <span class="inline-flex items-center gap-1.5"><IconClock class="size-3.5 shrink-0" />{relativeTime(stash.time)}</span>
        <span class="text-app-border">·</span>
        <span class="font-mono">{stash.hash.slice(0, 7)}</span>
      </div>
    </div>
    <div class="flex gap-2">
      <button type="button" class={btn} disabled={busy} title="Apply the changes and keep the stash" onclick={onApply}>
        <IconArrowDownToLine class="size-3.5 shrink-0" />
        Apply
      </button>
      <button type="button" class={btn} disabled={busy} title="Apply the changes and delete the stash" onclick={onPop}>
        <IconArchiveRestore class="size-3.5 shrink-0" />
        Pop
      </button>
      <button
        type="button"
        class="{btn} {confirmDrop ? 'border-red-400/40 bg-red-400/10 text-red-300 hover:border-red-400/60 hover:bg-red-400/15' : ''}"
        disabled={busy}
        title="Delete the stash without applying it"
        onclick={() => {
          if (!confirmDrop) confirmDrop = true;
          else onDrop();
        }}
        onblur={() => (confirmDrop = false)}
      >
        <IconTrash class="size-3.5 shrink-0" />
        {confirmDrop ? "Confirm drop" : "Drop"}
      </button>
    </div>
  </div>

  {#if filesError}
    <div class="p-3" role="alert">
      <div class="flex items-start gap-2 rounded-lg border border-red-400/30 bg-red-400/10 px-2.5 py-2 text-[11px] break-words text-red-300">
        <IconAlertCircle class="mt-0.5 size-3.5 shrink-0" />
        <span>{filesError}</span>
      </div>
    </div>
  {:else}
    <div class="flex h-9 shrink-0 items-center justify-between border-b border-app-border/70 bg-app-bar/35 px-3">
      <span class="flex items-center gap-2 text-[11px] font-semibold tracking-wide text-app-muted uppercase">
        <IconFiles class="size-3.5" />
        Files changed
        <span class="rounded-full bg-app-bg px-1.5 py-px font-mono text-[10px] tabular-nums text-app-muted">
          {files.length.toLocaleString()}
        </span>
      </span>
      {#if totals.added > 0 || totals.deleted > 0}
        <span class="flex shrink-0 items-center gap-1.5 font-mono text-[10.5px] tabular-nums">
          {#if totals.added > 0}
            <span class="text-diff-add-ink" title={`${totals.added.toLocaleString()} added lines`}>
              +{totals.added.toLocaleString()}
            </span>
          {/if}
          {#if totals.deleted > 0}
            <span class="text-diff-del-ink" title={`${totals.deleted.toLocaleString()} deleted lines`}>
              -{totals.deleted.toLocaleString()}
            </span>
          {/if}
        </span>
      {/if}
    </div>
    {#if filesLoading && files.length === 0}
      <div class="space-y-1 p-3" aria-busy="true" aria-label="Loading stashed files">
        {#each SKELETON_ROWS as i (i)}
          <div class="flex h-8 items-center gap-2.5">
            <span class="h-[18px] w-[18px] shrink-0 animate-pulse rounded-[5px] bg-app-hover"></span>
            <span class="h-2.5 animate-pulse rounded bg-app-hover" style="width: {46 + i * 15}%"></span>
          </div>
        {/each}
      </div>
    {:else if files.length === 0}
      <div class="flex flex-1 flex-col items-center justify-center gap-2 px-6 text-center">
        <span class="grid size-10 place-items-center rounded-xl border border-app-border bg-app-bg text-app-muted">
          <IconFiles class="size-5" />
        </span>
        <div class="text-[13px] font-medium text-app-text">No files in this stash</div>
        <p class="max-w-56 text-[11px] leading-relaxed text-app-muted">This stash does not contain any file changes.</p>
      </div>
    {:else}
      <div
        class="min-h-0 flex-1 overflow-y-auto"
        bind:this={scroller}
        bind:clientHeight={viewH}
        onscroll={(e) => (scrollTop = e.currentTarget.scrollTop)}
      >
        <div class="relative" style="height: {files.length * ROW_H}px">
          <div class="absolute inset-x-0" style="top: {start * ROW_H}px">
            {#each visibleFiles as f (f.status + f.path)}
              {@const untracked = f.status === "?"}
              {@const status = untracked ? "U" : f.status}
              {@const active = activeKey === `stash:${stash.hash}:${untracked ? "u" : "t"}:${f.path}`}
              <button
                type="button"
                class="group flex w-full items-center gap-2.5 px-3 text-left text-xs transition-colors {active
                  ? 'bg-app-accent-wash shadow-[inset_2px_0_0_var(--color-app-accent)]'
                  : 'hover:bg-app-hover'}"
                style="height: {ROW_H}px"
                title={f.oldPath ? `${f.oldPath} → ${f.path}` : f.path}
                aria-current={active ? "true" : undefined}
                onclick={() => onOpenFile(f.path, untracked, status)}
              >
                <FileStatusBadge {status} />
                <span class="min-w-0 flex-1 truncate">
                  <span class="font-medium text-app-text">{baseName(f.path)}</span>
                  {#if dirName(f.path)}
                    <span class="ml-1.5 text-[11px] text-app-muted">{dirName(f.path)}</span>
                  {/if}
                </span>
                {#if f.binary}
                  <span
                    class="shrink-0 rounded-[5px] border border-app-border bg-app-bg px-1.5 py-0.5 font-mono text-[9.5px] tracking-wide text-app-muted uppercase"
                    title="Binary file: no line counts">bin</span
                  >
                {:else if f.added > 0 || f.deleted > 0}
                  <span class="flex shrink-0 items-center gap-1.5 font-mono text-[10.5px] tabular-nums">
                    {#if f.added > 0}
                      <span class="text-diff-add-ink" title={`${f.added.toLocaleString()} added lines`}>
                        +{f.added.toLocaleString()}
                      </span>
                    {/if}
                    {#if f.deleted > 0}
                      <span class="text-diff-del-ink" title={`${f.deleted.toLocaleString()} deleted lines`}>
                        -{f.deleted.toLocaleString()}
                      </span>
                    {/if}
                  </span>
                {/if}
                <IconChevronRight class="size-3.5 shrink-0 text-app-muted opacity-0 transition-opacity group-hover:opacity-70" />
              </button>
            {/each}
          </div>
        </div>
      </div>
    {/if}
  {/if}
</aside>
