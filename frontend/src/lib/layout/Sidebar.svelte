<script lang="ts">
  import ResizeHandle from "./ResizeHandle.svelte";
  import { panelWidth } from "../panelSize.svelte";
  import type { Component, Snippet } from "svelte";
  import type { Ref, Remote, RepoConfigFile, StashEntry, Worktree } from "../../../bindings/gitgummy/internal/git/models";
  import { folderName, relativeTime } from "../format";
  import IconFileCog from "~icons/lucide/file-cog";
  import IconChevronRight from "~icons/lucide/chevron-right";
  import IconLaptop from "~icons/lucide/laptop";
  import IconCloud from "~icons/lucide/cloud";
  import IconStash from "~icons/lucide/archive";
  import IconTag from "~icons/lucide/tag";
  import IconPackage from "~icons/lucide/package";
  import IconHardDrive from "~icons/lucide/hard-drive";
  import IconSearch from "~icons/lucide/search";
  import IconBranch from "~icons/lucide/git-branch";
  import IconCheck from "~icons/lucide/check";
  import IconPlus from "~icons/lucide/plus";
  import IconTrash from "~icons/lucide/trash-2";
  import IconNewTab from "~icons/lucide/square-plus";
  import IconSwitch from "~icons/lucide/log-in";
  import IconFetch from "~icons/lucide/refresh-cw";
  import IconServer from "~icons/lucide/server";

  let {
    repoPath,
    branch,
    refs = [],
    remotes = [],
    worktrees = [],
    stashes = [],
    configFiles = [],
    activeView = "",
    selectedStash = "",
    tagTarget,
    busy = false,
    onSelectStash,
    onOpenConfigFile,
    onOpenReleases = () => {},
    onOpenLfs = () => {},
    onJump,
    onSwitch,
    onOpenTab,
    onCreateBranch,
    onDeleteBranch,
    onAddRemote,
    onRemoveRemote,
    onFetchRemote,
    onCreateTag,
    onDeleteTag,
  }: {
    repoPath: string;
    branch: string;
    refs?: Ref[];
    remotes?: Remote[];
    worktrees?: Worktree[];
    stashes?: StashEntry[];
    configFiles?: RepoConfigFile[];
    activeView?: string;
    selectedStash?: string;
    /** Where new branches and tags go: the selected commit or HEAD. */
    tagTarget: string;
    busy?: boolean;
    onSelectStash: (hash: string) => void;
    onOpenConfigFile: (name: string) => void;
    onOpenReleases?: () => void;
    onOpenLfs?: () => void;
    onJump: (hash: string) => void;
    onSwitch: (name: string, remote: boolean) => void;
    onOpenTab: (name: string, remote: boolean) => void;
    onCreateBranch: (name: string) => Promise<boolean>;
    /** Resolves to an error message, or "" on success. */
    onDeleteBranch: (name: string, force: boolean) => Promise<string>;
    onAddRemote: (name: string, url: string) => Promise<boolean>;
    onRemoveRemote: (name: string) => void;
    onFetchRemote: (name: string) => void;
    onCreateTag: (name: string, message: string) => Promise<boolean>;
    onDeleteTag: (name: string) => void;
  } = $props();

  // Long lists (thousands of branches) are capped; the filter narrows them.
  const LIMIT = 300;

  let filter = $state("");
  const f = $derived(filter.trim().toLowerCase());
  const match = (name: string) => !f || name.toLowerCase().includes(f);

  let open = $state<Record<string, boolean>>({ local: true, remote: true, tags: false, stashes: true, gitfiles: true });
  let remoteOpen = $state<Record<string, boolean>>({});
  let form = $state<"" | "branch" | "remote" | "tag">("");
  let formName = $state("");
  let formValue = $state("");
  let confirmKey = $state(""); // a destructive button waiting for its second click
  let forceKey = $state(""); // an unmerged branch whose delete needs force

  const byName = (a: Ref, b: Ref) => a.name.localeCompare(b.name);
  const locals = $derived(
    refs
      .filter((r) => r.kind === "branch" && match(r.name))
      .sort((a, b) => Number(b.name === branch) - Number(a.name === branch) || byName(a, b)),
  );
  const tags = $derived(refs.filter((r) => r.kind === "tag" && match(r.name)).sort((a, b) => b.name.localeCompare(a.name, undefined, { numeric: true })));
  const remoteGroups = $derived.by(() => {
    // Longest remote name first, so "origin-2/x" is not filed under "origin".
    const names = remotes.map((r) => r.name).sort((a, b) => b.length - a.length);
    const groups = new Map<string, Ref[]>(remotes.map((r) => [r.name, []]));
    for (const r of refs) {
      if (r.kind !== "remote") continue;
      const owner = names.find((n) => r.name.startsWith(n + "/"));
      if (owner && match(r.name.slice(owner.length + 1))) groups.get(owner)!.push(r);
    }
    for (const list of groups.values()) list.sort(byName);
    return remotes.map((r) => ({ remote: r, branches: groups.get(r.name) ?? [] }));
  });
  const shownStashes = $derived(stashes.filter((s) => match(s.message)));
  const shownConfigFiles = $derived(configFiles.filter((c) => match(c.name)));
  const elsewhere = $derived(new Map(worktrees.filter((w) => w.branch && w.path !== repoPath).map((w) => [w.branch, w.path])));
  const totalRemote = $derived(refs.filter((r) => r.kind === "remote").length);

  function toggleForm(kind: "branch" | "remote" | "tag") {
    form = form === kind ? "" : kind;
    formName = "";
    formValue = "";
  }

  async function submitForm(e: SubmitEvent) {
    e.preventDefault();
    if (!formName.trim() || busy) return;
    const ok =
      form === "branch"
        ? await onCreateBranch(formName.trim())
        : form === "remote"
          ? await onAddRemote(formName.trim(), formValue.trim())
          : await onCreateTag(formName.trim(), formValue);
    if (ok) form = "";
  }

  /** First click arms a destructive action, the second runs it. */
  function confirmThen(key: string, run: () => void) {
    if (confirmKey !== key) {
      confirmKey = key;
      return;
    }
    confirmKey = "";
    run();
  }

  async function deleteBranch(name: string) {
    const key = `branch:${name}`;
    const force = forceKey === key;
    const err = await onDeleteBranch(name, force);
    forceKey = err.includes("not fully merged") ? key : "";
  }
</script>

{#snippet section(
  id: string,
  label: string,
  Icon: Component,
  count: number,
  addTitle: string | null,
  onAdd: (() => void) | null,
  body: Snippet | null,
)}
  <div class="group/section flex items-center hover:bg-app-hover">
    <button
      class="flex min-w-0 flex-1 items-center gap-2 px-2 py-2 text-xs font-medium text-app-text"
      onclick={() => (open[id] = !open[id])}
      disabled={!body}
    >
      <IconChevronRight class="size-3.5 shrink-0 text-app-muted transition-transform {open[id] && body ? 'rotate-90' : ''}" />
      <Icon class="size-4 shrink-0 text-app-muted" />
      <span class="flex-1 truncate text-left">{label}</span>
      <span class="rounded-full bg-app-hover px-1.5 font-mono text-[10px] text-app-muted">{count}</span>
    </button>
    {#if onAdd}
      <button
        class="mr-1.5 rounded-md p-1 text-app-muted hover:bg-app-border hover:text-app-text disabled:opacity-40"
        title={addTitle}
        disabled={!repoPath || busy}
        onclick={() => {
          open[id] = true;
          onAdd();
        }}
      >
        <IconPlus class="size-3.5" />
      </button>
    {/if}
  </div>
  {#if body && open[id]}
    <div class="pb-1">{@render body()}</div>
  {/if}
{/snippet}

{#snippet actionButton(title: string, Icon: Component, run: () => void, danger = false, armed = false)}
  <button
    class="rounded p-1 hover:bg-app-border disabled:opacity-40 {armed
      ? 'bg-red-950/70 text-red-300'
      : danger
        ? 'text-app-muted hover:text-red-300'
        : 'text-app-muted hover:text-app-text'}"
    title={armed ? `${title}: click again to confirm` : title}
    disabled={busy}
    onclick={(e) => {
      e.stopPropagation();
      run();
    }}
    onblur={() => armed && (confirmKey = "")}
  >
    <Icon class="size-3.5" />
  </button>
{/snippet}

{#snippet refRow(name: string, label: string, hash: string, Icon: Component, current: boolean, actions: Snippet, note = "")}
  <div class="group flex items-center pr-1 hover:bg-app-hover {current ? 'bg-app-accent/10' : ''}">
    <button class="flex min-w-0 flex-1 items-center gap-2 py-1 pr-1 pl-9 text-left text-xs" title={`${name} — show in graph`} onclick={() => onJump(hash)}>
      <Icon class="size-3.5 shrink-0 {current ? 'text-app-accent' : 'text-app-muted'}" />
      <span class="truncate {current ? 'font-medium text-app-text' : 'text-app-text'}">{label}</span>
      {#if note}<span class="ml-auto shrink-0 truncate text-[10px] text-app-muted">{note}</span>{/if}
    </button>
    <div class="flex shrink-0 opacity-0 group-hover:opacity-100 focus-within:opacity-100">{@render actions()}</div>
  </div>
{/snippet}

{#snippet more(n: number)}
  {#if n > LIMIT}
    <div class="py-1 pl-9 text-[11px] text-app-muted">{n - LIMIT} more; use the filter</div>
  {/if}
{/snippet}

{#snippet newForm(placeholder: string, valuePlaceholder: string | null, submitLabel: string, hint: string)}
  <form class="space-y-1.5 px-3 py-2 pl-9" onsubmit={submitForm}>
    <!-- svelte-ignore a11y_autofocus -->
    <input
      autofocus
      bind:value={formName}
      class="w-full rounded-md border border-app-border bg-app-bg px-2 py-1 text-xs text-app-text outline-none placeholder:text-app-muted focus:border-app-accent"
      {placeholder}
      spellcheck="false"
      autocomplete="off"
      onkeydown={(e) => e.key === "Escape" && (form = "")}
    />
    {#if valuePlaceholder}
      <input
        bind:value={formValue}
        class="w-full rounded-md border border-app-border bg-app-bg px-2 py-1 text-xs text-app-text outline-none placeholder:text-app-muted focus:border-app-accent"
        placeholder={valuePlaceholder}
        spellcheck="false"
        autocomplete="off"
        onkeydown={(e) => e.key === "Escape" && (form = "")}
      />
    {/if}
    {#if hint}<div class="text-[10px] text-app-muted">{hint}</div>{/if}
    <div class="flex gap-1.5">
      <button
        type="submit"
        class="flex-1 rounded-md bg-app-primary px-2 py-1 text-xs font-medium text-app-on-primary hover:brightness-110 disabled:opacity-50"
        disabled={busy || !formName.trim() || (form === "remote" && !formValue.trim())}
      >
        {submitLabel}
      </button>
      <button type="button" class="rounded-md border border-app-border px-2 py-1 text-xs text-app-muted hover:bg-app-hover" onclick={() => (form = "")}>
        Cancel
      </button>
    </div>
  </form>
{/snippet}

{#snippet localBody()}
  {#if form === "branch"}
    {@render newForm("feature/my-branch", null, "Create & check out", `From ${tagTarget}`)}
  {/if}
  {#each locals.slice(0, LIMIT) as r (r.name)}
    {@const current = r.name === branch}
    {@const other = elsewhere.get(r.name)}
    {@const key = `branch:${r.name}`}
    {#snippet actions()}
      {#if !current && !other}{@render actionButton("Check out", IconSwitch, () => onSwitch(r.name, false))}{/if}
      {#if !current}{@render actionButton(other ? "Show its tab" : "Open in new tab", IconNewTab, () => onOpenTab(r.name, false))}{/if}
      {#if !current && !other}
        {@render actionButton(
          forceKey === key ? "Not merged: force delete" : "Delete branch",
          IconTrash,
          () => confirmThen(key, () => void deleteBranch(r.name)),
          true,
          confirmKey === key || forceKey === key,
        )}
      {/if}
    {/snippet}
    {@render refRow(r.name, r.name, r.hash, current ? IconCheck : IconBranch, current, actions, other ? folderName(other) : "")}
  {:else}
    {#if form !== "branch"}<div class="py-1 pl-9 text-xs text-app-muted">{f ? "No match" : "No branches"}</div>{/if}
  {/each}
  {@render more(locals.length)}
{/snippet}

{#snippet remoteBody()}
  {#if form === "remote"}
    {@render newForm("Name, e.g. upstream", "URL, e.g. https://github.com/owner/repo.git", "Add & fetch", "")}
  {/if}
  {#each remoteGroups as g (g.remote.name)}
    {@const expanded = remoteOpen[g.remote.name] ?? true}
    {@const key = `remote:${g.remote.name}`}
    <div class="group flex items-center pr-1 hover:bg-app-hover">
      <button
        class="flex min-w-0 flex-1 items-center gap-2 py-1 pl-5 text-left text-xs"
        title={g.remote.url}
        onclick={() => (remoteOpen[g.remote.name] = !expanded)}
      >
        <IconChevronRight class="size-3 shrink-0 text-app-muted transition-transform {expanded ? 'rotate-90' : ''}" />
        <IconServer class="size-3.5 shrink-0 text-app-muted" />
        <span class="max-w-32 shrink-0 truncate font-medium text-app-text">{g.remote.name}</span>
        <span class="min-w-0 truncate text-[10px] text-app-muted">{g.remote.url}</span>
      </button>
      <div class="flex shrink-0 opacity-0 group-hover:opacity-100 focus-within:opacity-100">
        {@render actionButton("Fetch", IconFetch, () => onFetchRemote(g.remote.name))}
        {@render actionButton(
          "Remove remote (local branches stay)",
          IconTrash,
          () => confirmThen(key, () => onRemoveRemote(g.remote.name)),
          true,
          confirmKey === key,
        )}
      </div>
    </div>
    {#if expanded}
      {#each g.branches.slice(0, LIMIT) as r (r.name)}
        {@const short = r.name.slice(g.remote.name.length + 1)}
        {#snippet actions()}
          {@render actionButton("Check out (tracking branch)", IconSwitch, () => onSwitch(r.name, true))}
          {@render actionButton("Open in new tab", IconNewTab, () => onOpenTab(r.name, true))}
        {/snippet}
        {@render refRow(r.name, short, r.hash, IconCloud, false, actions)}
      {:else}
        <div class="py-1 pl-9 text-[11px] text-app-muted">{f ? "No match" : "No branches fetched"}</div>
      {/each}
      {@render more(g.branches.length)}
    {/if}
  {:else}
    {#if form !== "remote"}<div class="py-1 pl-9 text-xs text-app-muted">No remotes. Use + to add one.</div>{/if}
  {/each}
{/snippet}

{#snippet tagBody()}
  {#if form === "tag"}
    {@render newForm("v1.0.0", "Message (optional: makes an annotated tag)", "Create tag", `On ${tagTarget}`)}
  {/if}
  {#each tags.slice(0, LIMIT) as r (r.name)}
    {@const key = `tag:${r.name}`}
    {#snippet actions()}
      {@render actionButton("Delete tag (local only)", IconTrash, () => confirmThen(key, () => onDeleteTag(r.name)), true, confirmKey === key)}
    {/snippet}
    {@render refRow(r.name, r.name, r.hash, IconTag, false, actions)}
  {:else}
    {#if form !== "tag"}<div class="py-1 pl-9 text-xs text-app-muted">{f ? "No match" : "No tags"}</div>{/if}
  {/each}
  {@render more(tags.length)}
{/snippet}

{#snippet stashBody()}
  {#each shownStashes as st (st.hash)}
    <button
      class="flex w-full flex-col px-3 py-1.5 pl-9 text-left hover:bg-app-hover {selectedStash === st.hash ? 'bg-app-accent/15' : ''}"
      title={`${st.ref}: ${st.message}`}
      onclick={() => onSelectStash(st.hash)}
    >
      <span class="truncate text-xs text-app-text">{st.message}</span>
      <span class="truncate text-[11px] text-app-muted">{st.ref} · {relativeTime(st.time)}</span>
    </button>
  {:else}
    <div class="py-1 pl-9 text-xs text-app-muted">{f ? "No match" : "No stashes"}</div>
  {/each}
{/snippet}

{#snippet configFilesBody()}
  {#each shownConfigFiles as cfg (cfg.name)}
    {@const active = activeView === `config:${cfg.name}`}
    <button
      class="flex w-full items-center gap-2 py-1 pr-2 pl-9 text-left text-xs hover:bg-app-hover {active ? 'bg-app-accent/15' : ''}"
      title={cfg.description}
      disabled={!repoPath}
      onclick={() => onOpenConfigFile(cfg.name)}
    >
      <IconFileCog class="size-3.5 shrink-0 {active ? 'text-app-accent' : 'text-app-muted'}" />
      <span class="min-w-0 flex-1 truncate font-mono {active ? 'font-medium text-app-text' : 'text-app-text'}">
        {cfg.name}
      </span>
      {#if !cfg.exists}
        <span class="shrink-0 rounded-md bg-app-border/70 px-1 py-0.2 text-[10px] text-app-muted">new</span>
      {/if}
    </button>
  {:else}
    <div class="py-1 pl-9 text-xs text-app-muted">{repoPath ? (f ? "No match" : "No config files") : "Open a repository"}</div>
  {/each}
{/snippet}

<aside
  class="relative flex w-64 max-w-[45vw] shrink-0 flex-col border-r border-app-border bg-app-panel"
  style={panelWidth("sidebar")}
>
  <ResizeHandle id="sidebar" edge="right" label="sidebar" min={180} keep={320} />
  <div class="p-2">
    <label class="flex items-center gap-2 rounded-md border border-app-border bg-app-bg px-2 py-1 text-sm text-app-muted focus-within:border-app-accent">
      <input
        bind:value={filter}
        class="w-full bg-transparent text-app-text outline-none placeholder:text-app-muted"
        placeholder="Filter branches, tags, files"
        spellcheck="false"
        autocomplete="off"
        onkeydown={(e) => e.key === "Escape" && (filter = "")}
      />
      <IconSearch class="size-4" />
    </label>
  </div>

  <nav class="flex-1 overflow-y-auto">
    <div class="eyebrow px-3 pt-2 pb-1">History</div>
    {@render section("local", "Local branches", IconLaptop, refs.filter((r) => r.kind === "branch").length, "New branch", () => toggleForm("branch"), localBody)}
    {@render section("remote", "Remotes", IconCloud, totalRemote, "Add remote", () => toggleForm("remote"), remoteBody)}
    {@render section("stashes", "Stashes", IconStash, stashes.length, null, null, stashBody)}
    {@render section("tags", "Tags", IconTag, refs.filter((r) => r.kind === "tag").length, "New tag", () => toggleForm("tag"), tagBody)}

    <div class="eyebrow mt-2 border-t border-app-border px-3 pt-3 pb-1">Repository</div>
    <button
      type="button"
      class="flex w-full items-center gap-2 px-2 py-2 text-xs font-medium disabled:opacity-45 {activeView === 'releases'
        ? 'bg-app-accent-wash text-app-accent'
        : 'text-app-text hover:bg-app-hover'}"
      disabled={!repoPath}
      onclick={onOpenReleases}
    >
      <span class="size-3.5 shrink-0"></span>
      <IconPackage class="size-4 shrink-0 {activeView === 'releases' ? 'text-app-accent' : 'text-app-muted'}" />
      <span class="flex-1 truncate text-left">Releases</span>
    </button>
    <button
      type="button"
      class="flex w-full items-center gap-2 px-2 py-2 text-xs font-medium disabled:opacity-45 {activeView === 'lfs'
        ? 'bg-app-accent-wash text-app-accent'
        : 'text-app-text hover:bg-app-hover'}"
      disabled={!repoPath}
      onclick={onOpenLfs}
    >
      <span class="size-3.5 shrink-0"></span>
      <IconHardDrive class="size-4 shrink-0 {activeView === 'lfs' ? 'text-app-accent' : 'text-app-muted'}" />
      <span class="flex-1 truncate text-left">Git LFS</span>
    </button>
    {@render section("gitfiles", "Git files", IconFileCog, configFiles.length, null, null, configFilesBody)}
  </nav>
</aside>
