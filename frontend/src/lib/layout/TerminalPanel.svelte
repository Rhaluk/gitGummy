<script lang="ts">
  import TerminalHost from "./TerminalHost.svelte";
  import IconX from "~icons/lucide/x";
  import IconTerminal from "~icons/lucide/square-terminal";

  // Holds every tab's shell; only the active tab's one is shown. The panel is
  // hidden, not destroyed, when the active tab has no visible terminal.
  let {
    terminals,
    activeId,
    fontSize = 12,
    onClose,
  }: {
    terminals: { id: string; dir: string }[];
    activeId: string;
    fontSize?: number;
    onClose: () => void;
  } = $props();

  let height = $state(280);
  const active = $derived(terminals.find((t) => t.id === activeId));

  function startDrag(e: PointerEvent) {
    const startY = e.clientY;
    const startH = height;
    const move = (m: PointerEvent) => {
      height = Math.min(Math.max(startH + (startY - m.clientY), 120), window.innerHeight - 200);
    };
    const up = () => {
      window.removeEventListener("pointermove", move);
      window.removeEventListener("pointerup", up);
    };
    window.addEventListener("pointermove", move);
    window.addEventListener("pointerup", up);
  }
</script>

<div class="shrink-0 flex-col border-t border-app-border bg-app-bg {active ? 'flex' : 'hidden'}" style="height: {height}px">
  <!-- svelte-ignore a11y_no_static_element_interactions -->
  <div class="h-1 shrink-0 cursor-row-resize hover:bg-app-accent/60" onpointerdown={startDrag}></div>
  <div class="flex h-8 shrink-0 items-center gap-2 border-b border-app-border bg-app-bar px-3 text-xs text-app-muted">
    <IconTerminal class="size-3.5" />
    <span class="flex-1 truncate">Terminal - {active?.dir ?? ""}</span>
    <button class="rounded-md p-1 hover:bg-app-hover hover:text-app-text" title="Close terminal (ends its shell)" onclick={onClose}>
      <IconX class="size-3.5" />
    </button>
  </div>
  <div class="min-h-0 flex-1">
    {#each terminals as t (t.id)}
      <TerminalHost id={t.id} dir={t.dir} visible={t.id === activeId} {fontSize} />
    {/each}
  </div>
</div>
