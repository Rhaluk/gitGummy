<script lang="ts">
  import type { Component } from "svelte";
  import IconCheck from "~icons/lucide/check";
  import IconChevronDown from "~icons/lucide/chevron-down";
  import IconChevronRight from "~icons/lucide/chevron-right";
  import IconCloud from "~icons/lucide/cloud";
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
    remotes = [],
    pullRemote = "",
    pushRemote = "",
    syncing = false,
    onPull,
    onPush,
    onSelectPullRemote,
    onSelectPushRemote,
    onTerminal,
  }: {
    repoName: string;
    branch: string;
    remotes?: string[];
    pullRemote?: string;
    pushRemote?: string;
    syncing?: boolean;
    onPull: () => void;
    onPush: () => void;
    onSelectPullRemote: (remote: string) => void;
    onSelectPushRemote: (remote: string) => void;
    onTerminal: () => void;
  } = $props();

  type Action = { label: string; icon: Component; disabled?: boolean; onclick?: () => void };

  let openMenu = $state<"pull" | "push" | null>(null);
  let pullGroupEl: HTMLDivElement | undefined = $state();
  let pushGroupEl: HTMLDivElement | undefined = $state();

  function handleWindowPointerDown(e: PointerEvent) {
    const target = e.target as Node;
    if (openMenu === "pull" && pullGroupEl && !pullGroupEl.contains(target)) {
      openMenu = null;
    } else if (openMenu === "push" && pushGroupEl && !pushGroupEl.contains(target)) {
      openMenu = null;
    }
  }

  function handleWindowKeyDown(e: KeyboardEvent) {
    if (openMenu && e.key === "Escape") {
      openMenu = null;
    }
  }
</script>

<svelte:window onpointerdown={handleWindowPointerDown} onkeydown={handleWindowKeyDown} />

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

{#snippet remoteAction(
  kind: "pull" | "push",
  label: string,
  Icon: Component,
  selectedRemote: string,
  onRun: () => void,
  onSelect: (remote: string) => void,
)}
  <div class="relative flex items-stretch">
    <button
      disabled={!repoName || syncing}
      onclick={onRun}
      title={selectedRemote ? `${label} (${selectedRemote})` : label}
      class="flex w-12 flex-col items-center gap-1 rounded-l py-1 text-app-text hover:bg-app-hover disabled:text-app-muted/50 disabled:hover:bg-transparent"
    >
      <span class="text-[11px] text-current opacity-80">{label}</span>
      <Icon class="size-5" />
    </button>
    <button
      disabled={!repoName || syncing || remotes.length === 0}
      onclick={() => (openMenu = openMenu === kind ? null : kind)}
      title={selectedRemote ? `Remote: ${selectedRemote}` : "Select remote"}
      class="flex items-center rounded-r px-1 text-app-muted hover:bg-app-hover hover:text-app-text disabled:text-app-muted/40 disabled:hover:bg-transparent"
    >
      <IconChevronDown class="size-3.5" />
    </button>

    {#if openMenu === kind}
      <div class="absolute top-full left-0 z-50 mt-1 w-48 rounded border border-app-border bg-app-panel py-1 shadow-xl">
        <div class="border-b border-app-border px-3 py-1 text-[10px] font-semibold tracking-wider text-app-muted uppercase">
          {label} Remote
        </div>
        {#each remotes as r (r)}
          <button
            class="flex w-full items-center gap-2 px-3 py-1.5 text-left text-xs hover:bg-app-hover {selectedRemote === r
              ? 'text-app-text font-medium'
              : 'text-app-muted'}"
            onclick={() => {
              onSelect(r);
              openMenu = null;
            }}
          >
            <IconCloud class="size-3.5 shrink-0" />
            <span class="flex-1 truncate">{r}</span>
            {#if selectedRemote === r}
              <IconCheck class="size-3.5 text-app-accent" />
            {/if}
          </button>
        {/each}
      </div>
    {/if}
  </div>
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
    {@render actionButton({ label: "Undo", icon: IconUndo, disabled: true })}
    {@render actionButton({ label: "Redo", icon: IconRedo, disabled: true })}

    <div bind:this={pullGroupEl}>
      {@render remoteAction("pull", "Pull", IconPull, pullRemote, onPull, onSelectPullRemote)}
    </div>
    <div bind:this={pushGroupEl}>
      {@render remoteAction("push", "Push", IconPush, pushRemote, onPush, onSelectPushRemote)}
    </div>

    {@render actionButton({ label: "Branch", icon: IconBranch })}
    {@render actionButton({ label: "Stash", icon: IconStash, disabled: true })}
    {@render actionButton({ label: "Pop", icon: IconPop, disabled: true })}
    <div class="mx-2 h-10 w-px bg-app-border"></div>
    {@render actionButton({ label: "Terminal", icon: IconTerminal, disabled: !repoName, onclick: onTerminal })}
  </div>

  {@render actionButton({ label: "Search", icon: IconSearch })}
</div>
