export type ThemeChoice = "system" | "light" | "dark";

const media = window.matchMedia("(prefers-color-scheme: dark)");
let choice: ThemeChoice = "system";

/** The theme actually on screen; canvas-like widgets (graph, terminal) read this. */
export const theme = $state<{ resolved: "light" | "dark" }>({ resolved: "dark" });

function apply() {
  theme.resolved = choice === "system" ? (media.matches ? "dark" : "light") : choice;
  document.documentElement.dataset.theme = theme.resolved;
}

export function setTheme(next: ThemeChoice) {
  choice = next;
  apply();
}

media.addEventListener("change", apply);
