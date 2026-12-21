<script lang="ts">
  import type { Component } from "svelte";
  import IconChevronDown from "~icons/lucide/chevron-down";
  import IconChevronRight from "~icons/lucide/chevron-right";
  import IconUndo from "~icons/lucide/undo-2";
  import IconRedo from "~icons/lucide/redo-2";
  import IconPull from "~icons/lucide/arrow-down-to-line";
  import IconPush from "~icons/lucide/arrow-up-from-line";
  import IconBranch from "~icons/lucide/git-branch-plus";
  import IconStash from "~icons/lucide/archive";
  import IconPop from "~icons/lucide/archive-restore";
  import IconTerminal from "~icons/lucide/square-terminal";
  import IconSearch from "~icons/lucide/search";

  let {
    repoName,
    branch,
    onTerminal,
  }: { repoName: string; branch: string; onTerminal: () => void } = $props();

  type Action = { label: string; icon: Component; disabled?: boolean; onclick?: () => void };

  const gitActions: Action[] = [
    { label: "Undo", icon: IconUndo, disabled: true },
    { label: "Redo", icon: IconRedo, disabled: true },
    { label: "Pull", icon: IconPull },
    { label: "Push", icon: IconPush },
    { label: "Branch", icon: IconBranch },
    { label: "Stash", icon: IconStash, disabled: true },
    { label: "Pop", icon: IconPop, disabled: true },
  ];
</script>

{#snippet actionButton(a: Action)}
  <button
    disabled={a.disabled}
    onclick={a.onclick}
    class="flex w-14 flex-col items-center gap-1 rounded py-1 text-app-text hover:bg-app-hover disabled:text-app-muted/50 disabled:hover:bg-transparent"
  >
    <span class="text-[11px] text-current opacity-80">{a.label}</span>
    <a.icon class="size-5" />
  </button>
{/snippet}

<div class="flex h-16 shrink-0 items-center border-b border-app-border bg-app-bar px-4">
  <div class="flex items-center gap-3">
    <div class="flex flex-col">
      <span class="text-[11px] text-app-muted">repository</span>
      <button class="flex items-center gap-1 text-base font-semibold text-app-text">
        {repoName || "No repository"}
        <IconChevronDown class="size-3.5 text-app-muted" />
      </button>
    </div>
    <IconChevronRight class="mt-3 size-4 text-app-muted" />
    <div class="flex min-w-28 flex-col">
      <span class="text-[11px] text-app-muted">branch</span>
      <button class="flex items-center justify-between gap-6 text-base text-app-text">
        {branch || "-"}
        <IconChevronDown class="size-3.5 text-app-muted" />
      </button>
    </div>
  </div>

  <div class="mx-auto flex items-center gap-1">
    {#each gitActions as a (a.label)}
      {@render actionButton(a)}
    {/each}
    <div class="mx-2 h-10 w-px bg-app-border"></div>
    {@render actionButton({ label: "Terminal", icon: IconTerminal, disabled: !repoName, onclick: onTerminal })}
  </div>

  {@render actionButton({ label: "Search", icon: IconSearch })}
</div>
