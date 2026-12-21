<script lang="ts">
  import { folderName } from "../format";
  import IconFolderOpen from "~icons/lucide/folder-open";
  import IconHistory from "~icons/lucide/history";
  import IconChevronDown from "~icons/lucide/chevron-down";
  import IconPlus from "~icons/lucide/plus";
  import IconX from "~icons/lucide/x";
  import IconBranch from "~icons/lucide/git-branch";
  import IconBell from "~icons/lucide/bell";
  import IconSettings from "~icons/lucide/settings";
  import IconTrash from "~icons/lucide/trash-2";

  let {
    repoName,
    isMac = true,
    recentRepos = [],
    onOpen,
    onOpenPath,
    onClearRecent,
  }: {
    repoName: string;
    isMac?: boolean;
    recentRepos?: string[];
    onOpen: () => void;
    onOpenPath: (path: string) => void;
    onClearRecent: () => void;
  } = $props();

  let menuOpen = $state(false);
  let menuContainer: HTMLDivElement | undefined = $state();

  function handleWindowPointerDown(e: PointerEvent) {
    if (menuOpen && menuContainer && !menuContainer.contains(e.target as Node)) {
      menuOpen = false;
    }
  }

  function handleWindowKeyDown(e: KeyboardEvent) {
    if (menuOpen && e.key === "Escape") {
      menuOpen = false;
    }
  }

  function selectRecent(path: string) {
    menuOpen = false;
    onOpenPath(path);
  }
</script>

<svelte:window onpointerdown={handleWindowPointerDown} onkeydown={handleWindowKeyDown} />

<header
  class="drag flex h-10 shrink-0 items-center border-b border-app-border bg-app-bg pr-3 text-sm {isMac ? 'pl-20' : 'pl-3'}"
>
  <button
    class="no-drag mr-1 rounded p-1.5 text-app-muted hover:bg-app-hover hover:text-app-text"
    title="Open repository"
    onclick={onOpen}
  >
    <IconFolderOpen class="size-4" />
  </button>

  {#if !isMac}
    <div class="no-drag relative mr-2" bind:this={menuContainer}>
      <button
        class="flex items-center gap-1.5 rounded px-2 py-1 text-xs text-app-muted hover:bg-app-hover hover:text-app-text"
        title="Open Recent"
        onclick={() => (menuOpen = !menuOpen)}
      >
        <IconHistory class="size-3.5" />
        <span>Open Recent</span>
        <IconChevronDown class="size-3" />
      </button>

      {#if menuOpen}
        <div
          class="absolute top-full left-0 z-50 mt-1 w-72 rounded border border-app-border bg-app-panel py-1 shadow-xl"
        >
          {#if recentRepos.length === 0}
            <div class="px-3 py-2 text-xs text-app-muted">No recent repositories</div>
          {:else}
            {#each recentRepos as path (path)}
              <button
                class="flex w-full flex-col px-3 py-1.5 text-left hover:bg-app-hover"
                title={path}
                onclick={() => selectRecent(path)}
              >
                <span class="truncate text-xs font-medium text-app-text">{folderName(path)}</span>
                <span class="truncate font-mono text-[11px] text-app-muted">{path}</span>
              </button>
            {/each}
            <div class="my-1 border-t border-app-border"></div>
            <button
              class="flex w-full items-center gap-2 px-3 py-1.5 text-left text-xs text-app-muted hover:bg-app-hover hover:text-app-text"
              onclick={() => {
                menuOpen = false;
                onClearRecent();
              }}
            >
              <IconTrash class="size-3.5" />
              <span>Clear Recent</span>
            </button>
          {/if}
        </div>
      {/if}
    </div>
  {/if}

  {#if repoName}
    <div class="no-drag flex h-full items-center gap-2 border-x border-app-border bg-app-panel px-4 text-app-text">
      <IconBranch class="size-3.5 text-app-muted" />
      <span class="font-medium">{repoName}</span>
      <IconX class="size-3.5 text-app-muted hover:text-app-text" />
    </div>
  {/if}

  <button
    class="no-drag ml-1 rounded p-1.5 text-app-muted hover:bg-app-hover hover:text-app-text"
    title="New tab"
    onclick={onOpen}
  >
    <IconPlus class="size-4" />
  </button>

  <div class="flex-1"></div>

  <div class="no-drag flex items-center gap-1 text-app-muted">
    <button class="rounded p-1.5 hover:bg-app-hover hover:text-app-text" title="Notifications">
      <IconBell class="size-4" />
    </button>
    <button class="rounded p-1.5 hover:bg-app-hover hover:text-app-text" title="Settings">
      <IconSettings class="size-4" />
    </button>
  </div>
</header>
