<script lang="ts">
  import IconCloud from "~icons/lucide/cloud";
  import IconPush from "~icons/lucide/arrow-up-from-line";
  import IconX from "~icons/lucide/x";

  let {
    remotes,
    onSelect,
    onCancel,
  }: {
    remotes: string[];
    onSelect: (remote: string) => void;
    onCancel: () => void;
  } = $props();

  let selected = $state("");

  $effect(() => {
    if (remotes.length > 0 && !remotes.includes(selected)) {
      selected = remotes[0];
    }
  });
</script>

<svelte:window
  onkeydown={(e) => {
    if (e.key === "Escape") onCancel();
  }}
/>

<div class="fixed inset-0 z-50 flex items-center justify-center bg-black/60">
  <div class="w-96 rounded-md border border-app-border bg-app-panel shadow-2xl">
    <div class="flex items-center justify-between border-b border-app-border px-4 py-3">
      <div class="flex items-center gap-2 text-sm font-semibold text-app-text">
        <IconPush class="size-4 text-app-accent" />
        <span>Select Remote to Push</span>
      </div>
      <button
        class="rounded-md p-1 text-app-muted hover:bg-app-hover hover:text-app-text"
        title="Cancel"
        onclick={onCancel}
      >
        <IconX class="size-4" />
      </button>
    </div>

    <div class="p-3">
      <p class="mb-2 text-xs text-app-muted">
        This repository has multiple remotes. Choose which remote to push to:
      </p>
      <div class="flex max-h-56 flex-col gap-1 overflow-y-auto">
        {#each remotes as remote (remote)}
          <button
            class="flex items-center gap-2.5 rounded border px-3 py-2 text-left text-sm {selected === remote
              ? 'border-app-accent bg-app-accent/15 text-app-text'
              : 'border-app-border bg-app-bg text-app-muted hover:bg-app-hover hover:text-app-text'}"
            onclick={() => (selected = remote)}
            ondblclick={() => onSelect(remote)}
          >
            <IconCloud class="size-4 shrink-0" />
            <span class="font-medium">{remote}</span>
          </button>
        {/each}
      </div>
    </div>

    <div class="flex justify-end gap-2 border-t border-app-border px-4 py-3">
      <button
        class="rounded-md border border-app-border px-3 py-1.5 text-xs text-app-muted hover:bg-app-hover hover:text-app-text"
        onclick={onCancel}
      >
        Cancel
      </button>
      <button
        disabled={!selected}
        class="rounded-md bg-app-primary px-3 py-1.5 text-xs font-medium text-app-on-primary hover:brightness-110 disabled:opacity-50"
        onclick={() => onSelect(selected)}
      >
        Push to {selected}
      </button>
    </div>
  </div>
</div>
