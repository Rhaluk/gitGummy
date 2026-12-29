import { writable } from "svelte/store";

export type TooltipPlacement = "top" | "bottom";

export type TooltipSpec =
  | string
  | {
      label: string;
      shortcut?: string;
      placement?: TooltipPlacement;
    };

export type ActiveTooltip = {
  label: string;
  shortcut?: string;
  anchorX: number;
  anchorTop: number;
  anchorBottom: number;
  placement: TooltipPlacement;
};

const HOVER_DELAY_MS = 280;

export const activeTooltip = writable<ActiveTooltip | null>(null);

let activeNode: HTMLElement | null = null;
let hoverTimer: ReturnType<typeof setTimeout> | null = null;

function clearTimer() {
  if (hoverTimer !== null) {
    clearTimeout(hoverTimer);
    hoverTimer = null;
  }
}

export function hideTooltip() {
  clearTimer();
  activeNode = null;
  activeTooltip.set(null);
}

function normalize(spec: TooltipSpec | null | undefined): { label: string; shortcut?: string; placement?: TooltipPlacement } | null {
  if (!spec) return null;
  if (typeof spec === "string") {
    const label = spec.trim();
    return label ? { label } : null;
  }
  const label = spec.label.trim();
  if (!label) return null;
  return {
    label,
    shortcut: spec.shortcut?.trim() || undefined,
    placement: spec.placement,
  };
}

function showForNode(node: HTMLElement, spec: TooltipSpec | null | undefined) {
  const norm = normalize(spec);
  if (!norm || !node.isConnected) {
    hideTooltip();
    return;
  }
  const rect = node.getBoundingClientRect();
  if (rect.width === 0 && rect.height === 0) {
    hideTooltip();
    return;
  }
  const autoPlacement: TooltipPlacement = rect.bottom > window.innerHeight - 90 ? "top" : "bottom";
  activeNode = node;
  activeTooltip.set({
    label: norm.label,
    shortcut: norm.shortcut,
    anchorX: rect.left + rect.width / 2,
    anchorTop: rect.top,
    anchorBottom: rect.bottom,
    placement: norm.placement ?? autoPlacement,
  });
}

/**
 * Svelte action that shows a styled hover tooltip (with optional shortcut pill)
 * after a brief hover hold, and hides immediately on click or leave.
 */
export function tooltip(node: HTMLElement, spec: TooltipSpec | null | undefined) {
  let current = spec;

  const onEnter = () => {
    const norm = normalize(current);
    if (!norm) return;
    clearTimer();
    activeNode = node;
    hoverTimer = setTimeout(() => {
      hoverTimer = null;
      if (activeNode === node) {
        showForNode(node, current);
      }
    }, HOVER_DELAY_MS);
  };

  const onLeave = () => {
    if (activeNode === node) {
      hideTooltip();
    }
  };

  const onPointerDown = () => {
    if (activeNode === node) {
      hideTooltip();
    }
  };

  node.addEventListener("pointerenter", onEnter);
  node.addEventListener("pointerleave", onLeave);
  node.addEventListener("pointerdown", onPointerDown);
  node.addEventListener("blur", onLeave);

  return {
    update(next: TooltipSpec | null | undefined) {
      current = next;
      if (activeNode === node && hoverTimer === null) {
        showForNode(node, current);
      }
    },
    destroy() {
      node.removeEventListener("pointerenter", onEnter);
      node.removeEventListener("pointerleave", onLeave);
      node.removeEventListener("pointerdown", onPointerDown);
      node.removeEventListener("blur", onLeave);
      if (activeNode === node) {
        hideTooltip();
      }
    },
  };
}
