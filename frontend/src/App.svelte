<script lang="ts">
  import { setTheme } from "./lib/theme.svelte";
  import { onMount } from "svelte";
  import { Events } from "@wailsio/runtime";
  import { GitHubService, GitService } from "../bindings/gitgummy";
  import type { AccountStatus, CommitAuthorQuery } from "../bindings/gitgummy/internal/github/models";
  import type {
    Ref,
    RefsInfo,
    Remote,
    RepoConfigFile,
    StashEntry,
    UndoState,
    WorkingStatus,
    Worktree,
  } from "../bindings/gitgummy/internal/git/models";
  import { authorAvatarKey, parseCommitLog, type GraphCommit } from "./lib/graph";
  import { folderName } from "./lib/format";
  import {
    formatNotificationReason,
    type ActivityLevel,
    type ActivityNotification,
    type GitHubNotification,
    type ToastItem,
  } from "./lib/notifications";
  import {
    formatShortcut,
    loadSettings,
    matchesShortcut,
    saveSettings,
    type AppSettings,
  } from "./lib/settings";
  import TitleBar from "./lib/layout/TitleBar.svelte";
  import ToastStack from "./lib/layout/ToastStack.svelte";
  import TooltipHost from "./lib/layout/TooltipHost.svelte";
  import SettingsModal, { type SettingsTab } from "./lib/layout/SettingsModal.svelte";
  import Toolbar from "./lib/layout/Toolbar.svelte";
  import Sidebar from "./lib/layout/Sidebar.svelte";
  import CommitList from "./lib/layout/CommitList.svelte";
  import StatusBar from "./lib/layout/StatusBar.svelte";
  import TerminalPanel from "./lib/layout/TerminalPanel.svelte";
  import RemotePickerModal from "./lib/layout/RemotePickerModal.svelte";
  import UndoConflictModal from "./lib/layout/UndoConflictModal.svelte";
  import CommitPanel from "./lib/layout/CommitPanel.svelte";
  import DiffTabView, { diffKey, type DiffSource } from "./lib/layout/DiffTabView.svelte";
  import RepoFileEditor from "./lib/layout/RepoFileEditor.svelte";
  import ReleasesView from "./lib/layout/ReleasesView.svelte";
  import LfsView from "./lib/layout/LfsView.svelte";
  import StashPanel from "./lib/layout/StashPanel.svelte";
  import MergeConflictsView from "./lib/layout/MergeConflictsView.svelte";
  import IconX from "~icons/lucide/x";
  import IconHistory from "~icons/lucide/history";
  import IconFileCog from "~icons/lucide/file-cog";
  import IconPackage from "~icons/lucide/package";
  import IconHardDrive from "~icons/lucide/hard-drive";
  import IconGitMerge from "~icons/lucide/git-merge";
  import ChangesPanel from "./lib/layout/ChangesPanel.svelte";
  import GitHubAuthModal from "./lib/layout/GitHubAuthModal.svelte";
  import Splash from "./lib/layout/Splash.svelte";

  type Tab = { id: number; path: string };

  let tabs = $state<Tab[]>([]);
  let activeId = $state(-1);
  let nextTabId = 1;
  let sessionReady = false;
  let loadSeq = 0;
  let repoPath = $derived(tabs.find((t) => t.id === activeId)?.path ?? "");
  // Raw state: the graph can hold 100k+ commits, which must not be proxied.
  let commits = $state.raw<GraphCommit[]>([]);
  let refsInfo = $state.raw<RefsInfo | null>(null);
  let loadingMore = $state(false);
  let graphSeq = 0;
  let work = $state.raw<WorkingStatus | null>(null);
  let remotes = $state<string[]>([]);
  let pullRemote = $state("");
  let pushRemote = $state("");
  let recentRepos = $state<string[]>([]);
  let githubStatus = $state<AccountStatus | null>(null);
  let githubModalOpen = $state(false);
  let settings = $state<AppSettings>(loadSettings());
  let settingsOpen = $state(false);
  let settingsTab = $state<SettingsTab>("appearance");
  let notificationsOpen = $state(false);
  let githubNotifications = $state<GitHubNotification[]>([]);
  let activityNotifications = $state<ActivityNotification[]>([]);
  let loadingNotifications = $state(false);
  let notificationsError = $state("");
  let toasts = $state<ToastItem[]>([]);
  let nextActivityId = 1;
  let nextToastId = 1;
  let lastNotifFetchMs = 0;
  let seededGitHubNotifs = false;
  const seenGitHubUnreadIds = new Set<string>();
  let authorAvatars = $state.raw<Record<string, string>>({});
  const inflightAvatars = new Set<string>();
  let avatarEpoch = 0;
  let isMac = $state(true);
  let loading = $state(false);
  let syncing = $state(false);
  let syncNote = $state("");
  let pushRemotes = $state<string[] | null>(null);
  let error = $state("");
  let undoState = $state<UndoState | null>(null);
  let undoConflict = $state<{ kind: "undo" | "redo"; label: string; conflicts: string[] } | null>(null);
  // Shared monotonic token for undo-state reads (see refreshUndoState).
  let undoSeq = 0;
  // One terminal per repository tab. Switching tabs only hides it, so a running
  // command and the scrollback survive; closing the terminal or the tab ends it.
  type TabTerminal = { tabId: number; dir: string; shown: boolean };
  let terminals = $state<TabTerminal[]>([]);
  const activeTerminal = $derived(terminals.find((t) => t.tabId === activeId));
  let changesOpen = $state(false);
  let selectedHash = $state("");
  let selectedStash = $state("");
  let stashes = $state.raw<StashEntry[]>([]);
  let worktrees = $state.raw<Worktree[]>([]);
  let remoteInfos = $state.raw<Remote[]>([]);
  let configFiles = $state.raw<RepoConfigFile[]>([]);
  const selectedStashEntry = $derived(stashes.find((s) => s.hash === selectedStash));
  // File diffs, repo config editors (.gitignore, .gitattributes), and Releases open as tabs next to History.
  type DiffTab = { key: string; title: string; source: DiffSource };
  let diffTabs = $state<DiffTab[]>([]);
  let configTabs = $state<string[]>([]);
  let configDirty = $state<Record<string, boolean>>({});
  let releasesOpen = $state(false);
  let lfsOpen = $state(false);
  let activeView = $state("history"); // "history", "releases", "lfs", a DiffTab key, or "config:<fileName>"
  const activeDiff = $derived(diffTabs.find((t) => t.key === activeView));
  const activeConfigFile = $derived(activeView.startsWith("config:") ? activeView.slice("config:".length) : "");

  // The Git LFS screen and the .gitattributes editor stay mounted (hidden) while
  // another view is active, so a repoPath change alone cannot tell them their
  // data went stale. These counters are passed down as props: bump them after
  // commit/pull/actions, after the editor changes .gitattributes, and after LFS
  // tracking changes, and the affected view re-reads on its next activation.
  let lfsRevision = $state(0);
  let gitattributesRevision = $state(0);

  // ---- Merge conflicts screen. ----
  let conflictsOpen = $state(false);
  let conflictFocusPath = $state("");
  let conflictFocusSeq = $state(0);
  // Set when a push was rejected because the remote is ahead: the error band
  // then offers the one-click "Pull & Resolve" bridge.
  let pushErrorAction = $state<{ label: string; run: () => void } | null>(null);
  const conflictedCount = $derived(work?.conflicted ?? 0);
  // True while a merge/rebase/cherry-pick is still waiting to be completed
  // even after every conflicted file has been resolved and staged.
  const conflictOperationActive = $derived(!!work?.operation && work.operation !== "unmerged");
  const showConflictsTab = $derived(conflictsOpen || conflictedCount > 0 || conflictOperationActive);

  function openConflicts(path = "") {
    if (!repoPath) return;
    conflictFocusPath = path;
    if (path) conflictFocusSeq++;
    conflictsOpen = true;
    activeView = "conflicts";
  }

  function closeConflicts() {
    conflictsOpen = false;
    conflictFocusPath = "";
    if (activeView === "conflicts") {
      const fallbackCfg = configTabs[configTabs.length - 1];
      activeView =
        diffTabs[diffTabs.length - 1]?.key ??
        (fallbackCfg ? `config:${fallbackCfg}` : releasesOpen ? "releases" : lfsOpen ? "lfs" : "history");
    }
  }

  // Reload the graph and working status after a merge completed or aborted.
  async function refreshAfterConflicts() {
    const path = repoPath;
    if (!path) return;
    await loadGraph(path);
    await refreshWork();
  }

  // A pull or stash pop that stopped on conflicts still changed the working
  // tree: reload it and hand the user the conflicts screen instead of leaving
  // a raw git error behind.
  async function revealConflictsIfAny() {
    const path = repoPath;
    if (!path) return;
    await loadGraph(path).catch(() => {});
    await refreshWork();
    if ((work?.conflicted ?? 0) > 0) openConflicts();
  }

  // Mirrors git.IsNonFastForwardError: a push rejected because the remote has
  // commits the local branch lacks gets the Pull & Resolve bridge.
  function isNonFastForwardMessage(msg: string): boolean {
    const m = msg.toLowerCase();
    return m.includes("non-fast-forward") || m.includes("fetch first") || m.includes("[rejected]");
  }

  // The push-rejected bridge: pull the remote changes; a clean merge pushes
  // right away, conflicts open the Merge Conflicts screen.
  async function pullAndResolve(remote: string) {
    if (!repoPath || syncing) return;
    const path = repoPath;
    pushErrorAction = null;
    syncing = true;
    syncNote = `Pulling from ${remote}...`;
    error = "";
    try {
      await GitService.PullRepo(path, remote);
      syncNote = `Pushing to ${remote}...`;
      await GitService.PushRepo(path, remote);
      syncNote = `Pulled from ${remote} and pushed`;
      recordActivity("success", `Pulled from ${remote} and pushed`);
      await loadGraph(path);
      await refreshWork();
    } catch (err) {
      syncNote = "";
      const msg = err instanceof Error ? err.message : String(err);
      error = msg;
      recordActivity("error", "Pull & Resolve failed", { detail: msg });
      await loadGraph(path).catch(() => {});
      await refreshWork();
      if ((work?.conflicted ?? 0) > 0) openConflicts();
    } finally {
      syncing = false;
    }
  }

  function openReleases() {
    if (!repoPath) return;
    releasesOpen = true;
    activeView = "releases";
  }

  function closeReleases() {
    releasesOpen = false;
    if (activeView === "releases") {
      const fallbackCfg = configTabs[configTabs.length - 1];
      activeView = fallbackCfg ? `config:${fallbackCfg}` : (diffTabs[diffTabs.length - 1]?.key ?? "history");
    }
  }

  function openLfs() {
    if (!repoPath) return;
    lfsOpen = true;
    activeView = "lfs";
  }

  function closeLfs() {
    lfsOpen = false;
    if (activeView === "lfs") {
      const fallbackCfg = configTabs[configTabs.length - 1];
      activeView = fallbackCfg ? `config:${fallbackCfg}` : (diffTabs[diffTabs.length - 1]?.key ?? "history");
    }
  }

  function openConfigFile(fileName: string) {
    if (!repoPath) return;
    if (!configTabs.includes(fileName)) {
      configTabs = [...configTabs, fileName];
    }
    activeView = `config:${fileName}`;
  }

  function closeConfigFile(fileName: string) {
    const idx = configTabs.indexOf(fileName);
    configTabs = configTabs.filter((n) => n !== fileName);
    delete configDirty[fileName];
    if (activeView === `config:${fileName}`) {
      const nextCfg = configTabs[Math.min(idx, configTabs.length - 1)];
      activeView = nextCfg
        ? `config:${nextCfg}`
        : (diffTabs[diffTabs.length - 1]?.key ?? (releasesOpen ? "releases" : lfsOpen ? "lfs" : "history"));
    }
  }

  async function refreshConfigFiles() {
    const path = repoPath;
    if (!path) return;
    try {
      const list = await GitService.GetRepoConfigFiles(path);
      if (path === repoPath) configFiles = list ?? [];
    } catch {
      // Keep previous metadata.
    }
  }

  function openDiff(source: DiffSource) {
    const key = diffKey(source);
    if (!diffTabs.some((t) => t.key === key)) {
      diffTabs = [...diffTabs, { key, title: source.path.slice(source.path.lastIndexOf("/") + 1), source }];
    }
    activeView = key;
  }

  function closeDiff(key: string) {
    const idx = diffTabs.findIndex((t) => t.key === key);
    diffTabs = diffTabs.filter((t) => t.key !== key);
    if (activeView === key) {
      const fallbackCfg = configTabs[configTabs.length - 1];
      activeView =
        diffTabs[Math.min(idx, diffTabs.length - 1)]?.key ??
        (fallbackCfg ? `config:${fallbackCfg}` : releasesOpen ? "releases" : lfsOpen ? "lfs" : "history");
    }
  }

  // ---- Undo / redo state. ----
  // Trailing separators may differ between terminal payloads and repoPath.
  function normalizeRepoPath(path: string): string {
    return path.replace(/[\\/]+$/, "");
  }

  function isCurrentRepoPath(path: string): boolean {
    if (!path || !repoPath) return false;
    return normalizeRepoPath(path) === normalizeRepoPath(repoPath);
  }

  // Every undo-state read shares one monotonic token: a slow response from an
  // earlier request must never overwrite a newer state (for example a
  // SyncUndoBaseline result that just picked up an external Git change).
  function applyUndoState(path: string, state: UndoState | null | undefined, seq: number) {
    if (!state || seq !== undoSeq || !isCurrentRepoPath(path)) return;
    undoState = state;
  }

  // Set while SyncUndoBaseline is running; undo-state reads wait for it so
  // they cannot observe undo.json mid-sync and report stale state.
  let undoBaselinePromise: Promise<void> | null = null;

  async function refreshUndoState(path = repoPath) {
    if (!path) return;
    const seq = ++undoSeq;
    while (undoBaselinePromise) await undoBaselinePromise;
    if (!isCurrentRepoPath(path)) return;
    try {
      const state = await GitService.GetUndoState(path);
      applyUndoState(path, state, seq);
    } catch {
      // Keep the last known undo state.
    }
  }

  async function syncUndoBaseline() {
    if (!repoPath || loading) return;
    const path = repoPath;
    const seq = ++undoSeq;
    const prev = undoBaselinePromise;
    const run = (async () => {
      if (prev) await prev;
      try {
        const state = await GitService.SyncUndoBaseline(path);
        applyUndoState(path, state, seq);
      } catch {
        // Keep the last known undo state.
      }
    })();
    undoBaselinePromise = run;
    try {
      await run;
    } finally {
      if (undoBaselinePromise === run) undoBaselinePromise = null;
    }
  }

  const commitByHash = $derived(new Map(commits.map((c) => [c.hash, c])));
  const selectedCommit = $derived(commitByHash.get(selectedHash));
  const refsByHash = $derived.by(() => {
    const m = new Map<string, Ref[]>();
    for (const r of refsInfo?.refs ?? []) {
      const list = m.get(r.hash);
      if (list) list.push(r);
      else m.set(r.hash, [r]);
    }
    return m;
  });

  const repoName = $derived(repoPath ? folderName(repoPath) : "");
  // Branch worktrees live in "<repo>.worktrees/<branch>". Their tabs lead with
  // the branch, which is what tells them apart, and name the repo after it.
  function tabTitle(path: string): { title: string; subtitle: string } {
    if (!path) return { title: "New Tab", subtitle: "" };
    const parent = folderName(path.slice(0, path.length - folderName(path).length).replace(/[\\/]+$/, ""));
    return parent.endsWith(".worktrees")
      ? { title: folderName(path), subtitle: parent.slice(0, -".worktrees".length) }
      : { title: folderName(path), subtitle: "" };
  }
  const tabItems = $derived(tabs.map((t) => ({ id: t.id, ...tabTitle(t.path), path: t.path })));

  // Persist open tabs and the active one so the next launch restores them.
  $effect(() => {
    const paths = tabs.map((t) => t.path).filter(Boolean);
    const active = repoPath;
    if (sessionReady) void GitService.SaveSession({ tabs: paths, active });
  });
  const branch = $derived(refsInfo?.branch || (refsInfo?.head ? "detached HEAD" : ""));
  const topUnreadGitHub = $derived(githubNotifications.find((n) => n.unread));
  const unreadPreview = $derived(topUnreadGitHub ? `${topUnreadGitHub.repo}: ${topUnreadGitHub.title}` : "");
  const status = $derived(
    syncNote ||
      (loading
        ? "Loading history..."
        : loadingMore
          ? `Loading history... ${commits.length.toLocaleString()} commits so far`
          : repoPath || "Ready"),
  );

  $effect(() => {
    saveSettings(settings);
    setTheme(settings.theme);
  });

  function openSettings(tab: SettingsTab = "appearance") {
    settingsTab = tab;
    settingsOpen = true;
  }

  function dismissToast(id: number) {
    toasts = toasts.filter((t) => t.id !== id);
  }

  function pushToast(
    level: ActivityLevel,
    title: string,
    opts?: { detail?: string; actionLabel?: string; onAction?: () => void },
  ) {
    if (!settings.showToasts) return;
    const id = nextToastId++;
    toasts = [...toasts.slice(-2), { id, level, title, detail: opts?.detail, actionLabel: opts?.actionLabel, onAction: opts?.onAction }];
    const ttl = level === "error" ? 6000 : 3500;
    setTimeout(() => dismissToast(id), ttl);
  }

  function recordActivity(
    level: ActivityLevel,
    title: string,
    opts?: { detail?: string; repo?: string; toast?: boolean },
  ) {
    const item: ActivityNotification = {
      id: nextActivityId++,
      level,
      title,
      detail: opts?.detail,
      repo: opts?.repo ?? (repoName || undefined),
      time: Math.floor(Date.now() / 1000),
      unread: level === "error",
    };
    activityNotifications = [item, ...activityNotifications].slice(0, 60);
    if (opts?.toast !== false) {
      pushToast(
        level,
        title,
        level === "error"
          ? { detail: opts?.detail, actionLabel: "Details", onAction: () => (notificationsOpen = true) }
          : { detail: opts?.detail },
      );
    }
  }

  // Bumped on every account change so a slow response for the previous account is dropped.
  let notifEpoch = 0;

  async function refreshGitHubNotifications(announceNew = false) {
    if (!githubStatus?.signedIn || loadingNotifications) return;
    const epoch = notifEpoch;
    loadingNotifications = true;
    lastNotifFetchMs = Date.now();
    try {
      const list = (await GitHubService.ListNotifications(30)) ?? [];
      if (epoch !== notifEpoch) return;
      notificationsError = "";
      githubNotifications = list;
      const freshUnread: GitHubNotification[] = [];
      for (const n of list) {
        if (n.unread && !seenGitHubUnreadIds.has(n.id)) {
          seenGitHubUnreadIds.add(n.id);
          if (seededGitHubNotifs && announceNew) freshUnread.push(n);
        }
      }
      seededGitHubNotifs = true;
      if (freshUnread.length === 1) {
        const n = freshUnread[0];
        pushToast("info", n.title, {
          detail: `${n.repo} · ${formatNotificationReason(n.reason)}`,
          actionLabel: "Open",
          onAction: () => void openGitHubNotification(n),
        });
      } else if (freshUnread.length > 1) {
        pushToast("info", `${freshUnread.length} new GitHub notifications`, {
          detail: `${freshUnread[0].repo}: ${freshUnread[0].title}`,
          actionLabel: "View",
          onAction: () => (notificationsOpen = true),
        });
      }
    } catch (err) {
      if (epoch === notifEpoch) notificationsError = err instanceof Error ? err.message : String(err);
    } finally {
      if (epoch === notifEpoch) loadingNotifications = false;
    }
  }

  async function openGitHubNotification(item: GitHubNotification) {
    if (item.unread) {
      githubNotifications = githubNotifications.map((n) => (n.id === item.id ? { ...n, unread: false } : n));
      void GitHubService.MarkNotificationRead(item.id).catch(() => {});
    }
    if (item.webUrl) {
      await GitHubService.OpenGitHubURL(item.webUrl).catch(() => {});
    }
  }

  function markGitHubNotificationRead(id: string) {
    githubNotifications = githubNotifications.map((n) => (n.id === id ? { ...n, unread: false } : n));
    void GitHubService.MarkNotificationRead(id).catch(() => {});
  }

  function markAllNotificationsRead() {
    const hadGitHubUnread = githubNotifications.some((n) => n.unread);
    githubNotifications = githubNotifications.map((n) => (n.unread ? { ...n, unread: false } : n));
    activityNotifications = activityNotifications.map((a) => (a.unread ? { ...a, unread: false } : a));
    if (hadGitHubUnread && githubStatus?.signedIn) {
      void GitHubService.MarkAllNotificationsRead().catch(() => {});
    }
  }

  function markActivityRead(id: number) {
    activityNotifications = activityNotifications.map((a) => (a.id === id ? { ...a, unread: false } : a));
  }

  function clearActivityNotifications() {
    activityNotifications = [];
  }

    // GitHub notification background polling obeys settings.notificationPollSeconds (0 = manual only).
  $effect(() => {
    const seconds = settings.notificationPollSeconds;
    const signedIn = !!githubStatus?.signedIn;
    if (!signedIn || seconds <= 0) return;
    const timer = setInterval(() => {
      void refreshGitHubNotifications(true);
    }, seconds * 1000);
    return () => clearInterval(timer);
  });

  onMount(() => {
    GitService.GetOS()
      .then((os) => (isMac = os === "darwin"))
      .catch(() => {});

    GitHubService.GetStatus()
      .then((st) => {
        githubStatus = st;
        // On first launch (not signed in and never prompted yet), ask to authorize GitHub.
        if (!st.signedIn && !st.prompted) {
          githubModalOpen = true;
        } else if (st.signedIn) {
          void refreshGitHubNotifications(false);
        }
      })
      .catch(() => {});

    void restoreSession();

    const offSelect = Events.On("repo:select", () => void openRepo());
    const offOpen = Events.On("repo:open", (ev: { data: string }) => {
      if (ev.data) void openRepoPath(ev.data);
    });
    const offRecent = Events.On("recent:updated", (ev: { data: string[] }) => {
      recentRepos = ev.data ?? [];
    });
    const offDropped = Events.On("repo:dropped", (ev: { data: { repos: string[] | null; errors: string[] | null } }) => {
      const repos = ev.data?.repos ?? [];
      const errors = ev.data?.errors ?? [];
      for (const msg of errors) {
        error = msg;
        recordActivity("error", msg, { repo: "Open repository" });
      }
      void (async () => {
        for (const path of repos) await openRepoPath(path);
      })();
    });
    const offTerminalDone = Events.On(
      "terminal:command-done",
      (ev: {
        data: {
          id: string;
          dir: string;
          command?: string;
          exitCode?: number;
          recorded?: boolean;
          label?: string;
        };
      }) => {
        const payload = ev?.data;
        if (!payload?.dir || !repoPath) return;
        // Ignore commands run from another open tab's terminal.
        if (!isCurrentRepoPath(payload.dir)) return;
        const path = repoPath;
        void refreshUndoState(path);
        if (payload.recorded) {
          void loadGraph(path);
          void refreshWork();
          lfsRevision += 1;
          gitattributesRevision += 1;
        } else {
          // Not recorded: the working tree may still differ (e.g. untracked files).
          void refreshWork();
        }
      },
    );

    window.addEventListener("keydown", onGlobalKey, true);

    return () => {
      window.removeEventListener("keydown", onGlobalKey, true);
      offSelect();
      offOpen();
      offRecent();
      offDropped();
      offTerminalDone();
    };
  });

  function toggleTerminal() {
    if (!repoPath) return;
    if (activeTerminal) activeTerminal.shown = !activeTerminal.shown;
    else terminals = [...terminals, { tabId: activeId, dir: repoPath, shown: true }];
  }

  let commitList: ReturnType<typeof CommitList> | undefined = $state();

  function openSearch() {
    if (!repoPath) return;
    activeView = "history"; // search lives in the History view
    void commitList?.openSearch();
  }

  function isEditableTarget(e: KeyboardEvent): boolean {
    const target = e.target as HTMLElement | null;
    return !!target?.closest?.('input, textarea, select, [contenteditable="true"], .xterm');
  }

  function onGlobalKey(e: KeyboardEvent) {
    if (settingsOpen) return;
    if (matchesShortcut(e, settings.shortcuts.openSettings, isMac)) {
      e.preventDefault();
      e.stopPropagation();
      openSettings("appearance");
      return;
    }
    if (matchesShortcut(e, settings.shortcuts.toggleTerminal, isMac)) {
      e.preventDefault();
      e.stopPropagation();
      toggleTerminal();
      return;
    }
    // Search commits (default Cmd+F / Ctrl+F); leave it to the terminal when it has focus.
    if (matchesShortcut(e, settings.shortcuts.search, isMac)) {
      if ((e.target as HTMLElement | null)?.closest?.(".xterm")) return;
      e.preventDefault();
      e.stopPropagation();
      openSearch();
      return;
    }
    // Undo / Redo. Leave text fields, terminal job control and background
    // modals alone so their own Cmd/Ctrl+Z behavior keeps working.
    if (undoConflict || githubModalOpen || pushRemotes) return;
    if (isEditableTarget(e)) return;
    if (matchesShortcut(e, settings.shortcuts.undo, isMac)) {
      e.preventDefault();
      e.stopPropagation();
      void runUndoRedo("undo", false);
      return;
    }
    if (matchesShortcut(e, settings.shortcuts.redo, isMac)) {
      e.preventDefault();
      e.stopPropagation();
      void runUndoRedo("redo", false);
    }
  }

  function closeTerminal() {
    terminals = terminals.filter((t) => t.tabId !== activeId);
  }

  async function restoreSession() {
    try {
      recentRepos = (await GitService.GetRecentRepos()) ?? [];
      const saved = await GitService.GetSession();
      let paths = saved?.tabs ?? [];
      // First run after upgrade: fall back to the last recent repository.
      if (paths.length === 0 && recentRepos[0]) paths = [recentRepos[0]];
      tabs = paths.map((path) => ({ id: nextTabId++, path }));
      const active = tabs.find((t) => t.path === saved?.active) ?? tabs[tabs.length - 1];
      if (active) {
        activeId = active.id;
        await loadRepo(active.path);
      }
    } catch {
      // Best effort: start with no tabs.
    } finally {
      sessionReady = true;
    }
  }

  // First page size: enough to fill the screen many times over, small enough
  // that git answers in well under 100 ms even in very large repositories.
  const FIRST_PAGE = 1500;

  /**
   * Load refs and the commit graph of path. Resolves once the first page is
   * shown; the rest of the history is appended in the background.
   */
  async function loadGraph(path: string): Promise<void> {
    const seq = ++graphSeq;
    const current = () => seq === graphSeq && path === repoPath;
    // Mutations that reload the graph (commit, pull, branch, ...) also refresh
    // the toolbar's undo state. Reads undo.json, so it is cheap.
    void refreshUndoState(path);
    // Ask for the rest right away: git walks it while the first page renders.
    // If the history fits in the first page, this returns empty at once.
    const restReq = GitService.GetCommitLog(path, FIRST_PAGE, 0);
    restReq.catch(() => {}); // handled below; avoid an unhandled rejection if the first page fails
    GitService.GetRemotes(path)
      .then((list) => {
        if (!current()) return;
        remoteInfos = list ?? [];
        // Keep the toolbar's remotes in step when remotes are added or removed.
        remotes = remoteInfos.map((r) => r.name);
        const fallback = remotes.includes("origin") ? "origin" : (remotes[0] ?? "");
        if (!remotes.includes(pullRemote)) pullRemote = fallback;
        if (!remotes.includes(pushRemote)) pushRemote = fallback;
      })
      .catch(() => {});
    GitService.ListWorktrees(path)
      .then((list) => {
        if (current()) worktrees = list ?? [];
      })
      .catch(() => {});
    GitService.GetRepoConfigFiles(path)
      .then((list) => {
        if (current()) configFiles = list ?? [];
      })
      .catch(() => {});
    GitService.ListStashes(path)
      .then((list) => {
        if (!current()) return;
        stashes = list ?? [];
        // Stash diff tabs of stashes that are gone show nothing useful.
        const alive = new Set(stashes.map((s) => s.hash));
        diffTabs = diffTabs.filter((t) => t.source.kind !== "stash" || alive.has(t.source.hash));
        if (
          activeView !== "releases" &&
          activeView !== "lfs" &&
          !activeView.startsWith("config:") &&
          !diffTabs.some((t) => t.key === activeView)
        ) {
          activeView = "history";
        }
      })
      .catch(() => {});
    const [refs, firstText] = await Promise.all([
      GitService.GetRefs(path),
      GitService.GetCommitLog(path, 0, FIRST_PAGE),
    ]);
    if (!current()) return;
    const first = parseCommitLog(firstText);
    refsInfo = refs;
    commits = first;
    loadingMore = false;
    if (first.length < FIRST_PAGE) return;

    loadingMore = true;
    restReq
      .then((rest) => {
        if (current()) commits = first.concat(parseCommitLog(rest));
      })
      .catch((err) => {
        if (current()) error = err instanceof Error ? err.message : String(err);
      })
      .finally(() => {
        if (seq === graphSeq) loadingMore = false;
      });
  }

  function resetAvatars() {
    avatarEpoch++;
    inflightAvatars.clear();
    authorAvatars = {};
  }

  function requestCommitAvatars(queries: CommitAuthorQuery[]) {
    if (!githubStatus?.signedIn || !repoPath || queries.length === 0) return;
    const fresh: CommitAuthorQuery[] = [];
    for (const q of queries) {
      if (!q.key || q.key in authorAvatars || inflightAvatars.has(q.key)) continue;
      inflightAvatars.add(q.key);
      fresh.push(q);
      if (fresh.length >= 24) break;
    }
    if (fresh.length === 0) return;

    const targetPath = repoPath;
    const epoch = avatarEpoch;
    GitHubService.ResolveCommitAvatars(targetPath, fresh)
      .then((resolved) => {
        for (const q of fresh) inflightAvatars.delete(q.key);
        if (epoch !== avatarEpoch || !githubStatus?.signedIn || !resolved) return;
        const next: Record<string, string> = { ...authorAvatars };
        let changed = false;
        for (const [k, v] of Object.entries(resolved)) {
          if (v !== undefined && next[k] !== v) {
            next[k] = v;
            changed = true;
          }
        }
        if (changed) authorAvatars = next;
      })
      .catch(() => {
        for (const q of fresh) inflightAvatars.delete(q.key);
      });
  }

  // Pre-warm avatars for the top commits whenever signed in to GitHub.
  $effect(() => {
    if (!githubStatus?.signedIn || !settings.showGraphAvatars || !repoPath || commits.length === 0) return;
    const known = authorAvatars;
    const topLimit = Math.min(commits.length, 250);
    const batch: CommitAuthorQuery[] = [];
    const seen = new Set<string>();
    for (let i = 0; i < topLimit && batch.length < 24; i++) {
      const c = commits[i];
      const key = authorAvatarKey(c.author, c.email);
      if (key in known || inflightAvatars.has(key) || seen.has(key)) continue;
      seen.add(key);
      batch.push({ key, name: c.author, email: c.email, sampleHash: c.hash });
    }
    if (batch.length > 0) requestCommitAvatars(batch);
  });

  function resetView() {
    graphSeq++;
    resetAvatars();
    undoState = null;
    undoConflict = null;
    undoSeq++;
    remoteInfos = [];
    stashes = [];
    worktrees = [];
    configFiles = [];
    selectedStash = "";
    refsInfo = null;
    loadingMore = false;
    diffTabs = [];
    configTabs = [];
    configDirty = {};
    releasesOpen = false;
    lfsOpen = false;
    activeView = "history";
    conflictsOpen = false;
    conflictFocusPath = "";
    pushErrorAction = null;
    commits = [];
    work = null;
    remotes = [];
    pullRemote = "";
    pushRemote = "";
    syncNote = "";
    error = "";
    loading = false;
  }

  // Tab order is part of the saved session, so it is restored on next launch.
  function reorderTab(id: number, index: number) {
    const from = tabs.findIndex((t) => t.id === id);
    if (from === -1 || from === index) return;
    const next = [...tabs];
    const [moved] = next.splice(from, 1);
    next.splice(Math.max(0, Math.min(index, next.length)), 0, moved);
    tabs = next;
  }

  function newTab() {
    const id = nextTabId++;
    tabs = [...tabs, { id, path: "" }];
    activeId = id;
    loadSeq++;
    resetView();
  }

  function selectTab(id: number) {
    if (id === activeId) return;
    activeId = id;
    const path = tabs.find((t) => t.id === id)?.path ?? "";
    if (path) void loadRepo(path);
    else {
      loadSeq++;
      resetView();
    }
  }

  function closeTab(id: number) {
    const idx = tabs.findIndex((t) => t.id === id);
    if (idx < 0) return;
    tabs = tabs.filter((t) => t.id !== id);
    terminals = terminals.filter((t) => t.tabId !== id); // ends that tab's shell
    if (id !== activeId) return;
    const next = tabs[Math.min(idx, tabs.length - 1)];
    if (next) {
      activeId = next.id;
      if (next.path) void loadRepo(next.path);
      else {
        loadSeq++;
        resetView();
      }
    } else {
      activeId = -1;
      loadSeq++;
      resetView();
    }
  }

  // Open a repo: focus its tab if open, reuse an empty active tab, else add a tab.
  async function openRepoPath(targetPath: string) {
    const existing = tabs.find((t) => t.path === targetPath);
    if (existing) {
      activeId = existing.id;
    } else {
      const active = tabs.find((t) => t.id === activeId);
      if (active && !active.path) {
        active.path = targetPath;
      } else {
        const id = nextTabId++;
        tabs = [...tabs, { id, path: targetPath }];
        activeId = id;
      }
    }
    await loadRepo(targetPath);
  }

  async function loadRepo(targetPath: string) {
    const seq = ++loadSeq;
    undoState = null;
    undoSeq++;
    resetAvatars();
    selectedHash = "";
    diffTabs = [];
    configTabs = [];
    configDirty = {};
    releasesOpen = false;
    lfsOpen = false;
    activeView = "history";
    loading = true;
    syncNote = "";
    error = "";
    try {
      const [, remoteList, status] = await Promise.all([
        loadGraph(targetPath),
        GitService.ListRemotes(targetPath),
        GitService.GetWorkingStatus(targetPath).catch(() => null),
      ]);
      if (seq !== loadSeq) return;
      work = status;
      remotes = remoteList ?? [];
      const defaultRemote = remotes.includes("origin") ? "origin" : (remotes[0] ?? "");
      pullRemote = defaultRemote;
      pushRemote = defaultRemote;
      recentRepos = (await GitService.AddRecentRepo(targetPath)) ?? [];
      if (seq === loadSeq) {
        // Detect Git changes made outside GitGummy since this repo was last open.
        // Sequenced after loadGraph so its fire-and-forget refresh cannot win.
        const baselineSeq = ++undoSeq;
        try {
          const state = await GitService.SyncUndoBaseline(targetPath);
          if (seq === loadSeq) applyUndoState(targetPath, state, baselineSeq);
        } catch {
          // The repo still opens even if the undo baseline cannot be synced.
        }
      }
    } catch (err) {
      if (seq !== loadSeq) return;
      resetView();
      error = err instanceof Error ? err.message : String(err);
    } finally {
      if (seq === loadSeq) loading = false;
    }
  }

  // Rewording changes the hash of the commit and of every later one.
  async function afterReword(newHash: string) {
    await loadGraph(repoPath);
    diffTabs = diffTabs.filter((t) => t.source.kind !== "commit");
    activeView =
      activeView === "releases" ||
      activeView === "lfs" ||
      activeView.startsWith("config:") ||
      diffTabs.some((t) => t.key === activeView)
        ? activeView
        : "history";
    selectedHash = newHash;
    await refreshWork();
    recordActivity("success", `Updated commit message (${newHash.slice(0, 7)})`);
  }

  async function afterCommit(push: boolean) {
    await loadGraph(repoPath);
    await refreshWork();
    // New commits change which files are LFS-tracked (and their disk state).
    lfsRevision += 1;
    // Uncommitted diffs are obsolete once committed.
    diffTabs = diffTabs.filter((t) => t.source.kind !== "wip");
    activeView =
      activeView === "releases" ||
      activeView === "lfs" ||
      activeView.startsWith("config:") ||
      diffTabs.some((t) => t.key === activeView)
        ? activeView
        : "history";
    // Show the commit that was just made.
    changesOpen = false;
    selectedHash = refsInfo?.head ?? "";
    if (push) {
      if (remotes.length === 0) {
        error = "Committed, but this repository has no remote to push to";
        recordActivity("error", "Committed, but no remote is configured to push");
      } else {
        recordActivity("success", `Committed on ${branch || "HEAD"}`, { toast: false });
        await executePush(pushRemote || remotes[0]);
      }
    } else {
      recordActivity("success", `Committed on ${branch || "HEAD"}`);
    }
  }

  let workRefreshing = false;
  let workRefreshQueued = false;

  // Re-read uncommitted changes, coalescing overlapping calls so focus/save events
  // never spawn concurrent `git status` processes on large repositories.
  async function refreshWork() {
    const path = repoPath;
    if (!path || loading) return;
    if (workRefreshing) {
      workRefreshQueued = true;
      return;
    }
    workRefreshing = true;
    try {
      do {
        workRefreshQueued = false;
        const target = repoPath;
        if (!target || loading) break;
        const status = await GitService.GetWorkingStatus(target);
        if (target === repoPath) {
          work = status;
          // Sub-panel mutations (stage/unstage, reword, config save, LFS,
          // conflicts, stash) come through here instead of loadGraph.
          void refreshUndoState(target);
        }
      } while (workRefreshQueued);
    } catch {
      // Keep the last known status.
    } finally {
      workRefreshing = false;
    }
  }

  function onWindowFocus() {
    void refreshWork();
    // Pick up Git changes made in another terminal or app since the last focus.
    void syncUndoBaseline();
    if (githubStatus?.signedIn && Date.now() - lastNotifFetchMs > 25_000) {
      void refreshGitHubNotifications(true);
    }
  }

  async function runUndoRedo(kind: "undo" | "redo", force: boolean) {
    if (!repoPath || syncing) return;
    const path = repoPath;
    syncing = true;
    error = "";
    pushErrorAction = null;
    try {
      const res = kind === "undo" ? await GitService.Undo(path, force) : await GitService.Redo(path, force);
      // The user may have switched tabs while the operation was running.
      if (!isCurrentRepoPath(path)) {
        if (res.applied) {
          const title = res.notice || `${kind === "undo" ? "Undid" : "Redid"}: ${res.label || "operation"}`;
          recordActivity(res.notice ? "info" : "success", title, { repo: folderName(path) });
        }
        return;
      }
      if (res.needsConfirm) {
        undoConflict = { kind, label: res.label ?? "", conflicts: res.conflicts ?? [] };
        return;
      }
      if (res.state) {
        undoState = res.state;
        // In-flight GetUndoState reads started before this result are stale now.
        undoSeq++;
      }
      if (!res.applied) return;
      // Diffs, stash selection and WIP panels referenced pre-undo state.
      selectedHash = "";
      selectedStash = "";
      changesOpen = false;
      diffTabs = [];
      activeView =
        activeView === "releases" || activeView === "lfs" || activeView.startsWith("config:") ? activeView : "history";
      await loadGraph(path);
      await refreshWork();
      lfsRevision += 1;
      gitattributesRevision += 1;
      if (res.notice) {
        recordActivity("info", res.notice, { repo: folderName(path) });
      } else {
        recordActivity("success", `${kind === "undo" ? "Undid" : "Redid"}: ${res.label || "operation"}`, {
          repo: folderName(path),
        });
      }
    } catch (err) {
      const msg = err instanceof Error ? err.message : String(err);
      error = msg;
      recordActivity("error", kind === "undo" ? "Undo failed" : "Redo failed", {
        detail: msg,
        repo: folderName(path),
      });
    } finally {
      syncing = false;
    }
  }

  async function confirmUndoConflict() {
    const pending = undoConflict;
    undoConflict = null;
    if (!pending) return;
    await runUndoRedo(pending.kind, true);
  }

  function cancelUndoConflict() {
    undoConflict = null;
  }

  async function handlePull() {
    if (!repoPath || syncing) return;
    syncing = true;
    syncNote = pullRemote ? `Pulling from ${pullRemote}...` : "Pulling...";
    error = "";
    try {
      const out = await GitService.PullRepo(repoPath, pullRemote);
      const summary = out ? out.split("\n")[0] : `Pulled from ${pullRemote || "remote"}`;
      syncNote = summary;
      recordActivity("success", summary);
      await loadGraph(repoPath);
      void refreshWork();
      // A pull can add or replace LFS objects, pointers and .gitattributes rules.
      lfsRevision += 1;
      gitattributesRevision += 1;
    } catch (err) {
      syncNote = "";
      error = err instanceof Error ? err.message : String(err);
      recordActivity("error", `Pull failed${pullRemote ? ` (${pullRemote})` : ""}`, { detail: error });
      // A conflicted pull leaves the merge state in the working tree; surface
      // the conflicts screen instead of only the raw git error.
      await revealConflictsIfAny();
    } finally {
      syncing = false;
    }
  }

  // Run a local git action, then show its first output line and reload.
  async function runAction(note: string, action: () => Promise<string | void>): Promise<boolean> {
    if (!repoPath || syncing) return false;
    const path = repoPath;
    const targetRepoName = folderName(path);
    syncing = true;
    syncNote = note;
    error = "";
    try {
      const out = await action();
      const summary = (out && out.split("\n")[0]) || "";
      syncNote = summary;
      if (summary) recordActivity("success", summary, { repo: targetRepoName });
      await loadGraph(path);
      await refreshWork();
      // Branch switches, merges, checkouts and stashes change LFS pointers and
      // can change .gitattributes on disk.
      lfsRevision += 1;
      gitattributesRevision += 1;
      return true;
    } catch (err) {
      syncNote = "";
      error = err instanceof Error ? err.message : String(err);
      recordActivity("error", note.replace(/\.\.\.$/, " failed"), { detail: error, repo: targetRepoName });
      // Stash apply/pop can stop on conflicts; reveal the conflicts screen.
      await revealConflictsIfAny();
      return false;
    } finally {
      syncing = false;
    }
  }

  const branchStart = $derived(!changesOpen && selectedHash ? selectedHash : "");

  function handleBranch(name: string, checkout: boolean) {
    const start = branchStart;
    return runAction(`Creating branch ${name}...`, async () => {
      await GitService.CreateBranch(repoPath, name, start, checkout);
      return checkout ? `Switched to new branch ${name}` : `Created branch ${name}`;
    });
  }

  function handleStash() {
    return runAction("Stashing changes...", async () => {
      await GitService.Stash(repoPath, "");
      changesOpen = false;
      return "Changes stashed";
    });
  }

  function handlePop() {
    return runAction("Applying stash...", async () => {
      await GitService.StashPop(repoPath, "");
      return "Stash applied";
    });
  }

  function switchBranch(name: string, remote: boolean) {
    return runAction(`Switching to ${name}...`, async () => {
      await GitService.SwitchBranch(repoPath, name, remote);
      selectedHash = "";
      return `Switched to ${name}`;
    });
  }

  // A tab per branch: each branch tab is a git worktree with its own files.
  async function openBranchTab(name: string, remote: boolean) {
    if (!repoPath || syncing) return;
    syncing = true;
    syncNote = `Opening ${name}...`;
    error = "";
    try {
      const path = await GitService.OpenBranchWorktree(repoPath, name, remote);
      syncNote = "";
      syncing = false;
      await openRepoPath(path);
    } catch (err) {
      syncNote = "";
      error = err instanceof Error ? err.message : String(err);
    } finally {
      syncing = false;
    }
  }

  // ---- Sidebar: branches, remotes and tags. ----
  const sidebarTarget = $derived(branchStart ? branchStart.slice(0, 7) : branch || "HEAD");

  function jumpTo(hash: string) {
    changesOpen = false;
    selectedStash = "";
    selectedHash = hash;
    activeView = "history";
    commitList?.revealCommit(hash);
  }

  function createBranchHere(name: string) {
    return handleBranch(name, true);
  }

  async function deleteBranch(name: string, force: boolean): Promise<string> {
    let message = "";
    await runAction(`Deleting ${name}...`, async () => {
      try {
        await GitService.DeleteBranch(repoPath, name, force);
      } catch (err) {
        message = err instanceof Error ? err.message : String(err);
        if (message.includes("not fully merged")) {
          message = `${name} has commits that are not merged anywhere else. Click delete again to force it.`;
        }
        throw new Error(message);
      }
      return `Deleted ${name}`;
    });
    return message;
  }

  function addRemote(name: string, url: string) {
    return runAction(`Adding ${name} and fetching...`, async () => {
      await GitService.AddRemote(repoPath, name, url);
      return `Added and fetched ${name}`;
    });
  }

  function removeRemote(name: string) {
    return runAction(`Removing ${name}...`, async () => {
      await GitService.RemoveRemote(repoPath, name);
      return `Removed ${name}`;
    });
  }

  function fetchRemote(name: string) {
    return runAction(`Fetching ${name}...`, async () => {
      await GitService.FetchRemote(repoPath, name);
      return `Fetched ${name}`;
    });
  }

  function createTag(name: string, message: string) {
    const target = branchStart;
    return runAction(`Tagging ${name}...`, async () => {
      await GitService.CreateTag(repoPath, name, target, message);
      return `Created tag ${name}`;
    });
  }

  function deleteTag(name: string) {
    return runAction(`Deleting tag ${name}...`, async () => {
      await GitService.DeleteTag(repoPath, name);
      return `Deleted tag ${name}`;
    });
  }

  function stashAction(kind: "apply" | "pop" | "drop", hash: string) {
    const st = stashes.find((s) => s.hash === hash);
    const name = st?.ref ?? "stash";
    const run = { apply: GitService.StashApply, pop: GitService.StashPop, drop: GitService.StashDrop }[kind];
    const verb = { apply: "Applying", pop: "Popping", drop: "Dropping" }[kind];
    const done = { apply: "Applied", pop: "Popped", drop: "Dropped" }[kind];
    return runAction(`${verb} ${name}...`, async () => {
      await run(repoPath, hash);
      return `${done} ${name}`;
    });
  }

  function selectStash(hash: string) {
    changesOpen = false;
    selectedHash = "";
    selectedStash = hash;
  }

  async function handlePush() {
    if (!repoPath || syncing) return;
    error = "";
    if (remotes.length === 0) {
      error = "No remotes configured for this repository";
      recordActivity("error", error);
      return;
    }
    if (!pushRemote && remotes.length > 1) {
      pushRemotes = remotes;
      return;
    }
    await executePush(pushRemote || remotes[0]);
  }

  async function executePush(remote: string) {
    pushRemotes = null;
    if (!repoPath || syncing) return;
    syncing = true;
    syncNote = `Pushing to ${remote}...`;
    error = "";
    pushErrorAction = null;
    try {
      const out = await GitService.PushRepo(repoPath, remote);
      const summary = out ? out.split("\n")[0] : `Pushed to ${remote}`;
      syncNote = summary;
      recordActivity("success", `Pushed to ${remote}`, { detail: out && out.split("\n")[0] !== `Pushed to ${remote}` ? out.split("\n")[0] : undefined });
      await loadGraph(repoPath);
      void refreshWork();
    } catch (err) {
      syncNote = "";
      error = err instanceof Error ? err.message : String(err);
      if (isNonFastForwardMessage(error)) {
        // The remote has new changes: offer the Pull & Resolve bridge instead
        // of a dead-end error.
        pushErrorAction = { label: "Pull & Resolve", run: () => void pullAndResolve(remote) };
        recordActivity("error", `Push to ${remote} rejected — the remote has new changes`, { detail: error });
      } else {
        recordActivity("error", `Push to ${remote} failed`, { detail: error });
      }
    } finally {
      syncing = false;
    }
  }

  async function openRepo() {
    try {
      const selected = await GitService.SelectDirectory();
      if (!selected) return;
      await openRepoPath(selected);
    } catch (err) {
      error = err instanceof Error ? err.message : String(err);
    }
  }

  async function clearRecent() {
    try {
      recentRepos = (await GitService.ClearRecentRepos()) ?? [];
    } catch (err) {
      error = err instanceof Error ? err.message : String(err);
    }
  }

  async function closeGitHubModal() {
    githubModalOpen = false;
    if (githubStatus && !githubStatus.prompted) {
      githubStatus = await GitHubService.DismissPrompt().catch(() => githubStatus);
    }
  }

  function applyGitHubAccountStatus(next: AccountStatus) {
    const prevLogin = (githubStatus?.login ?? "").toLowerCase();
    const nextLogin = (next.login ?? "").toLowerCase();
    const accountChanged = prevLogin !== nextLogin || !!githubStatus?.signedIn !== next.signedIn;
    githubStatus = next;
    if (!accountChanged) return;

    resetAvatars();
    notifEpoch++;
    loadingNotifications = false;
    githubNotifications = [];
    notificationsError = "";
    seededGitHubNotifs = false;
    seenGitHubUnreadIds.clear();
    lastNotifFetchMs = 0;
    if (next.signedIn) {
      void refreshGitHubNotifications(false);
    }
  }

  async function switchGitHubAccount(login: string) {
    if (!login || githubStatus?.login?.toLowerCase() === login.toLowerCase()) return;
    try {
      const next = await GitHubService.SwitchAccount(login);
      applyGitHubAccountStatus(next);
      syncNote = `Switched GitHub account to @${next.login}`;
      recordActivity("info", `Switched GitHub account to @${next.login}`, { repo: "GitHub" });
    } catch (err) {
      const msg = err instanceof Error ? err.message : String(err);
      error = msg;
      recordActivity("error", `Failed to switch to @${login}`, { detail: msg, repo: "GitHub" });
    }
  }

  async function removeGitHubAccount(login: string) {
    if (!login) return;
    const wasActive = githubStatus?.login?.toLowerCase() === login.toLowerCase();
    try {
      const next = await GitHubService.RemoveAccount(login);
      applyGitHubAccountStatus(next);
      if (wasActive && next.signedIn) {
        syncNote = `Signed out @${login} · Switched to @${next.login}`;
        recordActivity("info", `Signed out @${login} · Switched to @${next.login}`, { repo: "GitHub" });
      } else {
        recordActivity("info", `Removed GitHub account @${login}`, { repo: "GitHub" });
      }
    } catch (err) {
      error = err instanceof Error ? err.message : String(err);
    }
  }

  async function signOutGitHub() {
    const prev = githubStatus?.login ?? "";
    const next = await GitHubService.SignOut().catch(() => null);
    if (!next) return;
    applyGitHubAccountStatus(next);
    if (next.signedIn && prev) {
      syncNote = `Signed out @${prev} · Switched to @${next.login}`;
      recordActivity("info", `Signed out @${prev} · Switched to @${next.login}`, { repo: "GitHub" });
    } else {
      recordActivity("info", prev ? `Signed out @${prev}` : "Signed out of GitHub", { repo: "GitHub" });
    }
  }

  async function signOutAllGitHub() {
    const next = await GitHubService.SignOutAll().catch(() => null);
    if (!next) return;
    applyGitHubAccountStatus(next);
    recordActivity("info", "Signed out of all GitHub accounts", { repo: "GitHub" });
  }
</script>

<svelte:window onfocus={onWindowFocus} />

<div
  class="flex h-full flex-col bg-app-bg text-app-text"
  data-file-drop-target
  data-drop-zone="app"
>
  <TitleBar
    tabs={tabItems}
    {activeId}
    onSelectTab={selectTab}
    onCloseTab={closeTab}
    onNewTab={newTab}
    onReorderTab={reorderTab}
    {isMac}
    {recentRepos}
    {githubStatus}
    activeRepoName={repoName}
    {githubNotifications}
    {activityNotifications}
    {loadingNotifications}
    {notificationsError}
    bind:notificationsOpen
    onOpen={openRepo}
    onOpenPath={openRepoPath}
    onClearRecent={clearRecent}
    onOpenGitHubAuth={() => (githubModalOpen = true)}
    onSwitchGitHubAccount={(login) => void switchGitHubAccount(login)}
    onRemoveGitHubAccount={(login) => void removeGitHubAccount(login)}
    onSignOutGitHub={signOutGitHub}
    onSignOutAllGitHub={() => void signOutAllGitHub()}
    onOpenGitHubProfile={(login) => void GitHubService.OpenGitHubURL(`https://github.com/${login}`)}
    onOpenSettings={() => openSettings("appearance")}
    themeChoice={settings.theme}
    onSelectTheme={(theme) => (settings = { ...settings, theme })}
    settingsShortcut={formatShortcut(settings.shortcuts.openSettings, isMac)}
    onRefreshNotifications={() => void refreshGitHubNotifications(true)}
    onOpenGitHubNotification={(item) => void openGitHubNotification(item)}
    onMarkGitHubNotificationRead={markGitHubNotificationRead}
    onMarkAllNotificationsRead={markAllNotificationsRead}
    onClearActivity={clearActivityNotifications}
    onMarkActivityRead={markActivityRead}
  />
  <Toolbar
    {repoName}
    {branch}
    {remotes}
    {pullRemote}
    {pushRemote}
    {syncing}
    onPull={handlePull}
    onPush={handlePush}
    onSelectPullRemote={(r) => (pullRemote = r)}
    onSelectPushRemote={(r) => (pushRemote = r)}
    onTerminal={toggleTerminal}
    hasWork={(work?.total ?? 0) > 0}
    hasStash={!!refsInfo?.stash}
    branchFrom={branchStart ? branchStart.slice(0, 7) : branch || "HEAD"}
    onBranch={handleBranch}
    onStash={handleStash}
    onPop={handlePop}
    onSearch={openSearch}
    {repoPath}
    refs={refsInfo?.refs ?? []}
    {worktrees}
    {configFiles}
    onSwitchBranch={switchBranch}
    onOpenBranchTab={openBranchTab}
    onOpenConfigFile={openConfigFile}
    onReleases={openReleases}
    onOpenLfs={openLfs}
    terminalShortcut={formatShortcut(settings.shortcuts.toggleTerminal, isMac)}
    searchShortcut={formatShortcut(settings.shortcuts.search, isMac)}
    {undoState}
    undoShortcut={formatShortcut(settings.shortcuts.undo, isMac)}
    redoShortcut={formatShortcut(settings.shortcuts.redo, isMac)}
    onUndo={() => void runUndoRedo("undo", false)}
    onRedo={() => void runUndoRedo("redo", false)}
  />
  <div class="flex min-h-0 min-w-0 flex-1 overflow-hidden">
    <Sidebar
      {repoPath}
      {branch}
      refs={refsInfo?.refs ?? []}
      remotes={remoteInfos}
      {worktrees}
      {stashes}
      {configFiles}
      {activeView}
      {selectedStash}
      tagTarget={sidebarTarget}
      busy={syncing}
      onSelectStash={selectStash}
      onOpenConfigFile={openConfigFile}
      onOpenReleases={openReleases}
      onOpenLfs={openLfs}
      onJump={jumpTo}
      onSwitch={switchBranch}
      onOpenTab={openBranchTab}
      onCreateBranch={createBranchHere}
      onDeleteBranch={deleteBranch}
      onAddRemote={addRemote}
      onRemoveRemote={removeRemote}
      onFetchRemote={fetchRemote}
      onCreateTag={createTag}
      onDeleteTag={deleteTag}
    />
    <div class="flex min-h-0 min-w-0 flex-1 flex-col overflow-hidden">
      {#if releasesOpen || lfsOpen || diffTabs.length > 0 || configTabs.length > 0 || showConflictsTab}
        <div class="flex h-9 shrink-0 items-stretch overflow-x-auto border-b border-app-border bg-app-bg text-xs">
          <button
            class="flex shrink-0 items-center gap-1.5 border-r border-app-border px-3 {activeView === 'history'
              ? 'bg-app-panel text-app-text shadow-[inset_0_-2px_0_var(--color-app-accent)]'
              : 'text-app-muted hover:bg-app-hover hover:text-app-text'}"
            onclick={() => (activeView = "history")}
          >
            <IconHistory class="size-3.5" />History
          </button>
          {#if showConflictsTab}
            <div
              class="flex shrink-0 items-center gap-1.5 border-r border-app-border pr-1.5 pl-3 {activeView === 'conflicts'
                ? 'bg-app-panel text-app-text shadow-[inset_0_-2px_0_var(--color-app-accent)]'
                : 'text-app-muted hover:bg-app-hover hover:text-app-text'}"
            >
              <button class="flex items-center gap-1.5" onclick={() => openConflicts()} title="Merge conflicts">
                <IconGitMerge class="size-3.5 shrink-0 {conflictedCount > 0 ? 'text-amber-400' : 'text-app-accent'}" />
                <span>Conflicts{conflictedCount > 0 ? ` (${conflictedCount})` : ""}</span>
              </button>
              {#if conflictedCount === 0 && !conflictOperationActive}
                <button class="rounded-md p-0.5 hover:bg-app-border" title="Close" onclick={closeConflicts}>
                  <IconX class="size-3" />
                </button>
              {/if}
            </div>
          {/if}
          {#if releasesOpen}
            <div
              class="flex shrink-0 items-center gap-1.5 border-r border-app-border pr-1.5 pl-3 {activeView === 'releases'
                ? 'bg-app-panel text-app-text shadow-[inset_0_-2px_0_var(--color-app-accent)]'
                : 'text-app-muted hover:bg-app-hover hover:text-app-text'}"
            >
              <button class="flex items-center gap-1.5" onclick={() => (activeView = "releases")}>
                <IconPackage class="size-3.5 shrink-0 text-app-accent" />
                <span>Releases</span>
              </button>
              <button class="rounded-md p-0.5 hover:bg-app-border" title="Close" onclick={closeReleases}>
                <IconX class="size-3" />
              </button>
            </div>
          {/if}
          {#if lfsOpen}
            <div
              class="flex shrink-0 items-center gap-1.5 border-r border-app-border pr-1.5 pl-3 {activeView === 'lfs'
                ? 'bg-app-panel text-app-text shadow-[inset_0_-2px_0_var(--color-app-accent)]'
                : 'text-app-muted hover:bg-app-hover hover:text-app-text'}"
            >
              <button class="flex items-center gap-1.5" onclick={() => (activeView = "lfs")}>
                <IconHardDrive class="size-3.5 shrink-0 text-app-accent" />
                <span>Git LFS</span>
              </button>
              <button class="rounded-md p-0.5 hover:bg-app-border" title="Close" onclick={closeLfs}>
                <IconX class="size-3" />
              </button>
            </div>
          {/if}
          {#each configTabs as fileName (fileName)}
            {@const key = `config:${fileName}`}
            <div
              class="flex max-w-56 shrink-0 items-center gap-1.5 border-r border-app-border pr-1.5 pl-3 {activeView === key
                ? 'bg-app-panel text-app-text shadow-[inset_0_-2px_0_var(--color-app-accent)]'
                : 'text-app-muted hover:bg-app-hover hover:text-app-text'}"
              title={fileName}
            >
              <button class="flex min-w-0 items-center gap-1.5 truncate font-mono" onclick={() => (activeView = key)}>
                <IconFileCog class="size-3.5 shrink-0 text-app-accent" />
                <span class="truncate">{fileName}</span>
                {#if configDirty[fileName]}
                  <span class="size-1.5 shrink-0 rounded-full bg-app-primary" title="Unsaved changes"></span>
                {/if}
              </button>
              <button class="rounded-md p-0.5 hover:bg-app-border" title="Close" onclick={() => closeConfigFile(fileName)}>
                <IconX class="size-3" />
              </button>
            </div>
          {/each}
          {#each diffTabs as t (t.key)}
            <div
              class="flex max-w-56 shrink-0 items-center gap-1.5 border-r border-app-border pr-1.5 pl-3 {activeView === t.key
                ? 'bg-app-panel text-app-text shadow-[inset_0_-2px_0_var(--color-app-accent)]'
                : 'text-app-muted hover:bg-app-hover hover:text-app-text'}"
              title={t.source.path}
            >
              <button class="min-w-0 truncate" onclick={() => (activeView = t.key)}>{t.title}</button>
              <button class="rounded-md p-0.5 hover:bg-app-border" title="Close" onclick={() => closeDiff(t.key)}>
                <IconX class="size-3" />
              </button>
            </div>
          {/each}
        </div>
      {/if}
      {#if repoPath && releasesOpen}
        <div class="min-h-0 min-w-0 flex-1 {activeView === 'releases' ? 'flex' : 'hidden'}">
          {#key repoPath}
            <ReleasesView
              {repoPath}
              {branch}
              refs={refsInfo?.refs ?? []}
              remoteCount={remoteInfos.length}
              signedIn={!!githubStatus?.signedIn}
              accountLogin={githubStatus?.login ?? ""}
              onOpenGitHubAuth={() => (githubModalOpen = true)}
              onReleaseActivity={(level, title, detail) => recordActivity(level, title, { detail })}
              onTagsMayHaveChanged={() => {
                const r = pushRemote || remotes[0];
                if (r && repoPath) {
                  GitService.FetchRemote(repoPath, r)
                    .then(() => loadGraph(repoPath))
                    .catch(() => {});
                }
              }}
            />
          {/key}
        </div>
      {/if}
      {#if repoPath && lfsOpen}
        <div class="min-h-0 min-w-0 flex-1 {activeView === 'lfs' ? 'flex' : 'hidden'}">
          {#key repoPath}
            <LfsView
              {repoPath}
              {isMac}
              active={activeView === "lfs"}
              revision={lfsRevision}
              customPresets={settings.lfsPresets ?? []}
              onClose={closeLfs}
              onOpenGitattributes={() => openConfigFile(".gitattributes")}
              onOpenSettings={() => openSettings("lfs")}
              onAttributesChanged={() => (gitattributesRevision += 1)}
              onDataChanged={() => {
                void refreshWork();
                void refreshConfigFiles();
              }}
              onActivity={(level: ActivityLevel, title: string, detail?: string) =>
                recordActivity(level, title, detail ? { detail } : undefined)}
            />
          {/key}
        </div>
      {/if}
      {#if repoPath}
        {#each configTabs as fileName (`${repoPath}:${fileName}`)}
          <div class="min-h-0 min-w-0 flex-1 {activeConfigFile === fileName ? 'flex' : 'hidden'}">
            <RepoFileEditor
              {repoPath}
              {fileName}
              {isMac}
              active={activeConfigFile === fileName}
              revision={gitattributesRevision}
              shortcuts={settings.shortcuts}
              showInlineGhost={settings.editorShowInlineGhost}
              defaultPanelOpen={settings.editorAutoOpenSuggestions}
              onDirtyChange={(d) => (configDirty[fileName] = d)}
              onSaved={() => {
                // Editing .gitattributes by hand changes the LFS patterns too.
                if (fileName === ".gitattributes") lfsRevision += 1;
                void refreshWork();
                void refreshConfigFiles();
              }}
              onManageLfs={() => openLfs()}
            />
          </div>
        {/each}
      {/if}
      {#if activeDiff && repoPath}
        {#key activeDiff.key}
          <DiffTabView {repoPath} source={activeDiff.source} {work} />
        {/key}
      {/if}
      {#if repoPath && conflictsOpen}
        <div class="min-h-0 min-w-0 flex-1 {activeView === 'conflicts' ? 'flex' : 'hidden'}">
          {#key repoPath}
            <MergeConflictsView
              {repoPath}
              {isMac}
              active={activeView === "conflicts"}
              initialPath={conflictFocusPath}
              focusSeq={conflictFocusSeq}
              pushRemote={pushRemote || remotes[0] || ""}
              onClose={closeConflicts}
              onRefresh={refreshAfterConflicts}
              onWorkChanged={refreshWork}
              onActivity={(level, title, detail) => recordActivity(level, title, { detail })}
            />
          {/key}
        </div>
      {/if}
      <div
        class="min-h-0 min-w-0 flex-1 {activeDiff || activeConfigFile || activeView === 'releases' || activeView === 'lfs' || activeView === 'conflicts'
          ? 'hidden'
          : 'flex'}"
      >
    {#key repoPath}
    <CommitList
      bind:this={commitList}
      {repoPath}
      {commits}
      {refsByHash}
      head={refsInfo?.head ?? ""}
      {work}
      {branch}
      {loading}
      {error}
      errorActionLabel={pushErrorAction?.label ?? ""}
      onErrorAction={pushErrorAction?.run}
      onOpen={openRepo}
      selected={changesOpen ? "wip" : selectedHash}
      onSelectWip={() => {
        selectedHash = "";
        selectedStash = "";
        changesOpen = true;
      }}
      onSelectCommit={(hash) => {
        changesOpen = false;
        selectedStash = "";
        selectedHash = hash;
      }}
      showAvatars={settings.showGraphAvatars}
      avatars={authorAvatars}
      onNeedAvatars={githubStatus?.signedIn ? requestCommitAvatars : undefined}
    />
    {/key}
      </div>
    </div>
    {#if changesOpen && repoPath}
      <ChangesPanel
        {repoPath}
        {work}
        onClose={() => (changesOpen = false)}
        activeKey={activeView}
        onOpenFile={(path, area) => openDiff({ kind: "wip", path, area: area as "staged" | "unstaged" | "untracked" })}
        onOpenConflicts={openConflicts}
        onStatusChanged={refreshWork}
        onCommitted={afterCommit}
      />
    {:else if selectedCommit && repoPath}
      {#key selectedCommit.hash}
        <CommitPanel
          {repoPath}
          commit={selectedCommit}
          activeKey={activeView}
          onOpenFile={(path) => openDiff({ kind: "commit", hash: selectedCommit.hash, path })}
          onReworded={afterReword}
          onClose={() => (selectedHash = "")}
        />
      {/key}
    {:else if selectedStashEntry && repoPath}
      <StashPanel
        {repoPath}
        stash={selectedStashEntry}
        busy={syncing}
        activeKey={activeView}
        onOpenFile={(path, untracked) => openDiff({ kind: "stash", hash: selectedStashEntry.hash, path, untracked })}
        onApply={() => stashAction("apply", selectedStash)}
        onPop={() => stashAction("pop", selectedStash)}
        onDrop={() => stashAction("drop", selectedStash)}
        onClose={() => (selectedStash = "")}
      />
    {/if}
  </div>
  {#if terminals.length > 0}
    <TerminalPanel
      terminals={terminals.map((t) => ({ id: `tab-${t.tabId}`, dir: t.dir }))}
      activeId={activeTerminal?.shown ? `tab-${activeTerminal.tabId}` : ""}
      fontSize={settings.terminalFontSize}
      onClose={closeTerminal}
    />
  {/if}
  {#if pushRemotes}
    <RemotePickerModal
      remotes={pushRemotes}
      onSelect={executePush}
      onCancel={() => (pushRemotes = null)}
    />
  {/if}
  {#if githubModalOpen}
    <GitHubAuthModal
      status={githubStatus}
      onAuthenticated={(next) => {
        applyGitHubAccountStatus(next);
        githubModalOpen = false;
        syncNote = `Signed in to GitHub as @${next.login}`;
        recordActivity("success", `Signed in to GitHub as @${next.login}`, { repo: "GitHub" });
      }}
      onSwitchAccount={(login) => void switchGitHubAccount(login)}
      onClose={closeGitHubModal}
    />
  {/if}
  {#if settingsOpen}
    <SettingsModal
      {settings}
      {isMac}
      initialTab={settingsTab}
      {githubStatus}
      hasRepo={!!repoPath}
      onOpenLfs={() => {
        settingsOpen = false;
        openLfs();
      }}
      onLfsSaved={() => (lfsRevision += 1)}
      onChange={(next) => (settings = next)}
      onOpenGitHubAuth={() => (githubModalOpen = true)}
      onSwitchGitHubAccount={(login) => void switchGitHubAccount(login)}
      onRemoveGitHubAccount={(login) => void removeGitHubAccount(login)}
      onSignOutGitHub={signOutGitHub}
      onSignOutAllGitHub={() => void signOutAllGitHub()}
      onClose={() => (settingsOpen = false)}
    />
  {/if}
  {#if undoConflict}
    <UndoConflictModal
      kind={undoConflict.kind}
      label={undoConflict.label}
      conflicts={undoConflict.conflicts}
      onConfirm={() => void confirmUndoConflict()}
      onCancel={cancelUndoConflict}
    />
  {/if}
  <ToastStack {toasts} onDismiss={dismissToast} />
  <TooltipHost />
  <StatusBar
    {status}
    commitCount={commits.length}
    {unreadPreview}
    onOpenNotifications={() => (notificationsOpen = true)}
    onOpenShortcuts={() => openSettings("shortcuts")}
  />
</div>

<Splash />
