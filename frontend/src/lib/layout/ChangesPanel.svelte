<script lang="ts">
  import { GitService } from "../../../bindings/gitgummy";
  import type { WorkingStatus } from "../../../bindings/gitgummy/internal/git/models";
  import IconX from "~icons/lucide/x";

  let {
    repoPath,
    work,
    onClose,
    activeKey,
    onOpenFile,
    onCommitted,
  }: {
    repoPath: string;
    work: WorkingStatus | null;
    onClose: () => void;
    activeKey: string;
    onOpenFile: (path: string, untracked: boolean) => void;
    onCommitted: () => void | Promise<void>;
  } = $props();

  let summary = $state("");
  let description = $state("");
  let committing = $state(false);
  let commitError = $state("");

  async function commit() {
    if (!summary.trim() || committing) return;
    committing = true;
    commitError = "";
    try {
      await GitService.CommitAll(repoPath, summary, description);
      summary = "";
      description = "";
      await onCommitted();
    } catch (err) {
      commitError = err instanceof Error ? err.message : String(err);
    } finally {
      committing = false;
    }
  }

  function onSummaryKey(e: KeyboardEvent) {
    if (e.key === "Enter" && (e.metaKey || e.ctrlKey)) {
      e.preventDefault();
      void commit();
    }
  }

  type Entry = { path: string; code: string; untracked: boolean };

  // One row per file; staged and unstaged edits of a file are merged.
  const entries = $derived(
    (work?.files ?? []).map((f): Entry => {
      if (f.index === "?" && f.worktree === "?") return { path: f.path, code: "U", untracked: true };
      const code = f.index === "A" ? "A" : f.worktree !== " " ? f.worktree : f.index;
      return { path: f.path, code, untracked: false };
    }),
  );

  const codeColor: Record<string, string> = {
    M: "text-amber-400",
    A: "text-emerald-400",
    D: "text-red-400",
    R: "text-sky-400",
    C: "text-sky-400",
    U: "text-emerald-400",
  };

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

  {#if entries.length === 0}
    <div class="flex flex-1 items-center justify-center text-sm text-app-muted">Working tree clean</div>
  {:else}
    <div class="min-h-0 flex-1 overflow-y-auto py-1">
      {#each entries as e (e.path)}
        <button
          class="flex w-full items-center gap-2 px-3 py-1.5 text-left text-xs hover:bg-app-hover {activeKey === `wip:${e.path}`
            ? 'bg-app-accent/15'
            : ''}"
          title={e.path}
          onclick={() => onOpenFile(e.path, e.untracked)}
        >
          <span class="w-3 shrink-0 text-center font-mono font-semibold {codeColor[e.code] ?? 'text-app-muted'}">
            {e.code}
          </span>
          <span class="shrink-0 text-app-text">{baseName(e.path)}</span>
          <span class="min-w-0 truncate text-app-muted">{dirName(e.path)}</span>
        </button>
      {/each}
    </div>
  {/if}

  {#if entries.length > 0}
    <form
      class="shrink-0 space-y-2 border-t border-app-border p-3"
      onsubmit={(e) => {
        e.preventDefault();
        void commit();
      }}
    >
      <input
        class="w-full rounded border border-app-border bg-app-bg px-2 py-1.5 text-sm text-app-text outline-none placeholder:text-app-muted focus:border-app-accent"
        placeholder="Commit message"
        bind:value={summary}
        onkeydown={onSummaryKey}
        disabled={committing}
      />
      <textarea
        class="h-16 w-full resize-none rounded border border-app-border bg-app-bg px-2 py-1.5 text-xs text-app-text outline-none placeholder:text-app-muted focus:border-app-accent"
        placeholder="Description (optional)"
        bind:value={description}
        onkeydown={onSummaryKey}
        disabled={committing}
      ></textarea>
      {#if commitError}
        <div class="max-h-16 overflow-y-auto text-xs break-words text-red-300">{commitError}</div>
      {/if}
      <button
        type="submit"
        class="w-full rounded bg-app-accent px-3 py-1.5 text-sm font-medium text-white hover:brightness-110 disabled:opacity-50 disabled:hover:brightness-100"
        disabled={!summary.trim() || committing}
      >
        {committing ? "Committing..." : `Commit ${work?.total ?? 0} ${work?.total === 1 ? "file" : "files"}`}
      </button>
    </form>
  {/if}
</aside>
