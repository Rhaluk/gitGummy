import { normalizeCustomPresets, type LfsPreset } from "./lfsPresets";
import { DEFAULT_THEME_ID, isThemeChoice, type ThemeChoice } from "./themes";

export type ShortcutId =
  | "search"
  | "toggleTerminal"
  | "openSettings"
  | "undo"
  | "redo"
  | "editorSave"
  | "editorToggleSuggestions"
  | "editorFocusSuggestions";

export type ShortcutBinding = {
  key: string;
  /** Primary modifier: Command (⌘) on macOS, Ctrl on Windows/Linux. */
  mod?: boolean;
  shift?: boolean;
  alt?: boolean;
  ctrl?: boolean;
};

export type ShortcutMeta = {
  id: ShortcutId;
  group: "general" | "editor";
  label: string;
  description: string;
};

export const SHORTCUT_METAS: ShortcutMeta[] = [
  {
    id: "search",
    group: "general",
    label: "Search commits",
    description: "Open commit search bar in the graph view",
  },
  {
    id: "toggleTerminal",
    group: "general",
    label: "Toggle terminal",
    description: "Show or hide the embedded repository terminal",
  },
  {
    id: "openSettings",
    group: "general",
    label: "Open settings",
    description: "Open the GitGummy settings window",
  },
  {
    id: "undo",
    group: "general",
    label: "Undo",
    description: "Undo the last Git or terminal operation",
  },
  {
    id: "redo",
    group: "general",
    label: "Redo",
    description: "Redo the last undone operation",
  },
  {
    id: "editorSave",
    group: "editor",
    label: "Save Git file",
    description: "Save edits to .gitignore, .gitattributes, or exclude",
  },
  {
    id: "editorToggleSuggestions",
    group: "editor",
    label: "Toggle suggestions panel",
    description: "Show or hide the bottom path suggestions bar",
  },
  {
    id: "editorFocusSuggestions",
    group: "editor",
    label: "Focus suggestions bar",
    description: "Jump from editor text into the suggestions bar",
  },
];

export const DEFAULT_SHORTCUTS: Record<ShortcutId, ShortcutBinding> = {
  search: { key: "f", mod: true },
  toggleTerminal: { key: "t", mod: true, shift: true },
  openSettings: { key: ",", mod: true },
  undo: { key: "z", mod: true },
  redo: { key: "z", mod: true, shift: true },
  editorSave: { key: "s", mod: true },
  editorToggleSuggestions: { key: "j", mod: true },
  editorFocusSuggestions: { key: "ArrowDown", alt: true },
};

export type AppSettings = {
  theme: ThemeChoice;
  showGraphAvatars: boolean;
  terminalFontSize: number;
  editorShowInlineGhost: boolean;
  editorAutoOpenSuggestions: boolean;
  showToasts: boolean;
  notificationPollSeconds: number;
  shortcuts: Record<ShortcutId, ShortcutBinding>;
  /** User-created Git LFS tracking presets, shown beside the built-in packs. */
  lfsPresets: LfsPreset[];
};

export const DEFAULT_SETTINGS: AppSettings = {
  theme: DEFAULT_THEME_ID,
  showGraphAvatars: true,
  terminalFontSize: 12,
  editorShowInlineGhost: true,
  editorAutoOpenSuggestions: true,
  showToasts: true,
  notificationPollSeconds: 60,
  shortcuts: { ...DEFAULT_SHORTCUTS },
  lfsPresets: [],
};

const STORAGE_KEY = "gitgummy.settings.v1";

function normalizeTheme(value: unknown): ThemeChoice {
  if (isThemeChoice(value)) return value;
  // Old builds stored "system" to follow the OS. Migrate once to the concrete
  // GitGummy theme the user was seeing, then keep that choice fixed.
  if (value === "system") {
    const prefersDark =
      typeof window !== "undefined" &&
      typeof window.matchMedia === "function" &&
      window.matchMedia("(prefers-color-scheme: dark)").matches;
    return prefersDark ? "dark" : "light";
  }
  return DEFAULT_THEME_ID;
}

export function loadSettings(): AppSettings {
  try {
    const raw = localStorage.getItem(STORAGE_KEY);
    if (!raw) return cloneDefaults();
    const parsed = JSON.parse(raw) as Partial<AppSettings>;
    const fontSize =
      typeof parsed.terminalFontSize === "number" && Number.isFinite(parsed.terminalFontSize)
        ? Math.min(18, Math.max(10, Math.round(parsed.terminalFontSize)))
        : DEFAULT_SETTINGS.terminalFontSize;
    const poll =
      typeof parsed.notificationPollSeconds === "number" &&
      [0, 30, 60, 300].includes(parsed.notificationPollSeconds)
        ? parsed.notificationPollSeconds
        : DEFAULT_SETTINGS.notificationPollSeconds;

    const shortcuts: Record<ShortcutId, ShortcutBinding> = { ...DEFAULT_SHORTCUTS };
    if (parsed.shortcuts && typeof parsed.shortcuts === "object") {
      for (const meta of SHORTCUT_METAS) {
        const b = (parsed.shortcuts as Partial<Record<ShortcutId, ShortcutBinding>>)[meta.id];
        if (b && typeof b.key === "string" && b.key.length > 0) {
          // Migrate old broken macOS-reserved Cmd+` default for toggleTerminal to Cmd+Shift+T.
          if (meta.id === "toggleTerminal" && b.key === "`" && b.mod && !b.shift && !b.alt && !b.ctrl) {
            shortcuts[meta.id] = { ...DEFAULT_SHORTCUTS.toggleTerminal };
            continue;
          }
          shortcuts[meta.id] = {
            key: b.key,
            mod: !!b.mod,
            shift: !!b.shift,
            alt: !!b.alt,
            ctrl: !!b.ctrl,
          };
        }
      }
    }

    return {
      theme: normalizeTheme(parsed.theme),
      showGraphAvatars:
        typeof parsed.showGraphAvatars === "boolean" ? parsed.showGraphAvatars : DEFAULT_SETTINGS.showGraphAvatars,
      terminalFontSize: fontSize,
      editorShowInlineGhost:
        typeof parsed.editorShowInlineGhost === "boolean"
          ? parsed.editorShowInlineGhost
          : DEFAULT_SETTINGS.editorShowInlineGhost,
      editorAutoOpenSuggestions:
        typeof parsed.editorAutoOpenSuggestions === "boolean"
          ? parsed.editorAutoOpenSuggestions
          : DEFAULT_SETTINGS.editorAutoOpenSuggestions,
      showToasts: typeof parsed.showToasts === "boolean" ? parsed.showToasts : DEFAULT_SETTINGS.showToasts,
      notificationPollSeconds: poll,
      shortcuts,
      lfsPresets: normalizeCustomPresets(parsed.lfsPresets),
    };
  } catch {
    return cloneDefaults();
  }
}

export function saveSettings(settings: AppSettings): void {
  try {
    localStorage.setItem(STORAGE_KEY, JSON.stringify(settings));
  } catch {
    // Ignore storage quota / private mode failures.
  }
}

export function cloneDefaults(): AppSettings {
  const shortcuts: Record<ShortcutId, ShortcutBinding> = { ...DEFAULT_SHORTCUTS };
  for (const meta of SHORTCUT_METAS) {
    shortcuts[meta.id] = { ...DEFAULT_SHORTCUTS[meta.id] };
  }
  return {
    ...DEFAULT_SETTINGS,
    shortcuts,
    lfsPresets: DEFAULT_SETTINGS.lfsPresets.map((preset) => ({ ...preset, patterns: [...preset.patterns] })),
  };
}

const CODE_TO_KEY: Record<string, string> = {
  Backquote: "`",
  Minus: "-",
  Equal: "=",
  BracketLeft: "[",
  BracketRight: "]",
  Backslash: "\\",
  Semicolon: ";",
  Quote: "'",
  Comma: ",",
  Period: ".",
  Slash: "/",
  Space: "Space",
};

function keyFromCode(code: string): string {
  if (!code) return "";
  if (code.startsWith("Key") && code.length === 4) return code[3].toLowerCase();
  if (code.startsWith("Digit") && code.length === 6) return code[5];
  return CODE_TO_KEY[code] ?? "";
}

function normalizeEventKey(e: KeyboardEvent): string {
  // On macOS, Option (Alt) remaps letters/symbols to special glyphs (e.g. Option+T -> † or ₺);
  // use the physical key code so Option shortcuts record and match predictably across layouts.
  if (e.altKey) {
    const physical = keyFromCode(e.code);
    if (physical) return physical;
  }
  if (e.key === " ") return "Space";
  if (e.key.length === 1) return e.key.toLowerCase();
  return e.key;
}

export function matchesShortcut(e: KeyboardEvent, binding: ShortcutBinding, isMac: boolean): boolean {
  const wantKey = binding.key.length === 1 ? binding.key.toLowerCase() : binding.key;
  const gotKey = normalizeEventKey(e);
  const physicalKey = keyFromCode(e.code);
  if (gotKey !== wantKey && physicalKey !== wantKey) return false;

  const wantMeta = isMac ? !!binding.mod : false;
  const wantCtrl = isMac ? !!binding.ctrl : !!binding.mod || !!binding.ctrl;
  const wantAlt = !!binding.alt;
  const wantShift = !!binding.shift;

  return e.metaKey === wantMeta && e.ctrlKey === wantCtrl && e.altKey === wantAlt && e.shiftKey === wantShift;
}

export function captureShortcut(e: KeyboardEvent, isMac: boolean): ShortcutBinding | null {
  if (e.key === "Meta" || e.key === "Control" || e.key === "Alt" || e.key === "Shift") {
    return null;
  }
  const hasModifier = e.metaKey || e.ctrlKey || e.altKey;
  if (!hasModifier && !e.key.startsWith("F")) {
    return null;
  }
  return {
    key: normalizeEventKey(e),
    mod: isMac ? e.metaKey : e.ctrlKey,
    ctrl: isMac ? e.ctrlKey : false,
    alt: e.altKey,
    shift: e.shiftKey,
  };
}

function displayKey(key: string): string {
  switch (key) {
    case "ArrowUp":
      return "↑";
    case "ArrowDown":
      return "↓";
    case "ArrowLeft":
      return "←";
    case "ArrowRight":
      return "→";
    case "Space":
      return "Space";
    case "Escape":
      return "Esc";
    case "Backspace":
      return "⌫";
    default:
      return key.length === 1 ? key.toUpperCase() : key;
  }
}

export function formatShortcut(binding: ShortcutBinding, isMac: boolean): string {
  const k = displayKey(binding.key);
  if (isMac) {
    let out = "";
    if (binding.ctrl) out += "⌃";
    if (binding.alt) out += "⌥";
    if (binding.shift) out += "⇧";
    if (binding.mod) out += "⌘";
    return out + k;
  }
  const parts: string[] = [];
  if (binding.mod || binding.ctrl) parts.push("Ctrl");
  if (binding.alt) parts.push("Alt");
  if (binding.shift) parts.push("Shift");
  parts.push(k);
  return parts.join("+");
}
