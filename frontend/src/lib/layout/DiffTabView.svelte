<script lang="ts" module>
  export type DiffSource =
    | { kind: "wip"; path: string; area: "staged" | "unstaged" | "untracked" }
    | { kind: "commit"; path: string; hash: string }
    | { kind: "stash"; path: string; hash: string; untracked: boolean };

  /** Identity of a diff tab: opening the same source again focuses its tab. */
  export function diffKey(s: DiffSource): string {
    if (s.kind === "wip") return `wip:${s.area}:${s.path}`;
    if (s.kind === "commit") return `commit:${s.hash}:${s.path}`;
    return `stash:${s.hash}:${s.untracked ? "u" : "t"}:${s.path}`;
  }
</script>

<script lang="ts">
  import { GitService } from "../../../bindings/gitgummy";
  import type { WorkingStatus } from "../../../bindings/gitgummy/internal/git/models";
  import DiffView from "./DiffView.svelte";

  let { repoPath, source, work }: { repoPath: string; source: DiffSource; work: WorkingStatus | null } = $props();

  let diff = $state("");
  let error = $state("");
  let loading = $state(false);
  let seq = 0;

  // A working-tree diff goes stale when the status changes, so it also depends on `work`.
  $effect(() => {
    const src = source;
    const path = repoPath;
    if (src.kind === "wip") void work;
    const mySeq = ++seq;
    loading = true;
    const req =
      src.kind === "wip"
        ? GitService.GetFileDiff(path, src.path, src.area)
        : src.kind === "stash"
          ? GitService.GetStashFileDiff(path, src.hash, src.path, src.untracked)
          : GitService.GetCommitFileDiff(path, src.hash, src.path);
    req
      .then((out) => {
        if (mySeq !== seq) return;
        diff = out;
        error = "";
      })
      .catch((err) => {
        if (mySeq !== seq) return;
        diff = "";
        error = err instanceof Error ? err.message : String(err);
      })
      .finally(() => {
        if (mySeq === seq) loading = false;
      });
  });
</script>

<div class="flex min-h-0 flex-1 flex-col">
  <div class="flex h-8 shrink-0 items-center gap-2 border-b border-app-border px-3 text-xs">
    <span class="truncate font-mono text-app-text" title={source.path}>{source.path}</span>
    <span class="shrink-0 text-app-muted">
      {source.kind === "wip"
        ? { staged: "staged changes", unstaged: "unstaged changes", untracked: "new file, untracked" }[source.area]
        : source.kind === "stash"
          ? `stash ${source.hash.slice(0, 7)}`
          : `commit ${source.hash.slice(0, 7)}`}
    </span>
  </div>
  <DiffView {diff} {error} {loading} />
</div>
