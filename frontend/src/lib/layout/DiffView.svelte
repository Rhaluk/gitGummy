<script lang="ts">
  let {
    diff,
    error = "",
    loading = false,
  }: { diff: string; error?: string; loading?: boolean } = $props();

  const LINE_H = 20; // matches leading-5 (1.25rem = 20px)
  const OVERSCAN = 25;

  const lines = $derived(diff ? diff.replace(/\n$/, "").split("\n") : []);
  const maxCols = $derived.by(() => {
    let m = 0;
    for (let i = 0; i < lines.length; i++) {
      if (lines[i].length > m) m = lines[i].length;
    }
    return m;
  });

  let scroller: HTMLDivElement | undefined = $state();
  let scrollTop = $state(0);
  let viewH = $state(0);

  $effect(() => {
    void diff;
    scrollTop = 0;
    if (scroller) scroller.scrollTop = 0;
  });

  const start = $derived(Math.max(0, Math.floor(scrollTop / LINE_H) - OVERSCAN));
  const end = $derived(Math.min(lines.length, Math.ceil((scrollTop + (viewH || 800)) / LINE_H) + OVERSCAN));
  const visibleIndices = $derived(Array.from({ length: Math.max(0, end - start) }, (_, k) => start + k));

  function lineClass(line: string): string {
    if (line.startsWith("+++") || line.startsWith("---")) return "text-app-muted";
    if (line.startsWith("+")) return "bg-emerald-950/50 text-emerald-300";
    if (line.startsWith("-")) return "bg-red-950/50 text-red-300";
    if (line.startsWith("@@")) return "text-sky-400";
    if (line.startsWith("diff ") || line.startsWith("index ")) return "text-app-muted";
    return "text-app-text";
  }
</script>

<div
  class="min-h-0 flex-1 overflow-auto bg-app-bg font-mono text-[11px] leading-5"
  bind:this={scroller}
  bind:clientHeight={viewH}
  onscroll={(e) => (scrollTop = e.currentTarget.scrollTop)}
>
  {#if error}
    <div class="p-3 text-red-300">{error}</div>
  {:else if loading && lines.length === 0}
    <div class="p-3 text-app-muted">Loading diff...</div>
  {:else if lines.length === 0}
    <div class="p-3 text-app-muted">No textual changes to show</div>
  {:else}
    <div class="relative" style="height: {lines.length * LINE_H}px; min-width: max(100%, calc({maxCols}ch + 24px))">
      <div class="absolute inset-x-0" style="top: {start * LINE_H}px">
        {#each visibleIndices as i (i)}
          {@const line = lines[i]}
          <div class="h-5 px-3 whitespace-pre {lineClass(line)}">{line || " "}</div>
        {/each}
      </div>
    </div>
  {/if}
</div>
