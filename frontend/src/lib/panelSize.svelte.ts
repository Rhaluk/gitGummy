/**
 * Sizes the user dragged panels to, kept across restarts. A value is pixels, or
 * a share between 0 and 1 for two panes that split the same space. Panels
 * without an entry use the size in their own classes.
 */
const KEY = "gitgummy.panelSizes.v1";

function load(): Record<string, number> {
  try {
    const parsed: unknown = JSON.parse(localStorage.getItem(KEY) ?? "{}");
    if (!parsed || typeof parsed !== "object") return {};
    return Object.fromEntries(Object.entries(parsed).filter(([, v]) => Number.isFinite(v) && v > 0));
  } catch {
    return {};
  }
}

const sizes = $state<Record<string, number>>(load());

export function setPanelSize(id: string, size: number | null) {
  if (size === null) delete sizes[id];
  else sizes[id] = size;
}

export function savePanelSizes() {
  localStorage.setItem(KEY, JSON.stringify(sizes));
}

export const panelSize = (id: string) => (sizes[id] ? `${sizes[id]}px` : undefined);
export const panelWidth = (id: string) => (sizes[id] ? `width: ${sizes[id]}px` : undefined);

/** Style for a pane that shares its space; `rest` is for the pane beside it. */
export function paneShare(id: string, fallback: number, rest = false): string {
  const share = sizes[id] ?? fallback;
  return `flex: ${rest ? 1 - share : share} 1 0%`;
}
