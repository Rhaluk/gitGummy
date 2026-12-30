import { Window } from "@wailsio/runtime";
import { findTheme, type Theme, type ThemeChoice } from "./themes";

const media = window.matchMedia("(prefers-color-scheme: dark)");
let choice: ThemeChoice = "system";
// Seeded with the pre-paint inline bootstrap styles set in index.html so the
// first apply() hands control cleanly back to CSS variables.
let applied: string[] = ["--color-app-bg", "background-color", "color-scheme"];

function resolve(): Theme {
  return findTheme(choice) ?? findTheme(media.matches ? "dark" : "light")!;
}

let current = $state.raw<Theme>(resolve());

/** The theme on screen; widgets that cannot use CSS variables (graph, terminal) read this. */
export const theme = {
  get current() {
    return current;
  },
};

function syncWindowBackground(hex: string): Promise<void> {
  if (!/^#[0-9a-fA-F]{6}$/.test(hex)) return Promise.resolve();
  const r = parseInt(hex.slice(1, 3), 16);
  const g = parseInt(hex.slice(3, 5), 16);
  const b = parseInt(hex.slice(5, 7), 16);
  return Window.SetBackgroundColour(r, g, b, 255).then(
    () => {},
    () => {},
  );
}

function apply(): Promise<void> {
  const next = resolve();
  const root = document.documentElement;
  for (const name of applied) root.style.removeProperty(name);
  for (const [name, value] of Object.entries(next.vars)) root.style.setProperty(name, value);
  applied = Object.keys(next.vars);
  // Light or dark, which selects the base colours in app.css.
  root.dataset.theme = next.mode;
  current = next;
  return syncWindowBackground(next.preview.bg);
}

export function setTheme(next: ThemeChoice): Promise<void> {
  choice = next;
  return apply();
}

media.addEventListener("change", () => {
  void apply();
});
