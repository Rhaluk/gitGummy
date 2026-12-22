<script lang="ts">
  import { onMount } from "svelte";
  import { Events } from "@wailsio/runtime";
  import { GitService } from "../bindings/gitgummy";
  import type { Commit } from "../bindings/gitgummy/internal/git/models";
  import { folderName } from "./lib/format";
  import TitleBar from "./lib/layout/TitleBar.svelte";
  import Toolbar from "./lib/layout/Toolbar.svelte";
  import Sidebar from "./lib/layout/Sidebar.svelte";
  import CommitList from "./lib/layout/CommitList.svelte";
  import StatusBar from "./lib/layout/StatusBar.svelte";
  import TerminalPanel from "./lib/layout/TerminalPanel.svelte";
  import RemotePickerModal from "./lib/layout/RemotePickerModal.svelte";
  import Splash from "./lib/layout/Splash.svelte";

  let repoPath = $state("");
  let commits = $state<Commit[]>([]);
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

  const repoName = $derived(repoPath ? folderName(repoPath) : "");
  // Branch reading is not implemented on the backend yet.
  const branch = $derived(repoPath ? "main" : "");
  const status = $derived(
    syncNote || (loading ? "Loading history..." : repoPath || "Ready"),
  );

  onMount(() => {
    GitService.GetOS()
      .then((os) => (isMac = os === "darwin"))
      .catch(() => {});

    GitService.GetRecentRepos()
      .then((list) => {
        recentRepos = list ?? [];
        // Reopen the last repository (list is most-recent-first).
        if (recentRepos[0] && !repoPath) void openRepoPath(recentRepos[0]);
      })
      .catch(() => {});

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

  async function openRepoPath(targetPath: string) {
    repoPath = targetPath;
    loading = true;
    syncNote = "";
    error = "";
    try {
      const [history, remoteList] = await Promise.all([
        GitService.GetCommitHistory(targetPath, 0),
        GitService.ListRemotes(targetPath),
      ]);
      commits = history ?? [];
      remotes = remoteList ?? [];
      const defaultRemote = remotes.includes("origin") ? "origin" : (remotes[0] ?? "");
      pullRemote = defaultRemote;
      pushRemote = defaultRemote;
      recentRepos = (await GitService.AddRecentRepo(targetPath)) ?? [];
    } catch (err) {
      commits = [];
      remotes = [];
      pullRemote = "";
      pushRemote = "";
      error = err instanceof Error ? err.message : String(err);
    } finally {
      loading = false;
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

<div class="flex h-full flex-col bg-app-bg text-app-text">
  <TitleBar
    {repoName}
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
    <CommitList {commits} {branch} {loading} {error} onOpen={openRepo} />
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
