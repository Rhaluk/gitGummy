<script lang="ts">
  import { GitService } from "../../../bindings/gitgummy";
  import type { FileChange, WorkingStatus } from "../../../bindings/gitgummy/internal/git/models";
  import IconX from "~icons/lucide/x";

  let {
    repoPath,
    work,
    onClose,
  }: { repoPath: string; work: WorkingStatus | null; onClose: () => void } = $props();

  type Group = "staged" | "unstaged" | "untracked";
  type Entry = { key: string; group: Group; file: FileChange; code: string };

  const files = $derived(work?.files ?? []);

  const entries = $derived.by(() => {
    const out: Entry[] = [];
    for (const f of files) {
      if (f.index === "?" && f.worktree === "?") {
        out.push({ key: `untracked:${f.path}`, group: "untracked", file: f, code: "U" });
        continue;
      }
      if (f.index !== " ") out.push({ key: `staged:${f.path}`, group: "staged", file: f, code: f.index });
      if (f.worktree !== " ") out.push({ key: `unstaged:${f.path}`, group: "unstaged", file: f, code: f.worktree });
    }
    return out;
  });

  const groups = $derived(
    (
      [
        { id: "staged", title: "Staged" },
        { id: "unstaged", title: "Changes" },
        { id: "untracked", title: "Untracked" },
      ] as { id: Group; title: string }[]
    )
      .map((g) => ({ ...g, items: entries.filter((e) => e.group === g.id) }))
      .filter((g) => g.items.length > 0),
  );

  let selectedKey = $state("");
  let diff = $state("");
  let diffError = $state("");
  let loadingDiff = $state(false);
  let seq = 0;

  const selected = $derived(entries.find((e) => e.key === selectedKey));

  // Keep a valid selection: pick the first entry, or drop one that disappeared.
  $effect(() => {
    if (!entries.some((e) => e.key === selectedKey)) selectedKey = entries[0]?.key ?? "";
  });

  // Reload the diff when the selection or the underlying status changes.
  $effect(() => {
    const e = selected;
    void work;
    const path = repoPath;
    if (!e) {
      diff = "";
      diffError = "";
      return;
    }
    const mySeq = ++seq;
    loadingDiff = true;
    GitService.GetFileDiff(path, e.file.path, e.group === "staged", e.group === "untracked")
      .then((out) => {
        if (mySeq !== seq) return;
        diff = out;
        diffError = "";
      })
      .catch((err) => {
        if (mySeq !== seq) return;
        diff = "";
        diffError = err instanceof Error ? err.message : String(err);
      })
      .finally(() => {
        if (mySeq === seq) loadingDiff = false;
      });
  });

  const codeColor: Record<string, string> = {
    M: "text-amber-400",
    A: "text-emerald-400",
    D: "text-red-400",
    R: "text-sky-400",
    C: "text-sky-400",
    U: "text-emerald-400",
  };

  function lineClass(line: string): string {
    if (line.startsWith("+++") || line.startsWith("---")) return "text-app-muted";
    if (line.startsWith("+")) return "bg-emerald-950/50 text-emerald-300";
    if (line.startsWith("-")) return "bg-red-950/50 text-red-300";
    if (line.startsWith("@@")) return "text-sky-400";
    if (line.startsWith("diff ") || line.startsWith("index ")) return "text-app-muted";
    return "text-app-text";
  }

  const diffLines = $derived(diff ? diff.replace(/\n$/, "").split("\n") : []);
  const baseName = (p: string) => p.slice(p.lastIndexOf("/") + 1);
  const dirName = (p: string) => (p.includes("/") ? p.slice(0, p.lastIndexOf("/")) : "");
</script>

<aside class="flex w-[min(28rem,34vw)] min-w-72 shrink-0 flex-col border-l border-app-border bg-app-panel">
  <div class="flex h-8 shrink-0 items-center justify-between border-b border-app-border px-3">
    <span class="font-mono text-[11px] tracking-wide text-app-muted">
      CHANGES{work?.total ? ` · ${work.total}` : ""}
    </span>
    <button class="rounded p-1 text-app-muted hover:bg-app-hover hover:text-app-text" title="Close" onclick={onClose}>
      <IconX class="size-3.5" />
    </button>
  </div>

  {#if groups.length === 0}
    <div class="flex flex-1 items-center justify-center text-sm text-app-muted">Working tree clean</div>
  {:else}
    <div class="max-h-[40%] shrink-0 overflow-y-auto border-b border-app-border py-1">
      {#each groups as g (g.id)}
        <div class="px-3 pt-1.5 pb-0.5 text-[11px] font-medium tracking-wide text-app-muted uppercase">
          {g.title} ({g.items.length})
        </div>
        {#each g.items as e (e.key)}
          <button
            class="flex w-full items-center gap-2 px-3 py-1 text-left text-xs hover:bg-app-hover {selectedKey === e.key
              ? 'bg-app-accent/15'
              : ''}"
            title={e.file.path}
            onclick={() => (selectedKey = e.key)}
          >
            <span class="w-3 shrink-0 text-center font-mono font-semibold {codeColor[e.code] ?? 'text-app-muted'}">
              {e.code}
            </span>
            <span class="shrink-0 text-app-text">{baseName(e.file.path)}</span>
            <span class="min-w-0 truncate text-app-muted">{dirName(e.file.path)}</span>
          </button>
        {/each}
      {/each}
    </div>

    <div class="min-h-0 flex-1 overflow-auto bg-app-bg font-mono text-[11px] leading-5">
      {#if diffError}
        <div class="p-3 text-red-300">{diffError}</div>
      {:else if loadingDiff && diffLines.length === 0}
        <div class="p-3 text-app-muted">Loading diff...</div>
      {:else if diffLines.length === 0}
        <div class="p-3 text-app-muted">No textual changes to show</div>
      {:else}
        <div class="min-w-max">
          {#each diffLines as line, i (i)}
            <div class="px-3 whitespace-pre {lineClass(line)}">{line || " "}</div>
          {/each}
        </div>
      {/if}
    </div>
  {/if}
</aside>
