import type { ITheme } from "@xterm/xterm";

export type ThemeMode = "light" | "dark";

export type Theme = {
  id: string;
  label: string;
  mode: ThemeMode;
  /** CSS variables set on the root element. Empty for the themes in app.css. */
  vars: Record<string, string>;
  /** Commit graph lanes; the last entry is the uncommitted-changes lane. */
  lanes: string[];
  terminal: ITheme;
  /** Background, side panel, accent and text, for the picker's preview. */
  preview: { bg: string; panel: string; accent: string; text: string };
};

// ---- Colour maths (WCAG relative luminance) ----

function rgb(hex: string): number[] {
  return [1, 3, 5].map((i) => parseInt(hex.slice(i, i + 2), 16));
}

function mix(a: string, b: string, amount: number): string {
  const to = rgb(b);
  return "#" + rgb(a).map((v, i) => Math.round(v + (to[i] - v) * amount).toString(16).padStart(2, "0")).join("");
}

function luminance(hex: string): number {
  const [r, g, b] = rgb(hex).map((v) => {
    const c = v / 255;
    return c <= 0.03928 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4;
  });
  return 0.2126 * r + 0.7152 * g + 0.0722 * b;
}

export function contrast(a: string, b: string): number {
  const [hi, lo] = [luminance(a), luminance(b)].sort((x, y) => y - x);
  return (hi + 0.05) / (lo + 0.05);
}

/** Black or white, whichever reads better on the given fill. */
export function inkOn(fill: string): string {
  return contrast(fill, "#ffffff") >= contrast(fill, "#000000") ? "#ffffff" : "#000000";
}

/** Moves color towards ink in small steps until it stands out from every ground. */
function legible(color: string, grounds: string[], ratio: number, ink: string): string {
  let out = color;
  for (let step = 1; step <= 20 && grounds.some((g) => contrast(out, g) < ratio); step++) out = mix(color, ink, step / 20);
  return out;
}

// ---- Themes built from published palettes ----

type Palette = {
  background: string;
  secondBackground: string;
  contrast: string;
  border: string;
  highlight: string;
  buttons: string;
  foreground: string;
  text: string;
  accent: string;
  links: string;
};

type Hues = Record<"green" | "yellow" | "blue" | "red" | "purple" | "orange" | "cyan", string> & {
  /** Eighth graph lane, for palettes whose accent repeats another hue. */
  extra?: string;
};

// Material Theme shares one set of hues across its dark themes and one across
// its light ones.
const DARK_HUES: Hues = {
  green: "#c3e88d",
  yellow: "#ffcb6b",
  blue: "#82aaff",
  red: "#f07178",
  purple: "#c792ea",
  orange: "#f78c6c",
  cyan: "#89ddff",
};

const LIGHT_HUES: Hues = {
  green: "#91b859",
  yellow: "#f6a434",
  blue: "#6182b8",
  red: "#e53935",
  purple: "#7c4dff",
  orange: "#f76d47",
  cyan: "#39adb5",
};

/**
 * Builds a theme from a published palette: Material Theme unless noted, from
 * https://material-theme.com/docs/reference/color-palette/. Surfaces and accents
 * are used as published. Text, borders and status colours are nudged only where
 * the original would be too faint here: these palettes were drawn for code
 * editors, which use some of the colours for decoration rather than for reading.
 */
function fromPalette(
  id: string,
  label: string,
  mode: ThemeMode,
  p: Palette,
  hues: Hues = mode === "dark" ? DARK_HUES : LIGHT_HUES,
): Theme {
  const ink = mode === "dark" ? "#ffffff" : "#000000";
  const surfaces = [p.background, p.secondBackground, p.contrast];
  const hover = legible(p.highlight, surfaces, 1.12, ink);
  const wash = mix(p.background, p.accent, 0.16);
  const read = (color: string, ratio = 4.5) => legible(color, [...surfaces, hover], ratio, ink);

  const text = read(p.foreground, 5.5);
  const muted = read(p.text);
  const accent = legible(p.accent, [...surfaces, hover, wash], 4.5, ink);
  const h = Object.fromEntries(Object.entries(hues).map(([name, c]) => [name, read(c)])) as Hues;
  // Diff rows mix a status hue into the theme canvas, then nudge the ink until
  // it clears 4.5:1 against both the canvas and the tinted row it sits on.
  const addBg = mix(p.background, h.green, mode === "dark" ? 0.14 : 0.12);
  const delBg = mix(p.background, h.red, mode === "dark" ? 0.14 : 0.12);
  const hunkBg = mix(p.background, text, 0.06);
  const addInk = legible(h.green, [p.background, addBg], 4.5, ink);
  const delInk = legible(h.red, [p.background, delBg], 4.5, ink);
  const hunkInk = legible(muted, [p.background, hunkBg], 4.5, ink);
  const linenoInk = legible(muted, [p.background, addBg, delBg, hunkBg], 4.5, ink);
  // Semantic status colours follow the same recipe: wash on the canvas, ink
  // readable on both, and a border strong enough to outline a badge.
  const successWash = mix(p.background, h.green, mode === "dark" ? 0.14 : 0.12);
  const warningWash = mix(p.background, h.yellow, mode === "dark" ? 0.14 : 0.12);
  const dangerWash = mix(p.background, h.red, mode === "dark" ? 0.14 : 0.12);
  const successInk = legible(h.green, [p.background, successWash], 4.5, ink);
  const warningInk = legible(h.yellow, [p.background, warningWash], 4.5, ink);
  const dangerInk = legible(h.red, [p.background, dangerWash], 4.5, ink);

  return {
    id,
    label,
    mode,
    vars: {
      "--color-app-bg": p.background,
      "--color-app-panel": p.secondBackground,
      "--color-app-bar": p.contrast,
      "--color-app-raised": p.secondBackground,
      "--color-app-border": legible(p.border, surfaces, 1.25, ink),
      "--color-app-hover": hover,
      "--color-app-control": p.buttons,
      "--color-app-text": text,
      "--color-app-muted": muted,
      "--color-app-accent": accent,
      "--color-app-accent-wash": wash,
      "--color-app-primary": p.accent,
      "--color-app-on-primary": inkOn(p.accent),
      "--color-app-link": read(p.links),
      "--color-diff-add-bg": addBg,
      "--color-diff-del-bg": delBg,
      "--color-diff-hunk-bg": hunkBg,
      "--color-diff-add-ink": addInk,
      "--color-diff-del-ink": delInk,
      "--color-diff-hunk-ink": hunkInk,
      "--color-diff-lineno-ink": linenoInk,
      "--color-app-success": successInk,
      "--color-app-success-wash": successWash,
      "--color-app-success-border": successInk,
      "--color-app-warning": warningInk,
      "--color-app-warning-wash": warningWash,
      "--color-app-warning-border": warningInk,
      "--color-app-danger": dangerInk,
      "--color-app-danger-wash": dangerWash,
      "--color-app-danger-border": dangerInk,
      "--color-red-300": h.red,
      "--color-red-400": h.red,
      "--color-amber-300": h.yellow,
      "--color-amber-400": h.yellow,
      "--color-emerald-300": h.green,
      "--color-emerald-400": h.green,
      "--color-sky-300": h.blue,
      "--color-sky-400": h.blue,
      "--color-purple-300": h.purple,
      "--color-purple-400": h.purple,
    },
    lanes: [
      hues.cyan, hues.blue, hues.purple, hues.green, hues.orange, hues.red, hues.yellow, hues.extra ?? p.accent, p.text,
    ].map((c) => legible(c, [p.background], 3, ink)),
    terminal: {
      background: p.background,
      foreground: text,
      cursor: accent,
      cursorAccent: p.background,
      selectionBackground: p.accent + "55",
      black: mode === "dark" ? p.contrast : text,
      red: h.red,
      green: h.green,
      yellow: h.yellow,
      blue: h.blue,
      magenta: h.purple,
      cyan: h.cyan,
      white: mode === "dark" ? text : muted,
      brightBlack: muted,
      brightRed: h.red,
      brightGreen: h.green,
      brightYellow: h.yellow,
      brightBlue: h.blue,
      brightMagenta: h.purple,
      brightCyan: h.cyan,
      brightWhite: mode === "dark" ? "#ffffff" : muted,
    },
    preview: { bg: p.background, panel: p.secondBackground, accent: p.accent, text },
  };
}

// ---- GitGummy's own pair; its colours live in app.css ----

const GITGUMMY_DARK: Theme = {
  id: "dark",
  label: "GitGummy Dark",
  mode: "dark",
  vars: {},
  lanes: ["#39c5cf", "#58a6ff", "#bc8cff", "#57d364", "#ff9e64", "#f778ba", "#e3b341", "#f47067", "#8b949e"],
  terminal: { background: "#000000", foreground: "#f0f6fc", cursor: "#5fed83", selectionBackground: "#23863655" },
  preview: { bg: "#000000", panel: "#0f1511", accent: "#5fed83", text: "#f0f6fc" },
};

const GITGUMMY_LIGHT: Theme = {
  id: "light",
  label: "GitGummy Light",
  mode: "light",
  vars: {},
  lanes: ["#1b7c83", "#0969da", "#8250df", "#1a7f37", "#bc4c00", "#bf3989", "#9a6700", "#cf222e", "#6e7781"],
  // xterm's default ANSI colours are unreadable on white.
  terminal: {
    background: "#ffffff", foreground: "#1f2328", cursor: "#08872b", cursorAccent: "#ffffff", selectionBackground: "#08872b33",
    black: "#1f2328", red: "#cf222e", green: "#116329", yellow: "#7d4e00", blue: "#0969da", magenta: "#8250df", cyan: "#1b7c83", white: "#6e7781",
    brightBlack: "#57606a", brightRed: "#a40e26", brightGreen: "#1a7f37", brightYellow: "#633c01", brightBlue: "#218bff", brightMagenta: "#a475f9", brightCyan: "#3192aa", brightWhite: "#8c959f",
  },
  preview: { bg: "#ffffff", panel: "#f2f5f3", accent: "#08872b", text: "#1f2328" },
};

export const THEMES: Theme[] = [
  GITGUMMY_DARK,
  fromPalette("oceanic", "Oceanic", "dark", {
    background: "#263238", secondBackground: "#32424a", contrast: "#1e272c", border: "#2a373e", highlight: "#425b67",
    buttons: "#2e3c43", foreground: "#b0bec5", text: "#607d8b", accent: "#009688", links: "#80cbc4",
  }),
  fromPalette("darker", "Darker", "dark", {
    background: "#212121", secondBackground: "#292929", contrast: "#1a1a1a", border: "#292929", highlight: "#3f3f3f",
    buttons: "#2a2a2a", foreground: "#b0bec5", text: "#727272", accent: "#ff9800", links: "#80cbc4",
  }),
  // Frappé flavour, from https://catppuccin.com/palette/
  fromPalette("catppuccin", "Catppuccin", "dark", {
    background: "#303446", secondBackground: "#292c3c", contrast: "#232634", border: "#414559", highlight: "#414559",
    buttons: "#414559", foreground: "#c6d0f5", text: "#a5adce", accent: "#ca9ee6", links: "#8caaee",
  }, {
    green: "#a6d189", yellow: "#e5c890", blue: "#8caaee", red: "#e78284", purple: "#ca9ee6", orange: "#ef9f76", cyan: "#99d1db", extra: "#f4b8e4",
  }),
  fromPalette("deep-ocean", "Deep Ocean", "dark", {
    background: "#0f111a", secondBackground: "#181a1f", contrast: "#090b10", border: "#0f111a", highlight: "#1f2233",
    buttons: "#191a21", foreground: "#8f93a2", text: "#4b526d", accent: "#84ffff", links: "#80cbc4",
  }),
  fromPalette("forest", "Forest", "dark", {
    background: "#002626", secondBackground: "#002e2e", contrast: "#002020", border: "#003838", highlight: "#003f3f",
    buttons: "#003535", foreground: "#b2c2b0", text: "#49694d", accent: "#ffcc80", links: "#80cbc4",
  }),
  fromPalette("space", "Space", "dark", {
    background: "#1b2240", secondBackground: "#292f4d", contrast: "#060f2f", border: "#313852", highlight: "#383f56",
    buttons: "#313852", foreground: "#efeff1", text: "#959daa", accent: "#ad9bf6", links: "#80cbc4",
  }),
  // https://github.com/folke/tokyonight.nvim (night)
  fromPalette("tokyo-night", "Tokyo Night", "dark", {
    background: "#1a1b26", secondBackground: "#16161e", contrast: "#0c0e14", border: "#292e42", highlight: "#292e42",
    buttons: "#292e42", foreground: "#c0caf5", text: "#737aa2", accent: "#7aa2f7", links: "#7dcfff",
  }, {
    green: "#9ece6a", yellow: "#e0af68", blue: "#7aa2f7", red: "#f7768e", purple: "#bb9af7", orange: "#ff9e64", cyan: "#7dcfff", extra: "#1abc9c",
  }),
  GITGUMMY_LIGHT,
  fromPalette("lighter", "Lighter", "light", {
    background: "#fafafa", secondBackground: "#ffffff", contrast: "#eeeeee", border: "#d3e1e8", highlight: "#e7e7e8",
    buttons: "#f3f4f5", foreground: "#546e7a", text: "#94a7b0", accent: "#00bcd4", links: "#39adb5",
  }),
  fromPalette("sky-blue", "Sky Blue", "light", {
    background: "#f5f5f5", secondBackground: "#e7f2f3", contrast: "#e4f2f2", border: "#d0edf1", highlight: "#d1eafa",
    buttons: "#c9eef2", foreground: "#005761", text: "#01579b", accent: "#00c6e0", links: "#39adb5",
  }),
  fromPalette("sandy-beach", "Sandy Beach", "light", {
    background: "#fff8ed", secondBackground: "#f6edda", contrast: "#fff3db", border: "#f2edde", highlight: "#fbf1df",
    buttons: "#f6d7b0", foreground: "#546e7a", text: "#888477", accent: "#53c7f0", links: "#39adb5",
  }),
];

/** GitGummy's own dark theme, used until the user picks another one. */
export const DEFAULT_THEME_ID = "dark";

/** A concrete theme id. The old OS-following "system" choice has been removed. */
export type ThemeChoice = string;

export function isThemeChoice(value: unknown): value is ThemeChoice {
  return typeof value === "string" && THEMES.some((t) => t.id === value);
}

export function findTheme(id: string): Theme | undefined {
  return THEMES.find((t) => t.id === id);
}
