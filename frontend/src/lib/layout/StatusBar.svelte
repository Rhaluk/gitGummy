<script lang="ts">
  import IconMessage from "~icons/lucide/message-square";
  import IconCommits from "~icons/lucide/git-commit-horizontal";
  import IconKeyboard from "~icons/lucide/keyboard";
  import IconZoom from "~icons/lucide/zoom-in";

  let { status, commitCount }: { status: string; commitCount: number } = $props();
</script>

<footer class="flex h-7 shrink-0 items-center gap-4 border-t border-app-border bg-app-bar px-3 text-xs text-app-muted">
  <span class="flex min-w-0 flex-1 items-center gap-2 truncate">
    <IconMessage class="size-3.5 shrink-0" />{status}
  </span>
  <span class="flex items-center gap-1"><IconCommits class="size-3.5" />{commitCount} commit</span>
  <IconKeyboard class="size-3.5" />
  <span class="flex items-center gap-1"><IconZoom class="size-3.5" />100%</span>
  <span class="font-mono">v0.0.1</span>
</footer>
