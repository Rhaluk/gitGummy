<script lang="ts">
  import ResizeHandle from "./ResizeHandle.svelte";
  import { panelSize } from "../panelSize.svelte";
  import { onMount, untrack } from "svelte";
  import { GitService } from "../../../bindings/gitgummy";
  import type {
    LfsGlobalConfig,
    LfsLargeUntrackedFile,
    LfsPatternMatch,
    LfsPatternMatches,
    LfsPruneResult,
    LfsRepoState,
    LfsTrackedFile,
  } from "../../../bindings/gitgummy/internal/git/models";
  import { folderName } from "../format";
  import { BUILTIN_LFS_PRESETS, type LfsPreset } from "../lfsPresets";

  import IconAlertTriangle from "~icons/lucide/alert-triangle";
  import IconCheck from "~icons/lucide/check";
  import IconChevronDown from "~icons/lucide/chevron-down";
  import IconCloud from "~icons/lucide/cloud";
  import IconCloudOff from "~icons/lucide/cloud-off";
  import IconDownload from "~icons/lucide/download";
  import IconFileArchive from "~icons/lucide/file-archive";
  import IconFileCog from "~icons/lucide/file-cog";
  import IconHardDrive from "~icons/lucide/hard-drive";
  import IconPackage from "~icons/lucide/package";
  import IconPlus from "~icons/lucide/plus";
  import IconRefresh from "~icons/lucide/refresh-cw";
  import IconSettings from "~icons/lucide/settings";
  import IconTrash from "~icons/lucide/trash-2";
  import IconUpload from "~icons/lucide/upload";
  import IconX from "~icons/lucide/x";

  type LfsFilter = "all" | "downloaded" | "pointer";
  type StatusTone = "ok" | "warn" | "danger" | "neutral";
  type RunOptions = {
    refresh?: boolean;
    dataChanged?: boolean;
    attributesChanged?: boolean;
    level?: "success" | "info";
    successTitle?: string;
  };

  const FILTER_TABS: { id: LfsFilter; label: string; title: string }[] = [
    { id: "all", label: "All", title: "Show every tracked LFS file" },
    {
      id: "downloaded",
      label: "Downloaded on Disk",
      title: "Show files whose full contents are present in the working tree",
    },
    { id: "pointer", label: "Pointer Only", title: "Show files that are still 130-byte LFS pointers" },
  ];

  let {
    repoPath,
    isMac = true,
    active = true,
    revision = 0,
    customPresets = [],
    onClose,
    onOpenGitattributes,
    onOpenSettings,
    onAttributesChanged,
    onDataChanged,
    onActivity,
  }: {
    repoPath: string;
    isMac?: boolean;
    active?: boolean;
    revision?: number;
    /** User-created presets from Settings → Git LFS. */
    customPresets?: LfsPreset[];
    onClose: () => void;
    onOpenGitattributes: () => void;
    onOpenSettings: () => void;
    onAttributesChanged?: () => void;
    onDataChanged?: () => void;
    onActivity?: (level: "success" | "error" | "info", title: string, detail?: string) => void;
  } = $props();

  let lfsState = $state<LfsRepoState | null>(null);
  let globalConfig = $state<LfsGlobalConfig | null>(null);
  let remotes = $state<string[]>([]);
  let remoteError = $state("");
  let selectedRemote = $state("");
  let loading = $state(true);
  let refreshing = $state(false);
  let loadError = $state("");
  let error = $state("");
  let busy = $state<Record<string, string>>({});

  let activeFilter = $state<LfsFilter>("all");
  let selectedPaths = $state<string[]>([]);
  let newPattern = $state("");
  let pruneResult = $state<LfsPruneResult | null>(null);
  let pruneConfirm = $state(false);
  let selectAllEl = $state<HTMLInputElement | null>(null);
  let cleanButtonEl = $state<HTMLButtonElement | null>(null);
  let sectionEl = $state<HTMLElement | null>(null);
  let pruneConfirmTimer: ReturnType<typeof setTimeout> | undefined;

  let loadSeq = 0;
  let stateSeq = 0;
  // Set while an initial load or a running action blocks an activation refresh.
  let pendingRefresh = false;

  // Preset previews: which repository files a tracking preset actually covers.
  // Loaded lazily when a preset is expanded and re-read after LFS/HEAD changes.
  type PresetPreviewData = Omit<LfsPatternMatches, "files" | "patterns"> & {
    files: LfsPatternMatch[];
    patterns: string[];
  };
  type PresetPreview = { loading: boolean; error: string; data: PresetPreviewData | null };
  let presetPreviews = $state<Record<string, PresetPreview>>({});
  let expandedPreset = $state<string | null>(null);
  let previewSeq: Record<string, number> = {};

  const installed = $derived(lfsState?.installed ?? false);
  const effectiveVersion = $derived(lfsState?.version || globalConfig?.version || "");
  // Dedupe defensively so keyed pattern chips never collide on duplicate lines.
  const patterns = $derived([...new Set(lfsState?.patterns ?? [])]);
  const files = $derived(lfsState?.files ?? []);
  const largeUntracked = $derived(lfsState?.largeUntracked ?? []);
  const trackedSet = $derived(new Set(patterns));
  const repoName = $derived(folderName(repoPath));
  // Built-in packs plus the user's own presets. Custom ids are namespaced so a
  // stale or colliding id from settings can never break the keyed preset list.
  const presets = $derived.by(() => {
    const custom = customPresets
      .filter((preset) => Boolean(preset?.label) && (preset?.patterns?.length ?? 0) > 0)
      .map((preset) => ({
        id: `custom:${preset.id}`,
        label: preset.label,
        patterns: preset.patterns,
      }));
    return [...BUILTIN_LFS_PRESETS, ...custom];
  });

  const totalCount = $derived(files.length);
  const downloadedCount = $derived(files.filter((f) => f.downloaded).length);
  const pointerCount = $derived(totalCount - downloadedCount);
  const downloadedBytes = $derived(
    files.filter((f) => f.downloaded).reduce((sum, f) => sum + (Number.isFinite(f.size) ? f.size : 0), 0),
  );
  const totalLfsBytes = $derived(
    files.reduce((sum, f) => sum + (Number.isFinite(f.size) ? f.size : 0), 0),
  );
  const cacheBytes = $derived(lfsState?.cacheBytes ?? 0);
  const cacheObjectCount = $derived(lfsState?.cacheObjectCount ?? 0);
  const repoSkipSmudge = $derived(lfsState?.repoSkipSmudge ?? false);
  // Checked state for the Auto-download switch: on = smudge runs (no repo-local skip-smudge).
  const autoDownload = $derived(!repoSkipSmudge);

  const filteredFiles = $derived(
    files.filter((f) =>
      activeFilter === "all" ? true : activeFilter === "downloaded" ? f.downloaded : !f.downloaded,
    ),
  );

  const selectedSet = $derived(new Set(selectedPaths));
  const hasSelection = $derived(selectedPaths.length > 0);
  const selectedDownloadablePaths = $derived(
    files.filter((f) => selectedSet.has(f.path) && !f.downloaded).map((f) => f.path),
  );
  const selectedOffloadablePaths = $derived(
    files.filter((f) => selectedSet.has(f.path) && f.downloaded).map((f) => f.path),
  );
  const selectedDownloadableCount = $derived(selectedDownloadablePaths.length);
  const selectedOffloadableCount = $derived(selectedOffloadablePaths.length);
  const visibleSelectedCount = $derived(filteredFiles.filter((f) => selectedSet.has(f.path)).length);
  const allVisibleSelected = $derived(
    filteredFiles.length > 0 && visibleSelectedCount === filteredFiles.length,
  );
  const someVisibleSelected = $derived(
    visibleSelectedCount > 0 && visibleSelectedCount < filteredFiles.length,
  );

  const anyBusy = $derived(Object.keys(busy).length > 0);
  const globallyBusy = $derived(anyBusy || loading || refreshing);
  const activeLabel = $derived.by(() => {
    const labels = Object.values(busy);
    if (labels.length > 0) return labels[0];
    if (loading) return "Reading LFS state...";
    if (refreshing) return "Refreshing LFS state...";
    return "";
  });

  const status = $derived.by((): { label: string; tone: StatusTone; title: string } => {
    if (loading && !lfsState) {
      return {
        label: "Checking Git LFS",
        tone: "neutral",
        title: "Reading the Git LFS state of this repository",
      };
    }
    if (loadError && !lfsState) {
      return { label: "LFS Status Unavailable", tone: "danger", title: loadError };
    }
    if (!lfsState?.installed) {
      return {
        label: "git-lfs Not Installed",
        tone: "danger",
        title: "git-lfs was not found. Install it, then refresh this screen.",
      };
    }
    if (!lfsState.hooksInitialized) {
      return {
        label: "Hooks Not Initialized",
        tone: "warn",
        title:
          "Git LFS hooks are not installed in this repository. Click Initialize LFS to enable filtering and pre-push checks.",
      };
    }
    return {
      label: "LFS Active",
      tone: "ok",
      title: "Git LFS hooks are installed and LFS filtering is active for this repository.",
    };
  });

  const statusToneClass = $derived(
    status.tone === "ok"
      ? "border-app-success bg-app-success-wash text-app-success"
      : status.tone === "warn"
        ? "border-app-warning bg-app-warning-wash text-app-warning"
        : status.tone === "danger"
          ? "border-app-danger bg-app-danger-wash text-app-danger"
          : "border-app-border bg-app-bg text-app-muted",
  );
  const statusDotClass = $derived(
    status.tone === "ok"
      ? "bg-emerald-400"
      : status.tone === "warn"
        ? "bg-amber-400"
        : status.tone === "danger"
          ? "bg-red-400"
          : "bg-app-muted",
  );

  const uploadTitle = $derived.by(() => {
    if (!installed) return "Git LFS is not installed";
    if (!selectedRemote) {
      return "No git remote is configured. Add a remote to upload LFS objects.";
    }
    return `Upload pending LFS objects to ${selectedRemote} (git lfs push)`;
  });

  const bulkDownloadTitle = $derived(
    selectedDownloadableCount === 0
      ? "Selected files are already downloaded on disk"
      : `Download ${selectedDownloadableCount} selected pointer file${
          selectedDownloadableCount === 1 ? "" : "s"
        }${selectedRemote ? ` from ${selectedRemote}` : ""}`,
  );
  const bulkFreeTitle = $derived.by(() => {
    if (!installed) return "Git LFS is not installed";
    if (!hasSelection) return "Select one or more downloaded files to free their local copies";
    if (selectedOffloadableCount === 0) {
      return "Selected files are pointer-only — nothing to free on disk";
    }
    return `Replace ${selectedOffloadableCount} downloaded local file${
      selectedOffloadableCount === 1 ? "" : "s"
    } with 130-byte pointers. The objects stay in Git LFS and can be downloaded again.`;
  });

  function setBusy(key: string, label: string) {
    if (label) {
      busy = { ...busy, [key]: label };
      return;
    }
    const next = { ...busy };
    delete next[key];
    busy = next;
  }

  function errorMessage(err: unknown): string {
    if (err instanceof Error) return err.message;
    if (typeof err === "string") return err;
    if (err && typeof err === "object" && "message" in err) {
      const message = (err as { message?: unknown }).message;
      if (typeof message === "string" && message.trim()) return message;
    }
    return String(err);
  }

  function formatBytes(bytes: number): string {
    if (!Number.isFinite(bytes) || bytes <= 0) return "0 B";
    const units = ["B", "KB", "MB", "GB", "TB"];
    let value = bytes;
    let unit = 0;
    while (value >= 1024 && unit < units.length - 1) {
      value /= 1024;
      unit++;
    }
    const rounded = unit === 0 || value >= 100 ? Math.round(value) : Number(value.toFixed(1));
    return `${rounded} ${units[unit]}`;
  }

  function dirOf(path: string): string {
    const index = Math.max(path.lastIndexOf("/"), path.lastIndexOf("\\"));
    return index > 0 ? path.slice(0, index) : "";
  }

  function rowBusyKey(file: LfsTrackedFile): string {
    return file.downloaded ? `free:${file.path}` : `dl:${file.path}`;
  }

  function largePattern(file: LfsLargeUntrackedFile): string {
    const ext = (file.extension ?? "").trim();
    if (ext) {
      if (ext.includes("*")) return ext;
      if (ext.startsWith(".")) return `*${ext}`;
      // Backend falls back to the bare file name for extensionless files.
      return ext;
    }
    const base = folderName(file.path);
    const dot = base.lastIndexOf(".");
    return dot > 0 ? `*.${base.slice(dot + 1)}` : base;
  }

  function armPrune() {
    if (pruneConfirmTimer) clearTimeout(pruneConfirmTimer);
    pruneConfirm = true;
    pruneConfirmTimer = setTimeout(() => {
      pruneConfirm = false;
      pruneConfirmTimer = undefined;
    }, 5000);
  }

  function disarmPrune() {
    pruneConfirm = false;
    if (pruneConfirmTimer) {
      clearTimeout(pruneConfirmTimer);
      pruneConfirmTimer = undefined;
    }
  }

  function applyState(next: LfsRepoState) {
    const nextFiles = next.files ?? [];
    lfsState = {
      ...next,
      patterns: next.patterns ?? [],
      files: nextFiles,
      largeUntracked: next.largeUntracked ?? [],
    };
    // Keep selection limited to files visible under the active filter. A file
    // that changes between downloaded/pointer can drop out of the current view;
    // it must not stay silently selected and receive bulk actions.
    const visible = new Set(
      nextFiles
        .filter((f) =>
          activeFilter === "all" ? true : activeFilter === "downloaded" ? f.downloaded : !f.downloaded,
        )
        .map((f) => f.path),
    );
    selectedPaths = selectedPaths.filter((p) => visible.has(p));
  }

  async function fetchRemotes(path: string): Promise<string[] | null> {
    try {
      const list = await GitService.ListRemotes(path);
      remoteError = "";
      return (list ?? []).filter((r): r is string => typeof r === "string" && r.length > 0);
    } catch {
      remoteError = "Could not read the remotes for this repository.";
      return null;
    }
  }

  async function fetchGlobalConfig(): Promise<LfsGlobalConfig | null> {
    try {
      return await GitService.GetLfsGlobalConfig();
    } catch {
      return null;
    }
  }

  function applyRemotes(list: string[] | null) {
    if (!list) return;
    remotes = list;
    if (remotes.length === 0) {
      selectedRemote = "";
      return;
    }
    if (!remotes.includes(selectedRemote)) {
      selectedRemote = remotes.includes("origin") ? "origin" : remotes[0];
    }
  }

  async function loadAll(path: string): Promise<void> {
    const seq = ++loadSeq;
    stateSeq++;
    loading = true;
    refreshing = false;
    loadError = "";
    error = "";
    busy = {};
    lfsState = null;
    globalConfig = null;
    remotes = [];
    remoteError = "";
    selectedRemote = "";
    activeFilter = "all";
    selectedPaths = [];
    newPattern = "";
    pruneResult = null;
    presetPreviews = {};
    previewSeq = {};
    expandedPreset = null;
    // Do not call disarmPrune() here: loadAll runs synchronously inside the
    // repoPath $effect, and reading pruneConfirm there would make the effect
    // re-run whenever the confirmation state changes.
    if (pruneConfirmTimer) {
      clearTimeout(pruneConfirmTimer);
      pruneConfirmTimer = undefined;
    }
    pruneConfirm = false;
    if (!path) {
      loading = false;
      return;
    }
    try {
      const [repoState, config, remoteList] = await Promise.all([
        GitService.GetLfsRepoState(path),
        fetchGlobalConfig(),
        fetchRemotes(path),
      ]);
      if (seq !== loadSeq || path !== repoPath) return;
      applyState(repoState);
      globalConfig = config;
      selectedRemote = "";
      applyRemotes(remoteList);
    } catch (err) {
      if (seq === loadSeq && path === repoPath) {
        loadError = errorMessage(err);
        onActivity?.("error", "Could not load Git LFS state", loadError);
      }
    } finally {
      if (seq === loadSeq) {
        loading = false;
        if (pendingRefresh) {
          pendingRefresh = false;
          void refreshState({ remotes: true, global: true });
        }
      }
    }
  }

  async function refreshState(opts: { remotes?: boolean; global?: boolean } = {}): Promise<boolean> {
    const path = repoPath;
    if (!path) return false;
    const seq = ++stateSeq;
    const loadAtStart = loadSeq;
    refreshing = true;
    try {
      const [next, remoteList, config] = await Promise.all([
        GitService.GetLfsRepoState(path),
        opts.remotes ? fetchRemotes(path) : Promise.resolve(null),
        opts.global ? fetchGlobalConfig() : Promise.resolve(null),
      ]);
      if (seq !== stateSeq || loadAtStart !== loadSeq || path !== repoPath) return false;
      applyState(next);
      if (config) globalConfig = config;
      applyRemotes(remoteList);
      return true;
    } catch (err) {
      if (seq === stateSeq && loadAtStart === loadSeq && path === repoPath) {
        const message = errorMessage(err);
        error = `Could not refresh LFS state: ${message}`;
        onActivity?.("error", "Refresh LFS state failed", message);
      }
      return false;
    } finally {
      if (seq === stateSeq) refreshing = false;
    }
  }

  async function manualRefresh() {
    if (loading || refreshing || anyBusy || !lfsState) return;
    error = "";
    disarmPrune();
    await refreshState({ remotes: true, global: true });
  }

  async function run(
    key: string,
    busyLabel: string,
    actionName: string,
    fn: () => Promise<string | undefined>,
    opts: RunOptions = {},
  ): Promise<boolean> {
    if (anyBusy || loading || refreshing || !lfsState) return false;
    const path = repoPath;
    disarmPrune();
    setBusy(key, busyLabel);
    error = "";
    let detail: string | undefined;
    let failure: string | null = null;
    try {
      detail = await fn();
    } catch (err) {
      failure = errorMessage(err);
    }
    if (path !== repoPath) return false;
    if (opts.refresh !== false) {
      await refreshState();
    }
    setBusy(key, "");
    if (failure === null) {
      // Tracking/untracking rewrites .gitattributes behind the editor's back.
      if (opts.attributesChanged) onAttributesChanged?.();
      if (opts.attributesChanged) reloadExpandedPreset();
      if (opts.dataChanged !== false) onDataChanged?.();
      onActivity?.(opts.level ?? "success", opts.successTitle ?? actionName, detail || undefined);
      return true;
    }
    error = failure;
    onActivity?.("error", `${actionName} failed`, failure);
    return false;
  }

  async function initializeLfs() {
    if (!lfsState) return;
    // Preserve the repo's current on-demand preference when installing hooks.
    const skipSmudge = lfsState.repoSkipSmudge;
    await run(
      "init",
      "Initializing Git LFS hooks...",
      "Initialize LFS",
      async () => {
        await GitService.LfsInitRepo(repoPath, skipSmudge);
        return skipSmudge
          ? "Hooks installed with repo-local skip-smudge. On-Demand Mode stays enabled."
          : "Hooks installed. Git LFS filtering and pre-push checks are now active for this repository.";
      },
      { successTitle: "Git LFS initialized" },
    );
  }

  async function downloadAll() {
    const ok = await run(
      "pull-all",
      "Downloading LFS files...",
      "Download All",
      async () => {
        const message = await GitService.LfsPull(repoPath, selectedRemote, []);
        return (message ?? "").trim() || "All LFS objects are up to date.";
      },
      { successTitle: "LFS download complete" },
    );
    if (ok) selectedPaths = [];
  }

  async function uploadObjects() {
    if (!selectedRemote) return;
    await run(
      "push",
      "Uploading LFS objects...",
      "Upload Objects",
      async () => {
        const message = await GitService.LfsPush(repoPath, selectedRemote);
        return (message ?? "").trim() || `Pending LFS objects were uploaded to ${selectedRemote}.`;
      },
      { successTitle: "LFS upload complete", dataChanged: false },
    );
  }

  async function addPattern(e: SubmitEvent) {
    e.preventDefault();
    const pattern = newPattern.trim();
    if (!pattern || anyBusy || loading || refreshing || !lfsState?.installed) return;
    const ok = await run(
      "add-pattern",
      `Adding ${pattern}...`,
      "Add pattern",
      async () => {
        await GitService.LfsTrackPatterns(repoPath, [pattern]);
        return `Added ${pattern} to .gitattributes. Stage and commit matching files so they are stored as LFS objects.`;
      },
      { successTitle: `Now tracking ${pattern}`, attributesChanged: true },
    );
    if (ok) newPattern = "";
  }

  async function untrackPattern(pattern: string) {
    await run(
      `untrack:${pattern}`,
      `Removing ${pattern}...`,
      `Untrack ${pattern}`,
      async () => {
        await GitService.LfsUntrackPattern(repoPath, pattern);
        return `Removed ${pattern} from .gitattributes. Existing LFS objects are kept; new files matching this pattern will be committed directly to Git.`;
      },
      { successTitle: `Stopped tracking ${pattern}`, attributesChanged: true },
    );
  }

  async function togglePresetPattern(pattern: string) {
    if (trackedSet.has(pattern)) {
      await untrackPattern(pattern);
      return;
    }
    await run(
      `track:${pattern}`,
      `Tracking ${pattern}...`,
      `Track ${pattern}`,
      async () => {
        await GitService.LfsTrackPatterns(repoPath, [pattern]);
        return `Added ${pattern} to .gitattributes. Stage and commit matching files so they are stored as LFS objects.`;
      },
      { successTitle: `Now tracking ${pattern}`, attributesChanged: true },
    );
  }

  async function applyPreset(preset: LfsPreset) {
    const missing = preset.patterns.filter((p) => !trackedSet.has(p));
    if (missing.length === 0) return;
    await run(
      `preset:${preset.id}`,
      `Tracking ${preset.label} patterns...`,
      `Add ${preset.label} preset`,
      async () => {
        await GitService.LfsTrackPatterns(repoPath, missing);
        return `Added ${missing.length} pattern${missing.length === 1 ? "" : "s"} to .gitattributes: ${missing.join(
          ", ",
        )}. Stage and commit matching files so they are stored as LFS objects.`;
      },
      { successTitle: `Added ${preset.label} patterns`, attributesChanged: true },
    );
  }

  function previewFor(id: string): PresetPreview {
    return presetPreviews[id] ?? { loading: false, error: "", data: null };
  }

  async function loadPresetPreview(preset: LfsPreset, force = false): Promise<void> {
    const current = presetPreviews[preset.id];
    if (!force && (current?.loading || current?.data)) return;
    const targetPath = repoPath;
    const loadAtStart = loadSeq;
    const reqSeq = (previewSeq[preset.id] = (previewSeq[preset.id] ?? 0) + 1);
    presetPreviews = {
      ...presetPreviews,
      [preset.id]: { loading: true, error: "", data: current?.data ?? null },
    };
    try {
      const data = await GitService.GetLfsPatternMatches(targetPath, preset.patterns, 200);
      if (targetPath !== repoPath || loadAtStart !== loadSeq || previewSeq[preset.id] !== reqSeq) return;
      presetPreviews = {
        ...presetPreviews,
        [preset.id]: {
          loading: false,
          error: "",
          data: { ...data, files: data.files ?? [], patterns: data.patterns ?? [] },
        },
      };
    } catch (err) {
      if (targetPath !== repoPath || loadAtStart !== loadSeq || previewSeq[preset.id] !== reqSeq) return;
      presetPreviews = {
        ...presetPreviews,
        [preset.id]: { loading: false, error: errorMessage(err), data: null },
      };
    }
  }

  async function togglePreset(preset: LfsPreset) {
    if (expandedPreset === preset.id) {
      expandedPreset = null;
      return;
    }
    expandedPreset = preset.id;
    await loadPresetPreview(preset);
  }

  // Files and their LFS state change with HEAD, staged patterns or a new repo,
  // so the expanded preset is re-read whenever the app reports a revision.
  function reloadExpandedPreset(force = true) {
    const preset = presets.find((entry) => entry.id === expandedPreset);
    if (preset) void loadPresetPreview(preset, force);
  }

  async function trackLargePattern(file: LfsLargeUntrackedFile) {
    const pattern = largePattern(file);
    if (!pattern) return;
    await run(
      `large-ext:${pattern}`,
      `Tracking ${pattern}...`,
      `Track ${pattern}`,
      async () => {
        await GitService.LfsTrackPatterns(repoPath, [pattern]);
        return `Added ${pattern} to .gitattributes. Stage and commit matching files so they are stored as LFS objects.`;
      },
      { successTitle: `Now tracking ${pattern}`, attributesChanged: true },
    );
  }

  async function trackLargeFile(file: LfsLargeUntrackedFile) {
    const name = folderName(file.path);
    await run(
      `large-file:${file.path}`,
      `Tracking ${name}...`,
      `Track ${name}`,
      async () => {
        await GitService.LfsTrackPatterns(repoPath, [file.path]);
        return `Added a tracking rule for ${file.path} to .gitattributes. Commit the file so it is stored as an LFS object.`;
      },
      { successTitle: `Now tracking ${name}`, attributesChanged: true },
    );
  }

  async function prune(dryRun: boolean) {
    if (!lfsState) return;
    if (!dryRun) {
      if (!pruneConfirm) {
        armPrune();
        return;
      }
      disarmPrune();
    } else {
      disarmPrune();
    }
    const fallback = dryRun ? "Nothing to prune." : "Cache cleaned.";
    await run(
      dryRun ? "prune-preview" : "prune-clean",
      dryRun ? "Previewing prune..." : "Cleaning old cache...",
      dryRun ? "Prune preview" : "Clean old cache",
      async () => {
        const result = await GitService.LfsPrune(repoPath, dryRun);
        const normalized: LfsPruneResult = {
          dryRun: result?.dryRun ?? dryRun,
          summary: result?.summary ?? "",
        };
        pruneResult = normalized;
        return normalized.summary.trim() || fallback;
      },
      {
        refresh: !dryRun,
        dataChanged: false,
        level: dryRun ? "info" : "success",
        successTitle: dryRun ? "Prune preview ready" : "Old LFS cache cleaned",
      },
    );
  }

  async function toggleAutoDownload() {
    if (!lfsState) return;
    const nextAutoDownload = !autoDownload;
    await run(
      "on-demand",
      "Updating download mode...",
      "Update download mode",
      async () => {
        await GitService.LfsInitRepo(repoPath, !nextAutoDownload);
        return nextAutoDownload
          ? "Auto-download is on: Pull and Checkout will fetch LFS files automatically for this repository."
          : "On-Demand Mode is on: Pull and Checkout leave LFS files as 130-byte pointers (repo-local skip-smudge) until you download them.";
      },
      { successTitle: "LFS download mode updated" },
    );
  }

  async function downloadFile(file: LfsTrackedFile) {
    const name = folderName(file.path);
    await run(
      `dl:${file.path}`,
      `Downloading ${name}...`,
      `Download ${name}`,
      async () => {
        const message = await GitService.LfsPull(repoPath, selectedRemote, [file.path]);
        return (message ?? "").trim() || `${file.path} restored to the working tree.`;
      },
      { successTitle: `Downloaded ${name}` },
    );
  }

  async function freeFile(file: LfsTrackedFile) {
    const name = folderName(file.path);
    await run(
      `free:${file.path}`,
      `Freeing ${name}...`,
      `Free local copy of ${name}`,
      async () => {
        await GitService.LfsOffloadFiles(repoPath, [file.path]);
        return `${file.path} is now a 130-byte pointer. The object stays in Git LFS and can be downloaded again.`;
      },
      { successTitle: `Freed local copy of ${name}` },
    );
  }

  async function downloadSelected() {
    const paths = [...selectedDownloadablePaths];
    if (paths.length === 0) return;
    const count = paths.length;
    const ok = await run(
      "bulk-download",
      `Downloading ${count} selected file${count === 1 ? "" : "s"}...`,
      "Download Selected",
      async () => {
        const message = await GitService.LfsPull(repoPath, selectedRemote, paths);
        return (message ?? "").trim() || `${count} selected file${count === 1 ? "" : "s"} downloaded.`;
      },
      { successTitle: "Selected files downloaded" },
    );
    if (ok) selectedPaths = [];
  }

  async function freeSelected() {
    const paths = [...selectedOffloadablePaths];
    if (paths.length === 0) return;
    const count = paths.length;
    const ok = await run(
      "bulk-free",
      `Freeing ${count} local cop${count === 1 ? "y" : "ies"}...`,
      "Free Selected",
      async () => {
        await GitService.LfsOffloadFiles(repoPath, paths);
        return `${count} local file${
          count === 1 ? "" : "s"
        } replaced with 130-byte pointers. The objects stay in Git LFS and can be downloaded again.`;
      },
      { successTitle: "Local copies freed" },
    );
    if (ok) selectedPaths = [];
  }

  function toggleSelected(path: string) {
    if (globallyBusy) return;
    selectedPaths = selectedPaths.includes(path)
      ? selectedPaths.filter((p) => p !== path)
      : [...selectedPaths, path];
  }

  function toggleSelectAll() {
    if (globallyBusy || filteredFiles.length === 0) return;
    if (allVisibleSelected) {
      const visible = new Set(filteredFiles.map((f) => f.path));
      selectedPaths = selectedPaths.filter((p) => !visible.has(p));
      return;
    }
    selectedPaths = [...new Set([...selectedPaths, ...filteredFiles.map((f) => f.path)])];
  }

  function setFilter(next: LfsFilter) {
    if (activeFilter === next) return;
    activeFilter = next;
    selectedPaths = [];
  }

  function onWindowKeyDown(e: KeyboardEvent) {
    if (e.key !== "Escape" || e.defaultPrevented) return;
    // This screen stays mounted while hidden behind another tab; it must not
    // close itself when Escape is meant for a different view.
    if (!active) return;
    // Let any surface opened on top handle Escape first. Not every overlay uses
    // ARIA roles: menus are plain `absolute top-full` panels and the GitHub /
    // remote-picker modals are plain `fixed inset-0` overlays.
    if (
      document.querySelector(
        '[aria-modal="true"], [role="dialog"], [role="menu"], .fixed.inset-0, [class*="top-full"]',
      )
    ) {
      return;
    }
    // Keyboard focus outside this screen means another surface owns the key
    // (e.g. a toolbar menu trigger).
    const focused = e.target instanceof Node ? e.target : null;
    if (focused && focused !== document.body && sectionEl && !sectionEl.contains(focused)) return;
    if (pruneConfirm) {
      e.preventDefault();
      disarmPrune();
      return;
    }
    const target = e.target instanceof HTMLElement ? e.target : null;
    if (
      target &&
      (target.tagName === "INPUT" ||
        target.tagName === "TEXTAREA" ||
        target.tagName === "SELECT" ||
        target.isContentEditable)
    ) {
      target.blur();
      return;
    }
    e.preventDefault();
    onClose();
  }

  function onWindowPointerDown(e: PointerEvent) {
    if (!pruneConfirm) return;
    const target = e.target;
    if (cleanButtonEl && target instanceof Node && cleanButtonEl.contains(target)) return;
    disarmPrune();
  }

  $effect(() => {
    const path = repoPath;
    void loadAll(path);
  });

  // The screen remains mounted while another tab is active, so refresh when it
  // becomes visible again or when the app reports LFS-relevant changes (commit,
  // pull, settings save, an edited .gitattributes, ...).
  let wasActive = false;
  let lastRevision: number | null = null;
  $effect(() => {
    const isActive = active;
    const rev = revision;
    const isLoading = loading;
    untrack(() => {
      const becameActive = isActive && !wasActive;
      wasActive = isActive;
      const revisionChanged = lastRevision !== null && rev !== lastRevision;
      lastRevision = rev;
      if (!isActive) return;
      if (!lfsState || isLoading || refreshing || anyBusy) {
        // Remember the refresh so it runs as soon as the in-flight work ends.
        if (becameActive || revisionChanged) pendingRefresh = true;
        return;
      }
      if (becameActive || revisionChanged || pendingRefresh) {
        pendingRefresh = false;
        void refreshState({ remotes: true, global: true });
        reloadExpandedPreset();
      }
    });
  });

  $effect(() => {
    if (selectAllEl) selectAllEl.indeterminate = someVisibleSelected;
  });

  // Editing, adding or removing a custom preset in Settings changes both the
  // preset list and what its preview should show.
  $effect(() => {
    void customPresets;
    untrack(() => {
      presetPreviews = {};
      const preset = presets.find((entry) => entry.id === expandedPreset);
      if (preset) void loadPresetPreview(preset, true);
    });
  });

  onMount(() => {
    window.addEventListener("keydown", onWindowKeyDown);
    window.addEventListener("pointerdown", onWindowPointerDown, true);
    return () => {
      window.removeEventListener("keydown", onWindowKeyDown);
      window.removeEventListener("pointerdown", onWindowPointerDown, true);
      if (pruneConfirmTimer) clearTimeout(pruneConfirmTimer);
    };
  });
</script>

<section
  bind:this={sectionEl}
  class="@container flex h-full min-h-0 min-w-0 flex-1 flex-col bg-app-bg text-app-text"
  aria-label="Git LFS manager"
  aria-busy={globallyBusy}
>
  <!-- Header -->
  <header class="shrink-0 border-b border-app-border bg-app-bar">
    <div class="flex items-center justify-between gap-3 px-4 py-2.5">
      <div class="flex min-w-0 items-center gap-2.5">
        <div
          class="flex size-8 shrink-0 items-center justify-center rounded-md border border-app-accent/25 bg-app-accent-wash text-app-accent"
        >
          <IconHardDrive class="size-4" />
        </div>
        <div class="flex min-w-0 flex-wrap items-center gap-x-2 gap-y-1">
          <h1 class="text-sm font-semibold text-app-text">Git LFS</h1>
          <span class="max-w-[16rem] truncate font-mono text-[11px] text-app-muted" title={repoPath}>
            {repoName}
          </span>
          <span
            class="inline-flex shrink-0 items-center gap-1.5 rounded-full border px-2 py-0.5 text-[10px] font-medium {statusToneClass}"
            title={status.title}
            role="status"
          >
            {#if loading && !lfsState}
              <IconRefresh class="size-2.5 animate-spin" />
            {:else}
              <span class="size-1.5 rounded-full {statusDotClass}"></span>
            {/if}
            {status.label}
          </span>
          {#if installed && effectiveVersion}
            <span
              class="shrink-0 rounded-md border border-app-border bg-app-bg px-1.5 py-0.5 font-mono text-[10px] text-app-muted"
              title="Installed git-lfs version"
            >
              {effectiveVersion}
            </span>
          {/if}
          {#if installed && repoSkipSmudge}
            <span
              class="inline-flex shrink-0 items-center gap-1 rounded-full border border-app-warning bg-app-warning-wash px-2 py-0.5 text-[10px] font-medium text-app-warning"
              title="Repo-local skip-smudge is enabled: Pull and Checkout leave LFS files as pointers."
            >
              <IconCloud class="size-2.5" /> On-Demand
            </span>
          {/if}
        </div>
      </div>
    </div>

    <!-- Toolbar -->
    <div
      class="flex flex-wrap items-center gap-2 border-t border-app-border/70 bg-app-panel/50 px-4 py-2"
    >
      {#if lfsState && installed}
        {#if !lfsState.hooksInitialized}
          <button
            type="button"
            class="inline-flex items-center gap-1.5 rounded-md bg-app-primary px-2.5 py-1.5 text-xs font-medium text-app-on-primary transition-colors hover:brightness-110 disabled:cursor-not-allowed disabled:opacity-45"
            disabled={globallyBusy}
            title="Install Git LFS hooks in this repository (git lfs install --local)"
            onclick={() => void initializeLfs()}
          >
            {#if busy["init"]}
              <IconRefresh class="size-3.5 animate-spin" />
            {:else}
              <IconHardDrive class="size-3.5" />
            {/if}
            <span>{busy["init"] ? "Initializing..." : "Initialize LFS"}</span>
          </button>
        {/if}
        <button
          type="button"
          class="inline-flex items-center gap-1.5 rounded-md border border-app-border bg-app-bg px-2.5 py-1.5 text-xs font-medium text-app-text transition-colors hover:bg-app-hover disabled:cursor-not-allowed disabled:opacity-45"
          disabled={globallyBusy || pointerCount === 0}
          title={pointerCount === 0
            ? "All tracked LFS files are already downloaded on disk"
            : selectedRemote
              ? `Download ${pointerCount} missing LFS file${pointerCount === 1 ? "" : "s"} from ${selectedRemote} (git lfs pull)`
              : "Download all missing LFS files. No remote configured — cached objects may still be checked out."}
          onclick={() => void downloadAll()}
        >
          {#if busy["pull-all"]}
            <IconRefresh class="size-3.5 animate-spin text-app-accent" />
          {:else}
            <IconDownload class="size-3.5 text-app-accent" />
          {/if}
          <span>{busy["pull-all"] ? "Downloading..." : "Download All"}</span>
        </button>
        <span class="inline-flex" title={uploadTitle}>
          <button
            type="button"
            class="inline-flex items-center gap-1.5 rounded-md border border-app-border bg-app-bg px-2.5 py-1.5 text-xs font-medium text-app-text transition-colors hover:bg-app-hover disabled:cursor-not-allowed disabled:opacity-45"
            disabled={globallyBusy || !selectedRemote}
            title={uploadTitle}
            onclick={() => void uploadObjects()}
          >
            {#if busy["push"]}
              <IconRefresh class="size-3.5 animate-spin text-app-accent" />
            {:else}
              <IconUpload class="size-3.5 text-app-accent" />
            {/if}
            <span>{busy["push"] ? "Uploading..." : "Upload Objects"}</span>
          </button>
        </span>
        <span class="mx-0.5 hidden h-4 w-px bg-app-border sm:block"></span>
      {/if}
      <button
        type="button"
        class="inline-flex items-center gap-1.5 rounded-md border border-app-border bg-app-bg px-2.5 py-1.5 text-xs font-medium text-app-text transition-colors hover:bg-app-hover"
        title="Open .gitattributes in the repository file editor"
        onclick={onOpenGitattributes}
      >
        <IconFileCog class="size-3.5 text-app-muted" />
        <span>Edit .gitattributes</span>
      </button>
      <button
        type="button"
        class="inline-flex items-center gap-1.5 rounded-md border border-app-border bg-app-bg px-2.5 py-1.5 text-xs font-medium text-app-text transition-colors hover:bg-app-hover"
        title="Open Git LFS settings: auto-download, concurrent transfers, and cache retention"
        onclick={onOpenSettings}
      >
        <IconSettings class="size-3.5 text-app-muted" />
        <span>LFS Settings</span>
      </button>

      <div class="ml-auto flex flex-wrap items-center gap-2">
        {#if activeLabel}
          <span class="inline-flex items-center gap-1.5 text-[11px] text-app-accent" role="status">
            <IconRefresh class="size-3 animate-spin" />
            {activeLabel}
          </span>
        {/if}
        {#if lfsState && installed}
          {#if remoteError}
            <span
              class="inline-flex items-center gap-1 text-[11px] text-app-muted"
              title={remoteError}
            >
              <IconCloudOff class="size-3.5 shrink-0 text-app-danger" />
              <span class="text-app-danger">Remotes unavailable</span>
              <button
                type="button"
                class="ml-0.5 rounded-md border border-app-danger/60 bg-app-danger-wash px-1.5 py-0.5 text-[10px] font-medium text-app-danger transition-colors hover:bg-app-danger/15 disabled:cursor-not-allowed disabled:opacity-50"
                disabled={globallyBusy}
                title="Retry reading the repository's remotes"
                onclick={() => void manualRefresh()}
              >
                Retry
              </button>
            </span>
          {:else if remotes.length > 0}
            <label
              class="inline-flex items-center gap-1.5 text-[11px] text-app-muted"
              title="Remote used for LFS downloads and uploads"
            >
              <IconCloud class="size-3.5" />
              <span class="hidden sm:inline">Remote</span>
              <span class="relative inline-flex items-center">
                <select
                  bind:value={selectedRemote}
                  disabled={globallyBusy}
                  class="appearance-none rounded-md border border-app-border bg-app-bg py-1 pr-6 pl-2 font-mono text-[11px] leading-4 text-app-text outline-none focus:border-app-accent disabled:cursor-not-allowed disabled:opacity-50"
                  aria-label="Remote used for LFS transfers"
                >
                  {#each remotes as remote (remote)}
                    <option value={remote}>{remote}</option>
                  {/each}
                </select>
                <IconChevronDown class="pointer-events-none absolute right-1.5 size-3 text-app-muted" />
              </span>
            </label>
          {:else}
            <span
              class="inline-flex items-center gap-1 text-[11px] text-app-muted"
              title="Add a git remote to download from or upload to a server. Cached LFS objects can still be checked out."
            >
              <IconCloud class="size-3.5 shrink-0" /> No remote configured
            </span>
          {/if}
        {/if}
      </div>
    </div>
  </header>

  <!-- Body -->
  <div class="min-h-0 flex-1 overflow-y-auto @4xl:overflow-hidden">
    <div
      class="mx-auto flex min-h-0 w-full max-w-[1600px] flex-col gap-3 p-3 sm:p-4 @4xl:h-full"
    >
      {#if loading && !lfsState}
        <div class="flex shrink-0 flex-col gap-3" role="status" aria-live="polite">
          <div class="flex items-center gap-2 text-xs text-app-muted">
            <IconRefresh class="size-3.5 animate-spin text-app-accent" />
            <span>Reading repository LFS state...</span>
          </div>
          <div
            class="grid grid-cols-1 gap-3 @4xl:grid-cols-[minmax(17rem,21rem)_minmax(0,1fr)]"
            aria-hidden="true"
          >
            <div class="flex flex-col gap-3">
              <div class="animate-pulse rounded-lg border border-app-border bg-app-panel p-3">
                <div class="h-3 w-28 rounded-md bg-app-hover"></div>
                <div class="mt-3 flex flex-wrap gap-1.5">
                  <div class="h-6 w-16 rounded-md bg-app-hover/70"></div>
                  <div class="h-6 w-20 rounded-md bg-app-hover/70"></div>
                  <div class="h-6 w-14 rounded-md bg-app-hover/70"></div>
                </div>
                <div class="mt-3 h-8 w-full rounded-md bg-app-hover/60"></div>
                <div class="mt-3 space-y-1.5">
                  <div class="h-7 w-full rounded-md bg-app-hover/50"></div>
                  <div class="h-7 w-full rounded-md bg-app-hover/50"></div>
                </div>
              </div>
              <div class="animate-pulse rounded-lg border border-app-border bg-app-panel p-3">
                <div class="h-3 w-36 rounded-md bg-app-hover"></div>
                <div class="mt-3 grid grid-cols-2 gap-2">
                  <div class="h-16 rounded-md bg-app-hover/60"></div>
                  <div class="h-16 rounded-md bg-app-hover/60"></div>
                </div>
                <div class="mt-3 h-7 w-2/3 rounded-md bg-app-hover/50"></div>
              </div>
            </div>
            <div class="animate-pulse rounded-lg border border-app-border bg-app-panel p-3">
              <div class="h-3 w-40 rounded-md bg-app-hover"></div>
              <div class="mt-3 flex gap-2">
                <div class="h-6 w-48 rounded-md bg-app-hover/60"></div>
                <div class="ml-auto h-6 w-32 rounded-md bg-app-hover/60"></div>
              </div>
              <div class="mt-3 space-y-1.5">
                {#each [0, 1, 2, 3, 4, 5, 6] as row (row)}
                  <div class="h-8 w-full rounded-md bg-app-hover/50"></div>
                {/each}
              </div>
            </div>
          </div>
        </div>
      {:else if loadError && !lfsState}
        <div
          class="flex min-h-64 flex-1 flex-col items-center justify-center gap-3 rounded-lg border border-app-danger bg-app-danger-wash px-6 py-12 text-center"
          role="alert"
        >
          <div
            class="flex size-12 items-center justify-center rounded-full border border-app-danger bg-app-bg/40 text-app-danger"
          >
            <IconAlertTriangle class="size-6" />
          </div>
          <h2 class="text-sm font-semibold text-app-text">Could not load Git LFS state</h2>
          <p class="max-w-lg text-xs leading-relaxed break-words text-app-muted select-text">
            {loadError}
          </p>
          <button
            type="button"
            class="mt-1 inline-flex items-center gap-1.5 rounded-md bg-app-primary px-3 py-1.5 text-xs font-medium text-app-on-primary transition-colors hover:brightness-110 disabled:cursor-not-allowed disabled:opacity-50"
            disabled={loading}
            title="Retry loading the Git LFS state for this repository"
            onclick={() => void loadAll(repoPath)}
          >
            <IconRefresh class="size-3.5 {loading ? 'animate-spin' : ''}" />
            <span>Retry</span>
          </button>
        </div>
      {:else if lfsState}
        {#if error}
          <div
            class="flex shrink-0 items-start gap-2 rounded-lg border border-app-danger bg-app-danger-wash px-3 py-2 text-xs text-app-danger"
            role="alert"
          >
            <IconAlertTriangle class="mt-0.5 size-3.5 shrink-0" />
            <div class="min-w-0 flex-1 leading-relaxed break-words select-text">{error}</div>
            <button
              type="button"
              class="flex size-7 shrink-0 items-center justify-center rounded-md transition-colors hover:bg-app-bg/40"
              title="Dismiss error"
              aria-label="Dismiss error"
              onclick={() => (error = "")}
            >
              <IconX class="size-3.5" />
            </button>
          </div>
        {/if}

        {#if !installed}
          <div
            class="flex shrink-0 flex-wrap items-start gap-2.5 rounded-lg border border-app-danger bg-app-danger-wash px-3 py-2.5"
            role="alert"
          >
            <IconAlertTriangle class="mt-0.5 size-4 shrink-0 text-app-danger" />
            <div class="min-w-0 flex-1 space-y-1.5">
              <div class="text-xs font-medium text-app-danger">git-lfs is not installed</div>
              <p class="text-[11px] leading-relaxed text-app-text">
                Git LFS is required to track, download, and store large files. Install it, then refresh
                this screen.
              </p>
              {#if isMac}
                <div class="flex flex-wrap items-center gap-2">
                  <code
                    class="rounded-md border border-app-danger/60 bg-app-bg px-2 py-1 font-mono text-[11px] text-app-text select-text"
                  >
                    brew install git-lfs
                  </code>
                  <span class="text-[11px] text-app-muted">
                    Run in Terminal, then click Refresh.
                  </span>
                </div>
              {:else}
                <p class="text-[11px] leading-relaxed text-app-text">
                  Install Git LFS from <span class="font-mono text-app-danger">git-lfs.com</span> or your
                  package manager, then click Refresh.
                </p>
              {/if}
            </div>
            <button
              type="button"
              class="inline-flex shrink-0 items-center gap-1 rounded-md border border-app-danger bg-app-bg/40 px-2 py-1 text-[11px] font-medium text-app-danger transition-colors hover:bg-app-danger/15 disabled:cursor-not-allowed disabled:opacity-50"
              disabled={loading || refreshing}
              title="Re-check whether git-lfs is installed"
              onclick={() => void loadAll(repoPath)}
            >
              <IconRefresh class="size-3 {loading ? 'animate-spin' : ''}" /> Refresh
            </button>
          </div>
        {/if}

        {#if installed && largeUntracked.length > 0}
          <div class="shrink-0 overflow-hidden rounded-lg border border-app-warning bg-app-warning-wash">
            <div
              class="flex items-start gap-2.5 border-b border-app-warning/30 bg-app-warning/10 px-3 py-2"
            >
              <IconAlertTriangle class="mt-0.5 size-4 shrink-0 text-app-warning" />
              <div class="min-w-0 flex-1">
                <div class="text-xs font-medium text-app-warning">
                  {largeUntracked.length} large file{largeUntracked.length === 1 ? " is" : "s are"} not
                  tracked by Git LFS
                </div>
                <p class="mt-0.5 text-[11px] leading-relaxed text-app-text">
                  Files of 50 MB or more are committed directly to Git, slowing clones and possibly
                  exceeding remote push limits. Track them with LFS, then commit and push.
                </p>
              </div>
            </div>
            <div class="max-h-40 divide-y divide-app-warning/20 overflow-y-auto">
              {#each largeUntracked as file (file.path)}
                {@const pattern = largePattern(file)}
                {@const extBusy = pattern ? busy[`large-ext:${pattern}`] : undefined}
                {@const fileBusy = busy[`large-file:${file.path}`]}
                <div class="flex flex-wrap items-center gap-x-3 gap-y-1.5 px-3 py-1.5">
                  <p class="min-w-0 flex-1 text-[11px] leading-relaxed break-words text-app-text">
                    <span class="font-mono" title={file.path}>{file.path}</span>
                    <span class="ml-1 text-app-muted">({formatBytes(file.size)})</span>
                  </p>
                  <div class="flex shrink-0 flex-wrap items-center gap-1.5">
                    {#if pattern}
                      <button
                        type="button"
                        class="inline-flex items-center gap-1 rounded-md border border-app-warning/60 bg-app-bg/50 px-2 py-1 text-[11px] font-medium text-app-text transition-colors hover:border-app-warning hover:bg-app-warning/10 disabled:cursor-not-allowed disabled:opacity-45"
                        disabled={globallyBusy}
                        title={`Add ${pattern} to .gitattributes so files like this are stored with Git LFS`}
                        onclick={() => void trackLargePattern(file)}
                      >
                        {#if extBusy}
                          <IconRefresh class="size-3 animate-spin" />
                        {:else}
                          <IconPlus class="size-3" />
                        {/if}
                        <span>Track {pattern}</span>
                      </button>
                    {/if}
                    <button
                      type="button"
                      class="inline-flex items-center gap-1 rounded-md border border-app-border bg-transparent px-2 py-1 text-[11px] font-medium text-app-text transition-colors hover:border-app-warning hover:bg-app-warning/10 disabled:cursor-not-allowed disabled:opacity-45"
                      disabled={globallyBusy}
                      title={`Track only this file: ${file.path}`}
                      aria-label={`Track only ${file.path}`}
                      onclick={() => void trackLargeFile(file)}
                    >
                      {#if fileBusy}
                        <IconRefresh class="size-3 animate-spin" />
                      {:else}
                        <IconPlus class="size-3" />
                      {/if}
                      <span>Track this file only</span>
                    </button>
                  </div>
                </div>
              {/each}
            </div>
          </div>
        {/if}

        <div
          class="grid min-h-0 flex-1 grid-cols-1 gap-3 @4xl:grid-cols-[var(--patterns,minmax(17rem,21rem))_minmax(0,1fr)] @4xl:grid-rows-[minmax(0,1fr)]"
          style:--patterns={panelSize("lfs-patterns")}
        >
          <!-- Left column: patterns + storage -->
          <div class="relative flex min-h-0 min-w-0 flex-col">
          <!-- Stacked in a narrow pane, where there is no width to share. -->
          <ResizeHandle id="lfs-patterns" edge="right" label="patterns" min={240} keep={320} class="hidden @4xl:block" />
          <div class="flex min-h-0 flex-col gap-3 @4xl:overflow-y-auto @4xl:pr-0.5">
            <!-- Tracked Patterns -->
            <section class="shrink-0 rounded-lg border border-app-border bg-app-panel">
              <div class="flex items-center justify-between gap-2 border-b border-app-border px-3 py-2.5">
                <div class="flex min-w-0 items-center gap-2">
                  <IconFileCog class="size-4 shrink-0 text-app-accent" />
                  <h2 class="text-xs font-semibold text-app-text">Tracked Patterns</h2>
                </div>
                <span
                  class="shrink-0 rounded-full border border-app-border bg-app-bg px-1.5 py-0.5 font-mono text-[10px] text-app-muted"
                  title="Patterns tracked in .gitattributes"
                >
                  {patterns.length} tracked
                </span>
              </div>
              <div class="space-y-3 p-3">
                {#if patterns.length > 0}
                  <div class="flex flex-wrap gap-1.5">
                    {#each patterns as pattern (pattern)}
                      {@const untracking = busy[`untrack:${pattern}`]}
                      <span
                        class="inline-flex max-w-full items-center gap-1 rounded-md border border-app-border bg-app-bg py-0.5 pr-0.5 pl-1.5 font-mono text-[11px] leading-5 text-app-text"
                      >
                        <span class="truncate" title="Tracked pattern: {pattern}">{pattern}</span>
                        <button
                          type="button"
                          class="flex size-6 shrink-0 items-center justify-center rounded-md text-app-muted transition-colors hover:bg-app-hover hover:text-app-danger disabled:cursor-not-allowed disabled:opacity-40"
                          disabled={!installed || globallyBusy}
                          title={`Stop tracking ${pattern}`}
                          aria-label={`Stop tracking ${pattern}`}
                          onclick={() => void untrackPattern(pattern)}
                        >
                          {#if untracking}
                            <IconRefresh class="size-2.5 animate-spin" />
                          {:else}
                            <IconX class="size-2.5" />
                          {/if}
                        </button>
                      </span>
                    {/each}
                  </div>
                {:else}
                  <div
                    class="rounded-md border border-dashed border-app-border bg-app-bg/40 px-3 py-3 text-center text-[11px] leading-relaxed text-app-muted"
                  >
                    No patterns tracked yet. Add a pattern below or start with a preset.
                  </div>
                {/if}

                <form class="flex items-center gap-1.5" onsubmit={addPattern}>
                  <input
                    type="text"
                    bind:value={newPattern}
                    disabled={!installed || globallyBusy}
                    placeholder="*.glb"
                    spellcheck="false"
                    autocomplete="off"
                    aria-label="Add a tracking pattern, for example *.glb"
                    class="min-w-0 flex-1 rounded-md border border-app-border bg-app-bg px-2.5 py-1.5 font-mono text-xs text-app-text outline-none placeholder:text-app-muted focus:border-app-accent disabled:cursor-not-allowed disabled:opacity-50 select-text"
                  />
                  <button
                    type="submit"
                    class="inline-flex shrink-0 items-center gap-1 rounded-md bg-app-primary px-2.5 py-1.5 text-xs font-medium text-app-on-primary transition-colors hover:brightness-110 disabled:cursor-not-allowed disabled:opacity-45"
                    disabled={!installed || globallyBusy || !newPattern.trim()}
                    title="Add this pattern to .gitattributes (Enter)"
                  >
                    {#if busy["add-pattern"]}
                      <IconRefresh class="size-3.5 animate-spin" />
                    {:else}
                      <IconPlus class="size-3.5" />
                    {/if}
                    <span>Add</span>
                  </button>
                </form>
                <p class="-mt-1.5 text-[11px] leading-relaxed text-app-muted">
                  Patterns are written to <span class="font-mono text-app-text">.gitattributes</span> with
                  the LFS filter. Stage and commit matching files to store them as LFS objects.
                </p>

                <div class="space-y-1.5 border-t border-app-border pt-3">
                  <div class="flex items-center justify-between gap-2">
                    <span class="text-[10px] font-semibold tracking-wider text-app-muted uppercase">
                      Quick presets
                    </span>
                    <span class="text-[11px] text-app-muted">Create your own in Settings → Git LFS</span>
                  </div>
                  <div class="flex flex-col gap-1.5">
                    {#each presets as preset (preset.id)}
                      {@const missing = preset.patterns.filter((p) => !trackedSet.has(p))}
                      {@const presetBusy = busy[`preset:${preset.id}`]}
                      {@const preview = previewFor(preset.id)}
                      {@const presetOpen = expandedPreset === preset.id}
                      <div
                        class="rounded-md border transition-colors {presetOpen
                          ? 'border-app-accent/50 bg-app-bg'
                          : 'border-app-border bg-app-bg/60 hover:border-app-accent/30'}"
                      >
                        <div class="flex items-center gap-1 py-0.5 pr-1 pl-0.5">
                          <button
                            type="button"
                            class="flex min-w-0 flex-1 items-center gap-1.5 rounded-md px-1 py-1 text-left text-[11px] text-app-text transition-colors hover:bg-app-hover"
                            aria-expanded={presetOpen}
                            title={`Show the ${preset.label} extensions and the repository files they cover`}
                            onclick={() => void togglePreset(preset)}
                          >
                            <IconChevronDown
                              class="size-3 shrink-0 text-app-muted transition-transform {presetOpen
                                ? 'rotate-180'
                                : ''}"
                            />
                            <span class="truncate font-medium">{preset.label}</span>
                            {#if preset.id.startsWith("custom:")}
                              <span
                                class="shrink-0 rounded-md bg-app-accent-wash px-1 text-[9px] font-medium text-app-accent"
                                title="Custom preset, managed in Settings → Git LFS"
                              >
                                Custom
                              </span>
                            {/if}
                            <span class="shrink-0 font-mono text-[10px] text-app-muted">
                              {preset.patterns.length}
                            </span>
                          </button>
                          <button
                            type="button"
                            class="inline-flex shrink-0 items-center gap-1 rounded border border-app-border bg-app-panel px-1.5 py-0.5 text-[10px] font-medium transition-colors disabled:cursor-not-allowed disabled:opacity-45 {missing.length ===
                            0
                              ? 'text-emerald-400/90'
                              : 'text-app-text hover:border-app-accent/50 hover:bg-app-hover'}"
                            disabled={!installed || globallyBusy || missing.length === 0}
                            title={missing.length === 0
                              ? `All patterns in the ${preset.label} preset are already tracked`
                              : `Track ${missing.length} pattern${missing.length === 1 ? "" : "s"} for ${preset.label}: ${missing.join(", ")}`}
                            onclick={() => void applyPreset(preset)}
                          >
                            {#if presetBusy}
                              <IconRefresh class="size-3 shrink-0 animate-spin text-app-accent" />
                            {:else if missing.length === 0}
                              <IconCheck class="size-3 shrink-0" />
                            {:else}
                              <IconPlus class="size-3 shrink-0 text-app-accent" />
                            {/if}
                            <span>{missing.length === 0 ? "Tracked" : `+${missing.length}`}</span>
                          </button>
                        </div>

                        <div class="flex flex-wrap gap-1 px-2 pb-1.5">
                          {#each preset.patterns as pattern (pattern)}
                            {@const isTracked = trackedSet.has(pattern)}
                            {@const chipBusy = busy[`track:${pattern}`] || busy[`untrack:${pattern}`]}
                            <button
                              type="button"
                              aria-pressed={isTracked}
                              disabled={!installed || globallyBusy}
                            class="inline-flex items-center gap-1 rounded border px-1.5 py-px font-mono text-[10px] leading-4 transition-colors disabled:cursor-not-allowed disabled:opacity-50 {isTracked
                                ? 'border-app-success bg-app-success-wash text-app-success hover:border-app-danger hover:bg-app-danger-wash hover:text-app-danger'
                                : 'border-app-border bg-app-panel text-app-muted hover:border-app-accent/60 hover:bg-app-hover hover:text-app-text'}"
                              title={isTracked
                                ? `${pattern} is tracked — click to stop tracking`
                                : `Click to track ${pattern} with Git LFS`}
                              onclick={() => void togglePresetPattern(pattern)}
                            >
                              {#if chipBusy}
                                <IconRefresh class="size-2.5 shrink-0 animate-spin" />
                              {:else if isTracked}
                                <IconCheck class="size-2.5 shrink-0" />
                              {:else}
                                <IconPlus class="size-2.5 shrink-0 opacity-60" />
                              {/if}
                              <span>{pattern}</span>
                            </button>
                          {/each}
                        </div>

                        {#if presetOpen}
                          <div class="border-t border-app-border/70 px-2 py-1.5">
                            {#if preview.loading && !preview.data}
                              <div class="flex items-center gap-1.5 py-1 text-[11px] text-app-muted">
                                <IconRefresh class="size-3 animate-spin text-app-accent" />
                                <span>Scanning repository files...</span>
                              </div>
                            {:else if preview.error}
                              <div class="py-1 text-[11px] text-app-danger">{preview.error}</div>
                            {:else if preview.data}
                              <div
                                class="flex items-center justify-between gap-2 pb-1 text-[11px] text-app-muted"
                              >
                                <span>
                                  <span class="font-mono text-app-text tabular-nums">
                                    {preview.data.totalFiles}
                                  </span>
                                  file{preview.data.totalFiles === 1 ? "" : "s"} in this repository
                                </span>
                                <span class="font-mono tabular-nums">{formatBytes(preview.data.totalBytes)}</span>
                              </div>
                              {#if preview.data.files.length === 0}
                                <div
                                  class="rounded-md border border-dashed border-app-border bg-app-panel/40 px-2 py-2 text-center text-[11px] leading-relaxed text-app-muted"
                                >
                                  No repository files match these extensions yet.
                                </div>
                              {:else}
                                <div
                                  class="max-h-44 overflow-y-auto rounded-md border border-app-border/70 bg-app-panel/40"
                                >
                                  {#each preview.data.files as file (file.path)}
                                    <div
                                      class="flex items-center gap-2 border-b border-app-border/40 px-1.5 py-1 last:border-0"
                                    >
                                      <span
                                        class="min-w-0 flex-1 truncate font-mono text-[10px] text-app-text"
                                        title={file.path}
                                      >
                                        {file.path}
                                      </span>
                                      {#if file.tracked}
                                        <span
                                          class="shrink-0 rounded-md bg-app-accent-wash px-1 text-[9px] font-medium text-app-accent"
                                          title="Already stored as an LFS object"
                                        >
                                          LFS
                                        </span>
                                      {/if}
                                      <span class="shrink-0 font-mono text-[10px] tabular-nums text-app-muted">
                                        {formatBytes(file.size)}
                                      </span>
                                    </div>
                                  {/each}
                                </div>
                                {#if preview.data.totalFiles > preview.data.files.length}
                                  <div class="pt-1 text-[11px] text-app-muted">
                                    Showing the first {preview.data.files.length} of
                                    {preview.data.totalFiles} files.
                                  </div>
                                {/if}
                              {/if}
                            {/if}
                          </div>
                        {/if}
                      </div>
                    {/each}
                  </div>
                </div>
              </div>
            </section>

            <!-- Local Storage & Cache -->
            <section class="shrink-0 rounded-lg border border-app-border bg-app-panel">
              <div class="flex items-center justify-between gap-2 border-b border-app-border px-3 py-2.5">
                <div class="flex min-w-0 items-center gap-2">
                  <IconHardDrive class="size-4 shrink-0 text-app-accent" />
                  <h2 class="text-xs font-semibold text-app-text">Local Storage &amp; Cache</h2>
                </div>
              </div>
              <div class="space-y-3 p-3">
                <div class="grid grid-cols-2 gap-2">
                  <div
                    class="min-w-0 rounded-md border border-app-border bg-app-bg/50 px-2.5 py-2"
                    title="Size of the local LFS object cache under the repository's git common dir (lfs/objects)"
                  >
                    <div class="text-[10px] font-medium tracking-wider text-app-muted uppercase">
                      LFS cache
                    </div>
                    <div class="mt-1 font-mono text-sm font-semibold tabular-nums text-app-text">
                      {formatBytes(cacheBytes)}
                    </div>
                    <div class="mt-0.5 truncate text-[10px] text-app-muted">
                      {cacheObjectCount} object{cacheObjectCount === 1 ? "" : "s"} in .git/lfs/objects
                    </div>
                  </div>
                  <div
                    class="min-w-0 rounded-md border border-app-border bg-app-bg/50 px-2.5 py-2"
                    title="Total size of tracked LFS files currently materialized in the working tree"
                  >
                    <div class="text-[10px] font-medium tracking-wider text-app-muted uppercase">
                      On disk
                    </div>
                    <div class="mt-1 font-mono text-sm font-semibold tabular-nums text-app-text">
                      {formatBytes(downloadedBytes)}
                    </div>
                    <div class="mt-0.5 truncate text-[10px] text-app-muted">
                      {downloadedCount} of {totalCount} tracked file{totalCount === 1 ? "" : "s"}
                    </div>
                  </div>
                </div>

                <div class="space-y-2">
                  <div class="flex flex-wrap items-center gap-2">
                    <button
                      type="button"
                      class="inline-flex items-center gap-1.5 rounded-md border border-app-border bg-app-bg px-2.5 py-1.5 text-[11px] font-medium text-app-text transition-colors hover:border-app-accent/50 hover:bg-app-hover disabled:cursor-not-allowed disabled:opacity-45"
                      disabled={!installed || globallyBusy}
                      title="Run git lfs prune --dry-run to preview how much old cache can be cleaned"
                      onclick={() => void prune(true)}
                    >
                      {#if busy["prune-preview"]}
                        <IconRefresh class="size-3.5 animate-spin text-app-accent" />
                      {:else}
                        <IconHardDrive class="size-3.5 text-app-muted" />
                      {/if}
                      <span>{busy["prune-preview"] ? "Checking..." : "Preview Prune"}</span>
                    </button>
                    <button
                      bind:this={cleanButtonEl}
                      type="button"
                      class="inline-flex items-center gap-1.5 rounded-md border px-2.5 py-1.5 text-[11px] font-medium transition-colors disabled:cursor-not-allowed disabled:opacity-45 {pruneConfirm
                        ? 'border-app-danger bg-app-danger-wash text-app-danger hover:bg-app-danger/15'
                        : 'border-app-border bg-app-bg text-app-text hover:border-app-danger hover:bg-app-hover hover:text-app-danger'}"
                      disabled={!installed || globallyBusy}
                      title={pruneConfirm
                        ? "Click again to remove old, unreferenced LFS objects from the local cache. Unpushed objects are kept."
                        : "Remove old, unreferenced LFS objects from .git/lfs/objects. Objects that have not been pushed are kept."}
                      onclick={() => void prune(false)}
                      onblur={() => {
                        if (pruneConfirm) disarmPrune();
                      }}
                    >
                      {#if busy["prune-clean"]}
                        <IconRefresh class="size-3.5 animate-spin" />
                      {:else}
                        <IconTrash class="size-3.5" />
                      {/if}
                      <span>
                        {busy["prune-clean"]
                          ? "Cleaning..."
                          : pruneConfirm
                            ? "Confirm Clean"
                            : "Clean Old Cache"}
                      </span>
                    </button>
                  </div>
                  <p class="text-[11px] leading-relaxed text-app-muted">
                    Prune clears old, unreferenced objects from
                    <span class="font-mono text-app-text">.git/lfs/objects</span>; unpushed objects are
                    always kept.
                  </p>
                </div>

                {#if pruneResult}
                  <div
                    class="overflow-hidden rounded-md border border-app-border bg-app-bg"
                    role="status"
                  >
                    <div
                      class="flex items-center justify-between gap-2 border-b border-app-border/70 px-2.5 py-1.5"
                    >
                      <span class="text-[10px] font-semibold tracking-wider text-app-muted uppercase">
                        {pruneResult.dryRun ? "Prune preview" : "Prune result"}
                      </span>
                      <button
                        type="button"
                        class="flex size-6 shrink-0 items-center justify-center rounded-md text-app-muted transition-colors hover:bg-app-hover hover:text-app-text"
                        title="Dismiss prune output"
                        aria-label="Dismiss prune output"
                        onclick={() => (pruneResult = null)}
                      >
                        <IconX class="size-3" />
                      </button>
                    </div>
                    <pre
                      class="max-h-32 overflow-auto px-2.5 py-2 font-mono text-[11px] leading-relaxed whitespace-pre-wrap break-words text-app-text select-text">{pruneResult.summary.trim() ||
                        (pruneResult.dryRun ? "Nothing to prune." : "Cache cleaned.")}</pre>
                  </div>
                {/if}

                <div class="border-t border-app-border pt-3">
                  <div class="flex items-start justify-between gap-3">
                    <div class="min-w-0">
                      <div class="flex flex-wrap items-center gap-1.5">
                        <span class="text-xs font-medium text-app-text">Auto-download on Pull</span>
                        {#if installed && !autoDownload}
                          <span
                            class="rounded-full border border-app-warning bg-app-warning-wash px-1.5 py-0.5 text-[10px] font-medium text-app-warning"
                          >
                            On-Demand
                          </span>
                        {/if}
                        {#if busy["on-demand"]}
                          <IconRefresh class="size-3 animate-spin text-app-accent" />
                        {/if}
                      </div>
                      <p class="mt-1 text-[11px] leading-relaxed text-app-muted">
                        Skip auto-download on Pull by turning this off: On-Demand Mode keeps LFS files as
                        130-byte pointers in the working tree until you download them.
                      </p>
                    </div>
                    <button
                      type="button"
                      role="switch"
                      aria-checked={autoDownload}
                      aria-label="Auto-download LFS files on Pull"
                      disabled={!installed || globallyBusy}
                      class="relative mt-0.5 inline-flex h-5 w-9 shrink-0 items-center rounded-full border transition-colors disabled:cursor-not-allowed disabled:opacity-40 {autoDownload
                        ? 'border-app-accent bg-app-primary'
                        : 'border-app-border bg-app-bg'}"
                      title={autoDownload
                        ? "Auto-download is on. Turn off to enable On-Demand Mode (repo-local skip-smudge)."
                        : "On-Demand Mode is active. Turn on to download LFS files automatically on Pull and Checkout."}
                      onclick={() => void toggleAutoDownload()}
                    >
                      <span
                        class="inline-block size-3.5 rounded-full shadow-sm transition-transform {autoDownload
                          ? 'translate-x-[1.125rem] bg-app-on-primary'
                          : 'translate-x-0.5 bg-app-text'}"
                      ></span>
                    </button>
                  </div>
                  <p
                    class="mt-2 rounded-md border border-app-border/70 bg-app-bg/40 px-2.5 py-2 text-[11px] leading-relaxed text-app-muted"
                  >
                    Changing this writes a
                    <span class="font-mono text-app-text">repo-local skip-smudge</span> setting, so it only
                    affects this repository.
                    {autoDownload
                      ? "Pull and Checkout will fetch LFS files automatically."
                      : "On-Demand Mode is active: downloads happen only when you ask for them."}
                  </p>
                </div>

                {#if globalConfig?.installed}
                  <div
                    class="flex flex-wrap items-center justify-between gap-2 border-t border-app-border pt-2.5 text-[11px] text-app-muted"
                  >
                    <span>
                      Global defaults:
                      <span class="font-mono text-app-text">{globalConfig.concurrentTransfers}</span>
                      concurrent transfers ·
                      <span class="font-mono text-app-text">{globalConfig.pruneOffsetDays}</span>
                      day cache retention
                    </span>
                    <button
                      type="button"
                      class="inline-flex items-center gap-1 rounded-md px-1.5 py-1 text-[11px] font-medium text-app-accent transition-colors hover:bg-app-accent-wash"
                      title="Open Git LFS settings"
                      onclick={onOpenSettings}
                    >
                      <IconSettings class="size-3" /> Configure
                    </button>
                  </div>
                {/if}
              </div>
            </section>
          </div>
          </div>

          <!-- Right column: tracked files -->
          <section
            class="flex min-h-0 flex-col overflow-hidden rounded-lg border border-app-border bg-app-panel"
          >
            <div class="flex shrink-0 items-center justify-between gap-2 border-b border-app-border px-3 py-2.5">
              <div class="flex min-w-0 flex-wrap items-center gap-x-2 gap-y-1">
                <div class="flex items-center gap-2">
                  <IconPackage class="size-4 shrink-0 text-app-accent" />
                  <h2 class="text-xs font-semibold text-app-text">Tracked LFS Files</h2>
                </div>
                <span
                  class="rounded-full border border-app-border bg-app-bg px-1.5 py-0.5 font-mono text-[10px] text-app-muted"
                  title="Tracked LFS files in the current revision"
                >
                  {totalCount}
                </span>
                {#if totalCount > 0}
                  <span class="font-mono text-[10px] text-app-muted" title="Sum of the real LFS object sizes">
                    {formatBytes(totalLfsBytes)} in Git LFS
                  </span>
                {/if}
                {#if hasSelection}
                  <span
                    class="rounded-full border border-app-accent/30 bg-app-accent-wash px-1.5 py-0.5 text-[10px] font-medium text-app-accent"
                  >
                    {selectedPaths.length} selected
                  </span>
                {/if}
              </div>
              <button
                type="button"
                class="flex size-7 shrink-0 items-center justify-center rounded-md text-app-muted transition-colors hover:bg-app-hover hover:text-app-text disabled:cursor-not-allowed disabled:opacity-40"
                disabled={loading || globallyBusy || !lfsState}
                title="Refresh LFS files, cache stats, and remotes"
                aria-label="Refresh LFS state"
                onclick={() => void manualRefresh()}
              >
                <IconRefresh class="size-3.5 {refreshing ? 'animate-spin' : ''}" />
              </button>
            </div>

            <div
              class="flex shrink-0 flex-wrap items-center justify-between gap-2 border-b border-app-border bg-app-bg/30 px-3 py-2"
            >
              <div
                class="inline-flex rounded-md border border-app-border bg-app-bg p-0.5"
                role="group"
                aria-label="Filter tracked LFS files"
              >
                {#each FILTER_TABS as tab (tab.id)}
                  {@const count =
                    tab.id === "all" ? totalCount : tab.id === "downloaded" ? downloadedCount : pointerCount}
                  {@const active = activeFilter === tab.id}
                  <button
                    type="button"
                    aria-pressed={active}
                    class="inline-flex items-center gap-1 rounded px-2 py-1.5 text-[11px] font-medium transition-colors {active
                      ? 'bg-app-accent-wash text-app-accent'
                      : 'text-app-muted hover:bg-app-hover hover:text-app-text'}"
                    title={tab.title}
                    onclick={() => setFilter(tab.id)}
                  >
                    <span>{tab.label}</span>
                    <span
                      class="font-mono text-[10px] tabular-nums {active
                        ? 'text-app-accent'
                        : 'text-app-muted'}"
                    >
                      {count}
                    </span>
                  </button>
                {/each}
              </div>
              <div class="flex flex-wrap items-center gap-1.5">
                {#if hasSelection}
                  {#if selectedDownloadableCount > 0}
                    <button
                      type="button"
                      class="inline-flex h-7 items-center gap-1 rounded-md border border-app-border bg-app-bg px-2 text-[11px] font-medium text-app-text transition-colors hover:border-app-accent/50 hover:bg-app-hover disabled:cursor-not-allowed disabled:opacity-40"
                      disabled={!installed || globallyBusy || !lfsState}
                      title={bulkDownloadTitle}
                      onclick={() => void downloadSelected()}
                    >
                      {#if busy["bulk-download"]}
                        <IconRefresh class="size-3 animate-spin text-app-accent" />
                      {:else}
                        <IconDownload class="size-3 text-app-accent" />
                      {/if}
                      <span>
                        {busy["bulk-download"]
                          ? "Downloading..."
                          : `Download Selected (${selectedDownloadableCount})`}
                      </span>
                    </button>
                  {/if}
                  {#if selectedOffloadableCount > 0}
                    <button
                      type="button"
                      class="inline-flex h-7 items-center gap-1 rounded-md border border-app-border bg-app-bg px-2 text-[11px] font-medium text-app-text transition-colors hover:border-app-danger hover:bg-app-hover hover:text-app-danger disabled:cursor-not-allowed disabled:opacity-40"
                      disabled={!installed || globallyBusy || !lfsState}
                      title={bulkFreeTitle}
                      onclick={() => void freeSelected()}
                    >
                      {#if busy["bulk-free"]}
                        <IconRefresh class="size-3 animate-spin" />
                      {:else}
                        <IconCloudOff class="size-3" />
                      {/if}
                      <span>
                        {busy["bulk-free"] ? "Freeing..." : `Free Selected (${selectedOffloadableCount})`}
                      </span>
                    </button>
                  {/if}
                  <button
                    type="button"
                    class="inline-flex h-7 items-center rounded-md px-2 text-[11px] font-medium text-app-muted transition-colors hover:bg-app-hover hover:text-app-text disabled:cursor-not-allowed disabled:opacity-40"
                    disabled={globallyBusy}
                    title="Clear the current file selection"
                    onclick={() => (selectedPaths = [])}
                  >
                    Clear
                  </button>
                {/if}
              </div>
            </div>

            {#if filteredFiles.length === 0}
              <div
                class="flex min-h-56 flex-1 flex-col items-center justify-center gap-2.5 px-6 py-10 text-center"
              >
                <div
                  class="flex size-11 items-center justify-center rounded-full border border-app-border bg-app-bg {!installed
                    ? 'text-amber-300'
                    : 'text-app-muted'}"
                >
                  {#if !installed}
                    <IconAlertTriangle class="size-5" />
                  {:else}
                    <IconPackage class="size-5" />
                  {/if}
                </div>
                {#if !installed}
                  <div class="text-xs font-medium text-app-text">Git LFS is not installed</div>
                  <p class="max-w-sm text-[11px] leading-relaxed text-app-muted">
                    Install git-lfs, then refresh this screen to inspect tracked files.
                  </p>
                {:else if totalCount === 0}
                  <div class="text-xs font-medium text-app-text">No LFS files tracked yet</div>
                  {#if patterns.length > 0}
                    <p class="max-w-sm text-[11px] leading-relaxed text-app-muted">
                      Patterns are configured, but no committed LFS objects were found. Track files on
                      the left, then stage and commit matching files to start using Git LFS.
                    </p>
                  {:else}
                    <p class="max-w-sm text-[11px] leading-relaxed text-app-muted">
                      Add a pattern on the left (for example
                      <span class="font-mono text-app-text">*.blend</span>) and commit matching files to
                      store them with Git LFS. Files already committed to Git are not converted
                      automatically.
                    </p>
                  {/if}
                {:else}
                  <div class="text-xs font-medium text-app-text">No files match this filter</div>
                  <p class="max-w-sm text-[11px] leading-relaxed text-app-muted">
                    {#if activeFilter === "downloaded"}
                      None of the {totalCount} tracked LFS file{totalCount === 1 ? " is" : "s are"} downloaded
                      on disk yet.
                    {:else}
                      All {totalCount} tracked LFS file{totalCount === 1 ? " is" : "s are"} downloaded on
                      disk.
                    {/if}
                  </p>
                  <button
                    type="button"
                    class="inline-flex items-center gap-1 rounded-md border border-app-border bg-app-bg px-2.5 py-1 text-[11px] font-medium text-app-text transition-colors hover:bg-app-hover"
                    title="Show all tracked LFS files"
                    onclick={() => setFilter("all")}
                  >
                    Show all files
                  </button>
                {/if}
              </div>
            {:else}
              <div class="max-h-[60vh] min-h-0 overflow-auto @4xl:max-h-none @4xl:flex-1">
                <div class="min-w-[36rem]">
                  <div
                    class="sticky top-0 z-10 grid grid-cols-[1.25rem_minmax(0,1fr)_4rem_7.25rem_8.75rem] items-center gap-2 border-b border-app-border bg-app-bar/95 px-3 py-1.5 text-[10px] font-semibold tracking-wider text-app-muted uppercase backdrop-blur-sm"
                  >
                    <input
                      bind:this={selectAllEl}
                      type="checkbox"
                      checked={allVisibleSelected}
                      disabled={!installed || globallyBusy || filteredFiles.length === 0}
                      onchange={toggleSelectAll}
                      class="size-3.5 accent-app-accent disabled:cursor-not-allowed disabled:opacity-40"
                      title={allVisibleSelected
                        ? "Clear selection for visible files"
                        : "Select all visible files"}
                      aria-label="Select all visible LFS files"
                    />
                    <span>File</span>
                    <span class="text-right">Size</span>
                    <span>Status</span>
                    <span class="text-right">Action</span>
                  </div>
                  {#each filteredFiles as file (file.path)}
                    {@const selected = selectedSet.has(file.path)}
                    {@const name = folderName(file.path)}
                    {@const dir = dirOf(file.path)}
                    {@const rowBusy = busy[rowBusyKey(file)]}
                    <div
                      class="grid grid-cols-[1.25rem_minmax(0,1fr)_4rem_7.25rem_8.75rem] items-center gap-2 border-b border-app-border/50 px-3 py-1.5 transition-colors last:border-b-0 {selected
                        ? 'bg-app-accent-wash'
                        : 'hover:bg-app-hover/60'}"
                    >
                      <input
                        type="checkbox"
                        checked={selected}
                        disabled={globallyBusy}
                        onchange={() => toggleSelected(file.path)}
                        class="size-3.5 accent-app-accent disabled:cursor-not-allowed disabled:opacity-40"
                        title={selected ? `Deselect ${file.path}` : `Select ${file.path}`}
                        aria-label={`Select ${file.path}`}
                      />
                      <div class="flex min-w-0 items-center gap-2">
                        <IconFileArchive
                          class="size-3.5 shrink-0 {file.downloaded ? 'text-app-accent' : 'text-app-muted'}"
                        />
                        <div class="min-w-0">
                          <div class="truncate font-mono text-[11px] leading-4 text-app-text" title={file.path}>
                            {name}
                          </div>
                          {#if dir}
                            <div class="truncate font-mono text-[10px] leading-4 text-app-muted" title={file.path}>
                              {dir}
                            </div>
                          {/if}
                        </div>
                      </div>
                      <span
                        class="text-right font-mono text-[11px] text-app-text tabular-nums"
                        title={`Real LFS object size: ${formatBytes(file.size)}`}
                      >
                        {formatBytes(file.size)}
                      </span>
                      <div>
                        {#if file.downloaded}
                          <span
                            class="inline-flex items-center gap-1 rounded-full border border-app-success bg-app-success-wash px-1.5 py-0.5 text-[10px] font-medium whitespace-nowrap text-app-success"
                            title="The full file is present in the working tree"
                          >
                            <IconCheck class="size-2.5" /> Downloaded
                          </span>
                        {:else}
                          <span
                            class="inline-flex items-center gap-1 rounded-full border border-app-warning bg-app-warning-wash px-1.5 py-0.5 text-[10px] font-medium whitespace-nowrap text-app-warning"
                            title="The working tree contains a 130-byte Git LFS pointer; the real object is not materialized"
                          >
                            <IconCloud class="size-2.5" /> Pointer · 130 B
                          </span>
                        {/if}
                      </div>
                      <div class="flex justify-end">
                        {#if file.downloaded}
                          <button
                            type="button"
                            class="inline-flex w-full items-center justify-center gap-1 rounded-md border border-app-border bg-app-bg px-2 py-1 text-[11px] font-medium text-app-text transition-colors hover:border-app-danger hover:bg-app-hover hover:text-app-danger disabled:cursor-not-allowed disabled:opacity-40"
                            disabled={!installed || globallyBusy}
                            title="Free local copy: replace this file in the working tree with a 130-byte pointer. The object stays in Git LFS and the local cache."
                            onclick={() => void freeFile(file)}
                          >
                            {#if rowBusy}
                              <IconRefresh class="size-3 animate-spin" />
                              <span>Freeing...</span>
                            {:else}
                              <IconCloudOff class="size-3" />
                              <span>Free Local Copy</span>
                            {/if}
                          </button>
                        {:else}
                          <button
                            type="button"
                            class="inline-flex w-full items-center justify-center gap-1 rounded-md border border-app-border bg-app-bg px-2 py-1 text-[11px] font-medium text-app-text transition-colors hover:border-app-accent/50 hover:bg-app-hover disabled:cursor-not-allowed disabled:opacity-40"
                            disabled={!installed || globallyBusy}
                            title={selectedRemote
                              ? `Download this file from ${selectedRemote} (git lfs pull)`
                              : "Download this file. No remote configured — cached objects may still be checked out."}
                            onclick={() => void downloadFile(file)}
                          >
                            {#if rowBusy}
                              <IconRefresh class="size-3 animate-spin text-app-accent" />
                              <span>Downloading...</span>
                            {:else}
                              <IconDownload class="size-3 text-app-accent" />
                              <span>Download</span>
                            {/if}
                          </button>
                        {/if}
                      </div>
                    </div>
                  {/each}
                </div>
              </div>
            {/if}
          </section>
        </div>
      {/if}
    </div>
  </div>
</section>
