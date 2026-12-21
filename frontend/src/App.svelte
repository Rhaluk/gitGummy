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

  let repoPath = $state("");
  let commits = $state<Commit[]>([]);
  let recentRepos = $state<string[]>([]);
  let isMac = $state(true);
  let loading = $state(false);
  let error = $state("");
  let terminalOpen = $state(false);

  const repoName = $derived(repoPath ? folderName(repoPath) : "");
  // Branch reading is not implemented on the backend yet.
  const branch = $derived(repoPath ? "main" : "");
  const status = $derived(loading ? "Loading history..." : repoPath || "Ready");

  onMount(() => {
    GitService.GetOS()
      .then((os) => (isMac = os === "darwin"))
      .catch(() => {});

    GitService.GetRecentRepos()
      .then((list) => (recentRepos = list ?? []))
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
    error = "";
    try {
      commits = (await GitService.GetCommitHistory(targetPath, 0)) ?? [];
      recentRepos = (await GitService.AddRecentRepo(targetPath)) ?? [];
    } catch (err) {
      commits = [];
      error = err instanceof Error ? err.message : String(err);
    } finally {
      loading = false;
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
  <Toolbar {repoName} {branch} onTerminal={toggleTerminal} />
  <div class="flex min-h-0 flex-1">
    <Sidebar {branch} />
    <CommitList {commits} {branch} {loading} {error} onOpen={openRepo} />
  </div>
  {#if terminalOpen && repoPath}
    {#key repoPath}
      <TerminalPanel dir={repoPath} onClose={() => (terminalOpen = false)} />
    {/key}
  {/if}
  <StatusBar {status} commitCount={commits.length} />
</div>
