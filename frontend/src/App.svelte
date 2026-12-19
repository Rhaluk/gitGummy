<script lang="ts">
  import { GitService } from "../bindings/gitgummy";
  import type { Commit } from "../bindings/gitgummy/internal/git/models";

  let repoPath = $state("");
  let commits = $state<Commit[]>([]);
  let loading = $state(false);
  let errorMsg = $state("");

  async function loadHistory(targetPath: string = repoPath) {
    const trimmed = targetPath.trim();
    if (!trimmed) return;

    loading = true;
    errorMsg = "";
    try {
      const res = await GitService.GetCommitHistory(trimmed, 0);
      commits = res ?? [];
    } catch (err) {
      commits = [];
      errorMsg = err instanceof Error ? err.message : String(err);
    } finally {
      loading = false;
    }
  }

  async function pickFolder() {
    try {
      const selected = await GitService.SelectDirectory();
      if (selected) {
        repoPath = selected;
        await loadHistory(selected);
      }
    } catch (err) {
      errorMsg = err instanceof Error ? err.message : String(err);
    }
  }
</script>

<main class="flex h-full w-full flex-col bg-neutral-950 p-4 pt-12 text-neutral-200">
  <form
    class="mb-4 flex gap-2"
    onsubmit={(e) => {
      e.preventDefault();
      loadHistory();
    }}
  >
    <input
      type="text"
      bind:value={repoPath}
      placeholder="/path/to/git/repo"
      class="flex-1 rounded border border-neutral-800 bg-neutral-900 px-3 py-1.5 font-mono text-sm text-neutral-100 outline-none focus:border-neutral-600"
    />
    <button
      type="button"
      onclick={pickFolder}
      class="rounded border border-neutral-800 bg-neutral-900 px-3 py-1.5 text-sm hover:bg-neutral-800"
    >
      Klasör Seç
    </button>
    <button
      type="submit"
      disabled={loading || !repoPath.trim()}
      class="rounded bg-neutral-200 px-3 py-1.5 text-sm font-medium text-neutral-950 hover:bg-white disabled:opacity-50"
    >
      {loading ? "Yükleniyor..." : "Geçmişi Getir"}
    </button>
  </form>

  {#if errorMsg}
    <div class="mb-3 rounded border border-red-900 bg-red-950/50 px-3 py-2 text-sm text-red-300">
      {errorMsg}
    </div>
  {/if}

  <div class="flex-1 overflow-y-auto border-t border-neutral-900">
    {#each commits as commit (commit.hash)}
      <div class="flex items-baseline gap-3 border-b border-neutral-900 py-2 text-sm">
        <code class="shrink-0 font-mono text-xs text-amber-400">{commit.shortHash}</code>
        <span class="min-w-0 flex-1 truncate">{commit.subject}</span>
        <span class="shrink-0 text-xs text-neutral-400">{commit.authorName}</span>
        <span class="shrink-0 font-mono text-xs text-neutral-500">
          {new Date(commit.authorDate).toLocaleString()}
        </span>
      </div>
    {:else}
      {#if !loading && !errorMsg}
        <p class="py-4 text-sm text-neutral-500">Commit geçmişini görmek için bir klasör yolu girin veya seçin.</p>
      {/if}
    {/each}
  </div>
</main>
