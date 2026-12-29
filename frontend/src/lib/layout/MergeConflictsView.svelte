<script lang="ts">
  import { SvelteMap } from "svelte/reactivity";
  import { GitService } from "../../../bindings/gitgummy";
  import type { ConflictFile, ConflictFileDetail, ConflictState } from "../../../bindings/gitgummy/internal/git/models";
  import { folderName, relativeTime } from "../format";
  import DiffView from "./DiffView.svelte";
  import IconAlertTriangle from "~icons/lucide/alert-triangle";
  import IconBox from "~icons/lucide/box";
  import IconCheck from "~icons/lucide/check";
  import IconChevronLeft from "~icons/lucide/chevron-left";
  import IconChevronRight from "~icons/lucide/chevron-right";
  import IconCommit from "~icons/lucide/git-commit-horizontal";
  import IconFileText from "~icons/lucide/file-text";
  import IconGitMerge from "~icons/lucide/git-merge";
  import IconImage from "~icons/lucide/image";
  import IconRotateCcw from "~icons/lucide/rotate-ccw";
  import IconSave from "~icons/lucide/save";
  import IconTrash2 from "~icons/lucide/trash-2";

  let {
    repoPath,
    initialPath = "",
    focusSeq = 0,
    pushRemote = "",
    onClose,
    onRefresh,
    onWorkChanged,
    onActivity,
  }: {
    repoPath: string;
    /** File to pre-select once the conflict state loads or when requested from ChangesPanel. */
    initialPath?: string;
    /** Incremented each time the caller explicitly asks to focus initialPath. */
    focusSeq?: number;
    /** Remote for "Complete Merge & Push"; empty string hides that button. */
    pushRemote?: string;
    /** Close the conflicts view (called after a successful Complete Merge or Abort Merge). */
    onClose: () => void;
    /** Reload the repository graph + working status; call after complete/abort. */
    onRefresh: () => Promise<void>;
    /** Reload working tree status counts after resolving an individual file. */
    onWorkChanged?: () => void | Promise<void>;
    /** Report an activity entry: (level, title, detail?) where level is "success" | "error" | "info". */
    onActivity?: (level: "success" | "error" | "info", title: string, detail?: string) => void;
  } = $props();

  type ResolvedEntry = { label: string; file: ConflictFile | null };
  type ConflictBlock = {
    startLine: number;
    endLine: number;
    oursLines: string[];
    theirsLines: string[];
    oursLabel: string;
    theirsLabel: string;
  };

  const LINE_H = 20; // matches leading-5 in the editor
  const errMessage = (err: unknown): string => (err instanceof Error ? err.message : String(err));

  // ---------- state ----------
  let conflictState = $state<ConflictState | null>(null);
  let loadingState = $state(true);
  let actionError = $state("");
  let selectedPath = $state<string | null>(null);
  const resolved = new SvelteMap<string, ResolvedEntry>();

  let detail = $state<ConflictFileDetail | null>(null);
  let detailLoading = $state(false);
  let detailError = $state("");
  let editorContent = $state("");
  let viewMode = $state<"edit" | "diff">("edit");
  let blockIndex = $state(0);
  let confirmSave = $state(false);
  let saving = $state(false);
  let resolving = $state<string | null>(null);
  let editorEl: HTMLTextAreaElement | undefined = $state();

  let mergeMessage = $state("");
  let mergeMsgDirty = $state(false);
  let completing = $state(false);
  let aborting = $state(false);
  let abortConfirm = $state(false);
  let abortTimer: ReturnType<typeof setTimeout> | undefined = undefined;

  // Tokens guard against stale async responses when repoPath or the selection changes.
  let repoToken = 0;
  let detailToken = 0;

  // ---------- helpers ----------
  function formatBytes(n: number): string {
    if (n < 1024) return `${n} B`;
    const kb = n / 1024;
    if (kb < 1024) return `${Math.round(kb)} KB`;
    const mb = kb / 1024;
    if (mb < 1024) return `${mb.toFixed(2)} MB`;
    return `${(mb / 1024).toFixed(2)} GB`;
  }

  function sizeCompare(mine: number, theirs: number, otherLabel: string): { text: string; cls: string } {
    const delta = mine - theirs;
    if (delta === 0) return { text: "Same size", cls: "text-app-muted" };
    const abs = formatBytes(Math.abs(delta));
    return delta > 0
      ? { text: `+${abs} larger than ${otherLabel}`, cls: "text-emerald-400" }
      : { text: `-${abs} smaller than ${otherLabel}`, cls: "text-red-400" };
  }

  function dirName(p: string): string {
    const i = p.lastIndexOf("/");
    return i >= 0 ? p.slice(0, i) : "";
  }

  const CODE_LABELS: Record<string, string> = {
    UU: "Modified",
    AA: "Added by both",
    DD: "Deleted by both",
    AU: "Added locally",
    UA: "Added remotely",
    DU: "Deleted locally",
    UD: "Deleted remotely",
  };
  const DELETE_CODES = new Set(["DD", "DU", "UD"]);
  const CATEGORY_LABELS: Record<string, string> = {
    "3d": "3D / Scene",
    image: "Image",
    design: "Design",
    audio_video: "Audio / Video",
    engine: "Engine Asset",
    binary: "Binary",
  };

  /** Parse conflict blocks from editor content; unbalanced markers stop at EOF without crashing. */
  function parseBlocks(content: string): ConflictBlock[] {
    const lines = content.split("\n");
    const blocks: ConflictBlock[] = [];
    let i = 0;
    while (i < lines.length) {
      if (lines[i].startsWith("<<<<<<<")) {
        const startLine = i;
        const oursLabel = lines[i].slice(7).trim();
        const oursLines: string[] = [];
        const theirsLines: string[] = [];
        let theirsLabel = "";
        let endLine = lines.length - 1;
        i++;
        let inBase = false;
        while (i < lines.length && !lines[i].startsWith("=======")) {
          if (lines[i].startsWith("|||||||")) {
            inBase = true;
          } else if (!inBase) {
            oursLines.push(lines[i]);
          }
          i++;
        }
        if (i < lines.length) {
          i++; // skip the separator line
          let closed = false;
          while (i < lines.length) {
            if (lines[i].startsWith(">>>>>>>")) {
              theirsLabel = lines[i].slice(7).trim();
              endLine = i;
              closed = true;
              i++;
              break;
            }
            theirsLines.push(lines[i]);
            i++;
          }
          if (!closed) endLine = lines.length - 1; // unbalanced: stop at EOF
        }
        blocks.push({ startLine, endLine, oursLines, theirsLines, oursLabel, theirsLabel });
      } else {
        i++;
      }
    }
    return blocks;
  }

  function hasConflictMarkerLines(text: string): boolean {
    return text
      .split("\n")
      .some(
        (l) =>
          l.startsWith("<<<<<<<") ||
          l.startsWith("|||||||") ||
          l === "=======" ||
          l.startsWith("======= ") ||
          l.startsWith(">>>>>>>"),
      );
  }

  // ---------- derived ----------
  const unresolvedFiles = $derived((conflictState?.files ?? []).filter((f) => !resolved.has(f.path)));
  const resolvedEntries = $derived(Array.from(resolved, ([path, entry]) => ({ path, ...entry })));
  const selectedResolved = $derived(selectedPath ? resolved.get(selectedPath) ?? null : null);
  const blocks = $derived.by(() =>
    detail && !detail.file.isBinary && !detail.tooLargeText ? parseBlocks(editorContent) : [],
  );
  const safeBlockIndex = $derived(Math.max(0, Math.min(blockIndex, Math.max(0, blocks.length - 1))));
  const dirty = $derived(
    !!detail && !detail.file.isBinary && !detail.tooLargeText && editorContent !== detail.worktreeContent,
  );
  const markerCount = $derived(
    editorContent
      .split("\n")
      .filter((l) => l.startsWith("<<<<<<<"))
      .length,
  );
  const hasAnyMarkers = $derived(hasConflictMarkerLines(editorContent));
  const operation = $derived(conflictState?.operation ?? "");
  const canComplete = $derived(
    !loadingState &&
      (operation === "merge" || operation === "rebase" || operation === "cherry-pick") &&
      unresolvedFiles.length === 0,
  );
  const summary = $derived.by(() => {
    const s = conflictState;
    if (!s) return loadingState ? "Loading..." : "Resolving conflicts";
    switch (s.operation) {
      case "merge":
        return `Merging ${s.theirsLabel} into ${s.oursLabel}`;
      case "rebase":
        return `Rebasing — resolving onto ${s.oursLabel}`;
      case "cherry-pick":
        return `Cherry-picking ${s.theirsLabel}`;
      case "unmerged":
        return "Resolving stash conflicts";
      default:
        return "Resolving conflicts";
    }
  });

  // ---------- actions ----------
  function selectFile(path: string | null) {
    selectedPath = path;
    detailToken++;
    detail = null;
    detailError = "";
    detailLoading = false;
    editorContent = "";
    viewMode = "edit";
    blockIndex = 0;
    confirmSave = false;
    if (!path || resolved.has(path)) return; // resolved files need no detail fetch
    void loadDetail(path);
  }

  async function loadDetail(path: string) {
    const token = ++detailToken;
    const p = repoPath;
    detailLoading = true;
    detailError = "";
    try {
      const d = await GitService.GetConflictFileDetail(p, path);
      if (token !== detailToken || p !== repoPath) return;
      detail = d;
      if (!d.file.isBinary && !d.tooLargeText) editorContent = d.worktreeContent;
    } catch (err) {
      if (token !== detailToken || p !== repoPath) return;
      detailError = errMessage(err);
    } finally {
      if (token === detailToken && p === repoPath) detailLoading = false;
    }
  }

  function markResolved(path: string, label: string) {
    const file = conflictState?.files?.find((f) => f.path === path) ?? detail?.file ?? null;
    resolved.set(path, { label, file });
  }

  /** Re-fetch the conflict state after a resolution so counts stay accurate, then select the next file. */
  async function afterResolve(resolvedPath: string) {
    void resolvedPath;
    void onWorkChanged?.();
    const token = ++repoToken;
    try {
      const s = await GitService.GetConflictState(repoPath);
      if (token !== repoToken) return;
      for (const f of s.files ?? []) resolved.delete(f.path);
      conflictState = s;
      if (!mergeMsgDirty) mergeMessage = s.defaultMessage;
      const next = (s.files ?? []).find((f) => !resolved.has(f.path));
      selectFile(next ? next.path : null);
    } catch {
      // A failed count refresh is not fatal; keep the current view usable.
    }
  }

  async function resolveSide(path: string, side: "ours" | "theirs") {
    if (resolving) return;
    resolving = path;
    actionError = "";
    try {
      await GitService.ResolveConflictSide(repoPath, path, side);
      markResolved(path, side === "ours" ? "Kept local" : "Took incoming");
      await afterResolve(path);
    } catch (err) {
      actionError = errMessage(err);
    } finally {
      resolving = null;
    }
  }

  function requestSave() {
    if (!detail || !selectedPath || saving) return;
    if (hasAnyMarkers) {
      confirmSave = true;
      return;
    }
    void doSave();
  }

  async function doSave() {
    if (!detail || !selectedPath || saving) return;
    confirmSave = false;
    saving = true;
    actionError = "";
    try {
      await GitService.SaveConflictResolution(repoPath, detail.file.path, editorContent);
      markResolved(detail.file.path, "Hand-edited");
      await afterResolve(detail.file.path);
    } catch (err) {
      actionError = errMessage(err);
    } finally {
      saving = false;
    }
  }

  function onEditorKeydown(e: KeyboardEvent) {
    if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === "s") {
      e.preventDefault();
      requestSave();
    }
  }

  function gotoBlock(i: number) {
    const idx = Math.max(0, Math.min(i, blocks.length - 1));
    blockIndex = idx;
    const blk = blocks[idx];
    const ta = editorEl;
    if (!ta || !blk) return;
    const lines = editorContent.split("\n");
    let start = 0;
    for (let k = 0; k < blk.startLine; k++) start += lines[k].length + 1;
    let end = start;
    for (let k = blk.startLine; k <= blk.endLine && k < lines.length; k++) end += lines[k].length + 1;
    end = Math.min(end, editorContent.length);
    ta.focus();
    ta.setSelectionRange(start, end);
    ta.scrollTop = Math.max(0, blk.startLine * LINE_H - ta.clientHeight / 3);
  }

  function acceptBlock(i: number, choice: "ours" | "theirs" | "both") {
    const blk = blocks[i];
    if (!blk) return;
    const lines = editorContent.split("\n");
    const replacement =
      choice === "ours" ? blk.oursLines : choice === "theirs" ? blk.theirsLines : blk.oursLines.concat(blk.theirsLines);
    editorContent = [...lines.slice(0, blk.startLine), ...replacement, ...lines.slice(blk.endLine + 1)].join("\n");
    gotoBlock(Math.min(i, blocks.length - 1));
  }

  async function complete(push: boolean) {
    if (completing || aborting) return;
    completing = true;
    actionError = "";
    try {
      await GitService.CompleteMerge(repoPath, mergeMessage);
      onActivity?.("success", operation === "merge" ? "Merge completed" : "Operation completed");
      if (push && pushRemote) {
        try {
          await GitService.PushRepo(repoPath, pushRemote);
        } catch (err) {
          onActivity?.("error", "Merge completed but push failed", errMessage(err));
        }
      }
      await onRefresh();
      onClose();
    } catch (err) {
      actionError = errMessage(err);
      // Multi-commit rebase --continue may advance onto a new commit with fresh conflicts.
      const token = ++repoToken;
      try {
        const s = await GitService.GetConflictState(repoPath);
        if (token === repoToken) {
          const nextFiles = s.files ?? [];
          for (const f of nextFiles) resolved.delete(f.path);
          conflictState = s;
          if (!mergeMsgDirty && s.defaultMessage) mergeMessage = s.defaultMessage;
          if (nextFiles.length > 0) {
            selectFile(nextFiles[0].path);
          }
        }
      } catch {
        // Ignore secondary fetch failure.
      }
      await onRefresh().catch(() => {});
    } finally {
      completing = false;
    }
  }

  function onAbortClick() {
    if (aborting || completing) return;
    if (!abortConfirm) {
      abortConfirm = true;
      clearTimeout(abortTimer);
      abortTimer = setTimeout(() => (abortConfirm = false), 4000);
      return;
    }
    clearTimeout(abortTimer);
    void doAbort();
  }

  async function doAbort() {
    aborting = true;
    actionError = "";
    try {
      await GitService.AbortMerge(repoPath);
      onActivity?.("info", "Merge aborted");
      await onRefresh();
      onClose();
    } catch (err) {
      actionError = errMessage(err);
    } finally {
      aborting = false;
    }
  }

  // ---------- initial load ----------
  $effect(() => {
    const p = repoPath;
    repoToken++;
    conflictState = null;
    loadingState = true;
    actionError = "";
    selectedPath = null;
    resolved.clear();
    detail = null;
    detailLoading = false;
    detailError = "";
    editorContent = "";
    viewMode = "edit";
    blockIndex = 0;
    confirmSave = false;
    saving = false;
    resolving = null;
    mergeMessage = "";
    mergeMsgDirty = false;
    completing = false;
    aborting = false;
    abortConfirm = false;
    clearTimeout(abortTimer);
    if (!p) {
      loadingState = false;
      return () => clearTimeout(abortTimer);
    }
    void (async () => {
      const token = repoToken;
      try {
        const s = await GitService.GetConflictState(p);
        if (token !== repoToken) return;
        conflictState = s;
        if (!mergeMsgDirty) mergeMessage = s.defaultMessage;
        const files = s.files ?? [];
        const target = files.find((f) => f.path === initialPath);
        selectFile((target ?? files[0])?.path ?? null);
      } catch (err) {
        if (token !== repoToken) return;
        actionError = errMessage(err);
      } finally {
        if (token === repoToken) loadingState = false;
      }
    })();
    return () => clearTimeout(abortTimer);
  });

  // React when ChangesPanel focuses a specific conflicted file while this view is already mounted.
  $effect(() => {
    const targetPath = initialPath;
    void focusSeq;
    if (!targetPath || loadingState || !conflictState) return;
    if ((conflictState.files ?? []).some((f) => f.path === targetPath) || resolved.has(targetPath)) {
      if (selectedPath !== targetPath) selectFile(targetPath);
    }
  });
</script>

<div class="flex h-full min-h-0 flex-col bg-app-bg text-app-text">
  <!-- Operation bar -->
  <header class="shrink-0 border-b border-app-border bg-app-panel">
    <div class="flex h-10 items-center gap-2 px-3">
      {#if operation === "merge"}
        <IconGitMerge class="size-4 shrink-0 text-app-accent" />
      {:else if operation === "rebase"}
        <IconRotateCcw class="size-4 shrink-0 text-app-accent" />
      {:else if operation === "cherry-pick"}
        <IconCommit class="size-4 shrink-0 text-app-accent" />
      {:else}
        <IconAlertTriangle class="size-4 shrink-0 text-amber-400" />
      {/if}
      <span class="min-w-0 flex-1 truncate text-sm font-medium">{summary}</span>
      {#if !loadingState && conflictState}
        {#if unresolvedFiles.length > 0}
          <span class="shrink-0 text-xs text-amber-400">
            {unresolvedFiles.length} conflict{unresolvedFiles.length === 1 ? "" : "s"} remaining
          </span>
        {:else}
          <span class="shrink-0 text-xs text-emerald-400">All conflicts resolved</span>
        {/if}
      {/if}
      {#if conflictState && operation !== "unmerged"}
        <button
          class="flex shrink-0 items-center gap-1.5 rounded border border-red-900/60 bg-red-950/40 px-2.5 py-1 text-xs text-red-300 hover:bg-red-950/70 disabled:opacity-50"
          disabled={aborting || completing}
          title="Abort the in-progress operation"
          onclick={onAbortClick}
        >
          <IconAlertTriangle class="size-3.5" />
          {abortConfirm ? "Confirm Abort?" : aborting ? "Aborting..." : "Abort Merge"}
        </button>
      {/if}
    </div>

    {#if canComplete}
      <div class="flex items-center gap-2 border-t border-app-border px-3 py-2">
        <input
          class="min-w-0 flex-1 rounded border border-app-border bg-app-bg px-2 py-1 text-xs text-app-text outline-none placeholder:text-app-muted focus:border-app-accent"
          placeholder="Merge message"
          bind:value={mergeMessage}
          oninput={() => (mergeMsgDirty = true)}
          disabled={completing || aborting}
        />
        <button
          class="flex shrink-0 items-center gap-1.5 rounded bg-app-accent px-2.5 py-1 text-xs font-medium text-white hover:brightness-110 disabled:opacity-50"
          disabled={completing || aborting}
          onclick={() => void complete(false)}
        >
          <IconCheck class="size-3.5" />
          {completing ? "Completing..." : "Complete Merge"}
        </button>
        {#if pushRemote}
          <button
            class="shrink-0 rounded bg-app-accent/80 px-2.5 py-1 text-xs font-medium text-white hover:brightness-110 disabled:opacity-50"
            disabled={completing || aborting}
            title={`Complete the operation, then push to ${pushRemote}`}
            onclick={() => void complete(true)}
          >
            {completing ? "Completing..." : "Complete Merge & Push"}
          </button>
        {/if}
      </div>
    {/if}

    {#if operation === "unmerged" && !loadingState && unresolvedFiles.length === 0}
      <div class="border-t border-app-border px-3 py-2 text-xs text-emerald-400">
        All conflicts resolved — commit the staged files normally.
      </div>
    {/if}

    {#if actionError}
      <div class="border-t border-app-border bg-red-950/40 px-3 py-1.5 text-xs break-words text-red-300">
        {actionError}
      </div>
    {/if}
  </header>

  <div class="flex min-h-0 flex-1">
    <!-- Left: file list -->
    <div class="flex w-80 shrink-0 flex-col border-r border-app-border bg-app-panel">
      <div class="min-h-0 flex-1 overflow-y-auto pb-1">
        <div class="flex h-7 items-center px-3">
          <span class="text-[11px] font-medium tracking-wide text-app-muted uppercase">
            Unresolved ({unresolvedFiles.length})
          </span>
        </div>
        {#each unresolvedFiles as f (f.path)}
          {@const dir = dirName(f.path)}
          {@const category = CATEGORY_LABELS[f.assetCategory]}
          <div
            class="group flex items-center pr-1.5 hover:bg-app-hover {selectedPath === f.path ? 'bg-app-accent/15' : ''}"
            style="height: 28px"
          >
            <button
              class="flex h-full min-w-0 flex-1 items-center gap-2 pl-3 text-left text-xs"
              title={f.path}
              onclick={() => selectFile(f.path)}
            >
              <span class="w-3 shrink-0 text-center font-mono font-semibold text-amber-400">U</span>
              <span class="shrink-0 text-app-text">{folderName(f.path)}</span>
              <span class="min-w-0 truncate text-app-muted">{dir}</span>
              {#if DELETE_CODES.has(f.code)}
                <span class="shrink-0 rounded bg-red-950/40 px-1 text-[10px] text-red-400">
                  {CODE_LABELS[f.code] ?? f.code}
                </span>
              {:else if CODE_LABELS[f.code]}
                <span class="shrink-0 rounded bg-amber-950/40 px-1 text-[10px] text-amber-400">
                  {CODE_LABELS[f.code]}
                </span>
              {/if}
              {#if category}
                <span class="flex shrink-0 items-center gap-0.5 rounded bg-app-hover px-1 text-[10px] text-app-muted">
                  {#if f.assetCategory === "3d"}<IconBox class="size-3" />{:else if f.assetCategory === "image"}<IconImage class="size-3" />{:else}<IconFileText class="size-3" />{/if}
                  {category}
                </span>
              {/if}
              {#if f.assetCategory === "text" && f.markerCount > 0}
                <span class="shrink-0 text-[10px] text-amber-400/80">
                  {f.markerCount} marker{f.markerCount === 1 ? "" : "s"}
                </span>
              {/if}
            </button>
            <div class="flex shrink-0 gap-0.5 opacity-0 group-hover:opacity-100">
              <button
                class="rounded px-1 py-0.5 text-[10px] text-app-muted hover:bg-app-border hover:text-app-text disabled:opacity-40"
                title="Keep local version"
                disabled={resolving !== null}
                onclick={() => void resolveSide(f.path, "ours")}
              >
                Ours
              </button>
              <button
                class="rounded px-1 py-0.5 text-[10px] text-app-muted hover:bg-app-border hover:text-app-text disabled:opacity-40"
                title="Take incoming version"
                disabled={resolving !== null}
                onclick={() => void resolveSide(f.path, "theirs")}
              >
                Theirs
              </button>
            </div>
          </div>
        {/each}
        {#if unresolvedFiles.length === 0}
          <div class="px-3 py-6 text-center text-xs text-app-muted">No unresolved conflicts</div>
        {/if}

        <div class="flex h-7 items-center px-3">
          <span class="text-[11px] font-medium tracking-wide text-app-muted uppercase">
            Resolved ({resolvedEntries.length})
          </span>
        </div>
        {#each resolvedEntries as entry (entry.path)}
          {@const dir = entry.file ? dirName(entry.file.path) : ""}
          <button
            class="flex w-full items-center gap-2 px-3 text-left text-xs hover:bg-app-hover {selectedPath === entry.path ? 'bg-app-accent/15' : ''}"
            style="height: 28px"
            title={entry.path}
            onclick={() => selectFile(entry.path)}
          >
            <IconCheck class="size-3.5 shrink-0 text-emerald-400" />
            <span class="shrink-0 text-app-text">{entry.file ? folderName(entry.file.path) : folderName(entry.path)}</span>
            <span class="min-w-0 truncate text-app-muted">{dir}</span>
            <span class="ml-auto shrink-0 text-[10px] text-emerald-400/80">{entry.label}</span>
          </button>
        {/each}
      </div>
    </div>

    <!-- Right: resolution area -->
    <div class="flex min-h-0 flex-1 flex-col">
      {#if loadingState}
        <div class="flex flex-1 items-center justify-center text-sm text-app-muted">Loading conflicts...</div>
      {:else if selectedResolved}
        <div class="flex flex-1 items-center justify-center p-6">
          <div class="max-w-sm rounded border border-app-border bg-app-panel p-4 text-center">
            <IconCheck class="mx-auto size-6 text-emerald-400" />
            <div class="mt-2 text-sm font-medium">Resolved</div>
            <div class="mt-1 text-xs text-emerald-400">{selectedResolved.label}</div>
            <div class="mt-2 text-[11px] text-app-muted">Staged. Finish the operation from the header.</div>
          </div>
        </div>
      {:else if selectedPath && detailLoading}
        <div class="flex flex-1 items-center justify-center text-sm text-app-muted">Loading...</div>
      {:else if selectedPath && detailError}
        <div class="border-b border-app-border bg-red-950/40 px-3 py-2 text-xs break-words text-red-300">
          {detailError}
        </div>
      {:else if selectedPath && detail}
        {@const f = detail.file}
        {@const det = detail}
        <div class="flex min-h-0 flex-1 flex-col">
          {#if f.isBinary}
            <!-- Binary / asset resolution -->
            <div class="min-h-0 flex-1 overflow-auto p-3">
              <div class="grid grid-cols-1 gap-3 lg:grid-cols-2">
                {#each [
                  { side: "ours" as const, meta: detail.oursMeta, exists: f.oursExists, size: f.oursSize, label: `Local Version (Ours — ${conflictState?.oursLabel ?? ""})`, deletedNote: "Deleted on this branch", action: "Keep Local File (Ours)", other: "incoming" },
                  { side: "theirs" as const, meta: detail.theirsMeta, exists: f.theirsExists, size: f.theirsSize, label: `Incoming Version (Theirs — ${conflictState?.theirsLabel ?? ""})`, deletedNote: "Deleted remotely", action: "Take Incoming File (Theirs)", other: "local" },
                ] as card}
                  <div class="flex flex-col gap-3 rounded border border-app-border bg-app-panel p-4">
                    <div class="text-xs font-medium">
                      {card.label}
                    </div>
                    {#if card.exists}
                      {@const otherSize = card.side === "ours" ? f.theirsSize : f.oursSize}
                      {@const otherExists = card.side === "ours" ? f.theirsExists : f.oursExists}
                      <div class="text-xs text-app-muted">
                        {formatBytes(card.size)}
                        {#if otherExists}
                          {@const cmp = sizeCompare(card.size, otherSize, card.other)}
                          <span class="{cmp.cls}"> · {cmp.text}</span>
                        {/if}
                      </div>
                      {#if card.meta.hash}
                        <div class="flex items-start gap-2 rounded border border-app-border bg-app-bg p-2 text-[11px]">
                          <IconCommit class="mt-0.5 size-3.5 shrink-0 text-app-muted" />
                          <div class="min-w-0">
                            <div class="font-mono text-app-muted">{card.meta.hash.slice(0, 7)}</div>
                            <div class="truncate text-app-text">{card.meta.author}</div>
                            <div class="truncate text-app-muted">
                              {relativeTime(card.meta.timestamp)} — {card.meta.subject}
                            </div>
                          </div>
                        </div>
                      {:else}
                        <div class="text-[11px] text-app-muted">No commit info for this side</div>
                      {/if}
                      <button
                        class="mt-auto flex items-center justify-center gap-1.5 rounded bg-app-accent px-2.5 py-1.5 text-xs font-medium text-white hover:brightness-110 disabled:opacity-50"
                        disabled={resolving !== null}
                        onclick={() => void resolveSide(f.path, card.side)}
                      >
                        {resolving === f.path ? "Resolving..." : card.action}
                      </button>
                    {:else}
                      <div class="flex items-center gap-2 text-xs text-app-muted">
                        <IconTrash2 class="size-4" />
                        {card.deletedNote}
                      </div>
                      <button
                        class="mt-auto flex items-center justify-center gap-1.5 rounded border border-app-border px-2.5 py-1.5 text-xs text-app-text hover:bg-app-hover disabled:opacity-50"
                        title="Stage the deletion (keep this side's deletion)"
                        disabled={resolving !== null}
                        onclick={() => void resolveSide(f.path, card.side)}
                      >
                        {resolving === f.path ? "Resolving..." : "Delete File"}
                      </button>
                    {/if}
                  </div>
                {/each}
                {#if f.code === "DD"}
                  <div class="col-span-full text-center text-[11px] text-app-muted">
                    Deleted on both sides — stage the deletion to resolve.
                  </div>
                {/if}
              </div>
            </div>
          {:else if !f.oursExists && !f.theirsExists}
            <!-- Both sides deleted this text file -->
            <div class="flex flex-1 items-center justify-center p-6">
              <div class="max-w-sm space-y-3 rounded border border-app-border bg-app-panel p-4 text-center">
                <IconTrash2 class="mx-auto size-6 text-red-400" />
                <div class="text-sm font-medium">Deleted on both branches</div>
                <div class="text-xs text-app-muted">Stage the deletion to mark this conflict resolved.</div>
                <button
                  class="inline-flex items-center justify-center gap-1.5 rounded bg-app-accent px-3 py-1.5 text-xs font-medium text-white hover:brightness-110 disabled:opacity-50"
                  disabled={resolving !== null}
                  onclick={() => void resolveSide(f.path, "ours")}
                >
                  {resolving === f.path ? "Resolving..." : "Confirm Deletion"}
                </button>
              </div>
            </div>
          {:else if detail.tooLargeText}
            <!-- Oversized text: no editor, side buttons only -->
            <div class="min-h-0 flex-1 overflow-auto p-3">
              <div class="rounded border border-amber-900/50 bg-amber-950/40 px-3 py-2 text-xs text-amber-300">
                This file is larger than 2 MB — editing is disabled. Use the side buttons above/below or resolve from
                the file list.
              </div>
              <div class="mt-3 flex gap-2">
                <button
                  class="flex items-center gap-1.5 rounded bg-app-accent px-2.5 py-1.5 text-xs font-medium text-white hover:brightness-110 disabled:opacity-50"
                  disabled={!f.oursExists || resolving !== null}
                  title={f.oursExists ? "Keep the local version" : "The local side does not exist"}
                  onclick={() => void resolveSide(f.path, "ours")}
                >
                  Keep Local
                </button>
                <button
                  class="flex items-center gap-1.5 rounded bg-app-accent/80 px-2.5 py-1.5 text-xs font-medium text-white hover:brightness-110 disabled:opacity-50"
                  disabled={!f.theirsExists || resolving !== null}
                  title={f.theirsExists ? "Take the incoming version" : "The incoming side does not exist"}
                  onclick={() => void resolveSide(f.path, "theirs")}
                >
                  Take Incoming
                </button>
                {#if !f.oursExists || !f.theirsExists}
                  <button
                    class="flex items-center gap-1.5 rounded border border-red-900/60 bg-red-950/40 px-2.5 py-1.5 text-xs text-red-300 hover:bg-red-950/70 disabled:opacity-50"
                    disabled={resolving !== null}
                    onclick={() => void resolveSide(f.path, !f.oursExists ? "ours" : "theirs")}
                  >
                    <IconTrash2 class="size-3.5" />
                    Delete File
                  </button>
                {/if}
              </div>
            </div>
          {:else}
            <!-- Text editor / diff -->
            {#if !f.oursExists || !f.theirsExists}
              <div class="flex shrink-0 items-center justify-between gap-2 border-b border-app-border bg-amber-950/25 px-3 py-1.5 text-xs text-amber-300">
                <span>
                  {!f.oursExists
                    ? "Deleted on your local branch and modified on incoming — save below to keep it, or delete the file."
                    : "Modified on your local branch and deleted on incoming — save below to keep your file, or accept deletion."}
                </span>
                <button
                  class="inline-flex shrink-0 items-center gap-1 rounded border border-red-900/60 bg-red-950/40 px-2 py-0.5 text-[11px] font-medium text-red-300 hover:bg-red-950/70 disabled:opacity-50"
                  disabled={resolving !== null}
                  onclick={() => void resolveSide(f.path, !f.oursExists ? "ours" : "theirs")}
                >
                  <IconTrash2 class="size-3" />
                  Delete File
                </button>
              </div>
            {/if}
            <div class="flex shrink-0 flex-wrap items-center gap-2 border-b border-app-border px-3 py-1.5">
              <div class="flex rounded border border-app-border">
                <button
                  class="px-2 py-0.5 text-[11px] {viewMode === 'edit' ? 'bg-app-accent/20 text-app-text' : 'text-app-muted hover:bg-app-hover'}"
                  onclick={() => (viewMode = "edit")}
                >
                  Edit &amp; Resolve
                </button>
                <button
                  class="px-2 py-0.5 text-[11px] {viewMode === 'diff' ? 'bg-app-accent/20 text-app-text' : 'text-app-muted hover:bg-app-hover'}"
                  onclick={() => (viewMode = "diff")}
                >
                  Compare Diff
                </button>
              </div>
              {#if viewMode === "edit" && blocks.length > 0}
                <div class="flex items-center gap-1">
                  <button
                    class="rounded p-0.5 text-app-muted hover:bg-app-hover hover:text-app-text disabled:opacity-40"
                    title="Previous conflict block"
                    disabled={safeBlockIndex <= 0}
                    onclick={() => gotoBlock(safeBlockIndex - 1)}
                  >
                    <IconChevronLeft class="size-3.5" />
                  </button>
                  <span class="text-[11px] text-app-muted">
                    Conflict {safeBlockIndex + 1} / {blocks.length}
                  </span>
                  <button
                    class="rounded p-0.5 text-app-muted hover:bg-app-hover hover:text-app-text disabled:opacity-40"
                    title="Next conflict block"
                    disabled={safeBlockIndex >= blocks.length - 1}
                    onclick={() => gotoBlock(safeBlockIndex + 1)}
                  >
                    <IconChevronRight class="size-3.5" />
                  </button>
                </div>
              {/if}
              <div class="ml-auto flex items-center gap-1.5">
                <button
                  class="rounded border border-app-border px-1.5 py-0.5 text-[11px] text-app-muted hover:bg-app-hover hover:text-app-text disabled:opacity-40"
                  title={f.oursExists ? "Replace the editor content with the entire local version" : "The local side does not exist"}
                  disabled={!f.oursExists}
                  onclick={() => (editorContent = det.oursContent)}
                >
                  Use Entire Local
                </button>
                <button
                  class="rounded border border-app-border px-1.5 py-0.5 text-[11px] text-app-muted hover:bg-app-hover hover:text-app-text disabled:opacity-40"
                  title={f.theirsExists ? "Replace the editor content with the entire incoming version" : "The incoming side does not exist"}
                  disabled={!f.theirsExists}
                  onclick={() => (editorContent = det.theirsContent)}
                >
                  Use Entire Incoming
                </button>
                <button
                  class="rounded border border-app-border px-1.5 py-0.5 text-[11px] text-app-muted hover:bg-app-hover hover:text-app-text disabled:opacity-40"
                  title="Discard edits and restore the working copy"
                  disabled={!dirty}
                  onclick={() => (editorContent = det.worktreeContent)}
                >
                  Reset Markers
                </button>
              </div>
            </div>

            {#if viewMode === "diff"}
              <DiffView diff={detail.unifiedDiff} />
            {:else}
              {#if blocks.length > 0}
                <div class="max-h-36 shrink-0 overflow-y-auto border-b border-app-border">
                  {#each blocks as blk, i}
                    <div
                      class="flex items-center gap-2 px-3 py-1 hover:bg-app-hover {i === safeBlockIndex ? 'bg-app-accent/15' : ''}"
                    >
                      <button
                        class="flex min-w-0 flex-1 items-center gap-2 text-left text-[11px]"
                        title="Select this conflict block"
                        onclick={() => gotoBlock(i)}
                      >
                        <span class="shrink-0 font-medium text-app-text">Conflict {i + 1}</span>
                        <span class="truncate font-mono text-app-muted">
                          {blk.oursLabel || conflictState?.oursLabel || "ours"} vs
                          {blk.theirsLabel || conflictState?.theirsLabel || "theirs"}
                        </span>
                      </button>
                      <button
                        class="shrink-0 rounded border border-app-border px-1.5 py-0.5 text-[10px] text-app-muted hover:bg-app-border hover:text-app-text"
                        onclick={() => acceptBlock(i, "ours")}
                      >
                        Accept Local
                      </button>
                      <button
                        class="shrink-0 rounded border border-app-border px-1.5 py-0.5 text-[10px] text-app-muted hover:bg-app-border hover:text-app-text"
                        onclick={() => acceptBlock(i, "theirs")}
                      >
                        Accept Incoming
                      </button>
                      <button
                        class="shrink-0 rounded border border-app-border px-1.5 py-0.5 text-[10px] text-app-muted hover:bg-app-border hover:text-app-text"
                        onclick={() => acceptBlock(i, "both")}
                      >
                        Accept Both
                      </button>
                    </div>
                  {/each}
                </div>
              {/if}
              <textarea
                class="min-h-0 w-full flex-1 resize-none bg-app-bg p-3 font-mono text-xs leading-5 text-app-text outline-none"
                spellcheck={false}
                bind:value={editorContent}
                bind:this={editorEl}
                onkeydown={onEditorKeydown}
              ></textarea>
              <div class="flex shrink-0 items-center gap-3 border-t border-app-border px-3 py-2">
                <span class="text-[11px] {hasAnyMarkers ? 'text-amber-400' : 'text-emerald-400'}">
                  {markerCount > 0
                    ? `${markerCount} conflict marker${markerCount === 1 ? "" : "s"} left`
                    : hasAnyMarkers
                      ? "Leftover conflict marker line detected"
                      : "No markers left"}
                </span>
                {#if dirty}
                  <span class="size-2 rounded-full bg-amber-400" title="Unsaved changes"></span>
                {/if}
                <button
                  class="ml-auto flex items-center gap-1.5 rounded bg-app-accent px-2.5 py-1 text-xs font-medium text-white hover:brightness-110 disabled:opacity-50"
                  disabled={saving || resolving !== null}
                  title="Save the edited file and stage it as resolved (⌘S / Ctrl+S)"
                  onclick={requestSave}
                >
                  <IconSave class="size-3.5" />
                  {saving ? "Saving..." : "Save & Mark Resolved"}
                </button>
              </div>
              {#if confirmSave}
                <div class="flex shrink-0 items-center gap-2 border-t border-app-border bg-amber-950/40 px-3 py-1.5 text-xs text-amber-300">
                  <span class="min-w-0 flex-1">Conflict markers are still present — saving will commit them as-is.</span>
                  <button
                    class="shrink-0 rounded bg-amber-900/60 px-2 py-0.5 text-[11px] text-amber-100 hover:bg-amber-900"
                    onclick={() => void doSave()}
                  >
                    Save anyway
                  </button>
                  <button
                    class="shrink-0 rounded border border-app-border px-2 py-0.5 text-[11px] text-app-muted hover:bg-app-hover hover:text-app-text"
                    onclick={() => (confirmSave = false)}
                  >
                    Cancel
                  </button>
                </div>
              {/if}
            {/if}
          {/if}
        </div>
      {:else}
        <div class="flex flex-1 items-center justify-center text-sm text-app-muted">Select a file to resolve</div>
      {/if}
    </div>
  </div>
</div>