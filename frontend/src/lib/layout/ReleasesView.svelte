<script lang="ts">
  import ResizeHandle from "./ResizeHandle.svelte";
  import { panelWidth } from "../panelSize.svelte";
  import { onMount } from "svelte";
  import { Events } from "@wailsio/runtime";
  import { GitHubService } from "../../../bindings/gitgummy";
  import type { Ref } from "../../../bindings/gitgummy/internal/git/models";
  import type {
    LocalFileInfo,
    ReleaseItem,
  } from "../../../bindings/gitgummy/internal/github/models";

  type ReleaseUploadProgress = {
    fileName: string;
    fileIndex: number;
    totalFiles: number;
    bytesSent: number;
    totalBytes: number;
    percent: number;
  };
  import { relativeTime } from "../format";
  import IconGitHub from "~icons/codicon/github-inverted";
  import IconPackage from "~icons/lucide/package";
  import IconPlus from "~icons/lucide/plus";
  import IconUpload from "~icons/lucide/upload";
  import IconSparkles from "~icons/lucide/sparkles";
  import IconRefresh from "~icons/lucide/refresh-cw";
  import IconExternal from "~icons/lucide/external-link";
  import IconTrash from "~icons/lucide/trash-2";
  import IconTag from "~icons/lucide/tag";
  import IconDownload from "~icons/lucide/download";
  import IconX from "~icons/lucide/x";
  import IconCheck from "~icons/lucide/check";
  import IconFileArchive from "~icons/lucide/file-archive";
  import IconHardDrive from "~icons/lucide/hard-drive";
  import IconFolderOpen from "~icons/lucide/folder-open";

  let {
    repoPath,
    branch = "main",
    refs = [],
    remoteCount = 0,
    signedIn = false,
    accountLogin = "",
    onOpenGitHubAuth,
    onReleaseActivity,
    onTagsMayHaveChanged,
  }: {
    repoPath: string;
    branch?: string;
    refs?: Ref[];
    remoteCount?: number;
    signedIn?: boolean;
    accountLogin?: string;
    onOpenGitHubAuth: () => void;
    onReleaseActivity?: (level: "success" | "info" | "error", title: string, detail?: string) => void;
    onTagsMayHaveChanged?: () => void;
  } = $props();

  let repoSlug = $state("");
  let releases = $state<ReleaseItem[]>([]);
  let loading = $state(false);
  let loadError = $state("");

  let mode = $state<"create" | "inspect">("create");
  let selectedId = $state<number>(0);

  // Composer form state
  let tagName = $state("");
  let targetBranch = $state("");
  let releaseTitle = $state("");
  let releaseNotes = $state("");
  let isDraft = $state(false);
  let isPrerelease = $state(false);
  let autoGenerateIfEmpty = $state(true);
  let queuedFiles = $state<LocalFileInfo[]>([]);

  let generatingNotes = $state(false);
  let submitting = $state(false);
  let uploadingExisting = $state(false);
  let publishingDraft = $state(false);
  let formError = $state("");
  let uploadProgress = $state<ReleaseUploadProgress | null>(null);
  let confirmDeleteKey = $state("");

  const localBranches = $derived(
    refs
      .filter((r) => r.kind === "branch")
      .map((r) => r.name)
      .sort((a, b) => Number(b === branch) - Number(a === branch) || a.localeCompare(b)),
  );

  const releasedTagSet = $derived(new Set(releases.map((r) => r.tagName)));
  const unreleasedLocalTags = $derived(
    refs
      .filter((r) => r.kind === "tag" && !releasedTagSet.has(r.name))
      .map((r) => r.name)
      .sort((a, b) => b.localeCompare(a, undefined, { numeric: true }))
      .slice(0, 8),
  );

  const selectedRelease = $derived(releases.find((r) => r.id === selectedId) ?? null);
  const latestPublishedId = $derived(releases.find((r) => !r.draft && !r.prerelease)?.id ?? 0);
  const queuedTotalBytes = $derived(queuedFiles.reduce((sum, f) => sum + f.size, 0));

  $effect(() => {
    if (localBranches.length > 0) {
      if (!targetBranch || !localBranches.includes(targetBranch)) {
        targetBranch = branch && localBranches.includes(branch) ? branch : localBranches[0];
      }
    } else if (!targetBranch && branch) {
      targetBranch = branch;
    }
  });

  $effect(() => {
    const path = repoPath;
    const auth = signedIn;
    void remoteCount;
    void accountLogin;
    void loadRepoReleases(path, auth);
  });

  onMount(() => {
    const offDrop = Events.On(
      "release:files-dropped",
      (ev: { data: { target: string; files: LocalFileInfo[]; warnings?: string[] } }) => {
        const incoming = ev.data?.files ?? [];
        const warnings = ev.data?.warnings ?? [];
        if (warnings.length > 0) {
          formError = warnings.join(" ");
        } else if (incoming.length > 0) {
          formError = "";
        }
        if (incoming.length === 0) return;
        if (ev.data.target === "existing" && mode === "inspect" && selectedRelease) {
          void uploadToExisting(incoming.map((f) => f.path));
        } else {
          if (mode !== "create") mode = "create";
          mergeQueuedFiles(incoming);
        }
      },
    );

    const offProgress = Events.On("release:upload-progress", (ev: { data: ReleaseUploadProgress }) => {
      if (ev.data) uploadProgress = ev.data;
    });

    return () => {
      offDrop();
      offProgress();
    };
  });

  let releasesSeq = 0;

  async function loadRepoReleases(path: string, auth: boolean) {
    const seq = ++releasesSeq;
    loadError = "";
    formError = "";
    confirmDeleteKey = "";
    if (!path) {
      repoSlug = "";
      releases = [];
      return;
    }
    try {
      repoSlug = await GitHubService.GetRepoGitHubSlug(path);
    } catch {
      repoSlug = "";
    }
    if (seq !== releasesSeq) return;
    if (!auth || !repoSlug) {
      releases = [];
      return;
    }

    // A different account may see different releases (or none): never show the previous account's list.
    releases = [];
    selectedId = 0;
    loading = true;
    try {
      const list = (await GitHubService.ListReleases(path)) ?? [];
      if (path !== repoPath || seq !== releasesSeq) return;
      releases = list;
      if (list.length > 0) {
        if (!list.some((r) => r.id === selectedId)) {
          selectedId = list[0].id;
          if (queuedFiles.length === 0 && !tagName.trim()) {
            mode = "inspect";
          }
        }
      } else {
        selectedId = 0;
        mode = "create";
      }
    } catch (err) {
      if (path === repoPath && seq === releasesSeq) {
        releases = [];
        loadError = err instanceof Error ? err.message : String(err);
      }
    } finally {
      if (path === repoPath && seq === releasesSeq) loading = false;
    }
  }

  function mergeQueuedFiles(incoming: LocalFileInfo[]) {
    const byName = new Map(queuedFiles.map((f) => [f.name, f]));
    for (const f of incoming) {
      byName.set(f.name, f);
    }
    queuedFiles = [...byName.values()];
  }

  function removeQueuedFile(path: string) {
    queuedFiles = queuedFiles.filter((f) => f.path !== path);
  }

  async function browseForComposer() {
    try {
      const picked = (await GitHubService.SelectReleaseFiles()) ?? [];
      if (picked.length > 0) mergeQueuedFiles(picked);
    } catch (err) {
      formError = err instanceof Error ? err.message : String(err);
    }
  }

  async function browseForExisting() {
    if (!selectedRelease || uploadingExisting) return;
    try {
      const picked = (await GitHubService.SelectReleaseFiles()) ?? [];
      if (picked.length > 0) {
        await uploadToExisting(picked.map((f) => f.path));
      }
    } catch (err) {
      formError = err instanceof Error ? err.message : String(err);
    }
  }

  async function generateNotes() {
    const tag = tagName.trim();
    if (!tag) {
      formError = "Enter a tag name (e.g. v0.2.0) first to auto-generate release notes.";
      return;
    }
    generatingNotes = true;
    formError = "";
    try {
      const preview = await GitHubService.GenerateReleaseNotes(repoPath, tag, targetBranch || branch);
      if (!releaseTitle.trim() && preview.name) {
        releaseTitle = preview.name;
      }
      if (preview.body) {
        releaseNotes = releaseNotes.trim() ? `${releaseNotes.trim()}\n\n${preview.body}` : preview.body;
      }
    } catch (err) {
      formError = err instanceof Error ? err.message : String(err);
    } finally {
      generatingNotes = false;
    }
  }

  async function submitCreateRelease(e: SubmitEvent) {
    e.preventDefault();
    const tag = tagName.trim();
    if (!tag || submitting) return;

    submitting = true;
    formError = "";
    uploadProgress = null;
    try {
      const created = await GitHubService.CreateRelease(repoPath, {
        tagName: tag,
        target: targetBranch || branch,
        name: releaseTitle.trim() || tag,
        body: releaseNotes,
        draft: isDraft,
        prerelease: isPrerelease,
        generateNotes: autoGenerateIfEmpty && !releaseNotes.trim(),
        assetPaths: queuedFiles.map((f) => f.path),
      });

      releases = [created, ...releases.filter((r) => r.id !== created.id)];
      selectedId = created.id;
      mode = "inspect";

      // Reset composer for next release
      tagName = "";
      releaseTitle = "";
      releaseNotes = "";
      isDraft = false;
      isPrerelease = false;
      queuedFiles = [];

      onReleaseActivity?.(
        "success",
        `${created.draft ? "Saved draft release" : "Published release"} ${created.tagName}`,
        created.assets?.length
          ? `Uploaded ${created.assets.length} build ${created.assets.length === 1 ? "file" : "files"}`
          : undefined,
      );
      onTagsMayHaveChanged?.();
    } catch (err) {
      const errMsg = err instanceof Error ? err.message : String(err);
      formError = errMsg;
      onReleaseActivity?.("error", `Release ${tag} failed`, errMsg);
      // If the release itself was created before an asset upload failed, refresh the list and select it
      // so retrying does not hit "a release for this tag already exists".
      if (errMsg.toLowerCase().includes("failed uploading")) {
        await loadRepoReleases(repoPath, signedIn);
        const partial = releases.find((r) => r.tagName === tag);
        if (partial) {
          selectedId = partial.id;
          mode = "inspect";
          formError = `${errMsg} — Release ${tag} was created; drop the remaining build file below to retry.`;
        }
      }
    } finally {
      submitting = false;
      uploadProgress = null;
    }
  }

  async function uploadToExisting(paths: string[]) {
    if (!selectedRelease || paths.length === 0 || uploadingExisting) return;
    uploadingExisting = true;
    formError = "";
    uploadProgress = null;
    try {
      const updated = await GitHubService.UploadReleaseAssets(repoPath, selectedRelease.id, paths);
      releases = releases.map((r) => (r.id === updated.id ? updated : r));
      onReleaseActivity?.(
        "success",
        `Uploaded ${paths.length} build ${paths.length === 1 ? "file" : "files"} to ${updated.tagName}`,
      );
    } catch (err) {
      formError = err instanceof Error ? err.message : String(err);
      onReleaseActivity?.("error", "Asset upload failed", formError);
    } finally {
      uploadingExisting = false;
      uploadProgress = null;
    }
  }

  async function publishDraft() {
    if (!selectedRelease || publishingDraft) return;
    publishingDraft = true;
    formError = "";
    try {
      const updated = await GitHubService.PublishDraftRelease(repoPath, selectedRelease.id);
      releases = releases.map((r) => (r.id === updated.id ? updated : r));
      onReleaseActivity?.("success", `Published release ${updated.tagName}`);
      onTagsMayHaveChanged?.();
    } catch (err) {
      formError = err instanceof Error ? err.message : String(err);
      onReleaseActivity?.("error", "Failed to publish draft release", formError);
    } finally {
      publishingDraft = false;
    }
  }

  async function deleteAsset(assetId: number, assetName: string) {
    const key = `asset:${assetId}`;
    if (confirmDeleteKey !== key) {
      confirmDeleteKey = key;
      return;
    }
    confirmDeleteKey = "";
    if (!selectedRelease) return;
    try {
      await GitHubService.DeleteReleaseAsset(repoPath, assetId);
      releases = releases.map((r) =>
        r.id === selectedRelease!.id ? { ...r, assets: (r.assets ?? []).filter((a) => a.id !== assetId) } : r,
      );
      onReleaseActivity?.("info", `Removed ${assetName} from ${selectedRelease.tagName}`);
    } catch (err) {
      formError = err instanceof Error ? err.message : String(err);
    }
  }

  async function deleteSelectedRelease() {
    if (!selectedRelease) return;
    const key = `rel:${selectedRelease.id}`;
    if (confirmDeleteKey !== key) {
      confirmDeleteKey = key;
      return;
    }
    confirmDeleteKey = "";
    const target = selectedRelease;
    try {
      await GitHubService.DeleteRelease(repoPath, target.id);
      const remaining = releases.filter((r) => r.id !== target.id);
      releases = remaining;
      if (remaining.length > 0) {
        selectedId = remaining[0].id;
        mode = "inspect";
      } else {
        selectedId = 0;
        mode = "create";
      }
      onReleaseActivity?.("info", `Deleted release ${target.tagName}`);
    } catch (err) {
      formError = err instanceof Error ? err.message : String(err);
    }
  }

  function formatBytes(bytes: number): string {
    if (!Number.isFinite(bytes) || bytes <= 0) return "0 B";
    const units = ["B", "KB", "MB", "GB"];
    let val = bytes;
    let i = 0;
    while (val >= 1024 && i < units.length - 1) {
      val /= 1024;
      i++;
    }
    return `${val >= 100 || i === 0 ? Math.round(val) : val.toFixed(1)} ${units[i]}`;
  }

  function platformTag(fileName: string): { label: string; color: string } {
    const lower = fileName.toLowerCase();
    if (lower.endsWith(".dmg") || lower.endsWith(".pkg")) {
      return { label: "macOS", color: "bg-sky-500/15 text-sky-300 border-sky-500/30" };
    }
    if (lower.endsWith(".exe") || lower.endsWith(".msi") || lower.endsWith(".msix")) {
      return { label: "Windows", color: "bg-indigo-500/15 text-indigo-300 border-indigo-500/30" };
    }
    if (lower.endsWith(".appimage") || lower.endsWith(".deb") || lower.endsWith(".rpm")) {
      return { label: "Linux", color: "bg-amber-500/15 text-amber-300 border-amber-500/30" };
    }
    if (lower.endsWith(".zip") || lower.endsWith(".tar.gz") || lower.endsWith(".tgz")) {
      return { label: "Archive", color: "bg-emerald-500/15 text-emerald-300 border-emerald-500/30" };
    }
    return { label: "Build", color: "bg-app-border/70 text-app-muted border-app-border" };
  }
</script>

<section class="flex min-h-0 min-w-0 flex-1 bg-app-bg text-app-text">
  {#if !signedIn}
    <div class="flex flex-1 flex-col items-center justify-center gap-3 p-8 text-center">
      <div class="flex size-12 items-center justify-center rounded-full border border-app-border bg-app-panel text-app-muted">
        <IconGitHub class="size-6" />
      </div>
      <h2 class="text-base font-semibold text-app-text">Connect GitHub to Publish Releases</h2>
      <p class="max-w-sm text-xs leading-relaxed text-app-muted">
        Sign in to your GitHub account to create versioned releases and drag &amp; drop
        <span class="font-mono text-app-text">.dmg</span>, <span class="font-mono text-app-text">.exe</span>, and archive builds directly to GitHub Releases.
      </p>
      <button
        type="button"
        class="mt-1 inline-flex items-center gap-2 rounded-md bg-app-primary px-4 py-2 text-xs font-medium text-app-on-primary hover:brightness-110"
        onclick={onOpenGitHubAuth}
      >
        <IconGitHub class="size-4" />
        <span>Sign in to GitHub</span>
      </button>
    </div>
  {:else if !repoSlug}
    <div class="flex flex-1 flex-col items-center justify-center gap-2.5 p-8 text-center">
      <IconPackage class="size-10 text-app-muted/70" />
      <h2 class="text-sm font-semibold text-app-text">No GitHub Remote Configured</h2>
      <p class="max-w-md text-xs leading-relaxed text-app-muted">
        Add an <span class="font-mono text-app-text">origin</span> remote pointing to
        <span class="font-mono text-app-text">github.com/owner/repo</span> in the left sidebar to publish releases and upload build artifacts.
      </p>
    </div>
  {:else}
    <!-- Left Column: Existing Releases List -->
    <aside
      class="relative flex w-72 max-w-1/2 shrink-0 flex-col border-r border-app-border bg-app-panel"
      style={panelWidth("releases")}
    >
      <ResizeHandle id="releases" edge="right" label="release list" keep={320} />
      <div class="flex items-center justify-between gap-2 border-b border-app-border px-3 py-2.5">
        <div class="min-w-0">
          <div class="text-[10px] font-semibold tracking-wider text-app-muted uppercase">GitHub Releases</div>
          <div class="truncate font-mono text-xs text-app-text" title={repoSlug}>{repoSlug}</div>
        </div>
        <div class="flex shrink-0 items-center gap-1">
          <button
            type="button"
            class="rounded-md p-1.5 text-app-muted hover:bg-app-hover hover:text-app-text disabled:opacity-40"
            title="Refresh releases"
            disabled={loading}
            onclick={() => void loadRepoReleases(repoPath, signedIn)}
          >
            <IconRefresh class="size-3.5 {loading ? 'animate-spin' : ''}" />
          </button>
          <button
            type="button"
            class="inline-flex items-center gap-1 rounded-md bg-app-primary px-2.5 py-1 text-xs font-medium text-app-on-primary hover:brightness-110"
            onclick={() => {
              formError = "";
              mode = "create";
            }}
          >
            <IconPlus class="size-3.5" />
            <span>New</span>
          </button>
        </div>
      </div>

      {#if loadError}
        <div class="border-b border-red-900/60 bg-red-950/40 px-3 py-2 text-xs text-red-300">{loadError}</div>
      {/if}

      <div class="min-h-0 flex-1 overflow-y-auto">
        {#if loading && releases.length === 0}
          <div class="px-3 py-6 text-center text-xs text-app-muted">Loading releases...</div>
        {:else if releases.length === 0}
          <div class="px-4 py-8 text-center">
            <div class="text-xs font-medium text-app-text">No releases published yet</div>
            <p class="mt-1 text-[11px] text-app-muted">
              Drop your first <span class="font-mono">.dmg</span> or <span class="font-mono">.exe</span> build on the right to ship v0.1.0.
            </p>
          </div>
        {:else}
          <div class="divide-y divide-app-border/60">
            {#each releases as rel (rel.id)}
              {@const active = mode === "inspect" && selectedId === rel.id}
              {@const assetCount = rel.assets?.length ?? 0}
              <button
                type="button"
                class="flex w-full flex-col gap-1 px-3 py-2.5 text-left transition-colors hover:bg-app-hover {active
                  ? 'bg-app-accent/15'
                  : ''}"
                onclick={() => {
                  formError = "";
                  confirmDeleteKey = "";
                  selectedId = rel.id;
                  mode = "inspect";
                }}
              >
                <div class="flex items-center justify-between gap-2">
                  <span class="truncate text-xs font-semibold text-app-text">{rel.name || rel.tagName}</span>
                  {#if rel.draft}
                    <span class="shrink-0 rounded-md bg-amber-500/15 px-1.5 py-0.5 text-[10px] font-medium text-amber-300">
                      Draft
                    </span>
                  {:else if rel.prerelease}
                    <span class="shrink-0 rounded-md bg-purple-500/15 px-1.5 py-0.5 text-[10px] font-medium text-purple-300">
                      Pre-release
                    </span>
                  {:else if rel.id === latestPublishedId}
                    <span class="shrink-0 rounded-md bg-emerald-500/15 px-1.5 py-0.5 text-[10px] font-medium text-emerald-300">
                      Latest
                    </span>
                  {/if}
                </div>
                <div class="flex items-center gap-2 text-[11px] text-app-muted">
                  <span class="inline-flex items-center gap-1 font-mono">
                    <IconTag class="size-3" />{rel.tagName}
                  </span>
                  <span>·</span>
                  <span>{assetCount} {assetCount === 1 ? "build" : "builds"}</span>
                  {#if rel.publishedAt || rel.createdAt}
                    <span class="ml-auto">{relativeTime(rel.publishedAt || rel.createdAt)}</span>
                  {/if}
                </div>
              </button>
            {/each}
          </div>
        {/if}
      </div>
    </aside>

    <!-- Right Main Pane: Release Composer OR Release Inspector -->
    <div class="min-w-0 flex-1 overflow-y-auto p-6">
      <div class="mx-auto max-w-2xl space-y-5">
        {#if formError}
          <div class="rounded-md border border-red-900 bg-red-950/40 px-3.5 py-2.5 text-xs break-words text-red-300">
            {formError}
          </div>
        {/if}

        {#if mode === "create"}
          <form class="space-y-4" onsubmit={submitCreateRelease}>
            <div class="flex items-center justify-between">
              <div>
                <h2 class="text-base font-semibold text-app-text">Create New Release</h2>
                <p class="text-xs text-app-muted">
                  Tag a version, generate release notes, and drop your <span class="font-mono">.dmg</span> /
                  <span class="font-mono">.exe</span> installers.
                </p>
              </div>
              <button
                type="button"
                class="inline-flex items-center gap-1 text-xs text-app-accent hover:underline"
                onclick={() => void GitHubService.OpenGitHubURL(`https://github.com/${repoSlug}/releases`)}
              >
                <span>View on GitHub</span>
                <IconExternal class="size-3.5" />
              </button>
            </div>

            <!-- Tag & Target Branch -->
            <div class="grid grid-cols-1 gap-3 sm:grid-cols-2">
              <div class="space-y-1.5">
                <label for="rel-tag" class="block text-xs font-medium text-app-text">Tag version *</label>
                <div class="flex items-center gap-2 rounded-md border border-app-border bg-app-panel px-2.5 py-1.5 focus-within:border-app-accent">
                  <IconTag class="size-3.5 shrink-0 text-app-muted" />
                  <input
                    id="rel-tag"
                    bind:value={tagName}
                    disabled={submitting}
                    class="w-full bg-transparent font-mono text-xs text-app-text outline-none placeholder:text-app-muted select-text"
                    placeholder="v0.2.0"
                    spellcheck="false"
                    autocomplete="off"
                  />
                </div>
                {#if unreleasedLocalTags.length > 0}
                  <div class="flex flex-wrap items-center gap-1 pt-0.5">
                    <span class="text-[10px] text-app-muted">Local tags:</span>
                    {#each unreleasedLocalTags as t (t)}
                      <button
                        type="button"
                        class="rounded-md border border-app-border bg-app-panel px-1.5 py-0.5 font-mono text-[10px] text-app-text hover:border-app-accent hover:bg-app-hover"
                        onclick={() => {
                          tagName = t;
                          if (!releaseTitle.trim()) releaseTitle = t;
                        }}
                      >
                        {t}
                      </button>
                    {/each}
                  </div>
                {/if}
              </div>

              <div class="space-y-1.5">
                <label for="rel-target" class="block text-xs font-medium text-app-text">Target branch</label>
                <select
                  id="rel-target"
                  bind:value={targetBranch}
                  disabled={submitting}
                  class="w-full rounded-md border border-app-border bg-app-panel px-2.5 py-1.5 font-mono text-xs text-app-text outline-none focus:border-app-accent"
                >
                  {#if localBranches.length === 0}
                    <option value={branch || "main"}>{branch || "main"}</option>
                  {:else}
                    {#each localBranches as b (b)}
                      <option value={b}>{b}</option>
                    {/each}
                  {/if}
                </select>
                <div class="text-[10px] text-app-muted">Created on GitHub if the tag does not exist yet</div>
              </div>
            </div>

            <!-- Release Title -->
            <div class="space-y-1.5">
              <label for="rel-title" class="block text-xs font-medium text-app-text">Release title</label>
              <input
                id="rel-title"
                bind:value={releaseTitle}
                disabled={submitting}
                class="w-full rounded-md border border-app-border bg-app-panel px-3 py-1.5 text-xs text-app-text outline-none placeholder:text-app-muted focus:border-app-accent select-text"
                placeholder={tagName.trim() ? `Release ${tagName.trim()}` : "Release v0.2.0"}
                autocomplete="off"
              />
            </div>

            <!-- Release Notes + Auto-Generate -->
            <div class="space-y-1.5">
              <div class="flex items-center justify-between">
                <label for="rel-body" class="text-xs font-medium text-app-text">Release notes (Markdown)</label>
                <button
                  type="button"
                  disabled={submitting || generatingNotes}
                  class="inline-flex items-center gap-1 rounded-md border border-app-border bg-app-panel px-2 py-0.5 text-[11px] text-app-text hover:bg-app-hover disabled:opacity-45"
                  onclick={generateNotes}
                >
                  <IconSparkles class="size-3 text-app-accent" />
                  <span>{generatingNotes ? "Generating..." : "Auto-generate notes"}</span>
                </button>
              </div>
              <textarea
                id="rel-body"
                bind:value={releaseNotes}
                disabled={submitting}
                class="h-32 w-full resize-y rounded-md border border-app-border bg-app-panel px-3 py-2 font-mono text-xs leading-relaxed text-app-text outline-none placeholder:text-app-muted focus:border-app-accent select-text"
                placeholder="Describe new features, fixes, and download instructions..."
              ></textarea>
            </div>

            <!-- Native OS Drag-and-Drop Zone for .dmg / .exe / .zip builds -->
            <div class="space-y-2">
              <div class="flex items-center justify-between">
                <span class="text-xs font-medium text-app-text">Build artifacts (.dmg, .exe, .zip, .AppImage)</span>
                {#if queuedFiles.length > 0}
                  <span class="font-mono text-[11px] text-app-muted">
                    {queuedFiles.length} {queuedFiles.length === 1 ? "file" : "files"} · {formatBytes(queuedTotalBytes)}
                  </span>
                {/if}
              </div>

              <div
                data-file-drop-target
                data-release-drop="create"
                class="flex flex-col items-center justify-center gap-2 rounded-md border-2 border-dashed border-app-border bg-app-panel/65 px-4 py-7 text-center transition-colors hover:border-app-muted/70"
              >
                <div class="flex size-10 items-center justify-center rounded-full bg-app-accent/15 text-app-accent">
                  <IconUpload class="size-5" />
                </div>
                <div class="text-xs font-medium text-app-text">
                  Drag &amp; drop <span class="font-mono">.dmg</span>, <span class="font-mono">.exe</span>,
                  <span class="font-mono">.msi</span>, <span class="font-mono">.zip</span>, or Linux packages here
                </div>
                <div class="text-[11px] text-app-muted">
                  Files stream directly from disk to GitHub Releases without memory limits
                </div>
                <button
                  type="button"
                  disabled={submitting}
                  class="mt-1.5 inline-flex items-center gap-1.5 rounded-md border border-app-border bg-app-bg px-3 py-1.5 text-xs font-medium text-app-text hover:bg-app-hover disabled:opacity-45"
                  onclick={browseForComposer}
                >
                  <IconFolderOpen class="size-3.5" />
                  <span>Browse Build Files...</span>
                </button>
              </div>

              {#if queuedFiles.length > 0}
                <div class="divide-y divide-app-border/70 rounded-md border border-app-border bg-app-panel">
                  {#each queuedFiles as f (f.path)}
                    {@const pTag = platformTag(f.name)}
                    <div class="flex items-center justify-between gap-3 px-3 py-2">
                      <div class="flex min-w-0 items-center gap-2.5">
                        <IconHardDrive class="size-4 shrink-0 text-app-accent" />
                        <span class="shrink-0 rounded-md border px-1.5 py-0.5 text-[10px] font-medium {pTag.color}">
                          {pTag.label}
                        </span>
                        <span class="truncate font-mono text-xs text-app-text" title={f.path}>{f.name}</span>
                      </div>
                      <div class="flex shrink-0 items-center gap-2.5">
                        <span class="font-mono text-[11px] text-app-muted tabular-nums">{formatBytes(f.size)}</span>
                        <button
                          type="button"
                          disabled={submitting}
                          class="rounded-md p-1 text-app-muted hover:bg-app-hover hover:text-app-text disabled:opacity-40"
                          title="Remove from queue"
                          onclick={() => removeQueuedFile(f.path)}
                        >
                          <IconX class="size-3.5" />
                        </button>
                      </div>
                    </div>
                  {/each}
                </div>
              {/if}
            </div>

            <!-- Live Streaming Progress Bar -->
            {#if submitting && uploadProgress}
              <div class="space-y-1.5 rounded-md border border-app-accent/40 bg-app-panel p-3">
                <div class="flex items-center justify-between gap-2 text-xs">
                  <span class="truncate font-mono text-app-text">
                    Uploading {uploadProgress.fileName} ({uploadProgress.fileIndex}/{uploadProgress.totalFiles})
                  </span>
                  <span class="shrink-0 font-mono text-app-accent tabular-nums">
                    {formatBytes(uploadProgress.bytesSent)} / {formatBytes(uploadProgress.totalBytes)} · {uploadProgress.percent}%
                  </span>
                </div>
                <div class="h-2 w-full overflow-hidden rounded-full bg-app-bg">
                  <div
                    class="h-full bg-app-primary transition-all duration-150"
                    style="width: {uploadProgress.percent}%"
                  ></div>
                </div>
              </div>
            {/if}

            <!-- Options & Submit -->
            <div class="flex flex-wrap items-center justify-between gap-4 border-t border-app-border pt-4">
              <div class="flex flex-wrap items-center gap-4 text-xs text-app-muted">
                <label class="flex cursor-pointer items-center gap-1.5">
                  <input type="checkbox" bind:checked={isDraft} disabled={submitting} class="accent-app-accent" />
                  <span>Save as draft</span>
                </label>
                <label class="flex cursor-pointer items-center gap-1.5">
                  <input type="checkbox" bind:checked={isPrerelease} disabled={submitting} class="accent-app-accent" />
                  <span>Pre-release</span>
                </label>
                {#if !releaseNotes.trim()}
                  <label class="flex cursor-pointer items-center gap-1.5">
                    <input
                      type="checkbox"
                      bind:checked={autoGenerateIfEmpty}
                      disabled={submitting}
                      class="accent-app-accent"
                    />
                    <span>Auto-fill notes on publish</span>
                  </label>
                {/if}
              </div>

              <button
                type="submit"
                disabled={submitting || !tagName.trim()}
                class="inline-flex items-center gap-2 rounded-md bg-app-primary px-4 py-2 text-xs font-medium text-app-on-primary hover:brightness-110 disabled:opacity-45"
              >
                <IconPackage class="size-4" />
                <span>
                  {#if submitting}
                    {queuedFiles.length > 0 ? "Creating & uploading..." : "Creating release..."}
                  {:else if isDraft}
                    Save Draft{queuedFiles.length > 0 ? ` (${queuedFiles.length} builds)` : ""}
                  {:else}
                    Publish Release{queuedFiles.length > 0 ? ` (${queuedFiles.length} builds)` : ""}
                  {/if}
                </span>
              </button>
            </div>
          </form>
        {:else if selectedRelease}
          <!-- Selected Release Inspector & Additional Asset Dropzone -->
          <div class="space-y-5">
            <div class="flex flex-wrap items-start justify-between gap-3 border-b border-app-border pb-4">
              <div class="min-w-0 space-y-1">
                <div class="flex flex-wrap items-center gap-2">
                  <h2 class="text-lg font-semibold text-app-text">{selectedRelease.name || selectedRelease.tagName}</h2>
                  <span class="inline-flex items-center gap-1 rounded-md border border-app-border bg-app-panel px-2 py-0.5 font-mono text-xs text-app-text">
                    <IconTag class="size-3 text-app-accent" />{selectedRelease.tagName}
                  </span>
                  {#if selectedRelease.draft}
                    <span class="rounded-md bg-amber-500/15 px-2 py-0.5 text-xs font-medium text-amber-300">Draft</span>
                  {:else if selectedRelease.prerelease}
                    <span class="rounded-md bg-purple-500/15 px-2 py-0.5 text-xs font-medium text-purple-300">
                      Pre-release
                    </span>
                  {:else if selectedRelease.id === latestPublishedId}
                    <span class="rounded-md bg-emerald-500/15 px-2 py-0.5 text-xs font-medium text-emerald-300">Latest</span>
                  {/if}
                </div>
                <div class="text-xs text-app-muted">
                  {#if selectedRelease.authorLogin}
                    By <span class="font-mono text-app-text">@{selectedRelease.authorLogin}</span> ·
                  {/if}
                  {#if selectedRelease.target}
                    Target <span class="font-mono text-app-text">{selectedRelease.target}</span> ·
                  {/if}
                  {relativeTime(selectedRelease.publishedAt || selectedRelease.createdAt)}
                </div>
              </div>

              <div class="flex shrink-0 items-center gap-2">
                {#if selectedRelease.draft}
                  <button
                    type="button"
                    disabled={publishingDraft}
                    class="inline-flex items-center gap-1.5 rounded-md bg-app-primary px-3 py-1.5 text-xs font-medium text-app-on-primary hover:brightness-110 disabled:opacity-50"
                    onclick={publishDraft}
                  >
                    <IconCheck class="size-3.5" />
                    <span>{publishingDraft ? "Publishing..." : "Publish Draft"}</span>
                  </button>
                {/if}
                {#if selectedRelease.htmlUrl}
                  <button
                    type="button"
                    class="inline-flex items-center gap-1.5 rounded-md border border-app-border bg-app-panel px-2.5 py-1.5 text-xs text-app-text hover:bg-app-hover"
                    onclick={() => void GitHubService.OpenGitHubURL(selectedRelease!.htmlUrl)}
                  >
                    <span>GitHub</span>
                    <IconExternal class="size-3.5" />
                  </button>
                {/if}
                <button
                  type="button"
                  class="inline-flex items-center gap-1 rounded border px-2.5 py-1.5 text-xs {confirmDeleteKey ===
                  `rel:${selectedRelease.id}`
                    ? 'border-red-700 bg-red-950/70 text-red-200'
                    : 'border-app-border bg-app-panel text-app-muted hover:bg-app-hover hover:text-red-300'}"
                  onclick={deleteSelectedRelease}
                  onblur={() => {
                    if (confirmDeleteKey === `rel:${selectedRelease?.id}`) confirmDeleteKey = "";
                  }}
                >
                  <IconTrash class="size-3.5" />
                  <span>{confirmDeleteKey === `rel:${selectedRelease.id}` ? "Confirm delete" : "Delete"}</span>
                </button>
              </div>
            </div>

            {#if selectedRelease.body}
              <div class="rounded-md border border-app-border bg-app-panel p-4 font-mono text-xs leading-relaxed whitespace-pre-wrap break-words text-app-text select-text">
                {selectedRelease.body}
              </div>
            {:else}
              <div class="text-xs italic text-app-muted">No release notes provided.</div>
            {/if}

            <!-- Attached Build Assets -->
            <div class="space-y-2.5">
              <div class="flex items-center justify-between">
                <h3 class="text-xs font-semibold tracking-wider text-app-muted uppercase">
                  Release Builds ({selectedRelease.assets?.length ?? 0})
                </h3>
                <button
                  type="button"
                  disabled={uploadingExisting}
                  class="inline-flex items-center gap-1.5 rounded-md border border-app-border bg-app-panel px-2.5 py-1 text-xs text-app-text hover:bg-app-hover disabled:opacity-45"
                  onclick={browseForExisting}
                >
                  <IconUpload class="size-3.5 text-app-accent" />
                  <span>Add Build Files...</span>
                </button>
              </div>

              {#if (selectedRelease.assets?.length ?? 0) > 0}
                <div class="divide-y divide-app-border/70 rounded-md border border-app-border bg-app-panel">
                  {#each selectedRelease.assets ?? [] as asset (asset.id)}
                    {@const pTag = platformTag(asset.name)}
                    {@const delKey = `asset:${asset.id}`}
                    <div class="flex items-center justify-between gap-3 px-3.5 py-2.5">
                      <div class="flex min-w-0 items-center gap-2.5">
                        <IconFileArchive class="size-4 shrink-0 text-app-accent" />
                        <span class="shrink-0 rounded-md border px-1.5 py-0.5 text-[10px] font-medium {pTag.color}">
                          {pTag.label}
                        </span>
                        <button
                          type="button"
                          class="truncate font-mono text-xs text-app-text hover:text-app-accent hover:underline"
                          title="Download {asset.name}"
                          onclick={() => asset.downloadUrl && void GitHubService.OpenGitHubURL(asset.downloadUrl)}
                        >
                          {asset.name}
                        </button>
                      </div>

                      <div class="flex shrink-0 items-center gap-3 text-[11px] text-app-muted">
                        <span class="inline-flex items-center gap-1 tabular-nums" title="Total downloads">
                          <IconDownload class="size-3" />{asset.downloadCount.toLocaleString()}
                        </span>
                        <span class="font-mono tabular-nums">{formatBytes(asset.size)}</span>
                        <button
                          type="button"
                          class="rounded px-1.5 py-0.5 {confirmDeleteKey === delKey
                            ? 'bg-red-950 text-red-200'
                            : 'text-app-muted hover:bg-app-hover hover:text-red-300'}"
                          title="Remove asset from release"
                          onclick={() => void deleteAsset(asset.id, asset.name)}
                          onblur={() => {
                            if (confirmDeleteKey === delKey) confirmDeleteKey = "";
                          }}
                        >
                          {#if confirmDeleteKey === delKey}
                            <span class="text-[10px]">Confirm</span>
                          {:else}
                            <IconTrash class="size-3.5" />
                          {/if}
                        </button>
                      </div>
                    </div>
                  {/each}
                </div>
              {/if}

              <!-- Dropzone to upload more .dmg / .exe builds straight onto this existing release -->
              <div
                data-file-drop-target
                data-release-drop="existing"
                class="flex flex-col items-center justify-center gap-1.5 rounded-md border-2 border-dashed border-app-border bg-app-panel/50 px-4 py-5 text-center transition-colors hover:border-app-muted/70"
              >
                <IconUpload class="size-4 text-app-accent" />
                <div class="text-xs text-app-text">
                  Drop additional <span class="font-mono">.dmg</span> / <span class="font-mono">.exe</span> files here to attach or replace on
                  <span class="font-mono font-medium">{selectedRelease.tagName}</span>
                </div>
              </div>

              {#if uploadingExisting && uploadProgress}
                <div class="space-y-1.5 rounded-md border border-app-accent/40 bg-app-panel p-3">
                  <div class="flex items-center justify-between gap-2 text-xs">
                    <span class="truncate font-mono text-app-text">
                      Uploading {uploadProgress.fileName} ({uploadProgress.fileIndex}/{uploadProgress.totalFiles})
                    </span>
                    <span class="shrink-0 font-mono text-app-accent tabular-nums">
                      {formatBytes(uploadProgress.bytesSent)} / {formatBytes(uploadProgress.totalBytes)} · {uploadProgress.percent}%
                    </span>
                  </div>
                  <div class="h-2 w-full overflow-hidden rounded-full bg-app-bg">
                    <div
                      class="h-full bg-app-primary transition-all duration-150"
                      style="width: {uploadProgress.percent}%"
                    ></div>
                  </div>
                </div>
              {/if}
            </div>
          </div>
        {/if}
      </div>
    </div>
  {/if}
</section>
