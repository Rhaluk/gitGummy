<script lang="ts">
  import { untrack } from "svelte";
  import { GitService } from "../../../bindings/gitgummy";
  import type { WorkingStatus } from "../../../bindings/gitgummy/internal/git/models";
  import { composeMessage, parseMessage } from "../message";
  import IconX from "~icons/lucide/x";
  import IconCheck from "~icons/lucide/check";
  import IconChevronDown from "~icons/lucide/chevron-down";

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
    /** Called after a successful commit; with push set, the caller pushes next. */
    onCommitted: (push: boolean) => void | Promise<void>;
  } = $props();

  type Mode = "commit" | "push" | "amend";
  const MODE_KEY = "gitgummy.commitMode";
  const modes: { id: Mode; label: string; hint: string }[] = [
    { id: "commit", label: "Commit", hint: "Commit all changes" },
    { id: "push", label: "Commit & Push", hint: "Commit all changes, then push" },
    { id: "amend", label: "Amend", hint: "Add the changes to the last commit and replace its message" },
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

  const fileCount = $derived(work?.total ?? 0);
  const files = $derived(`${fileCount} ${fileCount === 1 ? "file" : "files"}`);
  const actionLabel = $derived(
    mode === "amend" ? "Amend last commit" : mode === "push" ? `Commit & Push ${files}` : `Commit ${files}`,
  );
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
      await GitService.CommitAll(repoPath, summary, description, mode === "amend");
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

<svelte:window
  onpointerdown={(e) => {
    if (modeMenuOpen && modeGroupEl && !modeGroupEl.contains(e.target as Node)) modeMenuOpen = false;
  }}
  onkeydown={(e) => {
    if (modeMenuOpen && e.key === "Escape") modeMenuOpen = false;
  }}
/>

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
      {#if mode === "amend" && headPushed}
        <div class="text-xs text-amber-400">
          The last commit is already on a remote: pushing the amended commit needs a force push.
        </div>
      {/if}
      <div class="relative flex" bind:this={modeGroupEl}>
        <button
          type="submit"
          class="flex-1 rounded-l bg-app-accent px-3 py-1.5 text-sm font-medium text-white hover:brightness-110 disabled:opacity-50 disabled:hover:brightness-100"
          disabled={!summary.trim() || committing}
          title={modes.find((m) => m.id === mode)?.hint}
        >
          {committing ? busyLabel : actionLabel}
        </button>
        <button
          type="button"
          class="rounded-r border-l border-white/25 bg-app-accent px-2 text-white hover:brightness-110 disabled:opacity-50"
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
            class="absolute right-0 bottom-full z-50 mb-1 w-64 rounded border border-app-border bg-app-panel py-1 shadow-xl"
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
