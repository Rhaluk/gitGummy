<script lang="ts">
  import { GitService } from "../../../bindings/gitgummy";
  import type { Commit, CommitFile } from "../../../bindings/gitgummy/internal/git/models";
  import { relativeTime } from "../format";
  import IconX from "~icons/lucide/x";

  let { repoPath, commit, activeKey, onOpenFile, onClose }: {
    repoPath: string;
    commit: Commit;
    activeKey: string;
    onOpenFile: (path: string) => void;
    onClose: () => void;
  } = $props();

  let files = $state<CommitFile[]>([]);
  let filesError = $state("");
  let filesSeq = 0;

  const body = $derived(commit.message.startsWith(commit.subject) ? commit.message.slice(commit.subject.length).trim() : "");

  $effect(() => {
    const path = repoPath;
    const hash = commit.hash;
    const seq = ++filesSeq;
    files = [];
    filesError = "";
    GitService.GetCommitFiles(path, hash)
      .then((list) => {
        if (seq !== filesSeq) return;
        files = list ?? [];
      })
      .catch((err) => {
        if (seq === filesSeq) filesError = err instanceof Error ? err.message : String(err);
      });
  });

  const codeColor: Record<string, string> = {
    M: "text-amber-400",
    A: "text-emerald-400",
    D: "text-red-400",
    R: "text-sky-400",
    C: "text-sky-400",
  };
  const baseName = (p: string) => p.slice(p.lastIndexOf("/") + 1);
  const dirName = (p: string) => (p.includes("/") ? p.slice(0, p.lastIndexOf("/")) : "");
</script>

<aside class="flex w-[min(28rem,34vw)] min-w-72 shrink-0 flex-col border-l border-app-border bg-app-panel">
  <div class="flex h-8 shrink-0 items-center justify-between border-b border-app-border px-3">
    <span class="font-mono text-[11px] tracking-wide text-app-muted">COMMIT · {commit.shortHash}</span>
    <button class="rounded p-1 text-app-muted hover:bg-app-hover hover:text-app-text" title="Close" onclick={onClose}>
      <IconX class="size-3.5" />
    </button>
  </div>

  <div class="max-h-32 shrink-0 overflow-y-auto border-b border-app-border px-3 py-2">
    <div class="text-sm font-medium break-words text-app-text">{commit.subject}</div>
    {#if body}
      <div class="mt-1 text-xs break-words whitespace-pre-wrap text-app-muted">{body}</div>
    {/if}
    <div class="mt-1 text-xs text-app-muted">{commit.authorName} · {relativeTime(commit.authorDate)}</div>
  </div>

  {#if filesError}
    <div class="p-3 text-sm text-red-300">{filesError}</div>
  {:else}
    <div class="min-h-0 flex-1 overflow-y-auto py-1">
      <div class="px-3 pt-1 pb-0.5 text-[11px] font-medium tracking-wide text-app-muted uppercase">
        Files ({files.length})
      </div>
      {#each files as f (f.path)}
        <button
          class="flex w-full items-center gap-2 px-3 py-1 text-left text-xs hover:bg-app-hover {activeKey === `commit:${commit.hash}:${f.path}`
            ? 'bg-app-accent/15'
            : ''}"
          title={f.oldPath ? `${f.oldPath} → ${f.path}` : f.path}
          onclick={() => onOpenFile(f.path)}
        >
          <span class="w-3 shrink-0 text-center font-mono font-semibold {codeColor[f.status] ?? 'text-app-muted'}">
            {f.status}
          </span>
          <span class="shrink-0 text-app-text">{baseName(f.path)}</span>
          <span class="min-w-0 truncate text-app-muted">{dirName(f.path)}</span>
        </button>
      {/each}
    </div>
  {/if}
</aside>
