import { findTheme, type Theme, type ThemeChoice } from "./themes";

const media = window.matchMedia("(prefers-color-scheme: dark)");
let choice: ThemeChoice = "system";
let applied: string[] = [];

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

function apply() {
  const next = resolve();
  const root = document.documentElement;
  for (const name of applied) root.style.removeProperty(name);
  for (const [name, value] of Object.entries(next.vars)) root.style.setProperty(name, value);
  applied = Object.keys(next.vars);
  // Light or dark, which selects the base colours in app.css.
  root.dataset.theme = next.mode;
  current = next;
}

export function setTheme(next: ThemeChoice) {
  choice = next;
  apply();
}

media.addEventListener("change", apply);
