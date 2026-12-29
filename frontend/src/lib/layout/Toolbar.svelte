<script lang="ts">
  import type { Component } from "svelte";
  import type { Ref, RepoConfigFile, Worktree } from "../../../bindings/gitgummy/internal/git/models";
  import { tooltip } from "../tooltip";
  import BranchMenu from "./BranchMenu.svelte";
  import IconFileCog from "~icons/lucide/file-cog";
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
  import IconPackage from "~icons/lucide/package";
  import IconHardDrive from "~icons/lucide/hard-drive";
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
    hasWork = false,
    hasStash = false,
    branchFrom = "HEAD",
    onBranch,
    onStash,
    onPop,
    onSearch,
    repoPath = "",
    refs = [],
    worktrees = [],
    configFiles = [],
    onSwitchBranch,
    onOpenBranchTab,
    onOpenConfigFile,
    onReleases = () => {},
    onOpenLfs = () => {},
    terminalShortcut = "",
    searchShortcut = "",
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
    hasWork?: boolean;
    hasStash?: boolean;
    /** Where a new branch starts: the selected commit or the current branch. */
    branchFrom?: string;
    onBranch: (name: string, checkout: boolean) => Promise<boolean>;
    onStash: () => void;
    onPop: () => void;
    onSearch: () => void;
    repoPath?: string;
    refs?: Ref[];
    worktrees?: Worktree[];
    configFiles?: RepoConfigFile[];
    onSwitchBranch: (name: string, remote: boolean) => void;
    onOpenBranchTab: (name: string, remote: boolean) => void;
    onOpenConfigFile: (name: string) => void;
    onReleases?: () => void;
    onOpenLfs?: () => void;
    terminalShortcut?: string;
    searchShortcut?: string;
  } = $props();

  let switchGroupEl: HTMLDivElement | undefined = $state();

  let branchName = $state("");
  let branchCheckout = $state(true);
  let branchGroupEl: HTMLDivElement | undefined = $state();
  let branchInput: HTMLInputElement | undefined = $state();

  function toggleBranchMenu() {
    openMenu = openMenu === "branch" ? null : "branch";
    if (openMenu === "branch") {
      branchName = "";
      queueMicrotask(() => branchInput?.focus());
    }
  }

  async function submitBranch(e: SubmitEvent) {
    e.preventDefault();
    const name = branchName.trim();
    if (!name || syncing) return;
    if (await onBranch(name, branchCheckout)) openMenu = null;
  }

  type Action = { label: string; icon: Component; disabled?: boolean; title?: string; shortcut?: string; onclick?: () => void };

  let openMenu = $state<"pull" | "push" | "branch" | "switch" | "files" | null>(null);
  let pullGroupEl: HTMLDivElement | undefined = $state();
  let pushGroupEl: HTMLDivElement | undefined = $state();
  let filesGroupEl: HTMLDivElement | undefined = $state();

  function handleWindowPointerDown(e: PointerEvent) {
    const target = e.target as Node;
    if (openMenu === "pull" && pullGroupEl && !pullGroupEl.contains(target)) {
      openMenu = null;
    } else if (openMenu === "push" && pushGroupEl && !pushGroupEl.contains(target)) {
      openMenu = null;
    } else if (openMenu === "branch" && branchGroupEl && !branchGroupEl.contains(target)) {
      openMenu = null;
    } else if (openMenu === "switch" && switchGroupEl && !switchGroupEl.contains(target)) {
      openMenu = null;
    } else if (openMenu === "files" && filesGroupEl && !filesGroupEl.contains(target)) {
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
    use:tooltip={a.title || a.shortcut ? { label: a.title || a.label, shortcut: a.shortcut } : null}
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
      use:tooltip={{ label: selectedRemote ? `${label} (${selectedRemote})` : label }}
      class="flex w-12 flex-col items-center gap-1 rounded-l py-1 text-app-text hover:bg-app-hover disabled:text-app-muted/50 disabled:hover:bg-transparent"
    >
      <span class="text-[11px] text-current opacity-80">{label}</span>
      <Icon class="size-5" />
    </button>
    <button
      disabled={!repoName || syncing || remotes.length === 0}
      onclick={() => (openMenu = openMenu === kind ? null : kind)}
      use:tooltip={{ label: selectedRemote ? `Select ${label.toLowerCase()} remote (${selectedRemote})` : "Select remote" }}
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
    <div class="relative flex min-w-28 flex-col" bind:this={switchGroupEl}>
      <span class="text-[11px] text-app-muted">branch</span>
      <button
        class="flex items-center justify-between gap-6 rounded text-base text-app-text hover:text-white disabled:text-app-muted"
        disabled={!repoName || syncing}
        title="Switch branch or open one in a new tab"
        onclick={() => (openMenu = openMenu === "switch" ? null : "switch")}
      >
        <span class="max-w-56 truncate">{branch || "-"}</span>
        <IconChevronDown class="size-3.5 shrink-0 text-app-muted" />
      </button>
      {#if openMenu === "switch"}
        <BranchMenu
          {refs}
          {branch}
          {repoPath}
          {worktrees}
          busy={syncing}
          onSwitch={(name, remote) => {
            openMenu = null;
            onSwitchBranch(name, remote);
          }}
          onOpenTab={(name, remote) => {
            openMenu = null;
            onOpenBranchTab(name, remote);
          }}
        />
      {/if}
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

    <div class="relative" bind:this={branchGroupEl}>
      {@render actionButton({
        label: "Branch",
        icon: IconBranch,
        disabled: !repoName || syncing,
        title: `New branch from ${branchFrom}`,
        onclick: toggleBranchMenu,
      })}
      {#if openMenu === "branch"}
        <form
          class="absolute top-full left-1/2 z-50 mt-1 w-64 -translate-x-1/2 space-y-2 rounded border border-app-border bg-app-panel p-3 shadow-xl"
          onsubmit={submitBranch}
        >
          <div class="text-[11px] text-app-muted">
            New branch from <span class="font-mono text-app-text">{branchFrom}</span>
          </div>
          <input
            bind:this={branchInput}
            bind:value={branchName}
            class="w-full rounded border border-app-border bg-app-bg px-2 py-1.5 text-sm text-app-text outline-none placeholder:text-app-muted focus:border-app-accent"
            placeholder="feature/my-branch"
            spellcheck="false"
            autocomplete="off"
            disabled={syncing}
          />
          <label class="flex items-center gap-2 text-xs text-app-muted">
            <input type="checkbox" bind:checked={branchCheckout} class="accent-app-accent" />
            Check out after creating
          </label>
          <button
            type="submit"
            class="w-full rounded bg-app-accent px-3 py-1.5 text-sm font-medium text-white hover:brightness-110 disabled:opacity-50"
            disabled={!branchName.trim() || syncing}
          >
            Create branch
          </button>
        </form>
      {/if}
    </div>
    {@render actionButton({
      label: "Stash",
      icon: IconStash,
      disabled: !repoName || syncing || !hasWork,
      title: "Stash all changes, untracked files included",
      onclick: onStash,
    })}
    {@render actionButton({
      label: "Pop",
      icon: IconPop,
      disabled: !repoName || syncing || !hasStash,
      title: "Apply and drop the latest stash",
      onclick: onPop,
    })}
    <div class="mx-2 h-10 w-px bg-app-border"></div>
    <div class="relative" bind:this={filesGroupEl}>
      {@render actionButton({
        label: "Git Files",
        icon: IconFileCog,
        disabled: !repoName,
        title: "Edit .gitignore, .gitattributes, or local exclude",
        onclick: () => (openMenu = openMenu === "files" ? null : "files"),
      })}
      {#if openMenu === "files"}
        <div class="absolute top-full left-1/2 z-50 mt-1 w-64 -translate-x-1/2 rounded border border-app-border bg-app-panel py-1 shadow-xl">
          <div class="border-b border-app-border px-3 py-1 text-[10px] font-semibold tracking-wider text-app-muted uppercase">
            Repository Config Files
          </div>
          {#each configFiles as cfg (cfg.name)}
            <button
              class="flex w-full flex-col px-3 py-1.5 text-left hover:bg-app-hover"
              onclick={() => {
                openMenu = null;
                onOpenConfigFile(cfg.name);
              }}
            >
              <div class="flex items-center justify-between gap-2">
                <span class="font-mono text-xs font-medium text-app-text">{cfg.name}</span>
                {#if !cfg.exists}
                  <span class="rounded bg-app-border/70 px-1 py-0.2 text-[10px] text-app-muted">create</span>
                {/if}
              </div>
              <span class="text-[11px] text-app-muted">{cfg.description}</span>
            </button>
          {/each}
          <div class="my-1 border-t border-app-border"></div>
          <button
            class="flex w-full items-center gap-2 px-3 py-1.5 text-left text-xs hover:bg-app-hover disabled:opacity-40 disabled:hover:bg-transparent"
            disabled={!repoPath}
            title={repoPath ? "Track large files with Git LFS" : "Open a repository first"}
            onclick={() => {
              openMenu = null;
              onOpenLfs();
            }}
          >
            <IconHardDrive class="size-3.5 shrink-0 text-app-muted" />
            <span class="flex-1 truncate font-medium text-app-text">Git LFS Manager...</span>
          </button>
        </div>
      {/if}
    </div>
    {@render actionButton({
      label: "Releases",
      icon: IconPackage,
      disabled: !repoName,
      title: "Create GitHub releases & upload .dmg / .exe builds",
      onclick: onReleases,
    })}
    {@render actionButton({
      label: "Terminal",
      icon: IconTerminal,
      disabled: !repoName,
      title: "Toggle terminal",
      shortcut: terminalShortcut,
      onclick: onTerminal,
    })}
  </div>

  {@render actionButton({
    label: "Search",
    icon: IconSearch,
    disabled: !repoName,
    title: "Search commits",
    shortcut: searchShortcut,
    onclick: onSearch,
  })}
</div>
