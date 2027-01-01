<script lang="ts">
  import { tooltip } from "../tooltip";
  import IconMessage from "~icons/lucide/message-square";
  import IconBell from "~icons/lucide/bell";
  import IconCommits from "~icons/lucide/git-commit-horizontal";
  import IconKeyboard from "~icons/lucide/keyboard";
  import IconZoom from "~icons/lucide/zoom-in";

  let {
    status,
    commitCount,
    unreadPreview = "",
    onOpenNotifications,
    onOpenShortcuts,
  }: {
    status: string;
    commitCount: number;
    unreadPreview?: string;
    onOpenNotifications?: () => void;
    onOpenShortcuts?: () => void;
  } = $props();
</script>

<footer class="flex h-7 shrink-0 items-center gap-4 border-t border-app-border bg-app-bar px-3 text-xs text-app-muted">
  {#if unreadPreview && onOpenNotifications}
    <button
      type="button"
      class="flex max-w-80 min-w-0 items-center gap-1.5 truncate rounded-md px-1.5 py-0.5 text-left text-app-text hover:bg-app-hover"
      use:tooltip={{ label: unreadPreview, placement: "top" }}
      onclick={onOpenNotifications}
    >
      <IconBell class="size-3.5 shrink-0 text-app-accent" />
      <span class="truncate">{unreadPreview}</span>
    </button>
    <span class="text-app-border">·</span>
  {/if}
  <span class="flex min-w-0 flex-1 items-center gap-2 truncate">
    <IconMessage class="size-3.5 shrink-0" />{status}
  </span>
  <span class="flex items-center gap-1"><IconCommits class="size-3.5" />{commitCount} commit</span>
  <button
    type="button"
    class="rounded-md p-0.5 text-app-muted hover:bg-app-hover hover:text-app-text"
    use:tooltip={{ label: "Keyboard shortcuts", placement: "top" }}
    onclick={onOpenShortcuts}
  >
    <IconKeyboard class="size-3.5" />
  </button>
  <span class="flex items-center gap-1"><IconZoom class="size-3.5" />100%</span>
  <span class="font-mono">v0.0.1</span>
</footer>
