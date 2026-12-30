<script lang="ts">
  import ResizeHandle from "./ResizeHandle.svelte";
  import { panelWidth } from "../panelSize.svelte";
  import { GitService } from "../../../bindings/gitgummy";
  import type { CommitFile, RewordInfo } from "../../../bindings/gitgummy/internal/git/models";
  import type { GraphCommit } from "../graph";
  import { relativeTime } from "../format";
  import { composeMessage, parseMessage } from "../message";
  import IconX from "~icons/lucide/x";
  import IconPencil from "~icons/lucide/pencil";

  let { repoPath, commit, activeKey, onOpenFile, onReworded, onClose }: {
    repoPath: string;
    commit: GraphCommit;
    activeKey: string;
    onOpenFile: (path: string) => void;
    onReworded: (newHash: string) => void | Promise<void>;
    onClose: () => void;
  } = $props();

  let files = $state.raw<CommitFile[]>([]);
  let filesError = $state("");
  let filesSeq = 0;

  const ROW_H = 26;
  const OVERSCAN = 15;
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
    scrollTop = 0;
    if (scroller) scroller.scrollTop = 0;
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

<aside
  class="relative flex w-[min(28rem,34vw)] max-w-[45vw] min-w-72 shrink-0 flex-col border-l border-app-border bg-app-panel"
  style={panelWidth("details")}
>
  <ResizeHandle id="details" edge="left" label="details panel" min={288} keep={320} />
  <div class="flex h-8 shrink-0 items-center justify-between border-b border-app-border px-3">
    <span class="font-mono text-[11px] tracking-wide text-app-muted">COMMIT · {commit.hash.slice(0, 7)}</span>
    <button class="rounded-md p-1 text-app-muted hover:bg-app-hover hover:text-app-text" title="Close" onclick={onClose}>
      <IconX class="size-3.5" />
    </button>
  </div>

  <div class="shrink-0 overflow-y-auto border-b border-app-border px-3 py-2 {editing ? 'max-h-[55%]' : 'max-h-44'}">
    {#if editing}
      <div class="space-y-2">
        <input
          class="w-full rounded-md border border-app-border bg-app-bg px-2 py-1.5 text-sm text-app-text outline-none focus:border-app-accent"
          placeholder="Commit message"
          bind:value={subject}
          disabled={saving}
        />
        <textarea
          class="h-20 w-full resize-y rounded-md border border-app-border bg-app-bg px-2 py-1.5 text-xs text-app-text outline-none placeholder:text-app-muted focus:border-app-accent"
          placeholder="Description"
          bind:value={body}
          disabled={saving}
        ></textarea>
        <label class="block text-[11px] text-app-muted" for="trailers">
          Trailers, one per line (Co-Authored-By, Signed-off-by, ...)
        </label>
        <textarea
          id="trailers"
          class="h-14 w-full resize-y rounded-md border border-app-border bg-app-bg px-2 py-1.5 font-mono text-[11px] text-app-text outline-none placeholder:text-app-muted focus:border-app-accent"
          placeholder="Co-Authored-By: Name <email>"
          bind:value={trailers}
          disabled={saving}
        ></textarea>

        {#if info && !info.canReword}
          <div class="text-xs text-amber-400">{info.reason}</div>
        {:else if info}
          {#if info.descendants > 0}
            <div class="text-xs text-amber-400">
              {info.descendants} later {info.descendants === 1 ? "commit gets" : "commits get"} a new hash.
            </div>
          {/if}
          {#if info.pushed}
            <div class="text-xs text-amber-400">Already on a remote branch: pushing this change needs a force push.</div>
          {/if}
        {/if}
        {#if saveError}
          <div class="text-xs break-words text-red-300">{saveError}</div>
        {/if}

        <div class="flex gap-2">
          <button
            class="flex-1 rounded px-3 py-1.5 text-sm font-medium hover:brightness-110 disabled:opacity-50 disabled:hover:brightness-100 {confirming
              ? 'bg-amber-600 text-white'
              : 'bg-app-primary text-app-on-primary'}"
            disabled={!subject.trim() || !dirty || saving || (info !== null && !info.canReword)}
            onclick={save}
          >
            {saving ? "Saving..." : confirming ? "Click again to rewrite history" : "Save message"}
          </button>
          <button
            class="rounded-md border border-app-border px-3 py-1.5 text-sm text-app-muted hover:bg-app-hover hover:text-app-text"
            disabled={saving}
            onclick={() => (editing = false)}
          >
            Cancel
          </button>
        </div>
      </div>
    {:else}
      <div
        class="group -mx-1.5 cursor-text rounded-md px-1.5 py-1 hover:bg-app-hover"
        role="button"
        tabindex="0"
        title="Click to edit message"
        onclick={startEdit}
        onkeydown={(e) => (e.key === "Enter" || e.key === " ") && (e.preventDefault(), startEdit())}
      >
        <div class="flex items-start gap-2">
          <div class="min-w-0 flex-1 text-sm font-medium break-words text-app-text">{parsed.subject}</div>
          <IconPencil class="mt-0.5 size-3 shrink-0 text-app-muted opacity-0 group-hover:opacity-100" />
        </div>
        {#if parsed.body}
          <div class="mt-1 text-xs break-words whitespace-pre-wrap text-app-muted">{parsed.body}</div>
        {/if}
        {#if parsed.trailers}
          <div class="mt-1.5 border-l-2 border-app-border pl-2 font-mono text-[11px] break-words whitespace-pre-wrap text-app-muted">{parsed.trailers}</div>
        {/if}
      </div>
      <div class="mt-1 text-xs text-app-muted">{commit.author} · {relativeTime(commit.time)}</div>
    {/if}
  </div>

  {#if filesError}
    <div class="p-3 text-sm text-red-300">{filesError}</div>
  {:else}
    <div class="shrink-0 px-3 pt-2 pb-1 text-[11px] font-medium tracking-wide text-app-muted uppercase">
      Files ({files.length.toLocaleString()})
    </div>
    <div
      class="min-h-0 flex-1 overflow-y-auto pb-1"
      bind:this={scroller}
      bind:clientHeight={viewH}
      onscroll={(e) => (scrollTop = e.currentTarget.scrollTop)}
    >
      <div class="relative" style="height: {files.length * ROW_H}px">
        <div class="absolute inset-x-0" style="top: {start * ROW_H}px">
          {#each visibleFiles as f (f.path)}
            <button
              class="flex w-full items-center gap-2 px-3 text-left text-xs hover:bg-app-hover {activeKey ===
              `commit:${commit.hash}:${f.path}`
                ? 'bg-app-accent/15'
                : ''}"
              style="height: {ROW_H}px"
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
      </div>
    </div>
  {/if}
</aside>
