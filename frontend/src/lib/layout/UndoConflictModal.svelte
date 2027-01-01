<script lang="ts">
  import IconAlertTriangle from "~icons/lucide/triangle-alert";
  import IconUndo from "~icons/lucide/undo-2";
  import IconRedo from "~icons/lucide/redo-2";
  import IconX from "~icons/lucide/x";

  let {
    kind,
    label,
    conflicts,
    onConfirm,
    onCancel,
  }: {
    kind: "undo" | "redo";
    label: string;
    conflicts: string[];
    onConfirm: () => void;
    onCancel: () => void;
  } = $props();

  const verb = $derived(kind === "undo" ? "Undoing" : "Redoing");
  const confirmLabel = $derived(kind === "undo" ? "Overwrite & Undo" : "Overwrite & Redo");
</script>

<svelte:window
  onkeydown={(e) => {
    if (e.key === "Escape") {
      e.preventDefault();
      onCancel();
    }
  }}
/>

<div class="fixed inset-0 z-50 flex items-center justify-center bg-black/60">
  <div
    class="w-[30rem] max-w-[calc(100vw-2rem)] rounded-md border border-app-border bg-app-panel shadow-2xl"
    role="alertdialog"
    aria-modal="true"
    aria-labelledby="undo-conflict-title"
    aria-describedby="undo-conflict-description"
  >
    <div class="flex items-center justify-between border-b border-app-border px-4 py-3">
      <div class="flex items-center gap-2 text-sm font-semibold text-app-text">
        {#if kind === "undo"}
          <IconUndo class="size-4 text-app-accent" />
        {:else}
          <IconRedo class="size-4 text-app-accent" />
        {/if}
        <span id="undo-conflict-title">Overwrite unsaved changes?</span>
      </div>
      <button
        type="button"
        class="rounded-md p-1 text-app-muted hover:bg-app-hover hover:text-app-text"
        title="Cancel"
        aria-label="Cancel"
        onclick={onCancel}
      >
        <IconX class="size-4" />
      </button>
    </div>

    <div class="space-y-3 p-4">
      <p id="undo-conflict-description" class="text-xs leading-relaxed text-app-muted">
        {verb}
        {#if label}
          <span class="font-medium text-app-text">{label}</span>
        {:else}
          this operation
        {/if}
        would overwrite files that were modified after this operation. Those newer edits cannot be recovered.
      </p>

      {#if conflicts.length > 0}
        <div class="rounded-md border border-app-border bg-app-bg">
          <div class="flex items-center gap-1.5 border-b border-app-border px-3 py-1.5 text-[10px] font-semibold tracking-wider text-app-muted uppercase">
            <IconAlertTriangle class="size-3.5 text-amber-400" />
            <span>Files that would be overwritten ({conflicts.length})</span>
          </div>
          <ul class="max-h-48 space-y-0.5 overflow-y-auto p-2">
            {#each conflicts as path (path)}
              <li class="truncate rounded px-1.5 py-0.5 font-mono text-[11px] text-app-text" title={path}>{path}</li>
            {/each}
          </ul>
        </div>
      {/if}

      <p class="text-[11px] text-app-muted">Ignored files and files larger than 10 MB are left untouched.</p>
    </div>

    <div class="flex justify-end gap-2 border-t border-app-border px-4 py-3">
      <button
        type="button"
        class="rounded-md border border-app-border px-3 py-1.5 text-xs text-app-muted hover:bg-app-hover hover:text-app-text"
        onclick={onCancel}
      >
        Cancel
      </button>
      <button
        type="button"
        class="rounded-md bg-app-primary px-3 py-1.5 text-xs font-medium text-app-on-primary hover:brightness-110"
        onclick={onConfirm}
      >
        {confirmLabel}
      </button>
    </div>
  </div>
</div>
