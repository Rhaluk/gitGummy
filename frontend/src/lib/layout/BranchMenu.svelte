<script lang="ts">
  import { onMount } from "svelte";
  import type { Ref, Worktree } from "../../../bindings/gitgummy/internal/git/models";
  import { folderName } from "../format";
  import IconCheck from "~icons/lucide/check";
  import IconBranch from "~icons/lucide/git-branch";
  import IconCloud from "~icons/lucide/cloud";
  import IconNewTab from "~icons/lucide/square-plus";
  import IconTab from "~icons/lucide/app-window";

  let {
    refs,
    branch,
    repoPath,
    worktrees,
    busy,
    onSwitch,
    onOpenTab,
  }: {
    refs: Ref[];
    branch: string;
    repoPath: string;
    worktrees: Worktree[];
    busy: boolean;
    onSwitch: (name: string, remote: boolean) => void;
    onOpenTab: (name: string, remote: boolean) => void;
  } = $props();

  const LIMIT = 200;
  let filter = $state("");
  let input: HTMLInputElement | undefined = $state();
  onMount(() => input?.focus());

  // A branch checked out in another worktree cannot be switched to here;
  // picking it opens that worktree's tab instead.
  const elsewhere = $derived(
    new Map(worktrees.filter((w) => w.branch && w.path !== repoPath).map((w) => [w.branch, w.path])),
  );

  type Item = { name: string; remote: boolean };
  const items = $derived.by(() => {
    const f = filter.trim().toLowerCase();
    const pick = (kind: string) =>
      refs
        .filter((r) => r.kind === kind && (!f || r.name.toLowerCase().includes(f)))
        .map((r) => ({ name: r.name, remote: kind === "remote" }))
        .sort((a, b) => Number(b.name === branch) - Number(a.name === branch) || a.name.localeCompare(b.name));
    return { local: pick("branch"), remote: pick("remote") };
  });
  const total = $derived(items.local.length + items.remote.length);

  function choose(it: Item) {
    if (busy) return;
    if (!it.remote && elsewhere.has(it.name)) onOpenTab(it.name, false);
    else if (!(it.name === branch && !it.remote)) onSwitch(it.name, it.remote);
  }

  function onKey(e: KeyboardEvent) {
    if (e.key === "Enter") {
      const first = items.local[0] ?? items.remote[0];
      if (first) choose(first);
    }
  }
</script>

{#snippet row(it: Item, i: number)}
  {#if i < LIMIT}
    {@const current = !it.remote && it.name === branch}
    {@const other = !it.remote ? elsewhere.get(it.name) : undefined}
    <div class="group flex items-center hover:bg-app-hover {current ? 'bg-app-accent/10' : ''}">
      <button
        class="flex min-w-0 flex-1 items-center gap-2 px-3 py-1.5 text-left text-xs disabled:cursor-default"
        disabled={busy || current}
        title={current ? "Current branch" : other ? `Checked out in ${other}; opens its tab` : `Switch to ${it.name}`}
        onclick={() => choose(it)}
      >
        <span class="w-3.5 shrink-0 text-app-accent">
          {#if current}<IconCheck class="size-3.5" />{:else if it.remote}<IconCloud class="size-3.5 text-app-muted" />{:else}<IconBranch
              class="size-3.5 text-app-muted"
            />{/if}
        </span>
        <span class="truncate {current ? 'font-medium text-app-text' : 'text-app-text'}">{it.name}</span>
        {#if other}
          <span class="ml-auto flex shrink-0 items-center gap-1 text-[10px] text-app-muted" title={other}>
            <IconTab class="size-3" />{folderName(other)}
          </span>
        {/if}
      </button>
      {#if !current}
        <button
          class="mr-1 rounded-md p-1 text-app-muted opacity-0 group-hover:opacity-100 hover:bg-app-border hover:text-app-text focus:opacity-100"
          title="Open in new tab"
          disabled={busy}
          onclick={() => onOpenTab(it.name, it.remote)}
        >
          <IconNewTab class="size-3.5" />
        </button>
      {/if}
    </div>
  {/if}
{/snippet}

<div class="absolute top-full left-0 z-50 mt-1 flex max-h-[70vh] w-80 flex-col rounded-md border border-app-border bg-app-panel shadow-xl">
  <div class="shrink-0 border-b border-app-border p-2">
    <input
      bind:this={input}
      bind:value={filter}
      onkeydown={onKey}
      class="w-full rounded-md border border-app-border bg-app-bg px-2 py-1 text-sm text-app-text outline-none placeholder:text-app-muted focus:border-app-accent"
      placeholder="Filter branches"
      spellcheck="false"
      autocomplete="off"
    />
  </div>
  <div class="min-h-0 flex-1 overflow-y-auto py-1">
    {#if items.local.length > 0}
      <div class="px-3 py-1 text-[10px] font-semibold tracking-wider text-app-muted uppercase">Local</div>
      {#each items.local as it, i (it.name)}{@render row(it, i)}{/each}
    {/if}
    {#if items.remote.length > 0}
      <div class="px-3 py-1 text-[10px] font-semibold tracking-wider text-app-muted uppercase">Remote</div>
      {#each items.remote as it, i (it.name)}{@render row(it, i)}{/each}
    {/if}
    {#if total === 0}
      <div class="px-3 py-2 text-xs text-app-muted">No branches match</div>
    {:else if items.local.length > LIMIT || items.remote.length > LIMIT}
      <div class="px-3 py-2 text-[11px] text-app-muted">Showing the first {LIMIT} of each; type to narrow down.</div>
    {/if}
  </div>
</div>
