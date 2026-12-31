<script lang="ts">
  import ResizeHandle from "./ResizeHandle.svelte";
  import { panelWidth } from "../panelSize.svelte";
  import { untrack } from "svelte";
  import { GitService } from "../../../bindings/gitgummy";
  import type { WorkingStatus } from "../../../bindings/gitgummy/internal/git/models";
  import { composeMessage, parseMessage } from "../message";
  import FileStatusBadge from "./FileStatusBadge.svelte";
  import IconAlertCircle from "~icons/lucide/alert-circle";
  import IconAlertTriangle from "~icons/lucide/alert-triangle";
  import IconCheck from "~icons/lucide/check";
  import IconCheckCheck from "~icons/lucide/check-check";
  import IconChevronDown from "~icons/lucide/chevron-down";
  import IconChevronRight from "~icons/lucide/chevron-right";
  import IconCircleCheck from "~icons/lucide/circle-check";
  import IconCircleDashed from "~icons/lucide/circle-dashed";
  import IconFileDiff from "~icons/lucide/file-diff";
  import IconGitCommitHorizontal from "~icons/lucide/git-commit-horizontal";
  import IconGitMerge from "~icons/lucide/git-merge";
  import IconListMinus from "~icons/lucide/list-minus";
  import IconListPlus from "~icons/lucide/list-plus";
  import IconLoaderCircle from "~icons/lucide/loader-circle";
  import IconMessageSquareText from "~icons/lucide/message-square-text";
  import IconMinus from "~icons/lucide/minus";
  import IconPanelRightClose from "~icons/lucide/panel-right-close";
  import IconPencilLine from "~icons/lucide/pencil-line";
  import IconPlus from "~icons/lucide/plus";
  import IconUpload from "~icons/lucide/upload";

  let {
    repoPath,
    work,
    onClose,
    activeKey,
    onOpenFile,
    onOpenConflicts,
    onStatusChanged,
    onCommitted,
  }: {
    repoPath: string;
    work: WorkingStatus | null;
    onClose: () => void;
    activeKey: string;
    /** area: "staged", "unstaged" or "untracked". */
    onOpenFile: (path: string, area: string, status?: string) => void;
    /** Opens the merge conflicts view, optionally with this file pre-selected. */
    onOpenConflicts: (path: string) => void;
    /** Re-read the working tree status after staging or unstaging. */
    onStatusChanged: () => Promise<void>;
    /** Called after a successful commit; with push set, the caller pushes next. */
    onCommitted: (push: boolean) => void | Promise<void>;
  } = $props();

  type Mode = "commit" | "push" | "amend";
  const MODE_KEY = "gitgummy.commitMode";
  const modes: { id: Mode; label: string; hint: string }[] = [
    { id: "commit", label: "Commit", hint: "Commit the staged changes (all changes if none are staged)" },
    { id: "push", label: "Commit & Push", hint: "Commit, then push" },
    { id: "amend", label: "Amend", hint: "Add the staged changes to the last commit and replace its message" },
  ];
  const savedMode = localStorage.getItem(MODE_KEY);
  let mode = $state<Mode>(savedMode === "push" || savedMode === "amend" ? savedMode : "commit");
  let modeMenuOpen = $state(false);
  let modeGroupEl: HTMLDivElement | undefined = $state();

  // Amending starts from the last commit's message; remember what was filled
  // in so switching back only clears it when the user did not edit it.
  let prefilled: { summary: string; description: string } | null = null;
  let headPushed = $state(false);

  function selectMode(next: Mode) {
    modeMenuOpen = false;
    if (next === mode) return;
    mode = next;
    localStorage.setItem(MODE_KEY, next);
    if (next !== "amend" && prefilled && summary === prefilled.summary && description === prefilled.description) {
      summary = "";
      description = "";
      prefilled = null;
    }
  }

  async function prefillFromHead() {
    headPushed = false;
    const path = repoPath;
    GitService.GetRewordInfo(path, "HEAD")
      .then((info) => {
        if (path === repoPath) headPushed = info.pushed;
      })
      .catch(() => {});
    if (summary.trim() || description.trim()) return;
    try {
      const parsed = parseMessage(await GitService.GetCommitMessage(path, "HEAD"));
      if (path !== repoPath || mode !== "amend" || summary.trim() || description.trim()) return;
      summary = parsed.subject;
      description = composeMessage({ subject: "", body: parsed.body, trailers: parsed.trailers });
      prefilled = { summary, description };
    } catch {
      // No commits yet: nothing to amend; git reports it on submit.
    }
  }

  // Prefill when amend is chosen, or right away if it was the saved choice.
  // Only `mode` is a dependency; typing must not refetch.
  $effect(() => {
    if (mode === "amend") untrack(() => void prefillFromHead());
  });

  const busyLabel = $derived(mode === "amend" ? "Amending..." : "Committing...");

  let summary = $state("");
  let description = $state("");
  let committing = $state(false);
  let commitError = $state("");

  async function commit() {
    if (!summary.trim() || committing) return;
    committing = true;
    commitError = "";
    try {
      await GitService.Commit(repoPath, summary, description, mode === "amend", stageAllFirst);
      summary = "";
      description = "";
      prefilled = null;
      await onCommitted(mode === "push");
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

  // A file can be in both lists: part of its changes staged, part not.
  type Entry = {
    path: string;
    origPath: string;
    code: string;
    area: "staged" | "unstaged" | "untracked" | "conflict";
  };

  // Git's unmerged porcelain codes (UU, AA, DD, AU, UA, DU, UD): these files
  // belong to the conflicts section, never to the staged/unstaged lists.
  const CONFLICT_CODES = new Set(["UU", "AA", "DD", "AU", "UA", "DU", "UD"]);
  const isConflictEntry = (f: { index: string; worktree: string }) => CONFLICT_CODES.has(f.index + f.worktree);
  const conflictedFiles = $derived(
    (work?.files ?? [])
      .filter(isConflictEntry)
      .map((f): Entry => ({ path: f.path, origPath: f.origPath, code: f.index + f.worktree, area: "conflict" })),
  );
  const conflictedCount = $derived(conflictedFiles.length);
  // Set while a merge, rebase or cherry-pick waits to be finished in the conflicts screen.
  const operationName = $derived(work?.operation && work.operation !== "unmerged" ? work.operation : "");
  const stagedList = $derived(
    (work?.files ?? [])
      .filter((f) => f.index !== " " && f.index !== "?" && !isConflictEntry(f))
      .map((f): Entry => ({ path: f.path, origPath: f.origPath, code: f.index, area: "staged" })),
  );
  const unstagedList = $derived(
    (work?.files ?? [])
      .filter((f) => f.worktree !== " " && !isConflictEntry(f))
      .map(
        (f): Entry =>
          f.worktree === "?"
            ? { path: f.path, origPath: "", code: "U", area: "untracked" }
            : { path: f.path, origPath: "", code: f.worktree, area: "unstaged" },
      ),
  );
  const hasChanges = $derived((work?.files ?? []).length > 0);

  let staging = $state(false);
  let stageError = $state("");

  async function runStage(op: () => Promise<void>) {
    if (staging) return;
    staging = true;
    stageError = "";
    try {
      await op();
      await onStatusChanged();
    } catch (err) {
      stageError = err instanceof Error ? err.message : String(err);
    } finally {
      staging = false;
    }
  }

  const stage = (e: Entry) => runStage(() => GitService.StageFiles(repoPath, [e.path]));
  // A staged rename is undone only with both its paths.
  const unstage = (e: Entry) =>
    runStage(() => GitService.UnstageFiles(repoPath, e.origPath ? [e.path, e.origPath] : [e.path]));
  const stageAll = () => runStage(() => GitService.StageAll(repoPath));
  const unstageAll = () => runStage(() => GitService.UnstageAll(repoPath));

  // Commits take what is staged. With nothing staged, the button stages
  // everything first, so a one-click commit still works.
  const stageAllFirst = $derived(stagedList.length === 0);
  const count = $derived(stageAllFirst ? (work?.total ?? 0) : stagedList.length);
  const files = $derived(`${count} ${count === 1 ? "file" : "files"}`);
  const actionLabel = $derived.by(() => {
    if (mode === "amend") return stageAllFirst ? "Stage all & amend" : `Amend ${files}`;
    if (stageAllFirst) return mode === "push" ? `Stage all & push ${files}` : `Stage all & commit ${files}`;
    return mode === "push" ? `Commit & push ${files}` : `Commit ${files}`;
  });

  const baseName = (p: string) => p.slice(p.lastIndexOf("/") + 1);
  const dirName = (p: string) => (p.includes("/") ? p.slice(0, p.lastIndexOf("/")) : "");

  type VirtualRow =
    | {
        kind: "header";
        id: string;
        title: string;
        count: number;
        actionLabel: string;
        action: () => void;
        icon: "conflicts" | "unstaged" | "staged";
        actionIcon: "merge" | "plus" | "minus";
      }
    | { kind: "empty"; id: string; label: string; icon: "check" | "dashed" }
    | { kind: "file"; id: string; entry: Entry }
    | { kind: "conflict"; id: string; entry: Entry };

  const ROW_H = 32;
  const OVERSCAN = 15;
  let scrollTop = $state(0);
  let viewH = $state(0);

  const virtualRows = $derived.by((): VirtualRow[] => {
    const out: VirtualRow[] = [];
    if (conflictedFiles.length > 0) {
      out.push({
        kind: "header",
        id: "hdr:conflicts",
        title: "Conflicts",
        count: conflictedFiles.length,
        actionLabel: "Resolve",
        action: () => onOpenConflicts(""),
        icon: "conflicts",
        actionIcon: "merge",
      });
      for (const e of conflictedFiles) out.push({ kind: "conflict", id: `f:conflict:${e.path}`, entry: e });
    }
    out.push({
      kind: "header",
      id: "hdr:unstaged",
      title: "Unstaged",
      count: unstagedList.length,
      actionLabel: "Stage all",
      action: stageAll,
      icon: "unstaged",
      actionIcon: "plus",
    });
    if (unstagedList.length === 0) {
      out.push({ kind: "empty", id: "empty:unstaged", label: "No unstaged changes", icon: "check" });
    } else {
      for (const e of unstagedList) out.push({ kind: "file", id: `f:${e.area}:${e.path}`, entry: e });
    }
    out.push({
      kind: "header",
      id: "hdr:staged",
      title: "Staged",
      count: stagedList.length,
      actionLabel: "Unstage all",
      action: unstageAll,
      icon: "staged",
      actionIcon: "minus",
    });
    if (stagedList.length === 0) {
      out.push({ kind: "empty", id: "empty:staged", label: "Nothing staged yet", icon: "dashed" });
    } else {
      for (const e of stagedList) out.push({ kind: "file", id: `f:${e.area}:${e.path}`, entry: e });
    }
    return out;
  });

  const start = $derived(Math.max(0, Math.floor(scrollTop / ROW_H) - OVERSCAN));
  const end = $derived(Math.min(virtualRows.length, Math.ceil((scrollTop + (viewH || 600)) / ROW_H) + OVERSCAN));
  const visibleRows = $derived(virtualRows.slice(start, end));
</script>

<svelte:window
  onpointerdown={(e) => {
    if (modeMenuOpen && modeGroupEl && !modeGroupEl.contains(e.target as Node)) modeMenuOpen = false;
  }}
  onkeydown={(e) => {
    if (modeMenuOpen && e.key === "Escape") modeMenuOpen = false;
  }}
/>

<aside
  class="relative flex w-[min(29rem,35vw)] max-w-[46vw] min-w-72 shrink-0 flex-col border-l border-app-border bg-app-panel"
  style={panelWidth("details")}
  aria-busy={staging || committing}
>
  <ResizeHandle id="details" edge="left" label="details panel" min={288} keep={320} />
  <div class="flex h-11 shrink-0 items-center gap-2.5 border-b border-app-border bg-app-panel px-3">
    <span class="grid size-7 shrink-0 place-items-center rounded-lg bg-app-accent-wash text-app-accent">
      <IconFileDiff class="size-4" />
    </span>
    <h2 class="truncate text-[13px] font-semibold tracking-[-0.01em] text-app-text">Working changes</h2>
    {#if work?.total}
      <span class="rounded-full border border-app-border bg-app-bg px-1.5 py-px font-mono text-[10px] tabular-nums text-app-muted">
        {work.total}
      </span>
    {/if}
    <div class="flex-1"></div>
    <button
      type="button"
      class="flex size-7 shrink-0 items-center justify-center rounded-md text-app-muted transition-colors hover:bg-app-hover hover:text-app-text"
      title="Close changes panel"
      aria-label="Close changes panel"
      onclick={onClose}
    >
      <IconPanelRightClose class="size-4" />
    </button>
  </div>

  {#snippet fileRow(e: Entry)}
    {@const key = `wip:${e.area}:${e.path}`}
    {@const active = activeKey === key}
    <div
      class="group flex items-center gap-1 pr-1.5 transition-colors {active
        ? 'bg-app-accent-wash shadow-[inset_2px_0_0_var(--color-app-accent)]'
        : 'hover:bg-app-hover'}"
      style="height: {ROW_H}px"
    >
      <button
        type="button"
        class="flex h-full min-w-0 flex-1 items-center gap-2.5 pl-3 text-left text-xs"
        title={e.origPath ? `${e.origPath} → ${e.path}` : e.path}
        aria-current={active ? "true" : undefined}
        onclick={() => onOpenFile(e.path, e.area, e.code)}
        ondblclick={() => (e.area === "staged" ? unstage(e) : stage(e))}
      >
        <FileStatusBadge status={e.code} />
        <span class="min-w-0 flex-1 truncate">
          <span class="font-medium text-app-text">{baseName(e.path)}</span>
          {#if dirName(e.path)}
            <span class="ml-1.5 text-[11px] text-app-muted">{dirName(e.path)}</span>
          {/if}
        </span>
      </button>
      <button
        type="button"
        class="mr-0.5 flex size-6 shrink-0 items-center justify-center rounded-md text-app-muted opacity-60 transition-all hover:bg-app-border/70 hover:text-app-text hover:opacity-100 focus-visible:opacity-100 disabled:opacity-30 group-hover:opacity-100"
        title={e.area === "staged" ? `Unstage ${e.path}` : `Stage ${e.path}`}
        aria-label={e.area === "staged" ? `Unstage ${e.path}` : `Stage ${e.path}`}
        disabled={staging || committing}
        onclick={() => (e.area === "staged" ? unstage(e) : stage(e))}
      >
        {#if e.area === "staged"}<IconMinus class="size-3.5" />{:else}<IconPlus class="size-3.5" />{/if}
      </button>
    </div>
  {/snippet}

  {#snippet conflictRow(e: Entry)}
    <div class="group flex items-center hover:bg-app-hover" style="height: {ROW_H}px">
      <button
        type="button"
        class="flex h-full min-w-0 flex-1 items-center gap-2.5 pl-3 text-left text-xs"
        title={e.path}
        onclick={() => onOpenConflicts(e.path)}
      >
        <FileStatusBadge status="!" />
        <span class="min-w-0 flex-1 truncate">
          <span class="font-medium text-app-text">{baseName(e.path)}</span>
          {#if dirName(e.path)}
            <span class="ml-1.5 text-[11px] text-app-muted">{dirName(e.path)}</span>
          {/if}
        </span>
        <IconChevronRight class="mr-2 size-3.5 shrink-0 text-app-muted opacity-0 transition-opacity group-hover:opacity-70" />
      </button>
    </div>
  {/snippet}

  {#if !hasChanges}
    <div class="flex flex-1 flex-col items-center justify-center gap-2 px-6 text-center">
      <span class="grid size-10 place-items-center rounded-xl bg-app-accent-wash text-app-accent">
        <IconCircleCheck class="size-5" />
      </span>
      <div class="text-[13px] font-medium text-app-text">
        {operationName ? "All conflicts are resolved" : "Working tree clean"}
      </div>
      <p class="max-w-56 text-[11px] leading-relaxed text-app-muted">
        {operationName ? `Finish the ${operationName} below to complete it.` : "No local changes to review or commit."}
      </p>
    </div>
  {:else}
    <div
      class="min-h-0 flex-1 overflow-y-auto"
      bind:clientHeight={viewH}
      onscroll={(e) => (scrollTop = e.currentTarget.scrollTop)}
    >
      <div class="relative" style="height: {virtualRows.length * ROW_H}px">
        <div class="absolute inset-x-0" style="top: {start * ROW_H}px">
          {#each visibleRows as row (row.id)}
            {#if row.kind === "header"}
              <div
                class="flex items-center justify-between gap-2 border-y border-app-border/50 bg-app-bar/35 px-3"
                style="height: {ROW_H}px"
              >
                <div class="flex min-w-0 items-center gap-2">
                  <span class="grid size-5 shrink-0 place-items-center rounded-md border border-app-border/70 bg-app-bg text-app-muted">
                    {#if row.icon === "conflicts"}
                      <IconAlertTriangle class="size-3 text-amber-400" />
                    {:else if row.icon === "unstaged"}
                      <IconPencilLine class="size-3" />
                    {:else}
                      <IconCheckCheck class="size-3" />
                    {/if}
                  </span>
                  <span class="truncate text-[11px] font-semibold tracking-wide text-app-text uppercase">
                    {row.title}
                  </span>
                  <span class="rounded-full bg-app-bg px-1.5 py-px font-mono text-[10px] tabular-nums text-app-muted">
                    {row.count.toLocaleString()}
                  </span>
                </div>
                {#if row.count > 0}
                  <button
                    type="button"
                    class="inline-flex h-6 shrink-0 items-center gap-1 rounded-md border border-app-border/80 bg-app-bg px-2 text-[11px] font-medium text-app-muted transition-colors hover:border-app-accent/40 hover:bg-app-hover hover:text-app-text disabled:opacity-40"
                    disabled={staging || committing}
                    onclick={row.action}
                  >
                    {#if row.actionIcon === "merge"}
                      <IconGitMerge class="size-3" />
                    {:else if row.actionIcon === "plus"}
                      <IconListPlus class="size-3" />
                    {:else}
                      <IconListMinus class="size-3" />
                    {/if}
                    {row.actionLabel}
                  </button>
                {/if}
              </div>
            {:else if row.kind === "empty"}
              <div class="flex items-center gap-2 px-3 text-[11px] text-app-muted" style="height: {ROW_H}px">
                {#if row.icon === "check"}
                  <IconCircleCheck class="size-3.5 shrink-0" />
                {:else}
                  <IconCircleDashed class="size-3.5 shrink-0" />
                {/if}
                <span>{row.label}</span>
              </div>
            {:else if row.kind === "conflict"}
              {@render conflictRow(row.entry)}
            {:else}
              {@render fileRow(row.entry)}
            {/if}
          {/each}
        </div>
      </div>
    </div>
    {#if stageError}
      <div class="shrink-0 border-t border-app-border px-3 py-2" role="alert">
        <div class="flex items-start gap-2 rounded-lg border border-red-400/30 bg-red-400/10 px-2.5 py-2 text-[11px] break-words text-red-300">
          <IconAlertCircle class="mt-0.5 size-3.5 shrink-0" />
          <span>{stageError}</span>
        </div>
      </div>
    {/if}
  {/if}

  {#if conflictedCount > 0 || operationName}
    <div class="shrink-0 space-y-2.5 border-t border-app-border bg-app-bar/45 p-3 text-xs">
      <p class="flex items-start gap-2 leading-relaxed text-app-text">
        {#if conflictedCount > 0}
          <IconAlertTriangle class="mt-0.5 size-3.5 shrink-0 text-amber-400" />
          <span>
            {conflictedCount} {conflictedCount === 1 ? "file has" : "files have"} conflicts to resolve before you can commit.
          </span>
        {:else}
          <IconCircleCheck class="mt-0.5 size-3.5 shrink-0 text-emerald-400" />
          <span>All conflicts are resolved. Finish the {operationName} to commit it.</span>
        {/if}
      </p>
      <button
        type="button"
        class="inline-flex h-8 w-full items-center justify-center gap-2 rounded-lg bg-app-primary px-3 text-xs font-semibold text-app-on-primary transition hover:brightness-110"
        onclick={() => onOpenConflicts("")}
      >
        <IconGitMerge class="size-3.5" />
        {conflictedCount > 0 ? "Resolve conflicts" : `Finish ${operationName}`}
      </button>
    </div>
  {:else if hasChanges}
    <form
      class="shrink-0 space-y-2.5 border-t border-app-border bg-app-bar/45 p-3"
      onsubmit={(e) => {
        e.preventDefault();
        void commit();
      }}
    >
      <div class="flex items-center justify-between gap-2">
        <span class="flex items-center gap-1.5 text-[11px] font-semibold tracking-wide text-app-muted uppercase">
          <IconMessageSquareText class="size-3.5" />
          Commit message
        </span>
        <div class="relative" bind:this={modeGroupEl}>
          <button
            type="button"
            class="inline-flex h-6 items-center gap-1.5 rounded-md border border-app-border bg-app-bg px-2 text-[11px] font-medium text-app-text transition-colors hover:border-app-accent/40 hover:bg-app-hover disabled:opacity-50"
            disabled={committing}
            title="Choose commit action"
            aria-haspopup="menu"
            aria-expanded={modeMenuOpen}
            onclick={() => (modeMenuOpen = !modeMenuOpen)}
          >
            {#if mode === "push"}
              <IconUpload class="size-3" />
            {:else if mode === "amend"}
              <IconPencilLine class="size-3" />
            {:else}
              <IconGitCommitHorizontal class="size-3" />
            {/if}
            <span>{modes.find((m) => m.id === mode)?.label}</span>
            <IconChevronDown class="size-3 text-app-muted" />
          </button>
          {#if modeMenuOpen}
            <div
              class="absolute right-0 bottom-full z-50 mb-1 w-64 rounded-lg border border-app-border bg-app-panel p-1 shadow-xl"
              role="menu"
            >
              {#each modes as m (m.id)}
                <button
                  type="button"
                  role="menuitemradio"
                  aria-checked={mode === m.id}
                  class="flex w-full items-start gap-2.5 rounded-md px-2 py-2 text-left transition-colors {mode === m.id
                    ? 'bg-app-accent-wash'
                    : 'hover:bg-app-hover'}"
                  onclick={() => selectMode(m.id)}
                >
                  <span
                    class="mt-0.5 grid size-7 shrink-0 place-items-center rounded-md border border-app-border/70 bg-app-bg {mode === m.id
                      ? 'text-app-accent'
                      : 'text-app-muted'}"
                  >
                    {#if m.id === "push"}
                      <IconUpload class="size-3.5" />
                    {:else if m.id === "amend"}
                      <IconPencilLine class="size-3.5" />
                    {:else}
                      <IconGitCommitHorizontal class="size-3.5" />
                    {/if}
                  </span>
                  <span class="flex min-w-0 flex-1 flex-col">
                    <span class="text-[12px] font-medium text-app-text">{m.label}</span>
                    <span class="mt-0.5 text-[11px] leading-snug text-app-muted">{m.hint}</span>
                  </span>
                  {#if mode === m.id}
                    <IconCheck class="mt-1 size-3.5 shrink-0 text-app-accent" />
                  {/if}
                </button>
              {/each}
            </div>
          {/if}
        </div>
      </div>
      <input
        class="h-9 w-full rounded-lg border border-app-border bg-app-bg px-2.5 text-[13px] font-medium text-app-text outline-none placeholder:font-normal placeholder:text-app-muted focus:border-app-accent focus:ring-2 focus:ring-app-accent/15"
        placeholder="Summary"
        aria-label="Commit summary"
        bind:value={summary}
        onkeydown={onSummaryKey}
        disabled={committing}
      />
      <textarea
        class="h-16 w-full resize-none rounded-lg border border-app-border bg-app-bg px-2.5 py-2 text-xs leading-relaxed text-app-text outline-none placeholder:text-app-muted focus:border-app-accent focus:ring-2 focus:ring-app-accent/15"
        placeholder="Add a description (optional)"
        aria-label="Commit description"
        bind:value={description}
        onkeydown={onSummaryKey}
        disabled={committing}
      ></textarea>
      {#if commitError}
        <div
          class="flex max-h-20 items-start gap-2 overflow-y-auto rounded-lg border border-red-400/30 bg-red-400/10 px-2.5 py-2 text-[11px] break-words text-red-300"
          role="alert"
        >
          <IconAlertCircle class="mt-0.5 size-3.5 shrink-0" />
          <span>{commitError}</span>
        </div>
      {/if}
      {#if mode === "amend" && headPushed}
        <div
          class="flex items-start gap-2 rounded-lg border border-amber-400/30 bg-amber-400/10 px-2.5 py-2 text-[11px] leading-relaxed text-amber-300"
        >
          <IconAlertTriangle class="mt-0.5 size-3.5 shrink-0" />
          <span>The last commit is already on a remote: pushing the amended commit needs a force push.</span>
        </div>
      {/if}
      <button
        type="submit"
        class="inline-flex h-9 w-full items-center justify-center gap-2 rounded-lg bg-app-primary px-3 text-[13px] font-semibold text-app-on-primary transition hover:brightness-110 disabled:opacity-50 disabled:hover:brightness-100"
        disabled={!summary.trim() || committing}
        title={`${modes.find((m) => m.id === mode)?.hint} (Cmd/Ctrl + Enter)`}
      >
        {#if committing}
          <IconLoaderCircle class="size-4 animate-spin" />
        {:else if mode === "push"}
          <IconUpload class="size-4" />
        {:else if mode === "amend"}
          <IconPencilLine class="size-4" />
        {:else}
          <IconGitCommitHorizontal class="size-4" />
        {/if}
        <span>{committing ? busyLabel : actionLabel}</span>
      </button>
    </form>
  {/if}
</aside>
