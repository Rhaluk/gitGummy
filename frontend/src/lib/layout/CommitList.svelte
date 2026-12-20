<script lang="ts">
  import type { Commit } from "../../../bindings/gitgummy/internal/git/models";
  import { relativeTime } from "../format";
  import IconCheck from "~icons/lucide/check";
  import IconFolderOpen from "~icons/lucide/folder-open";

  let {
    commits,
    branch,
    loading,
    error,
    onOpen,
  }: { commits: Commit[]; branch: string; loading: boolean; error: string; onOpen: () => void } = $props();

  let selected = $state("");
</script>

<section class="flex min-w-0 flex-1 flex-col bg-app-bg">
  <div class="flex h-8 shrink-0 items-center border-b border-app-border font-mono text-[11px] tracking-wide text-app-muted">
    <div class="w-44 border-r border-app-border px-3">BRANCH / TAG</div>
    <div class="w-28 border-r border-app-border px-3">GRAPH</div>
    <div class="flex-1 px-3">COMMIT MESSAGE</div>
    <div class="w-40 px-3">AUTHOR</div>
    <div class="w-32 px-3">DATE</div>
  </div>

  {#if error}
    <div class="m-3 rounded border border-red-900 bg-red-950/40 px-3 py-2 text-sm text-red-300">{error}</div>
  {/if}

  {#if commits.length === 0 && !loading && !error}
    <div class="flex flex-1 flex-col items-center justify-center gap-3 text-app-muted">
      <IconFolderOpen class="size-10" />
      <p class="text-sm">Open a Git repository to get started</p>
      <button class="rounded bg-app-accent px-4 py-1.5 text-sm font-medium text-white hover:brightness-110" onclick={onOpen}>
        Open Repository
      </button>
    </div>
  {:else}
    <div class="flex-1 overflow-y-auto">
      {#each commits as c, i (c.hash)}
        <button
          class="flex h-9 w-full items-center border-b border-app-border/40 text-left text-sm hover:bg-app-hover {selected === c.hash ? 'bg-app-accent/15' : ''}"
          onclick={() => (selected = c.hash)}
        >
          <div class="w-44 px-2">
            {#if i === 0 && branch}
              <span class="inline-flex items-center gap-1 rounded bg-app-accent/80 px-2 py-0.5 text-xs font-medium text-white">
                <IconCheck class="size-3" />{branch}
              </span>
            {/if}
          </div>
          <div class="flex w-28 justify-center">
            <span class="size-2.5 rounded-full bg-app-accent"></span>
          </div>
          <div class="min-w-0 flex-1 truncate border-l-2 border-app-accent/60 px-3 text-app-text">{c.subject}</div>
          <div class="w-40 truncate px-3 text-xs text-app-muted">{c.authorName}</div>
          <div class="w-32 px-3 text-xs text-app-muted">{relativeTime(c.authorDate)}</div>
        </button>
      {/each}
    </div>
  {/if}
</section>
