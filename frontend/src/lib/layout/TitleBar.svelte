<script lang="ts">
  import IconFolderOpen from "~icons/lucide/folder-open";
  import IconPlus from "~icons/lucide/plus";
  import IconX from "~icons/lucide/x";
  import IconBranch from "~icons/lucide/git-branch";
  import IconBell from "~icons/lucide/bell";
  import IconSettings from "~icons/lucide/settings";

  let { repoName, onOpen }: { repoName: string; onOpen: () => void } = $props();
</script>

<header class="drag flex h-10 shrink-0 items-center border-b border-app-border bg-app-bg pl-20 pr-3 text-sm">
  <button class="no-drag mr-2 rounded p-1.5 text-app-muted hover:bg-app-hover hover:text-app-text" title="Open repository" onclick={onOpen}>
    <IconFolderOpen class="size-4" />
  </button>

  {#if repoName}
    <div class="no-drag flex h-full items-center gap-2 border-x border-app-border bg-app-panel px-4 text-app-text">
      <IconBranch class="size-3.5 text-app-muted" />
      <span class="font-medium">{repoName}</span>
      <IconX class="size-3.5 text-app-muted hover:text-app-text" />
    </div>
  {/if}

  <button class="no-drag ml-1 rounded p-1.5 text-app-muted hover:bg-app-hover hover:text-app-text" title="New tab" onclick={onOpen}>
    <IconPlus class="size-4" />
  </button>

  <div class="flex-1"></div>

  <div class="no-drag flex items-center gap-1 text-app-muted">
    <button class="rounded p-1.5 hover:bg-app-hover hover:text-app-text" title="Notifications"><IconBell class="size-4" /></button>
    <button class="rounded p-1.5 hover:bg-app-hover hover:text-app-text" title="Settings"><IconSettings class="size-4" /></button>
  </div>
</header>
