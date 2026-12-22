<script lang="ts">
  let {
    diff,
    error = "",
    loading = false,
  }: { diff: string; error?: string; loading?: boolean } = $props();

  const lines = $derived(diff ? diff.replace(/\n$/, "").split("\n") : []);

  function lineClass(line: string): string {
    if (line.startsWith("+++") || line.startsWith("---")) return "text-app-muted";
    if (line.startsWith("+")) return "bg-emerald-950/50 text-emerald-300";
    if (line.startsWith("-")) return "bg-red-950/50 text-red-300";
    if (line.startsWith("@@")) return "text-sky-400";
    if (line.startsWith("diff ") || line.startsWith("index ")) return "text-app-muted";
    return "text-app-text";
  }
</script>

<div class="min-h-0 flex-1 overflow-auto bg-app-bg font-mono text-[11px] leading-5">
  {#if error}
    <div class="p-3 text-red-300">{error}</div>
  {:else if loading && lines.length === 0}
    <div class="p-3 text-app-muted">Loading diff...</div>
  {:else if lines.length === 0}
    <div class="p-3 text-app-muted">No textual changes to show</div>
  {:else}
    <div class="min-w-max">
      {#each lines as line, i (i)}
        <div class="px-3 whitespace-pre {lineClass(line)}">{line || " "}</div>
      {/each}
    </div>
  {/if}
</div>
