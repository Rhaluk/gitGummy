<script lang="ts">
  import type { ThemeChoice } from "../themes";
  import ThemePicker from "./ThemePicker.svelte";
  import IconPalette from "~icons/lucide/palette";
  import { flip } from "svelte/animate";
  import { tick } from "svelte";
  import { folderName } from "../format";
  import { tooltip } from "../tooltip";
  import type { AccountStatus } from "../../../bindings/gitgummy/internal/github/models";
  import type { ActivityNotification, GitHubNotification } from "../notifications";
  import NotificationsMenu from "./NotificationsMenu.svelte";
  import IconGitHub from "~icons/codicon/github-inverted";
  import IconLogOut from "~icons/lucide/log-out";
  import IconExternal from "~icons/lucide/external-link";
  import IconUserPlus from "~icons/lucide/user-plus";
  import IconCheck from "~icons/lucide/check";
  import IconFolderOpen from "~icons/lucide/folder-open";
  import IconHistory from "~icons/lucide/history";
  import IconChevronDown from "~icons/lucide/chevron-down";
  import IconPlus from "~icons/lucide/plus";
  import IconX from "~icons/lucide/x";
  import IconBranch from "~icons/lucide/git-branch";
  import IconBell from "~icons/lucide/bell";
  import IconSettings from "~icons/lucide/settings";
  import IconTrash from "~icons/lucide/trash-2";

  let {
    tabs = [],
    activeId = -1,
    onSelectTab,
    onCloseTab,
    onNewTab,
    onReorderTab,
    isMac = true,
    recentRepos = [],
    githubStatus = null,
    activeRepoName = "",
    githubNotifications = [],
    activityNotifications = [],
    loadingNotifications = false,
    notificationsError = "",
    notificationsOpen = $bindable(false),
    onOpen,
    onOpenPath,
    onClearRecent,
    onOpenGitHubAuth,
    onSwitchGitHubAccount = () => {},
    onRemoveGitHubAccount = () => {},
    onSignOutGitHub,
    onSignOutAllGitHub = () => {},
    onOpenGitHubProfile,
    onOpenSettings = () => {},
    themeChoice = "system",
    onSelectTheme = () => {},
    settingsShortcut = "",
    onRefreshNotifications = () => {},
    onOpenGitHubNotification = () => {},
    onMarkGitHubNotificationRead = () => {},
    onMarkAllNotificationsRead = () => {},
    onClearActivity = () => {},
    onMarkActivityRead = () => {},
  }: {
    tabs?: { id: number; title: string; subtitle?: string; path: string }[];
    activeId?: number;
    onSelectTab: (id: number) => void;
    onCloseTab: (id: number) => void;
    onNewTab: () => void;
    /** Move tab id to position index in the tab order. */
    onReorderTab: (id: number, index: number) => void;
    isMac?: boolean;
    recentRepos?: string[];
    githubStatus?: AccountStatus | null;
    activeRepoName?: string;
    githubNotifications?: GitHubNotification[];
    activityNotifications?: ActivityNotification[];
    loadingNotifications?: boolean;
    notificationsError?: string;
    notificationsOpen?: boolean;
    onOpen: () => void;
    onOpenPath: (path: string) => void;
    onClearRecent: () => void;
    onOpenGitHubAuth: () => void;
    onSwitchGitHubAccount?: (login: string) => void;
    onRemoveGitHubAccount?: (login: string) => void;
    onSignOutGitHub: () => void;
    onSignOutAllGitHub?: () => void;
    onOpenGitHubProfile: (login: string) => void;
    onOpenSettings?: () => void;
    themeChoice?: ThemeChoice;
    onSelectTheme?: (choice: ThemeChoice) => void;
    settingsShortcut?: string;
    onRefreshNotifications?: () => void;
    onOpenGitHubNotification?: (item: GitHubNotification) => void;
    onMarkGitHubNotificationRead?: (id: string) => void;
    onMarkAllNotificationsRead?: () => void;
    onClearActivity?: () => void;
    onMarkActivityRead?: (id: number) => void;
  } = $props();

  // ---- Reordering tabs by dragging ----
  // A press becomes a drag after a few pixels, so plain clicks still select.
  const DRAG_THRESHOLD = 4;
  let strip: HTMLDivElement | undefined = $state();
  let pressId: number | null = null;
  let pressX = 0;
  let draggingId = $state<number | null>(null);

  function onTabPointerDown(e: PointerEvent, id: number) {
    if (e.button !== 0) return;
    pressId = id;
    pressX = e.clientX;
  }

  function onTabPointerMove(e: PointerEvent) {
    if (pressId === null || !strip) return;
    if (draggingId === null) {
      if (Math.abs(e.clientX - pressX) < DRAG_THRESHOLD) return;
      draggingId = pressId;
      // Capture only once dragging: capturing on press would retarget the
      // click of a plain press away from the tab's button.
      (e.currentTarget as HTMLElement).setPointerCapture(e.pointerId);
    }
    // Scroll the strip when dragging near its edges.
    const box = strip.getBoundingClientRect();
    if (e.clientX < box.left + 24) strip.scrollLeft -= 12;
    else if (e.clientX > box.right - 24) strip.scrollLeft += 12;

    // Swap with a neighbour once the pointer passes its middle.
    const from = tabs.findIndex((t) => t.id === draggingId);
    const els = [...strip.querySelectorAll<HTMLElement>("[data-tab-id]")];
    for (let i = 0; i < els.length; i++) {
      if (i === from) continue;
      const r = els[i].getBoundingClientRect();
      const mid = r.left + r.width / 2;
      if ((i > from && e.clientX > mid && e.clientX <= r.right) || (i < from && e.clientX < mid && e.clientX >= r.left)) {
        onReorderTab(draggingId, i);
        break;
      }
    }
  }

  function onTabPointerUp() {
    pressId = null;
    draggingId = null;
  }

  // ---- Overflow: tabs shrink first; if they still do not fit, the strip
  // scrolls sideways (wheel or trackpad), fades at the cut-off edge, and a
  // menu lists every tab. ----
  let canLeft = $state(false);
  let canRight = $state(false);
  let listOpen = $state(false);
  let listContainer: HTMLDivElement | undefined = $state();

  function updateOverflow() {
    if (!strip) return;
    canLeft = strip.scrollLeft > 1;
    canRight = strip.scrollLeft + strip.clientWidth < strip.scrollWidth - 1;
  }

  $effect(() => {
    if (!strip) return;
    const ro = new ResizeObserver(updateOverflow);
    ro.observe(strip);
    return () => ro.disconnect();
  });

  // Keep the active tab in view, also after tabs are added or moved.
  $effect(() => {
    const id = activeId;
    void tabs.length;
    void tick().then(() => {
      strip?.querySelector<HTMLElement>(`[data-tab-id="${id}"]`)?.scrollIntoView({ inline: "nearest", block: "nearest" });
      updateOverflow();
    });
  });

  // A mouse wheel scrolls vertically; turn that into sideways scrolling here.
  function onStripWheel(e: WheelEvent) {
    if (!strip || Math.abs(e.deltaY) <= Math.abs(e.deltaX)) return;
    strip.scrollLeft += e.deltaY;
  }

  const fadeMask = $derived(
    canLeft || canRight
      ? `mask-image: linear-gradient(to right, ${canLeft ? "transparent, black 24px" : "black"}, ${canRight ? "black calc(100% - 24px), transparent" : "black"})`
      : "",
  );

  let menuOpen = $state(false);
  let menuContainer: HTMLDivElement | undefined = $state();
  let accountOpen = $state(false);
  let accountContainer: HTMLDivElement | undefined = $state();
  let themeOpen = $state(false);
  let themeContainer: HTMLDivElement | undefined = $state();
  let notifContainer: HTMLDivElement | undefined = $state();

  const unreadCount = $derived(
    githubNotifications.filter((n) => n.unread).length + activityNotifications.filter((a) => a.unread).length,
  );
  const hasUnreadError = $derived(activityNotifications.some((a) => a.unread && a.level === "error"));
  const savedAccounts = $derived(githubStatus?.accounts ?? []);

  function handleWindowPointerDown(e: PointerEvent) {
    if (listOpen && listContainer && !listContainer.contains(e.target as Node)) listOpen = false;
    if (menuOpen && menuContainer && !menuContainer.contains(e.target as Node)) {
      menuOpen = false;
    }
    if (accountOpen && accountContainer && !accountContainer.contains(e.target as Node)) {
      accountOpen = false;
    }
    if (themeOpen && themeContainer && !themeContainer.contains(e.target as Node)) themeOpen = false;
    if (notificationsOpen && notifContainer && !notifContainer.contains(e.target as Node)) {
      notificationsOpen = false;
    }
  }

  function handleWindowKeyDown(e: KeyboardEvent) {
    if (e.key !== "Escape") return;
    menuOpen = false;
    listOpen = false;
    accountOpen = false;
    themeOpen = false;
    notificationsOpen = false;
  }

  function selectRecent(path: string) {
    menuOpen = false;
    onOpenPath(path);
  }
</script>

<svelte:window onpointerdown={handleWindowPointerDown} onkeydown={handleWindowKeyDown} />

<header
  class="drag flex h-10 shrink-0 items-center border-b border-app-border bg-app-bg pr-3 text-sm {isMac ? 'pl-20' : 'pl-3'}"
>
  <button
    class="no-drag mr-1 rounded-md p-1.5 text-app-muted hover:bg-app-hover hover:text-app-text"
    use:tooltip={{ label: "Open repository", shortcut: isMac ? "⌘O" : "Ctrl+O" }}
    onclick={onOpen}
  >
    <IconFolderOpen class="size-4" />
  </button>

  {#if !isMac}
    <div class="no-drag relative mr-2" bind:this={menuContainer}>
      <button
        class="flex items-center gap-1.5 rounded-md px-2 py-1 text-xs text-app-muted hover:bg-app-hover hover:text-app-text"
        title="Open Recent"
        onclick={() => (menuOpen = !menuOpen)}
      >
        <IconHistory class="size-3.5" />
        <span>Open Recent</span>
        <IconChevronDown class="size-3" />
      </button>

      {#if menuOpen}
        <div
          class="absolute top-full left-0 z-50 mt-1 w-72 rounded-md border border-app-border bg-app-panel py-1 shadow-xl"
        >
          {#if recentRepos.length === 0}
            <div class="px-3 py-2 text-xs text-app-muted">No recent repositories</div>
          {:else}
            {#each recentRepos as path (path)}
              <button
                class="flex w-full flex-col px-3 py-1.5 text-left hover:bg-app-hover"
                title={path}
                onclick={() => selectRecent(path)}
              >
                <span class="truncate text-xs font-medium text-app-text">{folderName(path)}</span>
                <span class="truncate font-mono text-[11px] text-app-muted">{path}</span>
              </button>
            {/each}
            <div class="my-1 border-t border-app-border"></div>
            <button
              class="flex w-full items-center gap-2 px-3 py-1.5 text-left text-xs text-app-muted hover:bg-app-hover hover:text-app-text"
              onclick={() => {
                menuOpen = false;
                onClearRecent();
              }}
            >
              <IconTrash class="size-3.5" />
              <span>Clear Recent</span>
            </button>
          {/if}
        </div>
      {/if}
    </div>
  {/if}

  <div
    class="no-scrollbar flex h-full min-w-0 items-center overflow-x-auto"
    style={fadeMask}
    bind:this={strip}
    onscroll={updateOverflow}
    onwheel={onStripWheel}
  >
    {#each tabs as tab (tab.id)}
      {@const active = tab.id === activeId}
      {@const dragging = tab.id === draggingId}
      <div
        data-tab-id={tab.id}
        animate:flip={{ duration: dragging ? 0 : 150 }}
        class="no-drag group @container relative flex h-full w-48 min-w-28 shrink touch-none items-center gap-2 border-r border-app-border pr-1.5 pl-3 select-none {active
          ? 'bg-app-panel text-app-text'
          : 'text-app-muted hover:bg-app-hover hover:text-app-text'} {dragging ? 'z-10 cursor-grabbing shadow-lg ring-1 ring-app-accent/60' : ''}"
        title={tab.path || "New Tab"}
        onpointerdown={(e) => onTabPointerDown(e, tab.id)}
        onpointermove={onTabPointerMove}
        onpointerup={onTabPointerUp}
        onpointercancel={onTabPointerUp}
        role="tab"
        aria-selected={active}
        tabindex="-1"
      >
        <button class="flex min-w-0 flex-1 items-baseline gap-1.5" onclick={() => onSelectTab(tab.id)}>
          <!-- Narrow tabs drop the icon to keep room for the name. -->
          <IconBranch class="size-3.5 shrink-0 self-center @max-[9rem]:hidden" />
          <span class="truncate {active ? 'font-medium' : ''}">{tab.title}</span>
          {#if tab.subtitle}
            <span class="truncate text-[11px] text-app-muted @max-[9rem]:hidden">{tab.subtitle}</span>
          {/if}
        </button>
        <!-- Close shows on the active and hovered tab, so narrow tabs keep room for their title. -->
        <button
          class="shrink-0 rounded-md p-0.5 hover:bg-app-border focus:opacity-100 {active ? '' : 'opacity-0 group-hover:opacity-100'}"
          title="Close tab"
          onpointerdown={(e) => e.stopPropagation()}
          onclick={() => onCloseTab(tab.id)}
        >
          <IconX class="size-3.5" />
        </button>
      </div>
    {/each}
  </div>

  {#if canLeft || canRight}
    <div class="no-drag relative ml-1" bind:this={listContainer}>
      <button
        class="rounded-md p-1.5 text-app-muted hover:bg-app-hover hover:text-app-text"
        title="All tabs ({tabs.length})"
        onclick={() => (listOpen = !listOpen)}
      >
        <IconChevronDown class="size-4" />
      </button>
      {#if listOpen}
        <div class="absolute top-full right-0 z-50 mt-1 max-h-[60vh] w-72 overflow-y-auto rounded-md border border-app-border bg-app-panel py-1 shadow-xl">
          {#each tabs as tab (tab.id)}
            <button
              class="flex w-full items-center gap-2 px-3 py-1.5 text-left hover:bg-app-hover {tab.id === activeId ? 'bg-app-accent/10' : ''}"
              title={tab.path || "New Tab"}
              onclick={() => {
                listOpen = false;
                onSelectTab(tab.id);
              }}
            >
              <IconBranch class="size-3.5 shrink-0 text-app-muted" />
              <span class="truncate text-xs {tab.id === activeId ? 'font-medium text-app-text' : 'text-app-text'}">{tab.title}</span>
              {#if tab.subtitle}<span class="truncate text-[11px] text-app-muted">{tab.subtitle}</span>{/if}
            </button>
          {/each}
        </div>
      {/if}
    </div>
  {/if}

  <button
    class="no-drag ml-1 shrink-0 rounded-md p-1.5 text-app-muted hover:bg-app-hover hover:text-app-text"
    use:tooltip={{ label: "New tab" }}
    onclick={onNewTab}
  >
    <IconPlus class="size-4" />
  </button>

  <div class="flex-1"></div>

  <div class="no-drag flex shrink-0 items-center gap-1 text-app-muted">
    <div class="relative" bind:this={notifContainer}>
      <button
        type="button"
        class="relative rounded p-1.5 transition-colors hover:bg-app-hover hover:text-app-text {notificationsOpen
          ? 'bg-app-hover text-app-text'
          : ''}"
        use:tooltip={{ label: unreadCount > 0 ? `Notifications (${unreadCount} unread)` : "Notifications" }}
        aria-haspopup="dialog"
        aria-expanded={notificationsOpen}
        onclick={() => {
          notificationsOpen = !notificationsOpen;
          if (notificationsOpen && githubStatus?.signedIn) {
            onRefreshNotifications();
          }
        }}
      >
        <IconBell class="size-4" />
        {#if unreadCount > 0}
          <span
            class="pointer-events-none absolute -top-0.5 -right-0.5 flex h-3.5 min-w-3.5 items-center justify-center rounded-full px-1 font-sans text-[9px] leading-none font-bold shadow {hasUnreadError
              ? 'bg-red-500 text-white'
              : 'bg-app-primary text-app-on-primary'}"
          >
            {unreadCount > 99 ? "99+" : unreadCount}
          </span>
        {/if}
      </button>

      {#if notificationsOpen}
        <NotificationsMenu
          signedIn={!!githubStatus?.signedIn}
          {activeRepoName}
          githubItems={githubNotifications}
          activityItems={activityNotifications}
          loadingGitHub={loadingNotifications}
          githubError={notificationsError}
          onRefreshGitHub={onRefreshNotifications}
          onOpenGitHubItem={(item) => {
            notificationsOpen = false;
            onOpenGitHubNotification(item);
          }}
          onMarkGitHubRead={onMarkGitHubNotificationRead}
          onMarkAllRead={onMarkAllNotificationsRead}
          onClearActivity={onClearActivity}
          onMarkActivityRead={onMarkActivityRead}
          onSignInGitHub={() => {
            notificationsOpen = false;
            onOpenGitHubAuth();
          }}
        />
      {/if}
    </div>

    <div class="relative" bind:this={themeContainer}>
      <button
        type="button"
        class="rounded-md p-1.5 hover:bg-app-hover hover:text-app-text {themeOpen ? 'bg-app-hover text-app-text' : ''}"
        use:tooltip={{ label: "Theme" }}
        aria-label="Theme"
        aria-haspopup="dialog"
        aria-expanded={themeOpen}
        onclick={() => (themeOpen = !themeOpen)}
      >
        <IconPalette class="size-4" />
      </button>
      {#if themeOpen}
        <!-- Stays open after a choice, so themes can be tried one after another. -->
        <div class="absolute top-full right-0 z-50 mt-1 max-h-[80vh] w-56 overflow-y-auto rounded-lg border border-app-border bg-app-panel p-1.5 shadow-xl">
          <ThemePicker value={themeChoice} onSelect={onSelectTheme} />
        </div>
      {/if}
    </div>

    <button
      type="button"
      class="rounded-md p-1.5 hover:bg-app-hover hover:text-app-text"
      use:tooltip={{ label: "Settings", shortcut: settingsShortcut }}
      onclick={onOpenSettings}
    >
      <IconSettings class="size-4" />
    </button>

    {#if githubStatus?.signedIn}
      <div class="relative ml-1" bind:this={accountContainer}>
        <button
          type="button"
          class="flex items-center gap-1.5 rounded px-2 py-1 text-xs text-app-text hover:bg-app-hover {accountOpen
            ? 'bg-app-hover'
            : ''}"
          use:tooltip={{
            label:
              savedAccounts.length > 1
                ? `GitHub (@${githubStatus.login} · ${savedAccounts.length} accounts)`
                : `GitHub (@${githubStatus.login})`,
          }}
          aria-haspopup="menu"
          aria-expanded={accountOpen}
          onclick={() => (accountOpen = !accountOpen)}
        >
          {#if githubStatus.avatarUrl}
            <img src={githubStatus.avatarUrl} alt={githubStatus.login} class="size-4 rounded-full" />
          {:else}
            <IconGitHub class="size-4" />
          {/if}
          <span class="max-w-28 truncate font-medium">{githubStatus.login}</span>
          {#if savedAccounts.length > 1}
            <span
              class="rounded-md bg-app-accent/15 px-1 py-px font-mono text-[10px] leading-tight font-semibold text-app-accent"
            >
              {savedAccounts.length}
            </span>
          {/if}
          <IconChevronDown class="size-3 text-app-muted" />
        </button>

        {#if accountOpen}
          <div class="absolute top-full right-0 z-50 mt-1 w-64 rounded-md border border-app-border bg-app-panel py-1 shadow-xl">
            <div class="flex items-center justify-between gap-2 border-b border-app-border px-3 py-2">
              <div class="flex min-w-0 items-center gap-2">
                {#if githubStatus.avatarUrl}
                  <img src={githubStatus.avatarUrl} alt={githubStatus.login} class="size-7 shrink-0 rounded-full" />
                {:else}
                  <div class="flex size-7 shrink-0 items-center justify-center rounded-full border border-app-border bg-app-bg">
                    <IconGitHub class="size-4 text-app-text" />
                  </div>
                {/if}
                <div class="min-w-0">
                  {#if githubStatus.name}
                    <div class="truncate text-xs font-semibold text-app-text">{githubStatus.name}</div>
                  {/if}
                  <div class="truncate font-mono text-[11px] text-app-muted">@{githubStatus.login}</div>
                </div>
              </div>
              <button
                type="button"
                class="shrink-0 rounded-md p-1 text-app-muted hover:bg-app-hover hover:text-app-text"
                title="View @{githubStatus.login} on GitHub"
                onclick={() => {
                  accountOpen = false;
                  onOpenGitHubProfile(githubStatus!.login);
                }}
              >
                <IconExternal class="size-3.5" />
              </button>
            </div>

            {#if savedAccounts.length > 1}
              <div class="border-b border-app-border py-1">
                <div class="px-3 py-1 text-[10px] font-semibold tracking-wider text-app-muted uppercase">
                  Switch Account ({savedAccounts.length})
                </div>
                {#each savedAccounts as acc (acc.login)}
                  <div
                    class="group flex items-center gap-1 pr-1.5 {acc.active
                      ? 'bg-app-accent/10'
                      : 'hover:bg-app-hover'}"
                  >
                    <button
                      type="button"
                      class="flex min-w-0 flex-1 items-center gap-2 py-1.5 pl-3 text-left text-xs"
                      onclick={() => {
                        accountOpen = false;
                        if (!acc.active) onSwitchGitHubAccount(acc.login);
                      }}
                    >
                      {#if acc.avatarUrl}
                        <img src={acc.avatarUrl} alt={acc.login} class="size-5 shrink-0 rounded-full" />
                      {:else}
                        <IconGitHub class="size-4 shrink-0 text-app-muted" />
                      {/if}
                      <div class="min-w-0 flex-1">
                        <div class="truncate font-medium text-app-text">
                          {acc.name || acc.login}
                        </div>
                        <div class="truncate font-mono text-[10px] text-app-muted">@{acc.login}</div>
                      </div>
                      {#if acc.active}
                        <IconCheck class="mr-1.5 size-3.5 shrink-0 text-app-accent" />
                      {/if}
                    </button>
                    {#if !acc.active}
                      <button
                        type="button"
                        class="shrink-0 rounded-md p-1 text-app-muted opacity-0 transition-opacity group-hover:opacity-100 hover:bg-app-border hover:text-red-300 focus:opacity-100"
                        title="Remove @{acc.login}"
                        onclick={(e) => {
                          e.stopPropagation();
                          onRemoveGitHubAccount(acc.login);
                        }}
                      >
                        <IconX class="size-3" />
                      </button>
                    {/if}
                  </div>
                {/each}
              </div>
            {:else}
              <button
                type="button"
                class="flex w-full items-center justify-between px-3 py-1.5 text-left text-xs text-app-text hover:bg-app-hover"
                onclick={() => {
                  accountOpen = false;
                  onOpenGitHubProfile(githubStatus!.login);
                }}
              >
                <span>View GitHub Profile</span>
                <IconExternal class="size-3.5 text-app-muted" />
              </button>
            {/if}

            <button
              type="button"
              class="flex w-full items-center gap-2 px-3 py-1.5 text-left text-xs text-app-text hover:bg-app-hover"
              onclick={() => {
                accountOpen = false;
                onOpenGitHubAuth();
              }}
            >
              <IconUserPlus class="size-3.5 text-app-accent" />
              <span>Add another account...</span>
            </button>

            <div class="my-1 border-t border-app-border"></div>

            <button
              type="button"
              class="flex w-full items-center gap-2 px-3 py-1.5 text-left text-xs text-red-300 hover:bg-app-hover"
              onclick={() => {
                accountOpen = false;
                onSignOutGitHub();
              }}
            >
              <IconLogOut class="size-3.5 shrink-0" />
              <span class="truncate">
                {savedAccounts.length > 1 ? `Sign out @${githubStatus.login}` : "Sign out"}
              </span>
            </button>

            {#if savedAccounts.length > 1}
              <button
                type="button"
                class="flex w-full items-center gap-2 px-3 py-1.5 text-left text-xs text-app-muted hover:bg-app-hover hover:text-red-300"
                onclick={() => {
                  accountOpen = false;
                  onSignOutAllGitHub();
                }}
              >
                <IconLogOut class="size-3.5 shrink-0" />
                <span>Sign out of all accounts</span>
              </button>
            {/if}
          </div>
        {/if}
      </div>
    {:else}
      <button
        type="button"
        class="ml-1 flex items-center gap-1.5 rounded-md border border-app-border bg-app-panel px-2.5 py-1 text-xs font-medium text-app-text hover:bg-app-hover"
        title="Sign in to GitHub"
        onclick={onOpenGitHubAuth}
      >
        <IconGitHub class="size-3.5" />
        <span>Sign in</span>
      </button>
    {/if}
  </div>
</header>
