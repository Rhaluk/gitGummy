<script lang="ts">
  import ResizeHandle from "./ResizeHandle.svelte";
  import { panelWidth, paneShare } from "../panelSize.svelte";
  import { SvelteMap } from "svelte/reactivity";
  import { GitService } from "../../../bindings/gitgummy";
  import type { ConflictFile, ConflictFileDetail, ConflictState } from "../../../bindings/gitgummy/internal/git/models";
  import { countConflicts, parseConflicts, toEol, toLf, usesCrlf } from "../conflictBlocks";
  import { buildSideBySide, composeResultFromChoices, sidesFromMarkers, type HunkChoice } from "../conflictDiff";
  import { folderName, relativeTime } from "../format";
  import IconAlertTriangle from "~icons/lucide/alert-triangle";
  import IconBox from "~icons/lucide/box";
  import IconCheck from "~icons/lucide/check";
  import IconChevronLeft from "~icons/lucide/chevron-left";
  import IconChevronRight from "~icons/lucide/chevron-right";
  import IconCommit from "~icons/lucide/git-commit-horizontal";
  import IconFileText from "~icons/lucide/file-text";
  import IconGitMerge from "~icons/lucide/git-merge";
  import IconImage from "~icons/lucide/image";
  import IconPlus from "~icons/lucide/plus";
  import IconRotateCcw from "~icons/lucide/rotate-ccw";
  import IconSave from "~icons/lucide/save";
  import IconTrash2 from "~icons/lucide/trash-2";

  let {
    repoPath,
    isMac = true,
    active = true,
    initialPath = "",
    focusSeq = 0,
    pushRemote = "",
    onClose,
    onRefresh,
    onWorkChanged,
    onActivity,
  }: {
    repoPath: string;
    isMac?: boolean;
    /** False while another tab is in front: the view stays mounted but ignores the keyboard. */
    active?: boolean;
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

  type ResolvedEntry = {
    label: string;
    side: "ours" | "theirs" | "custom";
    file: ConflictFile | null;
    cachedDetail: ConflictFileDetail | null;
  };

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
  let customEdited = $state(false);
  const hunkChoices = new SvelteMap<number, HunkChoice>();
  let activeHunk = $state(0);
  let crlf = false;
  let confirmSave = $state(false);
  let saving = $state(false);
  let resolving = $state<string | null>(null);

  let editorEl: HTMLTextAreaElement | undefined = $state();
  let leftPaneEl: HTMLDivElement | undefined = $state();
  let rightPaneEl: HTMLDivElement | undefined = $state();
  let syncingScroll = false;

  let mergeMessage = $state("");
  let mergeMsgDirty = $state(false);
  let completing = $state(false);
  let aborting = $state(false);
  let abortConfirm = $state(false);
  let abortTimer: ReturnType<typeof setTimeout> | undefined = undefined;

  // Tokens guard against stale async responses when repoPath or the selection changes.
  let repoToken = 0;
  let detailToken = 0;

  // Each file as git left it, markers included. The differences come from here:
  // comparing the two whole sides would list lines git already merged as
  // conflicts again, and picking one side could drop them.
  const originals = new SvelteMap<string, string>();

  // ---------- helpers ----------
  function sidesOf(d: ConflictFileDetail) {
    const marked = originals.get(d.file.path);
    return marked ? sidesFromMarkers(marked) : buildSideBySide(d.oursContent, d.theirsContent);
  }

  /** git lists the conflicted files as # comments, which `git commit -m` would keep. */
  function withoutComments(message: string): string {
    return message
      .split("\n")
      .filter((l) => !l.startsWith("#"))
      .join("\n")
      .trim();
  }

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

  function syncPaneScroll(source: "left" | "right") {
    if (syncingScroll || !leftPaneEl || !rightPaneEl) return;
    syncingScroll = true;
    const src = source === "left" ? leftPaneEl : rightPaneEl;
    const dst = source === "left" ? rightPaneEl : leftPaneEl;
    dst.scrollTop = src.scrollTop;
    dst.scrollLeft = src.scrollLeft;
    requestAnimationFrame(() => {
      syncingScroll = false;
    });
  }

  // ---------- derived ----------
  const unresolvedFiles = $derived((conflictState?.files ?? []).filter((f) => !resolved.has(f.path)));
  const resolvedEntries = $derived(Array.from(resolved, ([path, entry]) => ({ path, ...entry })));
  const selectedResolved = $derived(selectedPath ? resolved.get(selectedPath) ?? null : null);

  const sideBySide = $derived.by(() => {
    if (!detail || detail.file.isBinary || detail.tooLargeText) {
      return { segments: [], hunkCount: 0 };
    }
    return sidesOf(detail);
  });

  const safeHunkIndex = $derived(Math.max(0, Math.min(activeHunk, Math.max(0, sideBySide.hunkCount - 1))));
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
    customEdited = false;
    hunkChoices.clear();
    activeHunk = 0;
    confirmSave = false;
    if (!path) return;
    void loadDetail(path);
  }

  async function loadDetail(path: string) {
    const token = ++detailToken;
    const p = repoPath;
    detailLoading = true;
    detailError = "";
    const cached = resolved.get(path)?.cachedDetail ?? null;
    try {
      const d = await GitService.GetConflictFileDetail(p, path);
      if (token !== detailToken || p !== repoPath) return;
      if (!d.file.isBinary && !d.tooLargeText) {
        crlf = usesCrlf(d.worktreeContent);
        // Text fields only hold \n; the file's own line endings return on save.
        d.worktreeContent = toLf(d.worktreeContent);
        if (countConflicts(parseConflicts(d.worktreeContent)) > 0) originals.set(path, d.worktreeContent);
      }
      detail = d;
      if (!d.file.isBinary && !d.tooLargeText) {
        editorContent = d.worktreeContent;
        initHunkChoicesFromResolution(d, resolved.get(path)?.side);
      }
    } catch (err) {
      if (token !== detailToken || p !== repoPath) return;
      if (cached) {
        detail = cached;
        if (!cached.file.isBinary && !cached.tooLargeText) {
          editorContent = cached.worktreeContent;
        }
      } else {
        detailError = errMessage(err);
      }
    } finally {
      if (token === detailToken && p === repoPath) detailLoading = false;
    }
  }

  function initHunkChoicesFromResolution(d: ConflictFileDetail, side?: "ours" | "theirs" | "custom") {
    hunkChoices.clear();
    if (!side || side === "custom") return;
    const sbs = sidesOf(d);
    for (const seg of sbs.segments) {
      if (seg.kind === "change") {
        hunkChoices.set(seg.hunkId, side);
      }
    }
  }

  function chooseHunk(hunkId: number, choice: HunkChoice) {
    if (!detail) return;
    const current = hunkChoices.get(hunkId) ?? "unset";
    const next: HunkChoice = current === choice ? "unset" : choice;
    hunkChoices.set(hunkId, next);
    customEdited = false;
    editorContent = composeResultFromChoices(
      sideBySide.segments,
      hunkChoices,
      conflictState?.oursLabel || "HEAD",
      conflictState?.theirsLabel || "incoming",
    );
    activeHunk = hunkId;
    confirmSave = false;
  }

  function chooseAllHunks(choice: "ours" | "theirs" | "both-ot" | "unset") {
    if (!detail) return;
    hunkChoices.clear();
    if (choice === "unset") {
      customEdited = false;
      editorContent = detail.worktreeContent;
      confirmSave = false;
      return;
    }
    for (const seg of sideBySide.segments) {
      if (seg.kind === "change") {
        hunkChoices.set(seg.hunkId, choice);
      }
    }
    customEdited = false;
    editorContent = composeResultFromChoices(
      sideBySide.segments,
      hunkChoices,
      conflictState?.oursLabel || "HEAD",
      conflictState?.theirsLabel || "incoming",
    );
    confirmSave = false;
  }

  function insertLineIntoResult(lineText: string) {
    const ta = editorEl;
    if (!ta) {
      editorContent = editorContent + (editorContent && !editorContent.endsWith("\n") ? "\n" : "") + lineText + "\n";
      customEdited = true;
      return;
    }
    const start = ta.selectionStart ?? editorContent.length;
    const end = ta.selectionEnd ?? start;
    const before = editorContent.slice(0, start);
    const after = editorContent.slice(end);
    const prefix = before.length > 0 && !before.endsWith("\n") ? "\n" : "";
    const suffix = after.length > 0 && !after.startsWith("\n") ? "\n" : after.length === 0 ? "\n" : "";
    const insert = prefix + lineText + suffix;
    editorContent = before + insert + after;
    customEdited = true;
    const nextPos = (before + insert).length;
    requestAnimationFrame(() => {
      ta.focus();
      ta.setSelectionRange(nextPos, nextPos);
    });
  }

  function scrollToHunk(idx: number) {
    const clamped = Math.max(0, Math.min(idx, sideBySide.hunkCount - 1));
    activeHunk = clamped;
    const el = leftPaneEl?.querySelector<HTMLElement>(`[data-hunk-id="${clamped}"]`);
    if (!el || !leftPaneEl) return;
    // Not smooth: every scroll step is mirrored to the other pane and back, which cancels the animation.
    const offset = el.getBoundingClientRect().top - leftPaneEl.getBoundingClientRect().top;
    leftPaneEl.scrollTop += offset - Math.max(0, (leftPaneEl.clientHeight - el.offsetHeight) / 2);
  }

  function markResolved(
    path: string,
    label: string,
    side: "ours" | "theirs" | "custom",
    snapshot: ConflictFileDetail | null,
  ) {
    const file = conflictState?.files?.find((f) => f.path === path) ?? snapshot?.file ?? null;
    const prevCached = resolved.get(path)?.cachedDetail ?? null;
    resolved.set(path, { label, side, file, cachedDetail: snapshot ?? prevCached });
  }

  /** Re-fetch the conflict state after a resolution so counts stay accurate. */
  async function afterResolve(resolvedPath: string, stayOnCurrent = false) {
    void onWorkChanged?.();
    const token = ++repoToken;
    try {
      const s = await GitService.GetConflictState(repoPath);
      if (token !== repoToken) return;
      for (const f of s.files ?? []) resolved.delete(f.path);
      conflictState = s;
      if (!mergeMsgDirty) mergeMessage = withoutComments(s.defaultMessage);
      if (stayOnCurrent && selectedPath === resolvedPath) {
        await loadDetail(resolvedPath);
        return;
      }
      const next = (s.files ?? []).find((f) => !resolved.has(f.path));
      selectFile(next ? next.path : resolvedPath);
    } catch {
      // A failed count refresh is not fatal; keep the current view usable.
    }
  }

  async function resolveSide(path: string, side: "ours" | "theirs") {
    if (resolving) return;
    const wasAlreadyResolved = resolved.has(path);
    const snapshot = detail && detail.file.path === path ? detail : null;
    const fileInfo = snapshot?.file ?? conflictState?.files?.find((x) => x.path === path) ?? null;
    const isDeletion =
      fileInfo !== null && ((side === "ours" && !fileInfo.oursExists) || (side === "theirs" && !fileInfo.theirsExists));
    resolving = path;
    actionError = "";
    try {
      await GitService.ResolveConflictSide(repoPath, path, side);
      markResolved(
        path,
        isDeletion ? "Deleted file" : side === "ours" ? "Kept local" : "Took incoming",
        side,
        snapshot,
      );
      await afterResolve(path, wasAlreadyResolved);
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
    const path = detail.file.path;
    const wasAlreadyResolved = resolved.has(path);
    const snapshot: ConflictFileDetail = { ...detail, worktreeContent: editorContent };
    confirmSave = false;
    saving = true;
    actionError = "";
    try {
      await GitService.SaveConflictResolution(repoPath, path, toEol(editorContent, crlf));
      markResolved(path, "Merged / Edited", "custom", snapshot);
      await afterResolve(path, wasAlreadyResolved);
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

  function onViewKeydown(e: KeyboardEvent) {
    if (!active || !detail || detail.file.isBinary || detail.tooLargeText) return;
    const mod = isMac ? e.metaKey : e.ctrlKey;
    if (mod && !e.altKey && e.code === "KeyS") {
      e.preventDefault();
      requestSave();
      return;
    }
    if (!e.altKey || e.metaKey || e.ctrlKey || sideBySide.hunkCount === 0) return;
    // In a text field these keys edit text (⌥⌫ deletes a word); picking a hunk there would replace the edits.
    if (e.target instanceof HTMLTextAreaElement || e.target instanceof HTMLInputElement) return;
    if (e.code === "ArrowUp") {
      e.preventDefault();
      scrollToHunk(safeHunkIndex - 1);
    } else if (e.code === "ArrowDown") {
      e.preventDefault();
      scrollToHunk(safeHunkIndex + 1);
    } else if (e.code === "Digit1") {
      e.preventDefault();
      chooseHunk(safeHunkIndex, "ours");
    } else if (e.code === "Digit2") {
      e.preventDefault();
      chooseHunk(safeHunkIndex, "theirs");
    } else if (e.code === "Digit3") {
      e.preventDefault();
      chooseHunk(safeHunkIndex, "both-ot");
    } else if (e.code === "Backspace" || e.code === "Delete") {
      e.preventDefault();
      chooseHunk(safeHunkIndex, "none");
    }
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
      const token = ++repoToken;
      try {
        const s = await GitService.GetConflictState(repoPath);
        if (token === repoToken) {
          const nextFiles = s.files ?? [];
          for (const f of nextFiles) resolved.delete(f.path);
          conflictState = s;
          if (!mergeMsgDirty && s.defaultMessage) mergeMessage = withoutComments(s.defaultMessage);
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
    originals.clear();
    detail = null;
    detailLoading = false;
    detailError = "";
    editorContent = "";
    customEdited = false;
    hunkChoices.clear();
    activeHunk = 0;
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
        if (!mergeMsgDirty) mergeMessage = withoutComments(s.defaultMessage);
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

<svelte:window onkeydown={onViewKeydown} />

<div class="flex h-full min-h-0 w-full min-w-0 flex-1 flex-col bg-app-bg text-app-text">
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
          class="flex shrink-0 items-center gap-1.5 rounded-md border border-red-400/35 bg-red-400/15 px-2.5 py-1 text-xs text-red-300 hover:bg-red-400/20 disabled:opacity-50"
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
          class="min-w-0 flex-1 rounded-md border border-app-border bg-app-bg px-2 py-1 text-xs text-app-text outline-none placeholder:text-app-muted focus:border-app-accent"
          placeholder="Merge message"
          bind:value={mergeMessage}
          oninput={() => (mergeMsgDirty = true)}
          disabled={completing || aborting}
        />
        <button
          class="flex shrink-0 items-center gap-1.5 rounded-md bg-app-primary px-2.5 py-1 text-xs font-medium text-app-on-primary hover:brightness-110 disabled:opacity-50"
          disabled={completing || aborting}
          onclick={() => void complete(false)}
        >
          <IconCheck class="size-3.5" />
          {completing ? "Completing..." : "Complete Merge"}
        </button>
        {#if pushRemote}
          <button
            class="shrink-0 rounded-md bg-app-primary px-2.5 py-1 text-xs font-medium text-app-on-primary hover:brightness-110 disabled:opacity-50"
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
      <div class="border-t border-app-border bg-red-400/15 px-3 py-1.5 text-xs break-words text-red-300">
        {actionError}
      </div>
    {/if}
  </header>

  <div class="flex min-h-0 flex-1">
    <!-- Left: file list -->
    <div
      class="relative flex w-72 max-w-1/2 shrink-0 flex-col border-r border-app-border bg-app-panel"
      style={panelWidth("conflict-files")}
    >
      <ResizeHandle id="conflict-files" edge="right" label="file list" min={160} keep={320} />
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
                <span class="shrink-0 rounded-md bg-red-400/15 px-1 text-[10px] text-red-400">
                  {CODE_LABELS[f.code] ?? f.code}
                </span>
              {:else if CODE_LABELS[f.code]}
                <span class="shrink-0 rounded-md bg-amber-400/15 px-1 text-[10px] text-amber-400">
                  {CODE_LABELS[f.code]}
                </span>
              {/if}
              {#if category}
                <span class="flex shrink-0 items-center gap-0.5 rounded-md bg-app-hover px-1 text-[10px] text-app-muted">
                  {#if f.assetCategory === "3d"}<IconBox class="size-3" />{:else if f.assetCategory === "image"}<IconImage class="size-3" />{:else}<IconFileText class="size-3" />{/if}
                  {category}
                </span>
              {/if}
            </button>
            <div class="flex shrink-0 gap-0.5 opacity-0 group-hover:opacity-100">
              <button
                class="rounded-md px-1 py-0.5 text-[10px] text-app-muted hover:bg-app-border hover:text-app-text disabled:opacity-40"
                title="Keep local version"
                disabled={resolving !== null}
                onclick={() => void resolveSide(f.path, "ours")}
              >
                Ours
              </button>
              <button
                class="rounded-md px-1 py-0.5 text-[10px] text-app-muted hover:bg-app-border hover:text-app-text disabled:opacity-40"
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
          <div class="px-3 py-5 text-center text-xs text-app-muted">No unresolved conflicts</div>
        {/if}

        <div class="flex h-7 items-center px-3">
          <span class="text-[11px] font-medium tracking-wide text-app-muted uppercase">
            Resolved ({resolvedEntries.length})
          </span>
        </div>
        {#each resolvedEntries as entry (entry.path)}
          {@const dir = entry.file ? dirName(entry.file.path) : dirName(entry.path)}
          <button
            class="flex w-full items-center gap-2 px-3 text-left text-xs hover:bg-app-hover {selectedPath === entry.path ? 'bg-app-accent/15' : ''}"
            style="height: 28px"
            title="{entry.path} — click to inspect or change resolution"
            onclick={() => selectFile(entry.path)}
          >
            <IconCheck class="size-3.5 shrink-0 text-emerald-400" />
            <span class="shrink-0 text-app-text">{folderName(entry.path)}</span>
            <span class="min-w-0 truncate text-app-muted">{dir}</span>
            <span class="ml-auto shrink-0 text-[10px] text-emerald-400/80">{entry.label}</span>
          </button>
        {/each}
      </div>
    </div>

    <!-- Right: resolution area -->
    <div class="flex min-h-0 min-w-0 flex-1 flex-col">
      {#if loadingState}
        <div class="flex flex-1 items-center justify-center text-sm text-app-muted">Loading conflicts...</div>
      {:else if selectedPath && detailLoading}
        <div class="flex flex-1 items-center justify-center text-sm text-app-muted">Loading...</div>
      {:else if selectedPath && detailError}
        <div class="m-3 rounded-md border border-red-400/35 bg-red-400/15 px-3 py-2 text-xs break-words text-red-300">
          {detailError}
        </div>
      {:else if selectedPath && detail}
        {@const f = detail.file}
        {@const det = detail}
        <div class="flex min-h-0 flex-1 flex-col">
          {#if selectedResolved}
            <div class="flex shrink-0 items-center justify-between gap-2 border-b border-emerald-400/35 bg-emerald-400/8 px-3 py-1.5 text-xs text-emerald-300">
              <div class="flex min-w-0 items-center gap-2">
                <IconCheck class="size-3.5 shrink-0 text-emerald-400" />
                <span class="truncate font-mono font-medium">{f.path}</span>
                <span class="shrink-0 rounded-md bg-emerald-400/15 px-1.5 py-0.5 text-[10px] text-emerald-300">
                  {selectedResolved.label} (Staged)
                </span>
              </div>
              <span class="shrink-0 text-[11px] text-emerald-400/80">
                You can still compare Local vs Incoming and switch or edit below.
              </span>
            </div>
          {/if}

          {#if f.isBinary}
            <!-- Binary / 3D asset resolution -->
            <div class="min-h-0 flex-1 overflow-auto p-4">
              <div class="grid grid-cols-1 gap-4 lg:grid-cols-2">
                {#each [
                  { side: "ours" as const, meta: det.oursMeta, exists: f.oursExists, size: f.oursSize, label: `Local Version (Ours — ${conflictState?.oursLabel ?? ""})`, deletedNote: "Deleted on this branch", action: "Keep Local File (Ours)", other: "incoming" },
                  { side: "theirs" as const, meta: det.theirsMeta, exists: f.theirsExists, size: f.theirsSize, label: `Incoming Version (Theirs — ${conflictState?.theirsLabel ?? ""})`, deletedNote: "Deleted remotely", action: "Take Incoming File (Theirs)", other: "local" },
                ] as card}
                  {@const isChosen = selectedResolved?.side === card.side}
                  <div
                    class="flex flex-col gap-3 rounded-md border p-4 {isChosen
                      ? 'border-emerald-400/35 bg-emerald-400/8'
                      : 'border-app-border bg-app-panel'}"
                  >
                    <div class="flex items-center justify-between gap-2">
                      <span class="text-xs font-medium">{card.label}</span>
                      {#if isChosen}
                        <span class="inline-flex items-center gap-1 rounded-md bg-emerald-400/15 px-1.5 py-0.5 text-[10px] font-medium text-emerald-300">
                          <IconCheck class="size-3" /> Selected
                        </span>
                      {/if}
                    </div>
                    {#if card.exists}
                      {@const otherSize = card.side === "ours" ? f.theirsSize : f.oursSize}
                      {@const otherExists = card.side === "ours" ? f.theirsExists : f.oursExists}
                      <div class="text-xs text-app-muted">
                        <span class="font-mono font-medium text-app-text">{formatBytes(card.size)}</span>
                        {#if otherExists}
                          {@const cmp = sizeCompare(card.size, otherSize, card.other)}
                          <span class="{cmp.cls}"> · {cmp.text}</span>
                        {/if}
                      </div>
                      {#if card.meta.hash}
                        <div class="flex items-start gap-2 rounded-md border border-app-border bg-app-bg p-2.5 text-[11px]">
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
                        class="mt-auto flex items-center justify-center gap-1.5 rounded-md px-2.5 py-1.5 text-xs font-medium disabled:opacity-50 {isChosen
                          ? 'bg-emerald-700 text-white hover:bg-emerald-600'
                          : 'bg-app-primary text-app-on-primary hover:brightness-110'}"
                        disabled={resolving !== null}
                        onclick={() => void resolveSide(f.path, card.side)}
                      >
                        {resolving === f.path ? "Resolving..." : isChosen ? `${card.action} (Active)` : card.action}
                      </button>
                    {:else}
                      <div class="flex items-center gap-2 text-xs text-app-muted">
                        <IconTrash2 class="size-4" />
                        {card.deletedNote}
                      </div>
                      <button
                        class="mt-auto flex items-center justify-center gap-1.5 rounded-md border border-app-border px-2.5 py-1.5 text-xs text-app-text hover:bg-app-hover disabled:opacity-50"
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
              <div class="max-w-sm space-y-3 rounded-md border border-app-border bg-app-panel p-4 text-center">
                <IconTrash2 class="mx-auto size-6 text-red-400" />
                <div class="text-sm font-medium">Deleted on both branches</div>
                <div class="text-xs text-app-muted">Stage the deletion to mark this conflict resolved.</div>
                <button
                  class="inline-flex items-center justify-center gap-1.5 rounded-md bg-app-primary px-3 py-1.5 text-xs font-medium text-app-on-primary hover:brightness-110 disabled:opacity-50"
                  disabled={resolving !== null}
                  onclick={() => void resolveSide(f.path, "ours")}
                >
                  {resolving === f.path ? "Resolving..." : "Confirm Deletion"}
                </button>
              </div>
            </div>
          {:else if det.tooLargeText}
            <!-- Oversized text -->
            <div class="min-h-0 flex-1 overflow-auto p-3">
              <div class="rounded-md border border-amber-400/35 bg-amber-400/15 px-3 py-2 text-xs text-amber-300">
                This file is larger than 2 MB — side-by-side editing is disabled. Use the buttons below to choose a side.
              </div>
              <div class="mt-3 flex gap-2">
                <button
                  class="flex items-center gap-1.5 rounded-md bg-app-primary px-2.5 py-1.5 text-xs font-medium text-app-on-primary hover:brightness-110 disabled:opacity-50"
                  disabled={!f.oursExists || resolving !== null}
                  onclick={() => void resolveSide(f.path, "ours")}
                >
                  Keep Local
                </button>
                <button
                  class="flex items-center gap-1.5 rounded-md bg-app-primary px-2.5 py-1.5 text-xs font-medium text-app-on-primary hover:brightness-110 disabled:opacity-50"
                  disabled={!f.theirsExists || resolving !== null}
                  onclick={() => void resolveSide(f.path, "theirs")}
                >
                  Take Incoming
                </button>
                {#if !f.oursExists || !f.theirsExists}
                  <button
                    class="flex items-center gap-1.5 rounded-md border border-red-400/35 bg-red-400/15 px-2.5 py-1.5 text-xs text-red-300 hover:bg-red-400/20 disabled:opacity-50"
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
            <!-- Code / Text: Top Side-by-Side (Ours vs Theirs) + Bottom Live Result Editor -->
            {#if !f.oursExists || !f.theirsExists}
              <div class="flex shrink-0 items-center justify-between gap-2 border-b border-app-border bg-amber-400/8 px-3 py-1.5 text-xs text-amber-300">
                <span>
                  {!f.oursExists
                    ? "Deleted on your local branch and modified on incoming — edit/save Result to keep, or delete."
                    : "Modified on your local branch and deleted on incoming — edit/save Result to keep, or accept deletion."}
                </span>
                <button
                  class="inline-flex shrink-0 items-center gap-1 rounded-md border border-red-400/35 bg-red-400/15 px-2 py-0.5 text-[11px] font-medium text-red-300 hover:bg-red-400/20 disabled:opacity-50"
                  disabled={resolving !== null}
                  onclick={() => void resolveSide(f.path, !f.oursExists ? "ours" : "theirs")}
                >
                  <IconTrash2 class="size-3" />
                  Delete File
                </button>
              </div>
            {/if}

            <!-- Toolbar -->
            <div class="flex shrink-0 flex-wrap items-center gap-2 border-b border-app-border bg-app-panel px-3 py-1.5">
              {#if sideBySide.hunkCount > 0}
                <div class="flex items-center gap-1">
                  <button
                    class="rounded-md p-0.5 text-app-muted hover:bg-app-hover hover:text-app-text disabled:opacity-40"
                    title="Previous difference"
                    disabled={safeHunkIndex <= 0}
                    onclick={() => scrollToHunk(safeHunkIndex - 1)}
                  >
                    <IconChevronLeft class="size-3.5" />
                  </button>
                  <span class="text-[11px] font-medium text-app-text">
                    {sideBySide.hunkCount} difference{sideBySide.hunkCount === 1 ? "" : "s"}
                  </span>
                  <button
                    class="rounded-md p-0.5 text-app-muted hover:bg-app-hover hover:text-app-text disabled:opacity-40"
                    title="Next difference"
                    disabled={safeHunkIndex >= sideBySide.hunkCount - 1}
                    onclick={() => scrollToHunk(safeHunkIndex + 1)}
                  >
                    <IconChevronRight class="size-3.5" />
                  </button>
                </div>
              {:else}
                <span class="text-[11px] text-app-muted">No textual differences between Local and Incoming</span>
              {/if}

              <div class="ml-auto flex flex-wrap items-center gap-1.5">
                {#if f.oursExists}
                  <button
                    class="rounded-md border border-sky-400/35 bg-sky-400/15 px-2 py-0.5 text-[11px] text-sky-300 hover:bg-sky-400/20 disabled:opacity-40"
                    onclick={() => chooseAllHunks("ours")}
                  >
                    {f.theirsExists ? "Use All Local" : "Keep Local File"}
                  </button>
                {:else}
                  <button
                    class="inline-flex items-center gap-1 rounded-md border border-red-400/35 bg-red-400/15 px-2 py-0.5 text-[11px] text-red-300 hover:bg-red-400/20 disabled:opacity-40"
                    disabled={resolving !== null}
                    onclick={() => void resolveSide(f.path, "ours")}
                  >
                    <IconTrash2 class="size-3" />
                    Delete File (Local)
                  </button>
                {/if}
                {#if f.theirsExists}
                  <button
                    class="rounded-md border border-purple-400/35 bg-purple-400/15 px-2 py-0.5 text-[11px] text-purple-300 hover:bg-purple-400/20 disabled:opacity-40"
                    onclick={() => chooseAllHunks("theirs")}
                  >
                    {f.oursExists ? "Use All Incoming" : "Keep Incoming File"}
                  </button>
                {:else}
                  <button
                    class="inline-flex items-center gap-1 rounded-md border border-red-400/35 bg-red-400/15 px-2 py-0.5 text-[11px] text-red-300 hover:bg-red-400/20 disabled:opacity-40"
                    disabled={resolving !== null}
                    onclick={() => void resolveSide(f.path, "theirs")}
                  >
                    <IconTrash2 class="size-3" />
                    Delete File (Incoming)
                  </button>
                {/if}
                {#if f.oursExists && f.theirsExists}
                  <button
                    class="rounded-md border border-app-border px-2 py-0.5 text-[11px] text-app-muted hover:bg-app-hover hover:text-app-text disabled:opacity-40"
                    onclick={() => chooseAllHunks("both-ot")}
                  >
                    Keep All Both
                  </button>
                {/if}
                <button
                  class="rounded-md border border-app-border px-2 py-0.5 text-[11px] text-app-muted hover:bg-app-hover hover:text-app-text disabled:opacity-40"
                  disabled={!dirty && hunkChoices.size === 0}
                  onclick={() => chooseAllHunks("unset")}
                >
                  Reset
                </button>
              </div>
            </div>

            <!-- Side-by-Side Local (Ours) vs Incoming (Theirs) -->
            <div class="flex min-h-0 border-b border-app-border" style={paneShare("conflict-result", 0.4, true)}>
              <!-- Left Pane: Local (Ours) -->
              <div class="relative flex min-h-0 min-w-0 flex-col border-r border-app-border" style={paneShare("conflict-local", 0.5)}>
                <ResizeHandle id="conflict-local" edge="right" label="local pane" min={160} keep={160} share />
                <div class="flex h-7 shrink-0 items-center justify-between border-b border-app-border bg-sky-400/8 px-3 text-[11px]">
                  <span class="truncate font-medium text-sky-300">
                    Local (Ours) — {conflictState?.oursLabel ?? "HEAD"}
                  </span>
                  {#if det.oursMeta.hash}
                    <span class="ml-2 shrink-0 truncate font-mono text-[10px] text-app-muted">
                      {det.oursMeta.hash.slice(0, 7)} · {det.oursMeta.author}
                    </span>
                  {/if}
                </div>
                <div
                  class="min-h-0 flex-1 overflow-auto bg-app-bg font-mono text-[11px] leading-5"
                  bind:this={leftPaneEl}
                  onscroll={() => syncPaneScroll("left")}
                >
                  {#if !f.oursExists}
                    <div class="flex h-full flex-col items-center justify-center gap-3 p-6 text-center font-sans">
                      <IconTrash2 class="size-7 text-red-400" />
                      <div class="text-xs font-medium text-app-text">Deleted on your local branch</div>
                      <div class="max-w-xs text-[11px] text-app-muted">
                        Choose below to confirm deleting this file, or keep the incoming version on the right.
                      </div>
                      <button
                        class="inline-flex items-center gap-1.5 rounded-md border border-red-400/35 bg-red-400/15 px-3 py-1.5 text-xs font-medium text-red-300 hover:bg-red-400/20 disabled:opacity-50"
                        disabled={resolving !== null}
                        onclick={() => void resolveSide(f.path, "ours")}
                      >
                        <IconTrash2 class="size-3.5" />
                        {resolving === f.path ? "Deleting..." : "Delete File (Keep Local Deletion)"}
                      </button>
                    </div>
                  {:else}
                    {#each sideBySide.segments as seg}
                      {#if seg.kind === "equal"}
                        {#each seg.ours as line}
                          <div class="group flex hover:bg-app-hover/50">
                            <span class="w-10 shrink-0 select-none border-r border-app-border/50 pr-2 text-right text-app-muted/60">
                              {line.num}
                            </span>
                            <span class="flex-1 px-2 whitespace-pre text-app-text/85">{line.text || " "}</span>
                            <button
                              class="shrink-0 px-1 text-app-muted opacity-0 group-hover:opacity-100 hover:text-app-accent"
                              title="Insert this line into Result at cursor"
                              onclick={() => insertLineIntoResult(line.text)}
                            >
                              <IconPlus class="size-3" />
                            </button>
                          </div>
                        {/each}
                      {:else}
                        {@const choice = hunkChoices.get(seg.hunkId) ?? "unset"}
                        {@const localPicked = choice === "ours" || choice === "both-ot" || choice === "both-to"}
                        {@const localDeleted = seg.ours.length === 0}
                        <div
                          data-hunk-id={seg.hunkId}
                          class="border-y {choice === 'none' || (localDeleted && choice === 'ours')
                            ? 'border-red-400/35 bg-red-400/8'
                            : 'border-sky-400/35 bg-sky-400/8'}"
                        >
                          <div class="flex items-center justify-between gap-1.5 border-b border-sky-400/35 bg-sky-400/15 px-2 py-0.5 text-[10px]">
                            <span class="font-medium text-sky-300">
                              Change #{seg.hunkId + 1}{localDeleted ? " · deleted locally" : ""}
                            </span>
                            <div class="flex items-center gap-1">
                              <button
                                class="rounded-md px-1.5 py-0.5 font-sans font-medium transition-colors {localDeleted
                                  ? choice === 'ours'
                                    ? 'bg-red-600 text-white'
                                    : 'border border-red-400/35 bg-red-400/15 text-red-300 hover:bg-red-400/20'
                                  : choice === 'ours'
                                    ? 'bg-sky-600 text-white'
                                    : localPicked
                                      ? 'bg-sky-400/25 text-sky-300'
                                      : 'border border-sky-400/35 bg-app-panel text-sky-300 hover:bg-sky-400/20'}"
                                onclick={() => chooseHunk(seg.hunkId, "ours")}
                              >
                                {localDeleted
                                  ? choice === "ours"
                                    ? "✓ Deleted"
                                    : "Delete Lines"
                                  : choice === "ours"
                                    ? "✓ Local"
                                    : "Take Local"}
                              </button>
                              {#if !localDeleted && seg.theirs.length > 0}
                                <button
                                  class="rounded-md px-1.5 py-0.5 font-sans transition-colors {choice === 'both-ot'
                                    ? 'bg-app-primary text-app-on-primary'
                                    : 'border border-app-border bg-app-panel text-app-muted hover:text-app-text'}"
                                  title="Take Local first, then Incoming"
                                  onclick={() => chooseHunk(seg.hunkId, "both-ot")}
                                >
                                  Both (L+I)
                                </button>
                                <button
                                  class="inline-flex items-center gap-0.5 rounded-md px-1.5 py-0.5 font-sans transition-colors {choice === 'none'
                                    ? 'bg-red-600 text-white'
                                    : 'border border-app-border bg-app-panel text-app-muted hover:border-red-400/35 hover:text-red-300'}"
                                  title="Delete both sides' lines in this change"
                                  onclick={() => chooseHunk(seg.hunkId, "none")}
                                >
                                  <IconTrash2 class="size-2.5" />
                                  {choice === "none" ? "Dropped" : "Drop"}
                                </button>
                              {/if}
                            </div>
                          </div>
                          {#if localDeleted}
                            <div class="px-3 py-1.5 text-[10px] text-red-300/80 italic">
                              (lines deleted on local branch — click Delete Lines to remove them)
                            </div>
                          {:else}
                            {#each seg.ours as line}
                              <div class="group flex bg-sky-400/8 hover:bg-sky-400/20">
                                <span class="w-10 shrink-0 select-none border-r border-sky-400/35 pr-2 text-right text-sky-400/70">
                                  {line.num}
                                </span>
                                <span class="flex-1 px-2 whitespace-pre text-app-text">{line.text || " "}</span>
                                <button
                                  class="shrink-0 px-1 text-sky-300 opacity-0 group-hover:opacity-100 hover:text-app-text"
                                  title="Insert this line into Result at cursor"
                                  onclick={() => insertLineIntoResult(line.text)}
                                >
                                  <IconPlus class="size-3" />
                                </button>
                              </div>
                            {/each}
                          {/if}
                        </div>
                      {/if}
                    {/each}
                  {/if}
                </div>
              </div>

              <!-- Right Pane: Incoming (Theirs) -->
              <div class="flex min-h-0 min-w-0 flex-col" style={paneShare("conflict-local", 0.5, true)}>
                <div class="flex h-7 shrink-0 items-center justify-between border-b border-app-border bg-purple-400/8 px-3 text-[11px]">
                  <span class="truncate font-medium text-purple-300">
                    Incoming (Theirs) — {conflictState?.theirsLabel ?? "Remote"}
                  </span>
                  {#if det.theirsMeta.hash}
                    <span class="ml-2 shrink-0 truncate font-mono text-[10px] text-app-muted">
                      {det.theirsMeta.hash.slice(0, 7)} · {det.theirsMeta.author}
                    </span>
                  {/if}
                </div>
                <div
                  class="min-h-0 flex-1 overflow-auto bg-app-bg font-mono text-[11px] leading-5"
                  bind:this={rightPaneEl}
                  onscroll={() => syncPaneScroll("right")}
                >
                  {#if !f.theirsExists}
                    <div class="flex h-full flex-col items-center justify-center gap-3 p-6 text-center font-sans">
                      <IconTrash2 class="size-7 text-red-400" />
                      <div class="text-xs font-medium text-app-text">Deleted on the incoming branch</div>
                      <div class="max-w-xs text-[11px] text-app-muted">
                        Choose below to delete this file too, or keep your local file on the left.
                      </div>
                      <button
                        class="inline-flex items-center gap-1.5 rounded-md border border-red-400/35 bg-red-400/15 px-3 py-1.5 text-xs font-medium text-red-300 hover:bg-red-400/20 disabled:opacity-50"
                        disabled={resolving !== null}
                        onclick={() => void resolveSide(f.path, "theirs")}
                      >
                        <IconTrash2 class="size-3.5" />
                        {resolving === f.path ? "Deleting..." : "Delete File (Accept Incoming Deletion)"}
                      </button>
                    </div>
                  {:else}
                    {#each sideBySide.segments as seg}
                      {#if seg.kind === "equal"}
                        {#each seg.theirs as line}
                          <div class="group flex hover:bg-app-hover/50">
                            <span class="w-10 shrink-0 select-none border-r border-app-border/50 pr-2 text-right text-app-muted/60">
                              {line.num}
                            </span>
                            <span class="flex-1 px-2 whitespace-pre text-app-text/85">{line.text || " "}</span>
                            <button
                              class="shrink-0 px-1 text-app-muted opacity-0 group-hover:opacity-100 hover:text-app-accent"
                              title="Insert this line into Result at cursor"
                              onclick={() => insertLineIntoResult(line.text)}
                            >
                              <IconPlus class="size-3" />
                            </button>
                          </div>
                        {/each}
                      {:else}
                        {@const choice = hunkChoices.get(seg.hunkId) ?? "unset"}
                        {@const incomingPicked = choice === "theirs" || choice === "both-ot" || choice === "both-to"}
                        {@const incomingDeleted = seg.theirs.length === 0}
                        <div
                          class="border-y {choice === 'none' || (incomingDeleted && choice === 'theirs')
                            ? 'border-red-400/35 bg-red-400/8'
                            : 'border-purple-400/35 bg-purple-400/8'}"
                        >
                          <div class="flex items-center justify-between gap-1.5 border-b border-purple-400/35 bg-purple-400/15 px-2 py-0.5 text-[10px]">
                            <span class="font-medium text-purple-300">
                              Change #{seg.hunkId + 1}{incomingDeleted ? " · deleted remotely" : ""}
                            </span>
                            <div class="flex items-center gap-1">
                              <button
                                class="rounded-md px-1.5 py-0.5 font-sans font-medium transition-colors {incomingDeleted
                                  ? choice === 'theirs'
                                    ? 'bg-red-600 text-white'
                                    : 'border border-red-400/35 bg-red-400/15 text-red-300 hover:bg-red-400/20'
                                  : choice === 'theirs'
                                    ? 'bg-purple-600 text-white'
                                    : incomingPicked
                                      ? 'bg-purple-400/25 text-purple-300'
                                      : 'border border-purple-400/35 bg-app-panel text-purple-300 hover:bg-purple-400/20'}"
                                onclick={() => chooseHunk(seg.hunkId, "theirs")}
                              >
                                {incomingDeleted
                                  ? choice === "theirs"
                                    ? "✓ Deleted"
                                    : "Delete Lines"
                                  : choice === "theirs"
                                    ? "✓ Incoming"
                                    : "Take Incoming"}
                              </button>
                              {#if !incomingDeleted && seg.ours.length > 0}
                                <button
                                  class="rounded-md px-1.5 py-0.5 font-sans transition-colors {choice === 'both-to'
                                    ? 'bg-app-primary text-app-on-primary'
                                    : 'border border-app-border bg-app-panel text-app-muted hover:text-app-text'}"
                                  title="Take Incoming first, then Local"
                                  onclick={() => chooseHunk(seg.hunkId, "both-to")}
                                >
                                  Both (I+L)
                                </button>
                                <button
                                  class="inline-flex items-center gap-0.5 rounded-md px-1.5 py-0.5 font-sans transition-colors {choice === 'none'
                                    ? 'bg-red-600 text-white'
                                    : 'border border-app-border bg-app-panel text-app-muted hover:border-red-400/35 hover:text-red-300'}"
                                  title="Delete both sides' lines in this change"
                                  onclick={() => chooseHunk(seg.hunkId, "none")}
                                >
                                  <IconTrash2 class="size-2.5" />
                                  {choice === "none" ? "Dropped" : "Drop"}
                                </button>
                              {/if}
                            </div>
                          </div>
                          {#if incomingDeleted}
                            <div class="px-3 py-1.5 text-[10px] text-red-300/80 italic">
                              (lines deleted on incoming branch — click Delete Lines to remove them)
                            </div>
                          {:else}
                            {#each seg.theirs as line}
                              <div class="group flex bg-purple-400/8 hover:bg-purple-400/20">
                                <span class="w-10 shrink-0 select-none border-r border-purple-400/35 pr-2 text-right text-purple-400/70">
                                  {line.num}
                                </span>
                                <span class="flex-1 px-2 whitespace-pre text-app-text">{line.text || " "}</span>
                                <button
                                  class="shrink-0 px-1 text-purple-300 opacity-0 group-hover:opacity-100 hover:text-app-text"
                                  title="Insert this line into Result at cursor"
                                  onclick={() => insertLineIntoResult(line.text)}
                                >
                                  <IconPlus class="size-3" />
                                </button>
                              </div>
                            {/each}
                          {/if}
                        </div>
                      {/if}
                    {/each}
                  {/if}
                </div>
              </div>
            </div>

            <!-- Bottom: Live Editable Result -->
            <div class="relative flex min-h-0 flex-col bg-app-bg" style={paneShare("conflict-result", 0.4)}>
              <ResizeHandle id="conflict-result" edge="top" label="result" min={120} keep={100} share />
              <div class="flex h-9 shrink-0 items-center justify-between gap-3 border-b border-app-border bg-app-panel px-3 text-[11px]">
                <div class="flex items-center gap-2">
                  <span class="font-medium text-app-text">Result (Editable Output)</span>
                  {#if customEdited}
                    <span class="rounded-md bg-app-hover px-1.5 py-0.5 text-[10px] text-app-muted">Custom edited</span>
                  {/if}
                  {#if dirty}
                    <span class="size-2 rounded-full bg-amber-400" title="Unsaved changes"></span>
                  {/if}
                </div>
                <div class="flex items-center gap-3">
                  <span class="text-[11px] {hasAnyMarkers ? 'text-amber-400' : 'text-emerald-400'}">
                    {markerCount > 0
                      ? `${markerCount} conflict marker${markerCount === 1 ? "" : "s"} left`
                      : hasAnyMarkers
                        ? "Leftover conflict marker line detected"
                        : "Ready to save"}
                  </span>
                  <button
                    class="flex items-center gap-1.5 rounded-md px-2.5 py-1 text-xs font-medium disabled:opacity-50 {!hasAnyMarkers
                      ? 'bg-emerald-700 text-white hover:bg-emerald-600'
                      : 'bg-app-primary text-app-on-primary hover:brightness-110'}"
                    disabled={saving || resolving !== null}
                    title="Save this Result as the resolved file and stage it (⌘S / Ctrl+S)"
                    onclick={requestSave}
                  >
                    <IconSave class="size-3.5" />
                    {saving
                      ? "Saving..."
                      : selectedResolved
                        ? "Update & Save (⌘S)"
                        : !hasAnyMarkers
                          ? "Apply Result & Resolve (⌘S)"
                          : "Save & Mark Resolved (⌘S)"}
                  </button>
                </div>
              </div>

              <textarea
                class="min-h-0 w-full flex-1 resize-none bg-app-bg p-3 font-mono text-xs leading-5 text-app-text outline-none select-text"
                spellcheck={false}
                bind:value={editorContent}
                bind:this={editorEl}
                oninput={() => (customEdited = true)}
                onkeydown={onEditorKeydown}
              ></textarea>

              <div class="flex shrink-0 flex-wrap items-center justify-between gap-2 border-t border-app-border bg-app-panel px-3 py-1.5 text-[11px] text-app-muted">
                <span>
                  Pick hunks above, insert individual lines (+), or edit freely here.
                </span>
                <span class="font-mono text-[10px] text-app-muted/90">
                  {isMac
                    ? "⌥↑↓ Diff · ⌥1 Local · ⌥2 Incoming · ⌥3 Both · ⌥⌫ Drop · ⌘S Save"
                    : "Alt+↑↓ Diff · Alt+1 Local · Alt+2 Incoming · Alt+3 Both · Alt+Backspace Drop · Ctrl+S Save"}
                </span>
              </div>
              {#if confirmSave}
                <div class="flex shrink-0 items-center gap-2 border-t border-app-border bg-amber-400/15 px-3 py-1.5 text-xs text-amber-300">
                  <span class="min-w-0 flex-1">Conflict markers are still present — saving will commit them as-is.</span>
                  <button
                    class="shrink-0 rounded-md bg-amber-400/15 px-2 py-0.5 text-[11px] text-amber-300 hover:bg-amber-400/20"
                    onclick={() => void doSave()}
                  >
                    Save anyway
                  </button>
                  <button
                    class="shrink-0 rounded-md border border-app-border px-2 py-0.5 text-[11px] text-app-muted hover:bg-app-hover hover:text-app-text"
                    onclick={() => (confirmSave = false)}
                  >
                    Cancel
                  </button>
                </div>
              {/if}
            </div>
          {/if}
        </div>
      {:else}
        <div class="flex flex-1 items-center justify-center text-sm text-app-muted">Select a file to resolve</div>
      {/if}
    </div>
  </div>
</div>
