<script lang="ts">
  import type { Commit, WorkingStatus } from "../../../bindings/gitgummy/internal/git/models";
  import { relativeTime } from "../format";
  import IconCheck from "~icons/lucide/check";
  import IconPencil from "~icons/lucide/pencil";
  import IconFolderOpen from "~icons/lucide/folder-open";

  let {
    commits,
    work,
    branch,
    loading,
    error,
    onOpen,
    onSelectWip,
    onSelectCommit,
  }: { commits: Commit[]; work: WorkingStatus | null; branch: string; loading: boolean; error: string; onOpen: () => void;
    onSelectWip: () => void;
    onSelectCommit: () => void;
  } = $props();

  let selected = $state("");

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
</script>

<section class="@container flex min-w-0 flex-1 flex-col bg-app-bg">
  <div class="flex h-8 shrink-0 items-center border-b border-app-border font-mono text-[11px] tracking-wide text-app-muted">
    <div class="w-44 @max-2xl:w-28 shrink-0 border-r border-app-border px-3">BRANCH / TAG</div>
    <div class="w-28 @max-2xl:w-12 shrink-0 border-r border-app-border px-3">GRAPH</div>
    <div class="flex-1 px-3">COMMIT MESSAGE / AUTHOR</div>
    <div class="w-32 shrink-0 @max-xl:hidden px-3">DATE</div>
  </div>

  {#if error}
    <div class="m-3 rounded border border-red-900 bg-red-950/40 px-3 py-2 text-sm text-red-300">{error}</div>
  {/if}

  {#if commits.length === 0 && !hasWork && !loading && !error}
    <div class="flex flex-1 flex-col items-center justify-center gap-3 text-app-muted">
      <IconFolderOpen class="size-10" />
      <p class="text-sm">Open a Git repository to get started</p>
      <button class="rounded bg-app-accent px-4 py-1.5 text-sm font-medium text-white hover:brightness-110" onclick={onOpen}>
        Open Repository
      </button>
    </div>
  {:else}
    <div class="flex-1 overflow-y-auto">
      {#if hasWork}
        <!-- Uncommitted changes sit above the newest commit, like a branch tip. -->
        <button
          class="flex h-12 w-full items-center border-b border-app-border/40 text-left text-sm hover:bg-app-hover {selected === WIP ? 'bg-app-accent/15' : ''}"
          onclick={() => {
            selected = WIP;
            onSelectWip();
          }}
        >
          <div class="w-44 @max-2xl:w-28 shrink-0 px-2">
            <span class="inline-flex items-center gap-1 rounded border border-dashed border-app-accent px-2 py-0.5 text-xs font-medium text-app-accent">
              <IconPencil class="size-3" />WIP
            </span>
          </div>
          <div class="relative flex w-28 @max-2xl:w-12 shrink-0 justify-center self-stretch">
            <span class="absolute top-1/2 bottom-0 w-px border-l border-dashed border-app-accent"></span>
            <span class="z-10 my-auto size-2.5 rounded-full border-2 border-dashed border-app-accent bg-app-bg"></span>
          </div>
          <div class="min-w-0 flex-1 border-l-2 border-dashed border-app-accent/60 px-3">
            <div class="truncate text-app-muted italic">
              {work?.total} uncommitted {work?.total === 1 ? "change" : "changes"}
            </div>
            <div class="truncate text-xs text-app-muted">{workSummary}</div>
          </div>
          <div class="w-32 shrink-0 @max-xl:hidden px-3 text-xs text-app-muted">now</div>
        </button>
      {/if}
      {#each commits as c, i (c.hash)}
        <button
          class="flex h-12 w-full items-center border-b border-app-border/40 text-left text-sm hover:bg-app-hover {selected === c.hash ? 'bg-app-accent/15' : ''}"
          onclick={() => {
            selected = c.hash;
            onSelectCommit();
          }}
        >
          <div class="w-44 @max-2xl:w-28 shrink-0 px-2">
            {#if i === 0 && branch}
              <span class="inline-flex items-center gap-1 rounded bg-app-accent/80 px-2 py-0.5 text-xs font-medium text-white">
                <IconCheck class="size-3" />{branch}
              </span>
            {/if}
          </div>
          <div class="flex w-28 @max-2xl:w-12 shrink-0 justify-center">
            <span class="size-2.5 rounded-full bg-app-accent"></span>
          </div>
          <div class="min-w-0 flex-1 border-l-2 border-app-accent/60 px-3">
            <div class="truncate text-app-text">{c.subject}</div>
            <div class="truncate text-xs text-app-muted">{c.authorName}</div>
          </div>
          <div class="w-32 shrink-0 @max-xl:hidden px-3 text-xs text-app-muted">{relativeTime(c.authorDate)}</div>
        </button>
      {/each}
    </div>
  {/if}
</section>
