<script lang="ts">
  import type { Component } from "svelte";
  import {
    UndoSource,
    type Ref,
    type RepoConfigFile,
    type UndoState,
    type UndoSummary,
    type Worktree,
  } from "../../../bindings/gitgummy/internal/git/models";
  import { tooltip } from "../tooltip";
  import BranchMenu from "./BranchMenu.svelte";
  import IconFileCog from "~icons/lucide/file-cog";
  import IconCheck from "~icons/lucide/check";
  import IconChevronDown from "~icons/lucide/chevron-down";
  import IconCurrentBranch from "~icons/lucide/git-branch";
  import IconCloud from "~icons/lucide/cloud";
  import IconPull from "~icons/lucide/arrow-down-to-line";
  import IconPush from "~icons/lucide/arrow-up-from-line";
  import IconBranch from "~icons/lucide/git-branch-plus";
  import IconStash from "~icons/lucide/archive";
  import IconPop from "~icons/lucide/archive-restore";
  import IconTerminal from "~icons/lucide/square-terminal";
  import IconPackage from "~icons/lucide/package";
  import IconHardDrive from "~icons/lucide/hard-drive";
  import IconSearch from "~icons/lucide/search";
  import IconUndo from "~icons/lucide/undo-2";
  import IconRedo from "~icons/lucide/redo-2";
  import IconHistory from "~icons/lucide/history";
  import IconPointer from "~icons/lucide/mouse-pointer-click";
  import IconRefresh from "~icons/lucide/refresh-cw";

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
    undoState = null,
    undoShortcut = "",
    redoShortcut = "",
    onUndo = () => {},
    onRedo = () => {},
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
    undoState?: UndoState | null;
    undoShortcut?: string;
    redoShortcut?: string;
    onUndo?: () => void;
    onRedo?: () => void;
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

  let openMenu = $state<"pull" | "push" | "branch" | "switch" | "files" | "history" | null>(null);
  let pullGroupEl: HTMLDivElement | undefined = $state();
  let pushGroupEl: HTMLDivElement | undefined = $state();
  let filesGroupEl: HTMLDivElement | undefined = $state();
  let historyGroupEl: HTMLDivElement | undefined = $state();

  const undoEntries = $derived(undoState?.undoEntries ?? []);
  const redoEntries = $derived(undoState?.redoEntries ?? []);

  function relativeTime(timestamp: number, nowMs = Date.now()): string {
    if (!Number.isFinite(timestamp) || timestamp <= 0) return "";
    const elapsed = Math.max(0, Math.floor(nowMs / 1000 - timestamp));
    if (elapsed < 45) return "just now";
    const minutes = Math.floor(elapsed / 60);
    if (minutes < 60) return `${Math.max(1, minutes)}m ago`;
    const hours = Math.floor(minutes / 60);
    if (hours < 24) return `${hours}h ago`;
    return `${Math.floor(hours / 24)}d ago`;
  }

  function sourceMeta(source: UndoSource): { icon: Component; label: string } {
    switch (source) {
      case UndoSource.UndoSourceTerminal:
        return { icon: IconTerminal, label: "Terminal command" };
      case UndoSource.UndoSourceExternal:
        return { icon: IconRefresh, label: "External Git change" };
      case UndoSource.UndoSourceUI:
      default:
        return { icon: IconPointer, label: "GitGummy action" };
    }
  }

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
    } else if (openMenu === "history" && historyGroupEl && !historyGroupEl.contains(target)) {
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
    aria-label={a.label}
    use:tooltip={{ label: a.title || a.label, shortcut: a.shortcut }}
    onclick={a.onclick}
    class="flex h-8 items-center gap-1.5 rounded-md px-2.5 text-xs font-medium whitespace-nowrap text-app-text hover:bg-app-hover disabled:opacity-40 disabled:hover:bg-transparent"
  >
    <a.icon class="size-4 shrink-0" />
    <span class="hidden @min-[64rem]:inline">{a.label}</span>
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
  <div class="relative flex h-8 items-stretch rounded-md border border-app-border bg-app-control">
    <button
      disabled={!repoName || syncing}
      onclick={onRun}
      use:tooltip={{ label: selectedRemote ? `${label} (${selectedRemote})` : label }}
      class="flex items-center gap-1.5 rounded-l-md px-2.5 text-xs font-medium text-app-text hover:bg-app-hover disabled:opacity-40 disabled:hover:bg-transparent"
    >
      <Icon class="size-4" />
      <span>{label}</span>
    </button>
    <button
      disabled={!repoName || syncing || remotes.length === 0}
      onclick={() => (openMenu = openMenu === kind ? null : kind)}
      use:tooltip={{ label: selectedRemote ? `Select ${label.toLowerCase()} remote (${selectedRemote})` : "Select remote" }}
      class="flex items-center rounded-r-md border-l border-app-border px-1 text-app-muted hover:bg-app-hover hover:text-app-text disabled:text-app-muted/40 disabled:hover:bg-transparent"
    >
      <IconChevronDown class="size-3.5" />
    </button>

    {#if openMenu === kind}
      <div class="absolute top-full left-0 z-50 mt-1 w-48 rounded-md border border-app-border bg-app-panel py-1 shadow-xl">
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

{#snippet historyRowContent(entry: UndoSummary)}
  {@const meta = sourceMeta(entry.source)}
  <span
    class="flex size-5 shrink-0 items-center justify-center rounded border border-app-border bg-app-bg text-app-muted"
    title={meta.label}
  >
    <meta.icon class="size-3" />
  </span>
  <span class="min-w-0 flex-1 truncate text-app-text">{entry.label}</span>
  <span class="shrink-0 text-[10px] whitespace-nowrap text-app-muted">{relativeTime(entry.timestamp)}</span>
{/snippet}

<!-- Left to right: where you are, sync with the remote, local work, repository tools. -->
<div class="@container relative z-30 shrink-0 border-b border-app-border bg-app-bar">
  <div class="flex h-12 items-center gap-2 px-3">
    <div class="relative shrink-0" bind:this={switchGroupEl}>
      <button
        class="flex h-8 items-center gap-2 rounded-md border border-app-border bg-app-bg px-2.5 text-xs hover:border-app-accent disabled:opacity-60 disabled:hover:border-app-border"
        disabled={!repoName || syncing}
        title="Switch branch or open one in a new tab"
        onclick={() => (openMenu = openMenu === "switch" ? null : "switch")}
      >
        <span class="hidden max-w-40 truncate text-app-muted @min-[52rem]:inline">{repoName || "No repository"}</span>
        <span class="hidden text-app-border @min-[52rem]:inline">/</span>
        <IconCurrentBranch class="size-3.5 shrink-0 text-app-accent" />
        <span class="max-w-48 truncate font-mono font-medium text-app-text">{branch || "-"}</span>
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

    <div class="h-6 w-px bg-app-border"></div>

    <div bind:this={pullGroupEl}>
      {@render remoteAction("pull", "Pull", IconPull, pullRemote, onPull, onSelectPullRemote)}
    </div>
    <div bind:this={pushGroupEl}>
      {@render remoteAction("push", "Push", IconPush, pushRemote, onPush, onSelectPushRemote)}
    </div>


    <div class="h-6 w-px bg-app-border"></div>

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
          class="absolute top-full left-1/2 z-50 mt-1 w-64 -translate-x-1/2 space-y-2 rounded-md border border-app-border bg-app-panel p-3 shadow-xl"
          onsubmit={submitBranch}
        >
          <div class="text-[11px] text-app-muted">
            New branch from <span class="font-mono text-app-text">{branchFrom}</span>
          </div>
          <input
            bind:this={branchInput}
            bind:value={branchName}
            class="w-full rounded-md border border-app-border bg-app-bg px-2 py-1.5 text-sm text-app-text outline-none placeholder:text-app-muted focus:border-app-accent"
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
            class="w-full rounded-md bg-app-primary px-3 py-1.5 text-sm font-medium text-app-on-primary hover:brightness-110 disabled:opacity-50"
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

    <div class="h-6 w-px bg-app-border"></div>

    <div class="relative" bind:this={filesGroupEl}>
      {@render actionButton({
        label: "Git Files",
        icon: IconFileCog,
        disabled: !repoName,
        title: "Edit .gitignore, .gitattributes, or local exclude; manage Git LFS",
        onclick: () => (openMenu = openMenu === "files" ? null : "files"),
      })}
      {#if openMenu === "files"}
        <div class="absolute top-full left-1/2 z-50 mt-1 w-64 -translate-x-1/2 rounded-md border border-app-border bg-app-panel py-1 shadow-xl">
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
                  <span class="rounded-md bg-app-border/70 px-1 py-0.2 text-[10px] text-app-muted">create</span>
                {/if}
              </div>
              <span class="text-[11px] text-app-muted">{cfg.description}</span>
            </button>
          {/each}
          <div class="my-1 border-t border-app-border"></div>
          <button
            class="flex w-full items-center gap-2 px-3 py-1.5 text-left text-xs hover:bg-app-hover disabled:opacity-40 disabled:hover:bg-transparent"
            disabled={!repoPath}
            title={repoPath ? "Inspect tracked files, download, and manage Git LFS" : "Open a repository first"}
            onclick={() => {
              openMenu = null;
              onOpenLfs();
            }}
          >
            <IconHardDrive class="size-3.5 shrink-0 text-app-muted" />
            <span class="flex-1 truncate font-medium text-app-text">Git LFS</span>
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

    <div class="flex-1"></div>

    <div
      class="relative flex h-8 shrink-0 items-stretch rounded-md border border-app-border bg-app-control"
      bind:this={historyGroupEl}
    >
      <span
        class="flex"
        use:tooltip={{
          label: undoState?.canUndo ? `Undo: ${undoState.undoLabel}` : "Nothing to undo",
          shortcut: undoShortcut,
        }}
      >
        <button
          type="button"
          disabled={!repoName || syncing || !undoState?.canUndo}
          aria-label="Undo"
          onclick={() => {
            openMenu = null;
            onUndo();
          }}
          class="flex items-center rounded-l-md px-2 text-app-text hover:bg-app-hover disabled:pointer-events-none disabled:opacity-40"
        >
          <IconUndo class="size-4 shrink-0" />
        </button>
      </span>
      <span
        class="flex"
        use:tooltip={{
          label: undoState?.canRedo ? `Redo: ${undoState.redoLabel}` : "Nothing to redo",
          shortcut: redoShortcut,
        }}
      >
        <button
          type="button"
          disabled={!repoName || syncing || !undoState?.canRedo}
          aria-label="Redo"
          onclick={() => {
            openMenu = null;
            onRedo();
          }}
          class="flex items-center border-l border-app-border px-2 text-app-text hover:bg-app-hover disabled:pointer-events-none disabled:opacity-40"
        >
          <IconRedo class="size-4 shrink-0" />
        </button>
      </span>
      <span
        class="flex"
        use:tooltip={{ label: "Recent operations" }}
      >
        <button
          type="button"
          disabled={!repoName}
          aria-label="Recent operations"
          aria-haspopup="menu"
          aria-expanded={openMenu === "history"}
          onclick={() => (openMenu = openMenu === "history" ? null : "history")}
          class="flex items-center rounded-r-md border-l border-app-border px-1 text-app-muted hover:bg-app-hover hover:text-app-text disabled:pointer-events-none disabled:opacity-40"
        >
          <IconChevronDown class="size-3.5 transition-transform {openMenu === 'history' ? 'rotate-180' : ''}" />
        </button>
      </span>

      {#if openMenu === "history"}
        <div class="absolute top-full right-0 z-50 mt-1 w-80 rounded-md border border-app-border bg-app-panel py-1 shadow-xl">
          <div class="flex items-center gap-2 border-b border-app-border px-3 py-1.5 text-[10px] font-semibold tracking-wider text-app-muted uppercase">
            <IconHistory class="size-3.5" />
            <span>Recent Operations</span>
          </div>
          {#if undoEntries.length === 0 && redoEntries.length === 0}
            <div class="px-3 py-4 text-center text-xs text-app-muted">No operations yet</div>
          {:else}
            <div class="max-h-80 overflow-y-auto">
              {#if undoEntries.length > 0}
                <div class="px-3 pt-2 pb-1 text-[10px] font-semibold tracking-wider text-app-muted uppercase">Undo</div>
                {#each undoEntries as entry, i (entry.id)}
                  {#if i === 0}
                    <button
                      type="button"
                      disabled={syncing}
                      title={`Undo: ${entry.label}`}
                      onclick={() => {
                        openMenu = null;
                        onUndo();
                      }}
                      class="flex w-full items-center gap-2 px-3 py-1.5 text-left text-xs hover:bg-app-hover disabled:opacity-40 disabled:hover:bg-transparent"
                    >
                      {@render historyRowContent(entry)}
                      <span class="shrink-0 rounded-sm border border-app-border px-1 text-[10px] font-medium text-app-accent">Undo</span>
                    </button>
                  {:else}
                    <div title={entry.label} class="flex w-full items-center gap-2 px-3 py-1.5 text-xs">
                      {@render historyRowContent(entry)}
                    </div>
                  {/if}
                {/each}
              {/if}
              {#if redoEntries.length > 0}
                <div class="px-3 pt-2 pb-1 text-[10px] font-semibold tracking-wider text-app-muted uppercase">Redo</div>
                {#each redoEntries as entry, i (entry.id)}
                  {#if i === 0}
                    <button
                      type="button"
                      disabled={syncing}
                      title={`Redo: ${entry.label}`}
                      onclick={() => {
                        openMenu = null;
                        onRedo();
                      }}
                      class="flex w-full items-center gap-2 px-3 py-1.5 text-left text-xs hover:bg-app-hover disabled:opacity-40 disabled:hover:bg-transparent"
                    >
                      {@render historyRowContent(entry)}
                      <span class="shrink-0 rounded-sm border border-app-border px-1 text-[10px] font-medium text-app-accent">Redo</span>
                    </button>
                  {:else}
                    <div title={entry.label} class="flex w-full items-center gap-2 px-3 py-1.5 text-xs">
                      {@render historyRowContent(entry)}
                    </div>
                  {/if}
                {/each}
              {/if}
            </div>
          {/if}
          {#if undoShortcut || redoShortcut}
            <div class="mt-1 flex items-center gap-3 border-t border-app-border px-3 py-1.5 text-[10px] text-app-muted">
              {#if undoShortcut}
                <span class="flex items-center gap-1">
                  <kbd class="rounded-sm border border-app-border bg-app-bg px-1 font-mono text-[10px]">{undoShortcut}</kbd>
                  Undo
                </span>
              {/if}
              {#if redoShortcut}
                <span class="flex items-center gap-1">
                  <kbd class="rounded-sm border border-app-border bg-app-bg px-1 font-mono text-[10px]">{redoShortcut}</kbd>
                  Redo
                </span>
              {/if}
            </div>
          {/if}
        </div>
      {/if}
    </div>

    <div class="h-6 w-px shrink-0 bg-app-border"></div>

    <button
      class="flex h-8 min-w-8 items-center gap-2 rounded-md border border-app-border bg-app-bg px-2 text-xs text-app-muted hover:border-app-accent hover:text-app-text disabled:opacity-40 @min-[72rem]:w-56"
      disabled={!repoName}
      aria-label="Search commits"
      use:tooltip={{ label: "Search commits", shortcut: searchShortcut }}
      onclick={onSearch}
    >
      <IconSearch class="size-4 shrink-0" />
      <span class="hidden flex-1 text-left @min-[72rem]:inline">Search commits</span>
      {#if searchShortcut}
        <kbd class="hidden rounded-sm border border-app-border px-1 font-mono text-[10px] @min-[72rem]:inline">{searchShortcut}</kbd>
      {/if}
    </button>
  </div>
</div>
