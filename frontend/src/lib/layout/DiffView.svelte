<script lang="ts">
  let {
    diff,
    error = "",
    loading = false,
  }: { diff: string; error?: string; loading?: boolean } = $props();

  const LINE_H = 20; // matches leading-5 (1.25rem = 20px)
  const OVERSCAN = 25;

  type Row = { kind: "add" | "del" | "same" | "hunk" | "note"; text: string; old: number | null; new: number | null };

  /**
   * Turns git's unified diff into numbered rows. The file header git prints
   * before the first hunk only repeats the path, so it is shown just when there
   * is nothing else (a mode change, a binary file).
   */
  function parseDiff(text: string): Row[] {
    if (!text) return [];
    const raw = text.replace(/\n$/, "").split("\n");
    const first = raw.findIndex((l) => l.startsWith("@@"));
    const note = (l: string): Row => ({ kind: "note", text: l, old: null, new: null });
    if (first < 0) return raw.map(note);
    const rows: Row[] = [];
    // A combined diff (@@@) has one column per parent and no single old line number.
    const combined = raw[first].startsWith("@@@");
    let o = 0;
    let n = 0;
    for (const line of raw.slice(first)) {
      const hunk = /^@@ -(\d+)(?:,\d+)? \+(\d+)(?:,\d+)? @@/.exec(line);
      if (hunk || line.startsWith("@@@")) {
        o = Number(hunk?.[1] ?? 0);
        n = Number(hunk?.[2] ?? 0);
        rows.push({ kind: "hunk", text: line, old: null, new: null });
      } else if (combined) {
        const marks = line.slice(0, 2);
        const kind = marks.includes("+") ? "add" : marks.includes("-") ? "del" : "same";
        rows.push({ kind, text: line, old: null, new: null });
      } else if (line.startsWith("+")) rows.push({ kind: "add", text: line, old: null, new: n++ });
      else if (line.startsWith("-")) rows.push({ kind: "del", text: line, old: o++, new: null });
      else if (line.startsWith(" ")) rows.push({ kind: "same", text: line, old: o++, new: n++ });
      else rows.push(note(line));
    }
    return rows;
  }

  const lines = $derived(parseDiff(diff));
  const added = $derived(lines.filter((l) => l.kind === "add").length);
  const removed = $derived(lines.filter((l) => l.kind === "del").length);
  const maxCols = $derived(lines.reduce((m, l) => Math.max(m, l.text.length), 0));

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

  const ROW_CLASS: Record<Row["kind"], string> = {
    add: "bg-emerald-400/12 text-app-text",
    del: "bg-red-400/12 text-app-text",
    same: "text-app-text/85",
    hunk: "bg-app-panel text-app-muted",
    note: "text-app-muted",
  };
  const MARK_CLASS: Partial<Record<Row["kind"], string>> = { add: "text-emerald-400", del: "text-red-400" };
</script>

{#if added || removed}
  <div class="flex h-7 shrink-0 items-center gap-3 border-b border-app-border px-3 text-xs tabular-nums">
    <span class="text-emerald-400">{added.toLocaleString()} added</span>
    <span class="text-red-400">{removed.toLocaleString()} removed</span>
  </div>
{/if}
<div
  class="min-h-0 flex-1 overflow-auto bg-app-bg font-mono text-xs leading-5"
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
    <div class="relative" style="height: {lines.length * LINE_H}px; min-width: max(100%, calc({maxCols}ch + 112px))">
      <div class="absolute inset-x-0" style="top: {start * LINE_H}px">
        {#each visibleIndices as i (i)}
          {@const line = lines[i]}
          <div class="flex h-5 whitespace-pre {ROW_CLASS[line.kind]}">
            {#if line.kind === "hunk" || line.kind === "note"}
              <span class="px-3">{line.text || " "}</span>
            {:else}
              <span class="w-11 shrink-0 pr-2 text-right text-app-muted/60 select-none" aria-hidden="true">{line.old ?? ""}</span>
              <span class="w-11 shrink-0 pr-2 text-right text-app-muted/60 select-none" aria-hidden="true">{line.new ?? ""}</span>
              <span class="shrink-0 select-text"><span class={MARK_CLASS[line.kind] ?? ""}>{line.text.slice(0, 1)}</span>{line.text.slice(1)}</span>
            {/if}
          </div>
        {/each}
      </div>
    </div>
  {/if}
</div>
