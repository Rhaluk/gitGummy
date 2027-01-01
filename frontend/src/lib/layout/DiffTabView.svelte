<script lang="ts" module>
  export type DiffSource =
    | { kind: "wip"; path: string; area: "staged" | "unstaged" | "untracked"; status?: string }
    | { kind: "commit"; path: string; hash: string; status?: string }
    | { kind: "stash"; path: string; hash: string; untracked: boolean; status?: string };

  /** Identity of a diff tab: opening the same source again focuses its tab. */
  export function diffKey(s: DiffSource): string {
    if (s.kind === "wip") return `wip:${s.area}:${s.path}`;
    if (s.kind === "commit") return `commit:${s.hash}:${s.path}`;
    return `stash:${s.hash}:${s.untracked ? "u" : "t"}:${s.path}`;
  }

  export function diffSourceStatus(s: DiffSource): string {
    if (s.status) return s.status;
    if (s.kind === "wip" && s.area === "untracked") return "U";
    if (s.kind === "stash" && s.untracked) return "U";
    return "";
  }

  export function diffSourceShortLabel(s: DiffSource): string {
    if (s.kind === "wip") return s.area === "staged" ? "staged" : s.area === "unstaged" ? "unstaged" : "new";
    if (s.kind === "stash") return `stash ${s.hash.slice(0, 7)}`;
    return s.hash.slice(0, 7);
  }
</script>

<script lang="ts">
  import { GitService } from "../../../bindings/gitgummy";
  import type { WorkingStatus } from "../../../bindings/gitgummy/internal/git/models";
  import DiffView, { diffCounts } from "./DiffView.svelte";
  import FileKindIcon from "./FileKindIcon.svelte";
  import FileStatusBadge, { statusLabel } from "./FileStatusBadge.svelte";
  import IconArchive from "~icons/lucide/archive";
  import IconGitCommitHorizontal from "~icons/lucide/git-commit-horizontal";
  import IconLoaderCircle from "~icons/lucide/loader-circle";
  import IconMinus from "~icons/lucide/minus";
  import IconPencilLine from "~icons/lucide/pencil-line";
  import IconPlus from "~icons/lucide/plus";

  let { repoPath, source, work }: { repoPath: string; source: DiffSource; work: WorkingStatus | null } = $props();

  let diff = $state("");
  let error = $state("");
  let loading = $state(true);
  let seq = 0;

  const baseName = $derived(source.path.slice(source.path.lastIndexOf("/") + 1));
  const dirName = $derived(source.path.includes("/") ? source.path.slice(0, source.path.lastIndexOf("/")) : "");
  const status = $derived(diffSourceStatus(source));
  const counts = $derived(diffCounts(diff));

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
  <div
    class="flex min-h-12 shrink-0 flex-wrap items-center gap-x-3 gap-y-2 border-b border-app-border bg-app-panel px-3 py-2"
  >
    <div class="flex min-w-0 flex-1 basis-60 items-center gap-2.5">
      <span class="grid size-8 shrink-0 place-items-center rounded-lg border border-app-border bg-app-bg shadow-sm">
        <FileKindIcon path={source.path} class="size-4 text-app-accent" />
      </span>
      <div class="min-w-0 flex-1">
        <div class="flex min-w-0 items-center gap-1 text-xs" title={source.path}>
          {#if dirName}
            <span class="min-w-0 truncate font-mono text-[11px] text-app-muted">{dirName}/</span>
          {/if}
          <span class="max-w-[70%] shrink-0 truncate font-mono text-xs font-semibold text-app-text">{baseName}</span>
        </div>
        <div class="mt-1 flex flex-wrap items-center gap-x-2 gap-y-1">
          <span
            class="inline-flex h-5 items-center gap-1.5 rounded-md border border-app-border/80 bg-app-bg px-1.5 text-[10.5px] font-medium text-app-muted"
          >
            {#if source.kind === "wip"}
              <IconPencilLine class="size-3 shrink-0 text-amber-400" />
              <span>
                {source.area === "staged"
                  ? "Staged changes"
                  : source.area === "unstaged"
                    ? "Unstaged changes"
                    : "Untracked file"}
              </span>
            {:else if source.kind === "stash"}
              <IconArchive class="size-3 shrink-0 text-purple-400" />
              <span>Stash</span>
              <span class="font-mono tabular-nums">{source.hash.slice(0, 7)}</span>
              {#if source.untracked}
                <span class="rounded bg-app-hover px-1 text-[9.5px] uppercase">untracked</span>
              {/if}
            {:else}
              <IconGitCommitHorizontal class="size-3 shrink-0 text-app-accent" />
              <span>Commit</span>
              <span class="font-mono tabular-nums">{source.hash.slice(0, 7)}</span>
            {/if}
          </span>
          {#if status}
            <span class="inline-flex items-center gap-1.5 text-[11px] text-app-muted">
              <FileStatusBadge {status} />
              {statusLabel(status)}
            </span>
          {/if}
          {#if loading && diff}
            <span class="inline-flex items-center gap-1 text-[10.5px] text-app-muted">
              <IconLoaderCircle class="size-3 animate-spin" />
              Refreshing
            </span>
          {/if}
        </div>
      </div>
    </div>
    <div class="flex shrink-0 items-center gap-1.5">
      {#if counts.added > 0}
        <span
          class="inline-flex h-6 items-center gap-1 rounded-md border border-diff-add-ink/25 bg-diff-add-bg px-2 text-[11px] font-medium text-diff-add-ink tabular-nums"
          title={`${counts.added.toLocaleString()} added lines`}
          aria-label={`${counts.added.toLocaleString()} added lines`}
        >
          <IconPlus class="size-3" />
          {counts.added.toLocaleString()}
        </span>
      {/if}
      {#if counts.removed > 0}
        <span
          class="inline-flex h-6 items-center gap-1 rounded-md border border-diff-del-ink/25 bg-diff-del-bg px-2 text-[11px] font-medium text-diff-del-ink tabular-nums"
          title={`${counts.removed.toLocaleString()} removed lines`}
          aria-label={`${counts.removed.toLocaleString()} removed lines`}
        >
          <IconMinus class="size-3" />
          {counts.removed.toLocaleString()}
        </span>
      {/if}
    </div>
  </div>
  <DiffView {diff} {error} {loading} />
</div>
