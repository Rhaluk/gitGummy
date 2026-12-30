<script lang="ts">
  import { THEMES, type Theme, type ThemeChoice } from "../themes";
  import IconMonitor from "~icons/lucide/monitor";
  import IconCheck from "~icons/lucide/check";

  let {
    value,
    onSelect,
    columns = 1,
  }: {
    value: ThemeChoice;
    onSelect: (choice: ThemeChoice) => void;
    columns?: number;
  } = $props();

  const groups = [
    { label: "Dark", themes: THEMES.filter((t) => t.mode === "dark") },
    { label: "Light", themes: THEMES.filter((t) => t.mode === "light") },
  ];
</script>

{#snippet option(id: ThemeChoice, label: string, preview: Theme["preview"] | null)}
  {@const selected = value === id}
  <button
    type="button"
    role="radio"
    aria-checked={selected}
    class="flex w-full min-w-0 items-center gap-2 rounded-md border px-2 py-1.5 text-left text-xs {selected
      ? 'border-app-accent bg-app-accent-wash font-medium text-app-accent'
      : 'border-transparent text-app-text hover:bg-app-hover'}"
    onclick={() => onSelect(id)}
  >
    {#if preview}
      <span class="flex h-5 w-8 shrink-0 overflow-hidden rounded-sm border border-app-border" style="background: {preview.bg}">
        <span class="w-2.5" style="background: {preview.panel}"></span>
        <span class="flex flex-1 flex-col justify-center gap-0.5 px-1">
          <span class="h-0.5 w-full" style="background: {preview.accent}"></span>
          <span class="h-0.5 w-2/3" style="background: {preview.text}"></span>
        </span>
      </span>
    {:else}
      <span class="flex h-5 w-8 shrink-0 items-center justify-center"><IconMonitor class="size-4" /></span>
    {/if}
    <span class="flex-1 truncate">{label}</span>
    {#if selected}<IconCheck class="size-3.5 shrink-0" />{/if}
  </button>
{/snippet}

<div role="radiogroup" aria-label="Theme">
  {@render option("system", "System (GitGummy)", null)}
  {#each groups as g (g.label)}
    <div class="eyebrow px-2 pt-2.5 pb-1">{g.label}</div>
    <div class="grid gap-1" style="grid-template-columns: repeat({columns}, minmax(0, 1fr))">
      {#each g.themes as t (t.id)}{@render option(t.id, t.label, t.preview)}{/each}
    </div>
  {/each}
</div>
