<script lang="ts">
  import type { Component } from "svelte";
  import IconChevronRight from "~icons/lucide/chevron-right";
  import IconLaptop from "~icons/lucide/laptop";
  import IconCloud from "~icons/lucide/cloud";
  import IconPR from "~icons/lucide/git-pull-request";
  import IconStash from "~icons/lucide/archive";
  import IconTag from "~icons/lucide/tag";
  import IconSubmodule from "~icons/codicon/repo";
  import IconSearch from "~icons/lucide/search";

  let { branch }: { branch: string } = $props();

  type Section = { label: string; icon: Component; count: number };

  const sections: Section[] = $derived([
    { label: "LOCAL", icon: IconLaptop, count: branch ? 1 : 0 },
    { label: "REMOTE", icon: IconCloud, count: 0 },
    { label: "PULL REQUESTS", icon: IconPR, count: 0 },
    { label: "STASHES", icon: IconStash, count: 0 },
    { label: "TAGS", icon: IconTag, count: 0 },
    { label: "SUBMODULES", icon: IconSubmodule, count: 0 },
  ]);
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
      <button class="flex w-full items-center gap-2 border-b border-app-border px-2 py-2.5 text-sm font-semibold text-app-text hover:bg-app-hover">
        <IconChevronRight class="size-3.5 text-app-muted" />
        <s.icon class="size-4 text-app-muted" />
        <span class="flex-1 text-left">{s.label}</span>
        <span class="text-app-accent">{s.count}</span>
      </button>
    {/each}
  </nav>
</aside>
