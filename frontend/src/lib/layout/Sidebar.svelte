<script lang="ts">
  import type { Component } from "svelte";
  import type { StashEntry } from "../../../bindings/gitgummy/internal/git/models";
  import { relativeTime } from "../format";
  import IconChevronRight from "~icons/lucide/chevron-right";
  import IconLaptop from "~icons/lucide/laptop";
  import IconCloud from "~icons/lucide/cloud";
  import IconPR from "~icons/lucide/git-pull-request";
  import IconStash from "~icons/lucide/archive";
  import IconTag from "~icons/lucide/tag";
  import IconSubmodule from "~icons/codicon/repo";
  import IconSearch from "~icons/lucide/search";

  let {
    branch,
    stashes = [],
    selectedStash = "",
    onSelectStash,
  }: {
    branch: string;
    stashes?: StashEntry[];
    selectedStash?: string;
    onSelectStash: (hash: string) => void;
  } = $props();

  type Section = { label: string; icon: Component; count: number };

  const sections: Section[] = $derived([
    { label: "LOCAL", icon: IconLaptop, count: branch ? 1 : 0 },
    { label: "REMOTE", icon: IconCloud, count: 0 },
    { label: "PULL REQUESTS", icon: IconPR, count: 0 },
    { label: "STASHES", icon: IconStash, count: stashes.length },
    { label: "TAGS", icon: IconTag, count: 0 },
    { label: "SUBMODULES", icon: IconSubmodule, count: 0 },
  ]);

  let stashesOpen = $state(true);
</script>

<aside class="flex w-64 shrink-0 flex-col border-r border-app-border bg-app-panel">
  <div class="p-2">
    <label class="flex items-center gap-2 rounded border border-app-border bg-app-bg px-2 py-1 text-sm text-app-muted focus-within:border-app-accent">
      <input class="w-full bg-transparent text-app-text outline-none placeholder:text-app-muted" placeholder="Filter" />
      <IconSearch class="size-4" />
    </label>
  </div>

  <nav class="flex-1 overflow-y-auto">
    {#each sections as s (s.label)}
      {@const isStashes = s.label === "STASHES"}
      <button
        class="flex w-full items-center gap-2 border-b border-app-border px-2 py-2.5 text-sm font-semibold text-app-text hover:bg-app-hover"
        onclick={() => {
          if (isStashes) stashesOpen = !stashesOpen;
        }}
      >
        <IconChevronRight
          class="size-3.5 text-app-muted transition-transform {isStashes && stashesOpen && stashes.length ? 'rotate-90' : ''}"
        />
        <s.icon class="size-4 text-app-muted" />
        <span class="flex-1 text-left">{s.label}</span>
        <span class="text-app-accent">{s.count}</span>
      </button>
      {#if isStashes && stashesOpen && stashes.length > 0}
        <div class="border-b border-app-border py-1">
          {#each stashes as st (st.hash)}
            <button
              class="flex w-full flex-col px-3 py-1.5 pl-9 text-left hover:bg-app-hover {selectedStash === st.hash
                ? 'bg-app-accent/15'
                : ''}"
              title={`${st.ref}: ${st.message}`}
              onclick={() => onSelectStash(st.hash)}
            >
              <span class="truncate text-xs text-app-text">{st.message}</span>
              <span class="truncate text-[11px] text-app-muted">{st.ref} · {relativeTime(st.time)}</span>
            </button>
          {/each}
        </div>
      {/if}
    {/each}
  </nav>
</aside>
