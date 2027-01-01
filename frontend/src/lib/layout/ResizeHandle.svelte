<script lang="ts">
  import { savePanelSizes, setPanelSize } from "../panelSize.svelte";

  // Sits on one edge of its parent, which must be `relative`, and resizes that
  // parent against the element next to it. Double-click restores the default.
  let {
    id,
    edge,
    label,
    min = 200,
    keep = 240,
    share = false,
    class: extra = "",
  }: {
    /** Key the size is stored under. */
    id: string;
    edge: "left" | "right" | "top";
    /** Names the panel for screen readers. */
    label: string;
    min?: number;
    /** Space always left to the neighbour. */
    keep?: number;
    /** Store a share of the common space instead of pixels. */
    share?: boolean;
    class?: string;
  } = $props();

  let el: HTMLDivElement | undefined = $state();
  let dragging = $state(false);
  const vertical = $derived(edge !== "top");

  function measure() {
    const panel = el!.parentElement!;
    const neighbour = edge === "right" ? panel.nextElementSibling : panel.previousElementSibling;
    const of = (e: Element | null) => {
      const r = e?.getBoundingClientRect();
      return r ? (vertical ? r.width : r.height) : 0;
    };
    return { size: of(panel), total: of(panel) + of(neighbour) };
  }

  function apply(size: number, total: number) {
    const px = Math.round(Math.max(min, Math.min(size, total - keep)));
    setPanelSize(id, share ? Math.min(0.95, px / total) : px);
  }

  function onpointerdown(e: PointerEvent) {
    if (e.button !== 0) return;
    e.preventDefault();
    const { size, total } = measure();
    const start = vertical ? e.clientX : e.clientY;
    const sign = edge === "right" ? 1 : -1;
    const handle = el!;
    handle.setPointerCapture(e.pointerId);
    dragging = true;
    const move = (m: PointerEvent) => {
      const delta = (vertical ? m.clientX : m.clientY) - start;
      if (delta !== 0) apply(size + sign * delta, total);
    };
    const end = () => {
      dragging = false;
      handle.removeEventListener("pointermove", move);
      handle.removeEventListener("lostpointercapture", end);
      savePanelSizes();
    };
    handle.addEventListener("pointermove", move);
    handle.addEventListener("lostpointercapture", end);
  }

  function onkeydown(e: KeyboardEvent) {
    const [less, more] = vertical ? ["ArrowLeft", "ArrowRight"] : ["ArrowUp", "ArrowDown"];
    if (e.altKey || e.metaKey || e.ctrlKey || (e.key !== less && e.key !== more)) return;
    e.preventDefault();
    const { size, total } = measure();
    apply(size + (e.key === more ? 16 : -16) * (edge === "right" ? 1 : -1), total);
    savePanelSizes();
  }

  function reset() {
    setPanelSize(id, null);
    savePanelSizes();
  }
</script>

<!-- svelte-ignore a11y_no_noninteractive_tabindex, a11y_no_noninteractive_element_interactions -->
<div
  bind:this={el}
  role="separator"
  tabindex="0"
  aria-label="Resize {label}"
  aria-orientation={vertical ? "vertical" : "horizontal"}
  title="Drag to resize, double-click to reset"
  class="no-drag absolute z-30 touch-none transition-colors hover:bg-app-accent/60 focus-visible:bg-app-accent/60 focus-visible:outline-none {dragging
    ? 'bg-app-accent/60'
    : ''} {edge === 'right'
    ? 'inset-y-0 -right-[3px] w-1.5 cursor-col-resize'
    : edge === 'left'
      ? 'inset-y-0 -left-[3px] w-1.5 cursor-col-resize'
      : 'inset-x-0 -top-[3px] h-1.5 cursor-row-resize'} {extra}"
  {onpointerdown}
  {onkeydown}
  ondblclick={reset}
></div>
