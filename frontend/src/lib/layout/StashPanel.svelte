<script lang="ts">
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

  let files = $state<CommitFile[]>([]);
  let filesError = $state("");
  let confirmDrop = $state(false);

  $effect(() => {
    const path = repoPath;
    const hash = stash.hash;
    files = [];
    filesError = "";
    confirmDrop = false;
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
    "flex-1 rounded border border-app-border px-2 py-1.5 text-xs text-app-text hover:bg-app-hover disabled:opacity-50 disabled:hover:bg-transparent";
</script>

<aside class="flex w-[min(28rem,34vw)] min-w-72 shrink-0 flex-col border-l border-app-border bg-app-panel">
  <div class="flex h-8 shrink-0 items-center justify-between border-b border-app-border px-3">
    <span class="font-mono text-[11px] tracking-wide text-app-muted">STASH · {stash.ref}</span>
    <button class="rounded p-1 text-app-muted hover:bg-app-hover hover:text-app-text" title="Close" onclick={onClose}>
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
    <div class="min-h-0 flex-1 overflow-y-auto py-1">
      <div class="px-3 pt-1 pb-0.5 text-[11px] font-medium tracking-wide text-app-muted uppercase">
        Files ({files.length})
      </div>
      {#each files as f (f.status + f.path)}
        {@const untracked = f.status === "?"}
        <button
          class="flex w-full items-center gap-2 px-3 py-1 text-left text-xs hover:bg-app-hover {activeKey ===
          `stash:${stash.hash}:${untracked ? 'u' : 't'}:${f.path}`
            ? 'bg-app-accent/15'
            : ''}"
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
  {/if}
</aside>
