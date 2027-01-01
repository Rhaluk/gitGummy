<script lang="ts">
  import type { ToastItem } from "../notifications";
  import IconAlertCircle from "~icons/lucide/circle-alert";
  import IconCheckCircle from "~icons/lucide/circle-check";
  import IconInfo from "~icons/lucide/info";
  import IconX from "~icons/lucide/x";

  let {
    toasts = [],
    onDismiss,
  }: {
    toasts?: ToastItem[];
    onDismiss: (id: number) => void;
  } = $props();
</script>

{#if toasts.length > 0}
  <div
    class="pointer-events-none fixed right-3 bottom-9 z-50 flex w-80 max-w-[calc(100vw-1.5rem)] flex-col gap-2"
    aria-live="polite"
  >
    {#each toasts as toast (toast.id)}
      <div
        class="pointer-events-auto flex items-start gap-2.5 rounded-md border border-app-border border-l-2 bg-app-panel/95 px-3 py-2.5 text-xs text-app-text shadow-xl backdrop-blur-sm {toast.level ===
        'error'
          ? 'border-l-red-400'
          : toast.level === 'success'
            ? 'border-l-emerald-400'
            : 'border-l-app-accent'}"
      >
        <div class="mt-0.5 shrink-0">
          {#if toast.level === "error"}
            <IconAlertCircle class="size-4 text-red-400" />
          {:else if toast.level === "success"}
            <IconCheckCircle class="size-4 text-emerald-400" />
          {:else}
            <IconInfo class="size-4 text-app-accent" />
          {/if}
        </div>

        <div class="flex min-w-0 flex-1 flex-col gap-0.5">
          <div class="font-medium {toast.level === 'error' ? 'text-red-200' : 'text-app-text'}">{toast.title}</div>
          {#if toast.detail}
            <div class="line-clamp-2 text-[11px] break-words text-app-muted">{toast.detail}</div>
          {/if}
          {#if toast.actionLabel && toast.onAction}
            <button
              type="button"
              class="mt-1 self-start font-medium text-app-accent hover:underline"
              onclick={() => {
                toast.onAction?.();
                onDismiss(toast.id);
              }}
            >
              {toast.actionLabel}
            </button>
          {/if}
        </div>

        <button
          type="button"
          class="shrink-0 rounded-md p-0.5 text-app-muted hover:bg-app-hover hover:text-app-text"
          title="Dismiss"
          onclick={() => onDismiss(toast.id)}
        >
          <IconX class="size-3.5" />
        </button>
      </div>
    {/each}
  </div>
{/if}
