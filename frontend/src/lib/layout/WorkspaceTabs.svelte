<script lang="ts" module>
  import type { Component } from "svelte";

  export type WorkspaceTab = {
    key: string;
    label: string;
    title?: string;
    /** Icon for a view or config tab. File tabs pass `filePath` instead. */
    icon?: Component;
    iconClass?: string;
    /** Renders a file-kind icon in place of `icon`. */
    filePath?: string;
    /** Git file status used to tint the file icon. */
    status?: string;
    /** Compact context after the label, e.g. "staged" or a commit hash. */
    sublabel?: string;
    badge?: string;
    badgeClass?: string;
    dirty?: boolean;
    active: boolean;
    onSelect: () => void;
    onClose?: () => void;
    closeTitle?: string;
  };
</script>

<script lang="ts">
  import IconFiles from "~icons/lucide/files";
  import IconX from "~icons/lucide/x";
  import FileKindIcon from "./FileKindIcon.svelte";
  import { statusIconClass } from "./FileStatusBadge.svelte";

  let { home, views = [], files = [] }: { home: WorkspaceTab; views?: WorkspaceTab[]; files?: WorkspaceTab[] } =
    $props();
</script>

{#snippet tabButton(tab: WorkspaceTab, isFile: boolean)}
  {@const active = tab.active}
  {@const iconTone = isFile
    ? tab.status
      ? statusIconClass(tab.status)
      : active
        ? "text-app-accent"
        : "text-app-muted"
    : (tab.iconClass ?? (active ? "text-app-accent" : ""))}
  <div
    class="group flex shrink-0 items-center rounded-lg border transition-colors {active
      ? 'border-app-border bg-app-panel text-app-text shadow-sm'
      : 'border-transparent text-app-muted hover:bg-app-hover/70 hover:text-app-text'}"
  >
    <button
      type="button"
      role="tab"
      aria-selected={active}
      class="flex h-8 min-w-0 items-center gap-1.5 rounded-lg px-2.5 text-xs"
      title={tab.title ?? tab.label}
      onclick={tab.onSelect}
    >
      {#if tab.filePath}
        <FileKindIcon path={tab.filePath} class="size-3.5 {iconTone}" />
      {:else if tab.icon}
        {@const TabIcon = tab.icon}
        <TabIcon class="size-3.5 shrink-0 {iconTone}" />
      {/if}
      <span class="truncate whitespace-nowrap {isFile ? 'max-w-40' : 'max-w-48'} {active ? 'font-medium' : ''}">
        {tab.label}
      </span>
      {#if tab.sublabel}
        <span class="shrink-0 font-mono text-[10px] text-app-muted">{tab.sublabel}</span>
      {/if}
      {#if tab.badge}
        <span
          class="shrink-0 rounded-full border px-1.5 py-px font-mono text-[10px] leading-tight {tab.badgeClass ??
            'border-app-border bg-app-bg text-app-muted'}"
        >
          {tab.badge}
        </span>
      {/if}
      {#if tab.dirty}
        <span class="size-1.5 shrink-0 rounded-full bg-app-primary" title="Unsaved changes"></span>
      {/if}
    </button>
    {#if tab.onClose}
      <button
        type="button"
        class="mr-1 flex size-6 shrink-0 items-center justify-center rounded-md text-app-muted transition-colors hover:bg-app-hover hover:text-app-text focus-visible:opacity-100 {active
          ? ''
          : 'opacity-0 group-hover:opacity-100 group-focus-within:opacity-100'}"
        title={tab.closeTitle ?? `Close ${tab.label}`}
        aria-label={tab.closeTitle ?? `Close ${tab.label}`}
        onclick={tab.onClose}
      >
        <IconX class="size-3.5" />
      </button>
    {/if}
  </div>
{/snippet}

<div
  class="flex h-11 shrink-0 items-stretch border-b border-app-border bg-app-bar/55"
  role="tablist"
  aria-label="Open views and files"
>
  <!-- History stays pinned while views and open files scroll horizontally. -->
  <div class="flex shrink-0 items-center px-2">
    {@render tabButton(home, false)}
  </div>
  <span class="my-2.5 h-5 w-px shrink-0 bg-app-border" aria-hidden="true"></span>
  <div class="no-scrollbar flex min-w-0 flex-1 items-center gap-1 overflow-x-auto px-2">
    {#each views as tab (tab.key)}
      {@render tabButton(tab, false)}
    {/each}
    {#if files.length > 0}
      {#if views.length > 0}
        <span class="mx-1 h-5 w-px shrink-0 bg-app-border" aria-hidden="true"></span>
      {/if}
      <span
        class="flex shrink-0 items-center gap-1.5 px-1 text-[10px] font-semibold tracking-wider text-app-muted uppercase"
        title="Open files"
        aria-hidden="true"
      >
        <IconFiles class="size-3.5" />
        Files
        <span class="font-mono font-medium">{files.length}</span>
      </span>
      {#each files as tab (tab.key)}
        {@render tabButton(tab, true)}
      {/each}
    {/if}
  </div>
</div>
