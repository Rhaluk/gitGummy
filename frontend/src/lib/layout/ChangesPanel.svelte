<script lang="ts">
  import ResizeHandle from "./ResizeHandle.svelte";
  import { panelWidth } from "../panelSize.svelte";
  import { untrack } from "svelte";
  import { GitService } from "../../../bindings/gitgummy";
  import type { WorkingStatus } from "../../../bindings/gitgummy/internal/git/models";
  import { composeMessage, parseMessage } from "../message";
  import IconX from "~icons/lucide/x";
  import IconCheck from "~icons/lucide/check";
  import IconChevronDown from "~icons/lucide/chevron-down";
  import IconPlus from "~icons/lucide/plus";
  import IconMinus from "~icons/lucide/minus";
  import IconAlertTriangle from "~icons/lucide/alert-triangle";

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
    onOpenFile: (path: string, area: string) => void;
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
  const actionLabel = $derived(
    mode === "amend"
      ? stageAllFirst
        ? "Stage all & amend"
        : `Amend with ${files}`
      : `${stageAllFirst ? "Stage all & " : ""}${mode === "push" ? "Commit & Push" : stageAllFirst ? "commit" : "Commit"} ${files}`,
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

  type VirtualRow =
    | { kind: "header"; id: string; title: string; count: number; actionLabel: string; action: () => void }
    | { kind: "empty"; id: string }
    | { kind: "file"; id: string; entry: Entry }
    | { kind: "conflict"; id: string; entry: Entry };

  const ROW_H = 28;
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
    });
    if (unstagedList.length === 0) {
      out.push({ kind: "empty", id: "empty:unstaged" });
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
    });
    if (stagedList.length === 0) {
      out.push({ kind: "empty", id: "empty:staged" });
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
  class="relative flex w-[min(28rem,34vw)] max-w-[45vw] min-w-72 shrink-0 flex-col border-l border-app-border bg-app-panel"
  style={panelWidth("details")}
>
  <ResizeHandle id="details" edge="left" label="details panel" min={288} keep={320} />
  <div class="flex h-8 shrink-0 items-center justify-between border-b border-app-border px-3">
    <span class="font-mono text-[11px] tracking-wide text-app-muted">
      CHANGES{work?.total ? ` · ${work.total}` : ""}
    </span>
    <button class="rounded-md p-1 text-app-muted hover:bg-app-hover hover:text-app-text" title="Close" onclick={onClose}>
      <IconX class="size-3.5" />
    </button>
  </div>

  {#snippet fileRow(e: Entry)}
    {@const key = `wip:${e.area}:${e.path}`}
    <div
      class="group flex items-center pr-1.5 hover:bg-app-hover {activeKey === key ? 'bg-app-accent/15' : ''}"
      style="height: {ROW_H}px"
    >
      <button
        class="flex h-full min-w-0 flex-1 items-center gap-2 pl-3 text-left text-xs"
        title={e.origPath ? `${e.origPath} → ${e.path}` : e.path}
        onclick={() => onOpenFile(e.path, e.area)}
        ondblclick={() => (e.area === "staged" ? unstage(e) : stage(e))}
      >
        <span class="w-3 shrink-0 text-center font-mono font-semibold {codeColor[e.code] ?? 'text-app-muted'}">
          {e.code}
        </span>
        <span class="shrink-0 text-app-text">{baseName(e.path)}</span>
        <span class="min-w-0 truncate text-app-muted">{dirName(e.path)}</span>
      </button>
      <button
        class="shrink-0 rounded-md p-0.5 text-app-muted opacity-0 group-hover:opacity-100 hover:bg-app-border hover:text-app-text focus:opacity-100 disabled:opacity-30"
        title={e.area === "staged" ? "Unstage" : "Stage"}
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
        class="flex h-full min-w-0 flex-1 items-center gap-2 pl-3 text-left text-xs"
        title={e.path}
        onclick={() => onOpenConflicts(e.path)}
      >
        <span class="w-3 shrink-0 text-center font-mono font-semibold text-amber-400">!</span>
        <span class="shrink-0 text-app-text">{baseName(e.path)}</span>
        <span class="min-w-0 truncate text-app-muted">{dirName(e.path)}</span>
      </button>
    </div>
  {/snippet}

  {#if !hasChanges}
    <div class="flex flex-1 items-center justify-center text-sm text-app-muted">Working tree clean</div>
  {:else}
    <div
      class="min-h-0 flex-1 overflow-y-auto pb-1"
      bind:clientHeight={viewH}
      onscroll={(e) => (scrollTop = e.currentTarget.scrollTop)}
    >
      <div class="relative" style="height: {virtualRows.length * ROW_H}px">
        <div class="absolute inset-x-0" style="top: {start * ROW_H}px">
          {#each visibleRows as row (row.id)}
            {#if row.kind === "header"}
              <div class="flex items-center justify-between px-3" style="height: {ROW_H}px">
                <span class="text-[11px] font-medium tracking-wide text-app-muted uppercase">
                  {row.title} ({row.count.toLocaleString()})
                </span>
                {#if row.count > 0}
                  <button
                    class="rounded-md px-1.5 py-0.5 text-[11px] text-app-muted hover:bg-app-hover hover:text-app-text disabled:opacity-40"
                    disabled={staging || committing}
                    onclick={row.action}
                  >
                    {row.actionLabel}
                  </button>
                {/if}
              </div>
            {:else if row.kind === "empty"}
              <div class="flex items-center px-3 text-[11px] text-app-muted/70" style="height: {ROW_H}px">
                Nothing here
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
      <div class="shrink-0 border-t border-app-border px-3 py-1 text-xs break-words text-red-300">{stageError}</div>
    {/if}
  {/if}

  {#if conflictedCount > 0 || operationName}
    <div class="shrink-0 space-y-2 border-t border-app-border p-3 text-xs">
      <p class="flex items-center gap-2 text-app-text">
        {#if conflictedCount > 0}
          <IconAlertTriangle class="size-3.5 shrink-0 text-amber-400" />
          {conflictedCount} {conflictedCount === 1 ? "file has" : "files have"} conflicts to resolve before you can commit.
        {:else}
          <IconCheck class="size-3.5 shrink-0 text-emerald-400" />
          All conflicts are resolved. Finish the {operationName} to commit it.
        {/if}
      </p>
      <button
        type="button"
        class="w-full rounded-md bg-app-primary px-3 py-1.5 text-sm font-medium text-app-on-primary hover:brightness-110"
        onclick={() => onOpenConflicts("")}
      >
        {conflictedCount > 0 ? "Resolve conflicts" : `Finish ${operationName}`}
      </button>
    </div>
  {:else if hasChanges}
    <form
      class="shrink-0 space-y-2 border-t border-app-border p-3"
      onsubmit={(e) => {
        e.preventDefault();
        void commit();
      }}
    >
      <input
        class="w-full rounded-md border border-app-border bg-app-bg px-2 py-1.5 text-sm text-app-text outline-none placeholder:text-app-muted focus:border-app-accent"
        placeholder="Commit message"
        bind:value={summary}
        onkeydown={onSummaryKey}
        disabled={committing}
      />
      <textarea
        class="h-16 w-full resize-none rounded-md border border-app-border bg-app-bg px-2 py-1.5 text-xs text-app-text outline-none placeholder:text-app-muted focus:border-app-accent"
        placeholder="Description (optional)"
        bind:value={description}
        onkeydown={onSummaryKey}
        disabled={committing}
      ></textarea>
      {#if commitError}
        <div class="max-h-16 overflow-y-auto text-xs break-words text-red-300">{commitError}</div>
      {/if}
      {#if mode === "amend" && headPushed}
        <div class="text-xs text-amber-400">
          The last commit is already on a remote: pushing the amended commit needs a force push.
        </div>
      {/if}
      <div class="relative flex" bind:this={modeGroupEl}>
        <button
          type="submit"
          class="flex-1 rounded-l bg-app-primary px-3 py-1.5 text-sm font-medium text-app-on-primary hover:brightness-110 disabled:opacity-50 disabled:hover:brightness-100"
          disabled={!summary.trim() || committing}
          title={modes.find((m) => m.id === mode)?.hint}
        >
          {committing ? busyLabel : actionLabel}
        </button>
        <button
          type="button"
          class="rounded-r border-l border-app-on-primary/25 bg-app-primary px-2 text-app-on-primary hover:brightness-110 disabled:opacity-50"
          disabled={committing}
          title="Choose commit action"
          aria-haspopup="menu"
          aria-expanded={modeMenuOpen}
          onclick={() => (modeMenuOpen = !modeMenuOpen)}
        >
          <IconChevronDown class="size-4" />
        </button>
        {#if modeMenuOpen}
          <div
            class="absolute right-0 bottom-full z-50 mb-1 w-64 rounded-md border border-app-border bg-app-panel py-1 shadow-xl"
            role="menu"
          >
            {#each modes as m (m.id)}
              <button
                type="button"
                role="menuitemradio"
                aria-checked={mode === m.id}
                class="flex w-full items-start gap-2 px-3 py-1.5 text-left hover:bg-app-hover"
                onclick={() => selectMode(m.id)}
              >
                <span class="mt-0.5 size-3.5 shrink-0 text-app-accent">
                  {#if mode === m.id}<IconCheck class="size-3.5" />{/if}
                </span>
                <span class="flex flex-col">
                  <span class="text-sm text-app-text">{m.label}</span>
                  <span class="text-[11px] text-app-muted">{m.hint}</span>
                </span>
              </button>
            {/each}
          </div>
        {/if}
      </div>
    </form>
  {/if}
</aside>
