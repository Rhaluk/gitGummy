<script lang="ts">
  import ResizeHandle from "./ResizeHandle.svelte";
  import { panelWidth } from "../panelSize.svelte";
  import { GitService } from "../../../bindings/gitgummy";
  import type { CommitFile, StashEntry } from "../../../bindings/gitgummy/internal/git/models";
  import { relativeTime } from "../format";
  import IconX from "~icons/lucide/x";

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
    onOpenFile: (path: string, untracked: boolean) => void;
    onApply: () => void;
    onPop: () => void;
    onDrop: () => void;
    onClose: () => void;
  } = $props();

  let files = $state.raw<CommitFile[]>([]);
  let filesError = $state("");
  let confirmDrop = $state(false);

  const ROW_H = 26;
  const OVERSCAN = 15;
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
    confirmDrop = false;
    scrollTop = 0;
    if (scroller) scroller.scrollTop = 0;
    GitService.GetStashFiles(path, hash)
      .then((list) => {
        if (hash === stash.hash) files = list ?? [];
      })
      .catch((err) => {
        if (hash === stash.hash) filesError = err instanceof Error ? err.message : String(err);
      });
  });

  const codeColor: Record<string, string> = {
    M: "text-amber-400",
    A: "text-emerald-400",
    D: "text-red-400",
    R: "text-sky-400",
    C: "text-sky-400",
    "?": "text-emerald-400",
  };
  const baseName = (p: string) => p.slice(p.lastIndexOf("/") + 1);
  const dirName = (p: string) => (p.includes("/") ? p.slice(0, p.lastIndexOf("/")) : "");
  const btn =
    "flex-1 rounded-md border border-app-border px-2 py-1.5 text-xs text-app-text hover:bg-app-hover disabled:opacity-50 disabled:hover:bg-transparent";
</script>

<aside
  class="relative flex w-[min(28rem,34vw)] max-w-[45vw] min-w-72 shrink-0 flex-col border-l border-app-border bg-app-panel"
  style={panelWidth("details")}
>
  <ResizeHandle id="details" edge="left" label="details panel" min={288} keep={320} />
  <div class="flex h-8 shrink-0 items-center justify-between border-b border-app-border px-3">
    <span class="font-mono text-[11px] tracking-wide text-app-muted">STASH · {stash.ref}</span>
    <button class="rounded-md p-1 text-app-muted hover:bg-app-hover hover:text-app-text" title="Close" onclick={onClose}>
      <IconX class="size-3.5" />
    </button>
  </div>

  <div class="shrink-0 space-y-2 border-b border-app-border px-3 py-2">
    <div class="text-sm font-medium break-words text-app-text">{stash.message}</div>
    <div class="text-xs text-app-muted">{stash.hash.slice(0, 7)} · {relativeTime(stash.time)}</div>
    <div class="flex gap-2">
      <button class={btn} disabled={busy} title="Apply the changes and keep the stash" onclick={onApply}>Apply</button>
      <button class={btn} disabled={busy} title="Apply the changes and delete the stash" onclick={onPop}>Pop</button>
      <button
        class="{btn} {confirmDrop ? 'border-red-700 bg-red-950/60 text-red-200' : ''}"
        disabled={busy}
        title="Delete the stash without applying it"
        onclick={() => {
          if (!confirmDrop) confirmDrop = true;
          else onDrop();
        }}
        onblur={() => (confirmDrop = false)}
      >
        {confirmDrop ? "Click again to delete" : "Drop"}
      </button>
    </div>
  </div>

  {#if filesError}
    <div class="p-3 text-sm text-red-300">{filesError}</div>
  {:else}
    <div class="shrink-0 px-3 pt-2 pb-1 text-[11px] font-medium tracking-wide text-app-muted uppercase">
      Files ({files.length.toLocaleString()})
    </div>
    <div
      class="min-h-0 flex-1 overflow-y-auto pb-1"
      bind:this={scroller}
      bind:clientHeight={viewH}
      onscroll={(e) => (scrollTop = e.currentTarget.scrollTop)}
    >
      <div class="relative" style="height: {files.length * ROW_H}px">
        <div class="absolute inset-x-0" style="top: {start * ROW_H}px">
          {#each visibleFiles as f (f.status + f.path)}
            {@const untracked = f.status === "?"}
            <button
              class="flex w-full items-center gap-2 px-3 text-left text-xs hover:bg-app-hover {activeKey ===
              `stash:${stash.hash}:${untracked ? 'u' : 't'}:${f.path}`
                ? 'bg-app-accent/15'
                : ''}"
              style="height: {ROW_H}px"
              title={f.oldPath ? `${f.oldPath} → ${f.path}` : f.path}
              onclick={() => onOpenFile(f.path, untracked)}
            >
              <span class="w-3 shrink-0 text-center font-mono font-semibold {codeColor[f.status] ?? 'text-app-muted'}">
                {untracked ? "U" : f.status}
              </span>
              <span class="shrink-0 text-app-text">{baseName(f.path)}</span>
              <span class="min-w-0 truncate text-app-muted">{dirName(f.path)}</span>
            </button>
          {/each}
        </div>
      </div>
    </div>
  {/if}
</aside>
