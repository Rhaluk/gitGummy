<script lang="ts">
  import { relativeTime } from "../format";
  import {
    formatNotificationReason,
    type ActivityNotification,
    type GitHubNotification,
  } from "../notifications";
  import IconGitHub from "~icons/codicon/github-inverted";
  import IconGitPR from "~icons/lucide/git-pull-request";
  import IconCircleDot from "~icons/lucide/circle-dot";
  import IconTag from "~icons/lucide/tag";
  import IconCommit from "~icons/lucide/git-commit-horizontal";
  import IconShieldAlert from "~icons/lucide/shield-alert";
  import IconMessage from "~icons/lucide/message-square";
  import IconCheck from "~icons/lucide/check";
  import IconCheckCheck from "~icons/lucide/check-check";
  import IconRefresh from "~icons/lucide/refresh-cw";
  import IconTrash from "~icons/lucide/trash-2";
  import IconExternal from "~icons/lucide/external-link";
  import IconBellOff from "~icons/lucide/bell-off";
  import IconAlertCircle from "~icons/lucide/circle-alert";
  import IconCheckCircle from "~icons/lucide/circle-check";
  import IconInfo from "~icons/lucide/info";

  let {
    signedIn = false,
    activeRepoName = "",
    githubItems = [],
    activityItems = [],
    loadingGitHub = false,
    githubError = "",
    onRefreshGitHub,
    onOpenGitHubItem,
    onMarkGitHubRead,
    onMarkAllRead,
    onClearActivity,
    onMarkActivityRead,
    onSignInGitHub,
  }: {
    signedIn?: boolean;
    activeRepoName?: string;
    githubItems?: GitHubNotification[];
    activityItems?: ActivityNotification[];
    loadingGitHub?: boolean;
    githubError?: string;
    onRefreshGitHub: () => void;
    onOpenGitHubItem: (item: GitHubNotification) => void;
    onMarkGitHubRead: (id: string) => void;
    onMarkAllRead: () => void;
    onClearActivity: () => void;
    onMarkActivityRead: (id: number) => void;
    onSignInGitHub: () => void;
  } = $props();

  type TabId = "all" | "github" | "activity";
  let tab = $state<TabId>("all");
  let unreadOnly = $state(false);

  const unreadGitHubCount = $derived(githubItems.filter((n) => n.unread).length);
  const unreadActivityCount = $derived(activityItems.filter((a) => a.unread).length);
  const totalUnread = $derived(unreadGitHubCount + unreadActivityCount);

  type UnifiedEntry =
    | { source: "github"; key: string; time: number; unread: boolean; gh: GitHubNotification }
    | { source: "activity"; key: string; time: number; unread: boolean; act: ActivityNotification };

  const visibleEntries = $derived.by((): UnifiedEntry[] => {
    const out: UnifiedEntry[] = [];
    if (tab === "all" || tab === "github") {
      for (const gh of githubItems) {
        if (unreadOnly && !gh.unread) continue;
        out.push({ source: "github", key: `gh:${gh.id}`, time: gh.updatedAt, unread: gh.unread, gh });
      }
    }
    if (tab === "all" || tab === "activity") {
      for (const act of activityItems) {
        if (unreadOnly && !act.unread) continue;
        out.push({ source: "activity", key: `act:${act.id}`, time: act.time, unread: act.unread, act });
      }
    }
    out.sort((a, b) => Number(b.unread) - Number(a.unread) || b.time - a.time);
    return out;
  });

  function isActiveRepo(repoFullName: string): boolean {
    if (!activeRepoName || !repoFullName) return false;
    const short = repoFullName.slice(repoFullName.indexOf("/") + 1);
    return short.toLowerCase() === activeRepoName.toLowerCase();
  }
</script>

<div
  class="absolute top-full right-0 z-50 mt-1 flex w-96 max-w-[calc(100vw-1.5rem)] flex-col overflow-hidden rounded-md border border-app-border bg-app-panel text-app-text shadow-2xl"
  role="dialog"
  aria-label="Notifications"
>
  <!-- Top header -->
  <div class="flex items-center justify-between border-b border-app-border px-3 py-2">
    <div class="flex items-center gap-2">
      <span class="text-xs font-semibold tracking-wide text-app-text">Notifications</span>
      {#if totalUnread > 0}
        <span class="rounded-full bg-app-accent/20 px-1.5 py-0.2 font-mono text-[10px] font-semibold text-app-accent">
          {totalUnread}
        </span>
      {/if}
    </div>

    <div class="flex items-center gap-1">
      <button
        type="button"
        class="rounded px-1.5 py-0.5 text-[11px] transition-colors {unreadOnly
          ? 'bg-app-accent/20 font-medium text-app-accent'
          : 'text-app-muted hover:bg-app-hover hover:text-app-text'}"
        title="Show only unread notifications"
        onclick={() => (unreadOnly = !unreadOnly)}
      >
        Unread
      </button>

      {#if signedIn}
        <button
          type="button"
          class="rounded-md p-1 text-app-muted hover:bg-app-hover hover:text-app-text disabled:opacity-40"
          title="Refresh GitHub notifications"
          disabled={loadingGitHub}
          onclick={onRefreshGitHub}
        >
          <IconRefresh class="size-3.5 {loadingGitHub ? 'animate-spin' : ''}" />
        </button>
      {/if}

      <button
        type="button"
        class="rounded-md p-1 text-app-muted hover:bg-app-hover hover:text-app-text disabled:opacity-35"
        title="Mark all as read"
        disabled={totalUnread === 0}
        onclick={onMarkAllRead}
      >
        <IconCheckCheck class="size-3.5" />
      </button>

      {#if activityItems.length > 0 && (tab === "activity" || tab === "all")}
        <button
          type="button"
          class="rounded-md p-1 text-app-muted hover:bg-app-hover hover:text-app-text"
          title="Clear local activity log"
          onclick={onClearActivity}
        >
          <IconTrash class="size-3.5" />
        </button>
      {/if}
    </div>
  </div>

  <!-- Filter tabs -->
  <div class="flex border-b border-app-border bg-app-bg/50 px-2 pt-1 text-xs">
    {#each [
      { id: "all" as const, label: "All", count: totalUnread },
      { id: "github" as const, label: "GitHub", count: unreadGitHubCount },
      { id: "activity" as const, label: "Activity", count: unreadActivityCount },
    ] as t (t.id)}
      <button
        type="button"
        class="flex items-center gap-1.5 border-b-2 px-3 py-1.5 font-medium transition-colors {tab === t.id
          ? 'border-app-accent text-app-text'
          : 'border-transparent text-app-muted hover:text-app-text'}"
        onclick={() => (tab = t.id)}
      >
        <span>{t.label}</span>
        {#if t.count > 0}
          <span class="rounded-full bg-app-accent/20 px-1.5 font-mono text-[10px] text-app-accent">{t.count}</span>
        {/if}
      </button>
    {/each}
  </div>

  {#if githubError && (tab === "github" || tab === "all") && signedIn}
    <div class="flex items-center justify-between gap-2 border-b border-amber-900/50 bg-amber-950/30 px-3 py-1.5 text-[11px] text-amber-300">
      <span class="truncate">{githubError}</span>
      <button type="button" class="shrink-0 underline hover:text-app-text" onclick={onRefreshGitHub}>Retry</button>
    </div>
  {/if}

  <!-- Body -->
  <div class="max-h-96 overflow-y-auto">
    {#if tab === "github" && !signedIn}
      <div class="flex flex-col items-center gap-2.5 px-5 py-8 text-center">
        <div class="flex size-9 items-center justify-center rounded-full border border-app-border bg-app-bg text-app-muted">
          <IconGitHub class="size-5" />
        </div>
        <div class="text-xs font-medium text-app-text">Connect GitHub Notifications</div>
        <p class="text-[11px] leading-relaxed text-app-muted">
          Sign in to GitHub to receive pull request reviews, mentions, issue updates, and CI status alerts right here.
        </p>
        <button
          type="button"
          class="mt-1 inline-flex items-center gap-1.5 rounded-md bg-app-primary px-3 py-1.5 text-xs font-medium text-app-on-primary hover:brightness-110"
          onclick={onSignInGitHub}
        >
          <IconGitHub class="size-3.5" />
          <span>Sign in to GitHub</span>
        </button>
      </div>
    {:else if visibleEntries.length === 0}
      <div class="flex flex-col items-center justify-center gap-2 px-4 py-10 text-center text-app-muted">
        <IconBellOff class="size-6 opacity-60" />
        <div class="text-xs font-medium text-app-text">
          {unreadOnly ? "No unread notifications" : "You're all caught up"}
        </div>
        <div class="text-[11px] text-app-muted">
          {#if !signedIn && tab === "all"}
            Git operations appear here.
            <button type="button" class="text-app-accent hover:underline" onclick={onSignInGitHub}>Sign in to GitHub</button>
            for PR &amp; issue alerts.
          {:else}
            Recent repository actions and GitHub updates will appear here.
          {/if}
        </div>
      </div>
    {:else}
      <div class="divide-y divide-app-border/60">
        {#each visibleEntries as entry (entry.key)}
          {#if entry.source === "github"}
            {@const item = entry.gh}
            <div
              class="group relative flex items-start gap-2.5 px-3 py-2.5 transition-colors hover:bg-app-hover {item.unread
                ? 'bg-app-accent/[0.06]'
                : ''}"
            >
              <div class="mt-0.5 shrink-0">
                {#if item.kind === "PullRequest"}
                  <IconGitPR class="size-4 text-purple-400" />
                {:else if item.kind === "Issue"}
                  <IconCircleDot class="size-4 text-emerald-400" />
                {:else if item.kind === "Release"}
                  <IconTag class="size-4 text-amber-400" />
                {:else if item.kind === "Commit"}
                  <IconCommit class="size-4 text-sky-400" />
                {:else if item.kind === "CheckSuite"}
                  <IconShieldAlert class="size-4 text-amber-400" />
                {:else}
                  <IconMessage class="size-4 text-app-muted" />
                {/if}
              </div>

              <button
                type="button"
                class="flex min-w-0 flex-1 flex-col gap-0.5 text-left"
                onclick={() => onOpenGitHubItem(item)}
              >
                <div class="flex items-center gap-1.5 text-[11px]">
                  <span
                    class="truncate font-mono {isActiveRepo(item.repo)
                      ? 'font-semibold text-app-accent'
                      : 'text-app-muted'}"
                  >
                    {item.repo}
                  </span>
                  {#if item.reason}
                    <span class="shrink-0 rounded-md bg-app-bg px-1 py-0.2 text-[10px] text-app-muted">
                      {formatNotificationReason(item.reason)}
                    </span>
                  {/if}
                  {#if item.updatedAt > 0}
                    <span class="ml-auto shrink-0 text-[10px] text-app-muted">{relativeTime(item.updatedAt)}</span>
                  {/if}
                </div>
                <div class="line-clamp-2 text-xs leading-snug {item.unread ? 'font-medium text-app-text' : 'text-app-muted'}">
                  {item.title}
                </div>
              </button>

              <div class="flex shrink-0 items-center gap-1 self-center">
                {#if item.unread}
                  <button
                    type="button"
                    class="rounded-md p-1 text-app-muted opacity-0 transition-opacity group-hover:opacity-100 hover:bg-app-border hover:text-app-text"
                    title="Mark as read"
                    onclick={(e) => {
                      e.stopPropagation();
                      onMarkGitHubRead(item.id);
                    }}
                  >
                    <IconCheck class="size-3.5" />
                  </button>
                  <span class="size-2 rounded-full bg-app-primary group-hover:hidden" title="Unread"></span>
                {:else}
                  <IconExternal class="size-3 text-app-muted opacity-0 group-hover:opacity-100" />
                {/if}
              </div>
            </div>
          {:else}
            {@const act = entry.act}
            <!-- svelte-ignore a11y_click_events_have_key_events -->
            <!-- svelte-ignore a11y_no_static_element_interactions -->
            <div
              class="flex items-start gap-2.5 px-3 py-2.5 transition-colors hover:bg-app-hover {act.unread
                ? 'bg-app-accent/[0.06]'
                : ''}"
              onclick={() => act.unread && onMarkActivityRead(act.id)}
            >
              <div class="mt-0.5 shrink-0">
                {#if act.level === "error"}
                  <IconAlertCircle class="size-4 text-red-400" />
                {:else if act.level === "success"}
                  <IconCheckCircle class="size-4 text-emerald-400" />
                {:else}
                  <IconInfo class="size-4 text-app-accent" />
                {/if}
              </div>

              <div class="flex min-w-0 flex-1 flex-col gap-0.5">
                <div class="flex items-center gap-1.5 text-[11px]">
                  {#if act.repo}
                    <span class="truncate font-mono text-app-muted">{act.repo}</span>
                  {:else}
                    <span class="text-app-muted">GitGummy</span>
                  {/if}
                  <span class="ml-auto shrink-0 text-[10px] text-app-muted">{relativeTime(act.time)}</span>
                </div>
                <div class="text-xs leading-snug {act.level === 'error' ? 'font-medium text-red-300' : 'text-app-text'}">
                  {act.title}
                </div>
                {#if act.detail}
                  <div class="line-clamp-3 font-mono text-[11px] break-words text-app-muted">{act.detail}</div>
                {/if}
              </div>

              {#if act.unread}
                <span class="mt-1.5 size-2 shrink-0 rounded-full {act.level === 'error' ? 'bg-red-400' : 'bg-app-primary'}"></span>
              {/if}
            </div>
          {/if}
        {/each}
      </div>
    {/if}
  </div>
</div>
