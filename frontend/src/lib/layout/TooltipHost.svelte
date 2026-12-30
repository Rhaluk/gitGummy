<script lang="ts">
  import { activeTooltip, hideTooltip } from "../tooltip";

  let tipEl: HTMLDivElement | undefined = $state();
  let tipWidth = $state(0);

  const pos = $derived.by(() => {
    const tip = $activeTooltip;
    if (!tip) return null;
    const pad = 8;
    const w = tipWidth || 160;
    const rawLeft = tip.anchorX - w / 2;
    const maxLeft = Math.max(pad, window.innerWidth - w - pad);
    const left = Math.min(Math.max(rawLeft, pad), maxLeft);
    const top = tip.placement === "top" ? tip.anchorTop - 8 : tip.anchorBottom + 8;
    return { left, top, placement: tip.placement };
  });
</script>

<svelte:window
  onkeydown={(e) => {
    if (e.key === "Escape") hideTooltip();
  }}
  onscroll={() => hideTooltip()}
  onblur={() => hideTooltip()}
/>

{#if $activeTooltip && pos}
  <div
    bind:this={tipEl}
    bind:clientWidth={tipWidth}
    role="tooltip"
    class="pointer-events-none fixed z-[90] flex items-center gap-2 rounded-md border border-app-border bg-app-panel px-2.5 py-1.5 text-xs whitespace-nowrap text-app-text shadow-xl"
    style="left: {pos.left}px; top: {pos.top}px; transform: {pos.placement === 'top' ? 'translateY(-100%)' : 'none'};"
  >
    <span>{$activeTooltip.label}</span>
    {#if $activeTooltip.shortcut}
      <kbd
        class="rounded-md border border-app-border bg-app-bg px-1.5 py-0.5 font-mono text-[10px] font-medium text-app-accent"
      >
        {$activeTooltip.shortcut}
      </kbd>
    {/if}
  </div>
{/if}
