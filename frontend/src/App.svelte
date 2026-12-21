<script lang="ts">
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
  let loading = $state(false);
  let error = $state("");
  let terminalOpen = $state(false);

  const repoName = $derived(repoPath ? folderName(repoPath) : "");
  // Branch reading is not implemented on the backend yet.
  const branch = $derived(repoPath ? "main" : "");
  const status = $derived(loading ? "Loading history..." : repoPath || "Ready");

  function toggleTerminal() {
    terminalOpen = !terminalOpen;
  }

  async function openRepo() {
    try {
      const selected = await GitService.SelectDirectory();
      if (!selected) return;
      repoPath = selected;
      loading = true;
      error = "";
      commits = (await GitService.GetCommitHistory(selected, 0)) ?? [];
    } catch (err) {
      commits = [];
      error = err instanceof Error ? err.message : String(err);
    } finally {
      loading = false;
    }
  }
</script>

<div class="flex h-full flex-col bg-app-bg text-app-text">
  <TitleBar {repoName} onOpen={openRepo} />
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
