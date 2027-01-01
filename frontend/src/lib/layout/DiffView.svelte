<script lang="ts" module>
  export type DiffRow = {
    kind: "add" | "del" | "same" | "hunk" | "note";
    text: string;
    old: number | null;
    new: number | null;
  };

  /**
   * Turns git's unified diff into numbered rows. The file header git prints
   * before the first hunk only repeats the path, so it is shown just when there
   * is nothing else (a mode change, a binary file).
   */
  export function parseDiff(text: string): DiffRow[] {
    if (!text) return [];
    const raw = text.replace(/\n$/, "").split("\n");
    const first = raw.findIndex((l) => l.startsWith("@@"));
    const note = (l: string): DiffRow => ({ kind: "note", text: l, old: null, new: null });
    if (first < 0) return raw.map(note);
    const rows: DiffRow[] = [];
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

  export function diffCounts(text: string): { added: number; removed: number } {
    let added = 0;
    let removed = 0;
    for (const row of parseDiff(text)) {
      if (row.kind === "add") added++;
      else if (row.kind === "del") removed++;
    }
    return { added, removed };
  }
</script>

<script lang="ts">
  import IconAlertCircle from "~icons/lucide/alert-circle";
  import IconFileCheck from "~icons/lucide/file-check";

  let {
    diff,
    error = "",
    loading = false,
  }: { diff: string; error?: string; loading?: boolean } = $props();

  const LINE_H = 20; // matches leading-5 (1.25rem = 20px)
  const OVERSCAN = 25;
  const SKELETON_ROWS = [0, 1, 2, 3, 4, 5];

  const lines = $derived(parseDiff(diff));
  const maxCols = $derived(
    lines.reduce((m, l) => Math.max(m, l.text.replace(/\t/g, "    ").length), 0),
  );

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

  const ROW_CLASS: Record<DiffRow["kind"], string> = {
    add: "bg-diff-add-bg text-app-text",
    del: "bg-diff-del-bg text-app-text",
    same: "text-app-text",
    hunk: "border-y border-app-border/70 bg-diff-hunk-bg text-diff-hunk-ink",
    note: "bg-diff-hunk-bg text-diff-hunk-ink",
  };
  const SIGN_CLASS: Partial<Record<DiffRow["kind"], string>> = {
    add: "text-diff-add-ink",
    del: "text-diff-del-ink",
  };
  const RAIL_CLASS: Partial<Record<DiffRow["kind"], string>> = {
    add: "bg-diff-add-ink",
    del: "bg-diff-del-ink",
  };
</script>

<div class="flex min-h-0 flex-1 flex-col bg-app-bg">
  {#if error}
    <div class="flex min-h-64 flex-1 flex-col items-center justify-center gap-3 p-6 text-center" role="alert">
      <span class="grid size-10 place-items-center rounded-xl border border-diff-del-ink/25 bg-diff-del-bg text-diff-del-ink">
        <IconAlertCircle class="size-5" />
      </span>
      <div>
        <div class="text-[13px] font-medium text-app-text">Could not load this diff</div>
        <div class="mx-auto mt-1 max-w-lg font-mono text-[11px] break-words text-app-muted">{error}</div>
      </div>
    </div>
  {:else if loading && lines.length === 0}
    <div class="flex flex-col gap-2 p-4" role="status" aria-label="Loading diff">
      <span class="sr-only">Loading diff...</span>
      {#each SKELETON_ROWS as i (i)}
        <div class="flex h-5 items-center gap-3" aria-hidden="true">
          <span class="h-2.5 w-10 shrink-0 animate-pulse rounded bg-app-hover"></span>
          <span class="h-2.5 animate-pulse rounded bg-app-hover" style="width: {28 + ((i * 17) % 44)}%"></span>
        </div>
      {/each}
    </div>
  {:else if lines.length === 0}
    <div class="flex min-h-64 flex-1 flex-col items-center justify-center gap-3 p-6 text-center">
      <span class="grid size-10 place-items-center rounded-xl border border-app-border bg-app-panel text-app-muted">
        <IconFileCheck class="size-5" />
      </span>
      <div>
        <div class="text-[13px] font-medium text-app-text">No text changes to display</div>
        <div class="mt-1 text-[11px] text-app-muted">This may be a binary file, rename, or metadata-only change.</div>
      </div>
    </div>
  {:else}
    <!-- Scrollable code region: focusable so keyboard users can scroll long diffs. -->
    <!-- svelte-ignore a11y_no_noninteractive_tabindex -->
    <div
      class="min-h-0 flex-1 overflow-auto bg-app-bg font-mono text-xs leading-5"
      bind:this={scroller}
      bind:clientHeight={viewH}
      onscroll={(e) => (scrollTop = e.currentTarget.scrollTop)}
      tabindex="0"
      role="region"
      aria-label="Diff content"
    >
      <div class="relative" style="height: {lines.length * LINE_H}px; min-width: max(100%, calc({maxCols}ch + 156px))">
        <div class="absolute inset-x-0" style="top: {start * LINE_H}px">
          {#each visibleIndices as i (i)}
            {@const line = lines[i]}
            <div class="flex h-5 whitespace-pre {ROW_CLASS[line.kind]}">
              {#if line.kind === "hunk" || line.kind === "note"}
                <span class="px-3 text-[11px]">{line.text || " "}</span>
              {:else}
                <span class="h-full w-0.5 shrink-0 {RAIL_CLASS[line.kind] ?? ''}" aria-hidden="true"></span>
                <span
                  class="h-full w-[52px] shrink-0 pr-2 text-right text-[11px] text-diff-lineno-ink tabular-nums select-none"
                  aria-hidden="true">{line.old ?? ""}</span
                >
                <span
                  class="h-full w-[52px] shrink-0 border-r border-app-border/60 pr-2 text-right text-[11px] text-diff-lineno-ink tabular-nums select-none"
                  aria-hidden="true">{line.new ?? ""}</span
                >
                <span
                  class="flex h-full w-6 shrink-0 items-center justify-center font-semibold {SIGN_CLASS[line.kind] ?? ''}"
                  aria-hidden="true">{line.text.slice(0, 1)}</span
                >
                <span class="shrink-0 pr-4 select-text">{line.text.slice(1)}</span>
              {/if}
            </div>
          {/each}
        </div>
      </div>
    </div>
  {/if}
</div>
