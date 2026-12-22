<script lang="ts">
  import { onMount } from "svelte";
  import { Events } from "@wailsio/runtime";
  import { GitService } from "../bindings/gitgummy";
  import type { Commit, WorkingStatus } from "../bindings/gitgummy/internal/git/models";
  import { folderName } from "./lib/format";
  import TitleBar from "./lib/layout/TitleBar.svelte";
  import Toolbar from "./lib/layout/Toolbar.svelte";
  import Sidebar from "./lib/layout/Sidebar.svelte";
  import CommitList from "./lib/layout/CommitList.svelte";
  import StatusBar from "./lib/layout/StatusBar.svelte";
  import TerminalPanel from "./lib/layout/TerminalPanel.svelte";
  import RemotePickerModal from "./lib/layout/RemotePickerModal.svelte";
  import ChangesPanel from "./lib/layout/ChangesPanel.svelte";
  import Splash from "./lib/layout/Splash.svelte";

  type Tab = { id: number; path: string };

  let tabs = $state<Tab[]>([]);
  let activeId = $state(-1);
  let nextTabId = 1;
  let sessionReady = false;
  let loadSeq = 0;
  let repoPath = $derived(tabs.find((t) => t.id === activeId)?.path ?? "");
  let commits = $state<Commit[]>([]);
  let work = $state<WorkingStatus | null>(null);
  let remotes = $state<string[]>([]);
  let pullRemote = $state("");
  let pushRemote = $state("");
  let recentRepos = $state<string[]>([]);
  let isMac = $state(true);
  let loading = $state(false);
  let syncing = $state(false);
  let syncNote = $state("");
  let pushRemotes = $state<string[] | null>(null);
  let error = $state("");
  let terminalOpen = $state(false);
  let changesOpen = $state(false);

  const repoName = $derived(repoPath ? folderName(repoPath) : "");
  const tabItems = $derived(
    tabs.map((t) => ({ id: t.id, title: t.path ? folderName(t.path) : "New Tab", path: t.path })),
  );

  // Persist open tabs and the active one so the next launch restores them.
  $effect(() => {
    const paths = tabs.map((t) => t.path).filter(Boolean);
    const active = repoPath;
    if (sessionReady) void GitService.SaveSession({ tabs: paths, active });
  });
  // Branch reading is not implemented on the backend yet.
  const branch = $derived(repoPath ? "main" : "");
  const status = $derived(
    syncNote || (loading ? "Loading history..." : repoPath || "Ready"),
  );

  onMount(() => {
    GitService.GetOS()
      .then((os) => (isMac = os === "darwin"))
      .catch(() => {});

    void restoreSession();

    const offSelect = Events.On("repo:select", () => void openRepo());
    const offOpen = Events.On("repo:open", (ev: { data: string }) => {
      if (ev.data) void openRepoPath(ev.data);
    });
    const offRecent = Events.On("recent:updated", (ev: { data: string[] }) => {
      recentRepos = ev.data ?? [];
    });

    return () => {
      offSelect();
      offOpen();
      offRecent();
    };
  });

  function toggleTerminal() {
    terminalOpen = !terminalOpen;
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

  function resetView() {
    commits = [];
    work = null;
    remotes = [];
    pullRemote = "";
    pushRemote = "";
    syncNote = "";
    error = "";
    loading = false;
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
    loading = true;
    syncNote = "";
    error = "";
    try {
      const [history, remoteList, status] = await Promise.all([
        GitService.GetCommitHistory(targetPath, 0),
        GitService.ListRemotes(targetPath),
        GitService.GetWorkingStatus(targetPath).catch(() => null),
      ]);
      if (seq !== loadSeq) return;
      commits = history ?? [];
      work = status;
      remotes = remoteList ?? [];
      const defaultRemote = remotes.includes("origin") ? "origin" : (remotes[0] ?? "");
      pullRemote = defaultRemote;
      pushRemote = defaultRemote;
      recentRepos = (await GitService.AddRecentRepo(targetPath)) ?? [];
    } catch (err) {
      if (seq !== loadSeq) return;
      resetView();
      error = err instanceof Error ? err.message : String(err);
    } finally {
      if (seq === loadSeq) loading = false;
    }
  }

  // Re-read uncommitted changes, e.g. after returning from an editor or terminal.
  async function refreshWork() {
    const path = repoPath;
    if (!path || loading) return;
    try {
      const status = await GitService.GetWorkingStatus(path);
      if (path === repoPath) work = status;
    } catch {
      // Keep the last known status.
    }
  }

  async function handlePull() {
    if (!repoPath || syncing) return;
    syncing = true;
    syncNote = pullRemote ? `Pulling from ${pullRemote}...` : "Pulling...";
    error = "";
    try {
      const out = await GitService.PullRepo(repoPath, pullRemote);
      syncNote = out ? out.split("\n")[0] : "Pull completed";
      commits = (await GitService.GetCommitHistory(repoPath, 0)) ?? [];
      void refreshWork();
    } catch (err) {
      syncNote = "";
      error = err instanceof Error ? err.message : String(err);
    } finally {
      syncing = false;
    }
  }

  async function handlePush() {
    if (!repoPath || syncing) return;
    error = "";
    if (remotes.length === 0) {
      error = "No remotes configured for this repository";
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
    try {
      const out = await GitService.PushRepo(repoPath, remote);
      syncNote = out ? out.split("\n")[0] : `Pushed to ${remote}`;
      commits = (await GitService.GetCommitHistory(repoPath, 0)) ?? [];
      void refreshWork();
    } catch (err) {
      syncNote = "";
      error = err instanceof Error ? err.message : String(err);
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
</script>

<svelte:window onfocus={refreshWork} />

<div class="flex h-full flex-col bg-app-bg text-app-text">
  <TitleBar
    tabs={tabItems}
    {activeId}
    onSelectTab={selectTab}
    onCloseTab={closeTab}
    onNewTab={newTab}
    {isMac}
    {recentRepos}
    onOpen={openRepo}
    onOpenPath={openRepoPath}
    onClearRecent={clearRecent}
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
  />
  <div class="flex min-h-0 flex-1">
    <Sidebar {branch} />
    <CommitList
      {commits}
      {work}
      {branch}
      {loading}
      {error}
      onOpen={openRepo}
      onSelectWip={() => (changesOpen = true)}
      onSelectCommit={() => (changesOpen = false)}
    />
    {#if changesOpen && repoPath}
      <ChangesPanel {repoPath} {work} onClose={() => (changesOpen = false)} />
    {/if}
  </div>
  {#if terminalOpen && repoPath}
    {#key repoPath}
      <TerminalPanel dir={repoPath} onClose={() => (terminalOpen = false)} />
    {/key}
  {/if}
  {#if pushRemotes}
    <RemotePickerModal
      remotes={pushRemotes}
      onSelect={executePush}
      onCancel={() => (pushRemotes = null)}
    />
  {/if}
  <StatusBar {status} commitCount={commits.length} />
</div>

<Splash />
