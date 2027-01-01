<script lang="ts">
  import ResizeHandle from "./ResizeHandle.svelte";
  import { panelWidth } from "../panelSize.svelte";
  import { untrack } from "svelte";
  import { GitService } from "../../../bindings/gitgummy";
  import type { CommitFile, RewordInfo } from "../../../bindings/gitgummy/internal/git/models";
  import type { GraphCommit } from "../graph";
  import { relativeTime } from "../format";
  import { composeMessage, parseMessage } from "../message";
  import FileStatusBadge from "./FileStatusBadge.svelte";
  import IconAlertCircle from "~icons/lucide/alert-circle";
  import IconAlertTriangle from "~icons/lucide/alert-triangle";
  import IconCheck from "~icons/lucide/check";
  import IconChevronRight from "~icons/lucide/chevron-right";
  import IconClock from "~icons/lucide/clock";
  import IconFiles from "~icons/lucide/files";
  import IconGitCommitHorizontal from "~icons/lucide/git-commit-horizontal";
  import IconLoaderCircle from "~icons/lucide/loader-circle";
  import IconPanelRightClose from "~icons/lucide/panel-right-close";
  import IconPencil from "~icons/lucide/pencil";
  import IconUserRound from "~icons/lucide/user-round";

  let { repoPath, commit, activeKey, onOpenFile, onReworded, onClose }: {
    repoPath: string;
    commit: GraphCommit;
    activeKey: string;
    onOpenFile: (path: string, status?: string) => void;
    onReworded: (newHash: string) => void | Promise<void>;
    onClose: () => void;
  } = $props();

  let files = $state.raw<CommitFile[]>([]);
  let filesError = $state("");
  let filesLoading = $state(true);
  let filesSeq = 0;

  const ROW_H = 32;
  const OVERSCAN = 15;
  const SKELETON_ROWS = [0, 1, 2, 3];
  let scroller: HTMLDivElement | undefined = $state();
  let scrollTop = $state(0);
  let viewH = $state(0);
  const start = $derived(Math.max(0, Math.floor(scrollTop / ROW_H) - OVERSCAN));
  const end = $derived(Math.min(files.length, Math.ceil((scrollTop + (viewH || 600)) / ROW_H) + OVERSCAN));
  const visibleFiles = $derived(files.slice(start, end));

  // The graph carries subjects only; the full message is loaded on demand.
  let message = $state("");
  const parsed = $derived(parseMessage(message || commit.subject));

  $effect(() => {
    const path = repoPath;
    const hash = commit.hash;
    message = "";
    GitService.GetCommitMessage(path, hash)
      .then((m) => {
        if (hash === commit.hash) message = m;
      })
      .catch(() => {});
  });

  let info = $state<RewordInfo | null>(null);
  let editing = $state(false);
  let subject = $state("");
  let body = $state("");
  let trailers = $state("");
  let saving = $state(false);
  let saveError = $state("");
  let confirming = $state(false);

  $effect(() => {
    const path = repoPath;
    const hash = commit.hash;
    editing = false;
    info = null;
    GitService.GetRewordInfo(path, hash)
      .then((i) => {
        if (hash === commit.hash) info = i;
      })
      .catch(() => {});
  });

  function startEdit() {
    // Editing before the full message arrives would drop its body and trailers.
    if (editing || !message) return;
    subject = parsed.subject;
    body = parsed.body;
    trailers = parsed.trailers;
    saveError = "";
    confirming = false;
    editing = true;
  }

  const risky = $derived(!!info && (info.pushed || info.descendants > 0));
  const dirty = $derived(composeMessage({ subject, body, trailers }) !== composeMessage(parsed));

  async function save() {
    if (!subject.trim() || saving || !dirty) return;
    if (risky && !confirming) {
      confirming = true;
      return;
    }
    saving = true;
    saveError = "";
    try {
      const newHash = await GitService.RewordCommit(repoPath, commit.hash, composeMessage({ subject, body, trailers }));
      editing = false;
      await onReworded(newHash);
    } catch (err) {
      saveError = err instanceof Error ? err.message : String(err);
      confirming = false;
    } finally {
      saving = false;
    }
  }

  $effect(() => {
    const path = repoPath;
    const hash = commit.hash;
    const seq = ++filesSeq;
    files = [];
    filesError = "";
    filesLoading = true;
    scrollTop = 0;
    // Reset the DOM scroller without subscribing the loader to its mount state:
    // the scrolling list only exists once loading finishes, so tracking it here
    // would reload, flip back to the skeleton, and loop forever.
    untrack(() => {
      if (scroller) scroller.scrollTop = 0;
    });
    GitService.GetCommitFiles(path, hash)
      .then((list) => {
        if (seq !== filesSeq) return;
        files = list ?? [];
      })
      .catch((err) => {
        if (seq === filesSeq) filesError = err instanceof Error ? err.message : String(err);
      })
      .finally(() => {
        if (seq === filesSeq) filesLoading = false;
      });
  });

  const baseName = (p: string) => p.slice(p.lastIndexOf("/") + 1);
  const dirName = (p: string) => (p.includes("/") ? p.slice(0, p.lastIndexOf("/")) : "");
  const totals = $derived.by(() => {
    let added = 0;
    let deleted = 0;
    for (const f of files) {
      if (!f.binary) {
        added += f.added || 0;
        deleted += f.deleted || 0;
      }
    }
    return { added, deleted };
  });
</script>

<aside
  class="relative flex w-[min(29rem,35vw)] max-w-[46vw] min-w-72 shrink-0 flex-col border-l border-app-border bg-app-panel"
  style={panelWidth("details")}
>
  <ResizeHandle id="details" edge="left" label="details panel" min={288} keep={320} />
  <div class="flex h-11 shrink-0 items-center gap-2.5 border-b border-app-border bg-app-panel px-3">
    <span class="grid size-7 shrink-0 place-items-center rounded-lg bg-app-accent-wash text-app-accent">
      <IconGitCommitHorizontal class="size-4" />
    </span>
    <h2 class="truncate text-[13px] font-semibold tracking-[-0.01em] text-app-text">Commit</h2>
    <span class="rounded-md border border-app-border bg-app-bg px-1.5 py-0.5 font-mono text-[10.5px] tabular-nums text-app-muted">
      {commit.hash.slice(0, 7)}
    </span>
    <div class="flex-1"></div>
    <button
      type="button"
      class="flex size-7 shrink-0 items-center justify-center rounded-md text-app-muted transition-colors hover:bg-app-hover hover:text-app-text"
      title="Close commit panel"
      aria-label="Close commit panel"
      onclick={onClose}
    >
      <IconPanelRightClose class="size-4" />
    </button>
  </div>

  <div class="shrink-0 overflow-y-auto border-b border-app-border px-3 py-3 {editing ? 'max-h-[60%]' : 'max-h-56'}">
    {#if editing}
      <div class="space-y-2.5">
        <label class="block">
          <span class="mb-1 block text-[11px] font-medium text-app-muted">Summary</span>
          <input
            class="h-9 w-full rounded-lg border border-app-border bg-app-bg px-2.5 text-[13px] font-medium text-app-text outline-none placeholder:font-normal placeholder:text-app-muted focus:border-app-accent focus:ring-2 focus:ring-app-accent/15"
            placeholder="Commit message"
            bind:value={subject}
            disabled={saving}
          />
        </label>
        <label class="block">
          <span class="mb-1 block text-[11px] font-medium text-app-muted">Description</span>
          <textarea
            class="h-20 w-full resize-y rounded-lg border border-app-border bg-app-bg px-2.5 py-2 text-xs leading-relaxed text-app-text outline-none placeholder:text-app-muted focus:border-app-accent focus:ring-2 focus:ring-app-accent/15"
            placeholder="Add more detail (optional)"
            bind:value={body}
            disabled={saving}
          ></textarea>
        </label>
        <label class="block" for="trailers">
          <span class="mb-1 block text-[11px] font-medium text-app-muted">
            Trailers <span class="font-normal">(optional, one per line)</span>
          </span>
          <textarea
            id="trailers"
            class="h-14 w-full resize-y rounded-lg border border-app-border bg-app-bg px-2.5 py-2 font-mono text-[11px] text-app-text outline-none placeholder:text-app-muted focus:border-app-accent focus:ring-2 focus:ring-app-accent/15"
            placeholder="Co-Authored-By: Name <email>"
            bind:value={trailers}
            disabled={saving}
          ></textarea>
        </label>

        {#if info && !info.canReword}
          <div class="flex items-start gap-2 rounded-lg border border-amber-400/30 bg-amber-400/10 px-2.5 py-2 text-[11px] leading-relaxed text-amber-300">
            <IconAlertTriangle class="mt-0.5 size-3.5 shrink-0" />
            <span>{info.reason}</span>
          </div>
        {:else if info}
          {#if info.descendants > 0}
            <div class="flex items-start gap-2 rounded-lg border border-amber-400/30 bg-amber-400/10 px-2.5 py-2 text-[11px] leading-relaxed text-amber-300">
              <IconAlertTriangle class="mt-0.5 size-3.5 shrink-0" />
              <span>{info.descendants} later {info.descendants === 1 ? "commit gets" : "commits get"} a new hash.</span>
            </div>
          {/if}
          {#if info.pushed}
            <div class="flex items-start gap-2 rounded-lg border border-amber-400/30 bg-amber-400/10 px-2.5 py-2 text-[11px] leading-relaxed text-amber-300">
              <IconAlertTriangle class="mt-0.5 size-3.5 shrink-0" />
              <span>Already on a remote branch: pushing this change needs a force push.</span>
            </div>
          {/if}
        {/if}
        {#if saveError}
          <div
            class="flex items-start gap-2 rounded-lg border border-red-400/30 bg-red-400/10 px-2.5 py-2 text-[11px] break-words text-red-300"
            role="alert"
          >
            <IconAlertCircle class="mt-0.5 size-3.5 shrink-0" />
            <span>{saveError}</span>
          </div>
        {/if}

        <div class="flex gap-2">
          <button
            type="button"
            class="inline-flex h-8 flex-1 items-center justify-center gap-1.5 rounded-lg px-3 text-xs font-semibold transition disabled:opacity-50 disabled:hover:brightness-100 {confirming
              ? 'bg-app-text text-app-bg ring-2 ring-amber-400/70'
              : 'bg-app-primary text-app-on-primary'}"
            disabled={!subject.trim() || !dirty || saving || (info !== null && !info.canReword)}
            onclick={save}
          >
            {#if saving}
              <IconLoaderCircle class="size-3.5 animate-spin" />
            {:else}
              <IconCheck class="size-3.5" />
            {/if}
            {saving ? "Saving..." : confirming ? "Click again to rewrite history" : "Save message"}
          </button>
          <button
            type="button"
            class="h-8 rounded-lg border border-app-border px-3 text-xs text-app-muted transition-colors hover:bg-app-hover hover:text-app-text disabled:opacity-50"
            disabled={saving}
            onclick={() => (editing = false)}
          >
            Cancel
          </button>
        </div>
      </div>
    {:else}
      <button
        type="button"
        class="group block w-full cursor-text rounded-lg border border-app-border bg-app-bg/60 p-3 text-left transition-colors hover:border-app-accent/35 hover:bg-app-bg focus-visible:border-app-accent disabled:cursor-default disabled:opacity-70"
        title={message ? "Click to edit message" : "Loading commit message..."}
        onclick={startEdit}
        disabled={!message}
      >
        <span class="flex items-start gap-2">
          <span class="min-w-0 flex-1">
            <span class="block text-[13px] font-semibold leading-snug break-words text-app-text">{parsed.subject}</span>
            {#if parsed.body}
              <span class="mt-1.5 block text-[11px] leading-relaxed break-words whitespace-pre-wrap text-app-muted">
                {parsed.body}
              </span>
            {/if}
            {#if parsed.trailers}
              <span
                class="mt-2 block border-l-2 border-app-border pl-2 font-mono text-[11px] leading-relaxed break-words whitespace-pre-wrap text-app-muted"
              >
                {parsed.trailers}
              </span>
            {/if}
          </span>
          <span
            class="grid size-6 shrink-0 place-items-center rounded-md border border-transparent text-app-muted opacity-0 transition-all group-hover:border-app-border group-hover:bg-app-panel group-hover:opacity-100 group-focus-visible:opacity-100"
          >
            <IconPencil class="size-3.5" />
          </span>
        </span>
      </button>
      <div class="mt-2.5 flex flex-wrap items-center gap-x-3 gap-y-1 px-0.5 text-[11px] text-app-muted">
        <span class="inline-flex min-w-0 items-center gap-1.5">
          <IconUserRound class="size-3.5 shrink-0" />
          <span class="truncate text-app-text">{commit.author}</span>
        </span>
        <span class="inline-flex items-center gap-1.5">
          <IconClock class="size-3.5 shrink-0" />
          {relativeTime(commit.time)}
        </span>
      </div>
    {/if}
  </div>

  {#if filesError}
    <div class="p-3" role="alert">
      <div class="flex items-start gap-2 rounded-lg border border-red-400/30 bg-red-400/10 px-2.5 py-2 text-[11px] break-words text-red-300">
        <IconAlertCircle class="mt-0.5 size-3.5 shrink-0" />
        <span>{filesError}</span>
      </div>
    </div>
  {:else}
    <div class="flex h-9 shrink-0 items-center justify-between border-b border-app-border/70 bg-app-bar/35 px-3">
      <span class="flex items-center gap-2 text-[11px] font-semibold tracking-wide text-app-muted uppercase">
        <IconFiles class="size-3.5" />
        Files changed
        <span class="rounded-full bg-app-bg px-1.5 py-px font-mono text-[10px] tabular-nums text-app-muted">
          {files.length.toLocaleString()}
        </span>
      </span>
      {#if totals.added > 0 || totals.deleted > 0}
        <span class="flex shrink-0 items-center gap-1.5 font-mono text-[10.5px] tabular-nums">
          {#if totals.added > 0}
            <span class="text-diff-add-ink" title={`${totals.added.toLocaleString()} added lines`}>
              +{totals.added.toLocaleString()}
            </span>
          {/if}
          {#if totals.deleted > 0}
            <span class="text-diff-del-ink" title={`${totals.deleted.toLocaleString()} deleted lines`}>
              -{totals.deleted.toLocaleString()}
            </span>
          {/if}
        </span>
      {/if}
    </div>
    {#if filesLoading && files.length === 0}
      <div class="space-y-1 p-3" aria-busy="true" aria-label="Loading changed files">
        {#each SKELETON_ROWS as i (i)}
          <div class="flex h-8 items-center gap-2.5">
            <span class="h-[18px] w-[18px] shrink-0 animate-pulse rounded-[5px] bg-app-hover"></span>
            <span class="h-2.5 animate-pulse rounded bg-app-hover" style="width: {42 + i * 13}%"></span>
          </div>
        {/each}
      </div>
    {:else if files.length === 0}
      <div class="flex flex-1 flex-col items-center justify-center gap-2 px-6 text-center">
        <span class="grid size-10 place-items-center rounded-xl border border-app-border bg-app-bg text-app-muted">
          <IconFiles class="size-5" />
        </span>
        <div class="text-[13px] font-medium text-app-text">No file changes</div>
        <p class="max-w-56 text-[11px] leading-relaxed text-app-muted">This commit does not touch any files.</p>
      </div>
    {:else}
      <div
        class="min-h-0 flex-1 overflow-y-auto"
        bind:this={scroller}
        bind:clientHeight={viewH}
        onscroll={(e) => (scrollTop = e.currentTarget.scrollTop)}
      >
        <div class="relative" style="height: {files.length * ROW_H}px">
          <div class="absolute inset-x-0" style="top: {start * ROW_H}px">
            {#each visibleFiles as f (f.path)}
              {@const active = activeKey === `commit:${commit.hash}:${f.path}`}
              <button
                type="button"
                class="group flex w-full items-center gap-2.5 px-3 text-left text-xs transition-colors {active
                  ? 'bg-app-accent-wash shadow-[inset_2px_0_0_var(--color-app-accent)]'
                  : 'hover:bg-app-hover'}"
                style="height: {ROW_H}px"
                title={f.oldPath ? `${f.oldPath} → ${f.path}` : f.path}
                aria-current={active ? "true" : undefined}
                onclick={() => onOpenFile(f.path, f.status)}
              >
                <FileStatusBadge status={f.status} />
                <span class="min-w-0 flex-1 truncate">
                  <span class="font-medium text-app-text">{baseName(f.path)}</span>
                  {#if dirName(f.path)}
                    <span class="ml-1.5 text-[11px] text-app-muted">{dirName(f.path)}</span>
                  {/if}
                </span>
                {#if f.binary}
                  <span
                    class="shrink-0 rounded-[5px] border border-app-border bg-app-bg px-1.5 py-0.5 font-mono text-[9.5px] tracking-wide text-app-muted uppercase"
                    title="Binary file: no line counts">bin</span
                  >
                {:else if f.added > 0 || f.deleted > 0}
                  <span class="flex shrink-0 items-center gap-1.5 font-mono text-[10.5px] tabular-nums">
                    {#if f.added > 0}
                      <span class="text-diff-add-ink" title={`${f.added.toLocaleString()} added lines`}>
                        +{f.added.toLocaleString()}
                      </span>
                    {/if}
                    {#if f.deleted > 0}
                      <span class="text-diff-del-ink" title={`${f.deleted.toLocaleString()} deleted lines`}>
                        -{f.deleted.toLocaleString()}
                      </span>
                    {/if}
                  </span>
                {/if}
                <IconChevronRight class="size-3.5 shrink-0 text-app-muted opacity-0 transition-opacity group-hover:opacity-70" />
              </button>
            {/each}
          </div>
        </div>
      </div>
    {/if}
  {/if}
</aside>
