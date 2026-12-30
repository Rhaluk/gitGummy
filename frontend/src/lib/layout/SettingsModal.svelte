<script lang="ts">
  import IconMonitor from "~icons/lucide/monitor";
  import IconSun from "~icons/lucide/sun";
  import IconMoon from "~icons/lucide/moon";
  import { onMount, type Component } from "svelte";
  import { GitService } from "../../../bindings/gitgummy";
  import type { AccountStatus } from "../../../bindings/gitgummy/internal/github/models";
  import type { LfsGlobalConfig } from "../../../bindings/gitgummy/internal/git/models";
  import {
    captureShortcut,
    cloneDefaults,
    DEFAULT_SHORTCUTS,
    formatShortcut,
    SHORTCUT_METAS,
    type AppSettings,
    type ShortcutId,
  } from "../settings";
  import {
    MAX_CUSTOM_PRESETS,
    MAX_PRESET_LABEL_LENGTH,
    MAX_PRESET_PATTERNS,
    createPresetId,
    isValidPresetPattern,
    parsePresetPatterns,
    type LfsPreset,
  } from "../lfsPresets";
  import IconX from "~icons/lucide/x";
  import IconPalette from "~icons/lucide/palette";
  import IconKeyboard from "~icons/lucide/keyboard";
  import IconFileCog from "~icons/lucide/file-cog";
  import IconTerminal from "~icons/lucide/square-terminal";
  import IconBell from "~icons/lucide/bell";
  import IconRotateCcw from "~icons/lucide/rotate-ccw";
  import IconUserPlus from "~icons/lucide/user-plus";
  import IconCheck from "~icons/lucide/check";
  import IconPlus from "~icons/lucide/plus";
  import IconTrash from "~icons/lucide/trash-2";
  import IconPencil from "~icons/lucide/pencil";
  import IconGitHub from "~icons/codicon/github-inverted";
  import IconHardDrive from "~icons/lucide/hard-drive";
  import IconRefresh from "~icons/lucide/refresh-cw";

  export type SettingsTab = "appearance" | "shortcuts" | "editor" | "terminal" | "notifications" | "lfs";

  let {
    settings,
    isMac = true,
    initialTab = "appearance",
    githubStatus = null,
    hasRepo = false,
    onChange,
    onOpenGitHubAuth,
    onSwitchGitHubAccount = () => {},
    onRemoveGitHubAccount = () => {},
    onSignOutGitHub,
    onSignOutAllGitHub = () => {},
    onOpenLfs = () => {},
    onLfsSaved = () => {},
    onClose,
  }: {
    settings: AppSettings;
    isMac?: boolean;
    initialTab?: SettingsTab;
    githubStatus?: AccountStatus | null;
    hasRepo?: boolean;
    onChange: (next: AppSettings) => void;
    onOpenGitHubAuth: () => void;
    onSwitchGitHubAccount?: (login: string) => void;
    onRemoveGitHubAccount?: (login: string) => void;
    onSignOutGitHub: () => void;
    onSignOutAllGitHub?: () => void;
    onOpenLfs?: () => void;
    onLfsSaved?: () => void;
    onClose: () => void;
  } = $props();

  const savedAccounts = $derived(githubStatus?.accounts ?? []);

  let activeTab = $state<SettingsTab>("appearance");
  let recordingId = $state<ShortcutId | null>(null);
  let shortcutError = $state("");

  let lfsLoaded = $state(false);
  let lfsLoading = $state(true);
  let lfsSaving = $state(false);
  let lfsSaved = $state(false);
  let lfsError = $state("");
  let lfsConfig = $state<LfsGlobalConfig | null>(null);
  let lfsAutoDownload = $state(true);
  let lfsConcurrent = $state(8);
  let lfsPruneDays = $state(3);
  let lfsLoadSeq = 0;

  // Custom LFS presets live in AppSettings (localStorage); this inline form adds
  // or edits one without a nested modal.
  let editingPresetId = $state<string | null>(null);
  let presetLabel = $state("");
  let presetPatterns = $state("");
  let presetError = $state("");
  const customPresets = $derived(settings.lfsPresets ?? []);

  $effect(() => {
    activeTab = initialTab;
  });

  $effect(() => {
    if (activeTab !== "lfs" || lfsLoaded) return;
    lfsLoaded = true;
    void loadLfsConfig();
  });

  const navItems: { id: SettingsTab; label: string; icon: Component }[] = [
    { id: "appearance", label: "Themes & Appearance", icon: IconPalette },
    { id: "shortcuts", label: "Shortcuts", icon: IconKeyboard },
    { id: "editor", label: "Git Files Editor", icon: IconFileCog },
    { id: "terminal", label: "Terminal", icon: IconTerminal },
    { id: "lfs", label: "Git LFS", icon: IconHardDrive },
    { id: "notifications", label: "Notifications & GitHub", icon: IconBell },
  ];

  const generalShortcuts = SHORTCUT_METAS.filter((m) => m.group === "general");
  const editorShortcuts = SHORTCUT_METAS.filter((m) => m.group === "editor");

  function update(patch: Partial<AppSettings>) {
    onChange({ ...settings, ...patch });
  }

  function resetShortcut(id: ShortcutId) {
    shortcutError = "";
    recordingId = null;
    update({
      shortcuts: {
        ...settings.shortcuts,
        [id]: { ...DEFAULT_SHORTCUTS[id] },
      },
    });
  }

  function resetAllShortcuts() {
    shortcutError = "";
    recordingId = null;
    const next = { ...settings.shortcuts };
    for (const meta of SHORTCUT_METAS) {
      next[meta.id] = { ...DEFAULT_SHORTCUTS[meta.id] };
    }
    update({ shortcuts: next });
  }

  function resetAllSettings() {
    shortcutError = "";
    recordingId = null;
    cancelPresetEdit();
    // Custom LFS presets are user content, not a preference: keep them when
    // resetting the remaining settings to their defaults.
    onChange({ ...cloneDefaults(), lfsPresets: settings.lfsPresets ?? [] });
  }

  function startAddPreset() {
    editingPresetId = "";
    presetLabel = "";
    presetPatterns = "";
    presetError = "";
  }

  function startEditPreset(preset: LfsPreset) {
    editingPresetId = preset.id;
    presetLabel = preset.label;
    presetPatterns = preset.patterns.join(", ");
    presetError = "";
  }

  function cancelPresetEdit() {
    editingPresetId = null;
    presetLabel = "";
    presetPatterns = "";
    presetError = "";
  }

  function savePreset() {
    presetError = "";
    const label = presetLabel.trim().slice(0, MAX_PRESET_LABEL_LENGTH);
    if (!label) {
      presetError = "Give the preset a name.";
      return;
    }
    const patterns = parsePresetPatterns(presetPatterns);
    if (patterns.length === 0) {
      presetError = "Add at least one pattern, for example *.glb or *.uasset.";
      return;
    }
    const invalid = patterns.find((pattern) => !isValidPresetPattern(pattern));
    if (invalid) {
      presetError = `"${invalid}" is not a valid pattern. Use a glob like *.fbx (no spaces, must not start with -).`;
      return;
    }
    const bareDotExt = patterns.find((pattern) => /^\.[a-zA-Z0-9]+$/.test(pattern));
    if (bareDotExt) {
      presetError = `"${bareDotExt}" only matches a hidden file named "${bareDotExt}". Use "*${bareDotExt}" to track all ${bareDotExt} files.`;
      return;
    }
    if (patterns.length > MAX_PRESET_PATTERNS) {
      presetError = `A preset can hold at most ${MAX_PRESET_PATTERNS} patterns.`;
      return;
    }
    const duplicateLabel = customPresets.some(
      (preset) =>
        preset.id !== editingPresetId && preset.label.trim().toLowerCase() === label.toLowerCase(),
    );
    if (duplicateLabel) {
      presetError = `Another preset is already named "${label}".`;
      return;
    }

    if (editingPresetId) {
      update({
        lfsPresets: customPresets.map((preset) =>
          preset.id === editingPresetId ? { ...preset, label, patterns } : preset,
        ),
      });
    } else {
      if (customPresets.length >= MAX_CUSTOM_PRESETS) {
        presetError = `You can keep at most ${MAX_CUSTOM_PRESETS} custom presets.`;
        return;
      }
      update({
        lfsPresets: [...customPresets, { id: createPresetId(), label, patterns }],
      });
    }
    cancelPresetEdit();
  }

  function removePreset(id: string) {
    if (editingPresetId === id) cancelPresetEdit();
    update({ lfsPresets: customPresets.filter((preset) => preset.id !== id) });
  }

  function clampLfs(value: number, min: number, max: number, fallback: number): number {
    if (!Number.isFinite(value)) return fallback;
    return Math.min(max, Math.max(min, Math.round(value)));
  }

  function applyLfsConfig(cfg: LfsGlobalConfig) {
    lfsConfig = cfg;
    lfsAutoDownload = !cfg.skipSmudge;
    lfsConcurrent = clampLfs(cfg.concurrentTransfers, 1, 16, 8);
    lfsPruneDays = clampLfs(cfg.pruneOffsetDays, 0, 30, 3);
  }

  async function loadLfsConfig() {
    const seq = ++lfsLoadSeq;
    lfsLoading = true;
    lfsError = "";
    try {
      const cfg = await GitService.GetLfsGlobalConfig();
      if (seq !== lfsLoadSeq) return;
      if (!cfg) throw new Error("Git LFS settings are unavailable");
      applyLfsConfig(cfg);
    } catch (err) {
      if (seq !== lfsLoadSeq) return;
      lfsError = err instanceof Error ? err.message : String(err);
    } finally {
      if (seq === lfsLoadSeq) lfsLoading = false;
    }
  }

  async function saveLfsConfig() {
    if (!lfsConfig || lfsSaving) return;
    lfsSaving = true;
    lfsSaved = false;
    lfsError = "";
    const next: LfsGlobalConfig = {
      ...lfsConfig,
      skipSmudge: !lfsAutoDownload,
      concurrentTransfers: clampLfs(lfsConcurrent, 1, 16, 8),
      pruneOffsetDays: clampLfs(lfsPruneDays, 0, 30, 3),
    };
    try {
      await GitService.SaveLfsGlobalConfig(next);
      try {
        const fresh = await GitService.GetLfsGlobalConfig();
        applyLfsConfig(fresh ?? next);
      } catch {
        applyLfsConfig(next);
      }
      lfsSaved = true;
      // Keep an already-open Git LFS screen in sync with the new defaults.
      onLfsSaved();
    } catch (err) {
      lfsError = err instanceof Error ? err.message : String(err);
    } finally {
      lfsSaving = false;
    }
  }

  function isDefaultShortcut(id: ShortcutId): boolean {
    const a = settings.shortcuts[id];
    const b = DEFAULT_SHORTCUTS[id];
    return (
      a.key === b.key &&
      !!a.mod === !!b.mod &&
      !!a.shift === !!b.shift &&
      !!a.alt === !!b.alt &&
      !!a.ctrl === !!b.ctrl
    );
  }

  function onWindowKeyDown(e: KeyboardEvent) {
    if (recordingId) {
      e.preventDefault();
      e.stopPropagation();
      if (e.key === "Escape") {
        recordingId = null;
        shortcutError = "";
        return;
      }
      const captured = captureShortcut(e, isMac);
      if (!captured) {
        shortcutError = isMac
          ? "Include at least one modifier key (⌘, ⌥, or ⌃) or a function key."
          : "Include at least one modifier key (Ctrl or Alt) or a function key.";
        return;
      }
      shortcutError = "";
      const targetId = recordingId;
      recordingId = null;
      update({
        shortcuts: {
          ...settings.shortcuts,
          [targetId]: captured,
        },
      });
      return;
    }

    if (e.key === "Escape") {
      e.preventDefault();
      if (editingPresetId !== null) {
        e.stopPropagation();
        cancelPresetEdit();
        return;
      }
      onClose();
    }
  }

  onMount(() => {
    window.addEventListener("keydown", onWindowKeyDown, true);
    return () => window.removeEventListener("keydown", onWindowKeyDown, true);
  });

  const THEMES = [
    { id: "system", label: "System", icon: IconMonitor },
    { id: "light", label: "Light", icon: IconSun },
    { id: "dark", label: "Dark", icon: IconMoon },
  ] as const;
</script>

<!-- svelte-ignore a11y_click_events_have_key_events -->
<!-- svelte-ignore a11y_no_static_element_interactions -->
<div
  class="fixed inset-0 z-50 flex items-center justify-center bg-black/60 p-4 backdrop-blur-[1px]"
  onclick={(e) => {
    if (e.target === e.currentTarget) {
      recordingId = null;
      onClose();
    }
  }}
>
  <div
    class="flex h-[min(36rem,85vh)] w-[min(48rem,94vw)] flex-col overflow-hidden rounded-lg border border-app-border bg-app-panel text-app-text shadow-2xl"
    role="dialog"
    aria-modal="true"
    aria-label="Settings"
  >
    <!-- Header -->
    <div class="flex h-11 shrink-0 items-center justify-between border-b border-app-border bg-app-bar px-4">
      <div class="flex items-center gap-2">
        <span class="text-sm font-semibold text-app-text">Settings</span>
        <span class="rounded-md border border-app-border bg-app-bg px-1.5 py-0.5 font-mono text-[10px] text-app-muted">
          {formatShortcut(settings.shortcuts.openSettings, isMac)}
        </span>
      </div>
      <button
        type="button"
        class="rounded-md p-1 text-app-muted hover:bg-app-hover hover:text-app-text"
        title="Close (Esc)"
        onclick={onClose}
      >
        <IconX class="size-4" />
      </button>
    </div>

    <!-- Body: Sidebar + Content -->
    <div class="flex min-h-0 flex-1">
      <nav class="flex w-52 shrink-0 flex-col gap-0.5 border-r border-app-border bg-app-bg/50 p-2">
        {#each navItems as item (item.id)}
          {@const active = activeTab === item.id}
          <button
            type="button"
            class="flex items-center gap-2.5 rounded px-2.5 py-2 text-left text-xs font-medium transition-colors {active
              ? 'bg-app-accent/15 text-app-accent'
              : 'text-app-muted hover:bg-app-hover hover:text-app-text'}"
            onclick={() => {
              recordingId = null;
              shortcutError = "";
              activeTab = item.id;
            }}
          >
            <item.icon class="size-4 shrink-0" />
            <span class="truncate">{item.label}</span>
          </button>
        {/each}
      </nav>

      <div class="min-w-0 flex-1 overflow-y-auto p-5">
        {#if activeTab === "appearance"}
          <div class="space-y-5">
            <div>
              <h3 class="text-sm font-semibold text-app-text">Theme</h3>
              <p class="mt-0.5 text-xs text-app-muted">System follows your OS light or dark setting.</p>

              <div class="mt-3 grid grid-cols-3 gap-2" role="radiogroup" aria-label="Theme">
                {#each THEMES as t (t.id)}
                  <button
                    type="button"
                    role="radio"
                    aria-checked={settings.theme === t.id}
                    class="flex items-center justify-center gap-2 rounded-md border px-3 py-2.5 text-xs font-medium {settings.theme === t.id
                      ? 'border-app-accent bg-app-accent-wash text-app-accent'
                      : 'border-app-border text-app-text hover:bg-app-hover'}"
                    onclick={() => update({ theme: t.id })}
                  >
                    <t.icon class="size-4" />{t.label}
                  </button>
                {/each}
              </div>
            </div>

            <div class="border-t border-app-border pt-4">
              <h3 class="text-sm font-semibold text-app-text">Commit Graph</h3>
              <label class="mt-3 flex cursor-pointer items-start justify-between gap-4 rounded-md border border-app-border bg-app-bg/50 px-3 py-2.5">
                <div>
                  <div class="text-xs font-medium text-app-text">Show GitHub author avatars on graph</div>
                  <div class="mt-0.5 text-[11px] text-app-muted">
                    Display circular GitHub profile photos inside commit nodes when signed in.
                  </div>
                </div>
                <input
                  type="checkbox"
                  checked={settings.showGraphAvatars}
                  onchange={(e) => update({ showGraphAvatars: e.currentTarget.checked })}
                  class="mt-1 size-4 accent-app-accent"
                />
              </label>
            </div>
          </div>
        {:else if activeTab === "shortcuts"}
          <div class="space-y-5">
            <div class="flex items-start justify-between gap-3">
              <div>
                <h3 class="text-sm font-semibold text-app-text">Keyboard Shortcuts</h3>
                <p class="mt-0.5 text-xs text-app-muted">
                  Click any shortcut to record a new key combination. Press <kbd class="rounded-md border border-app-border bg-app-bg px-1 font-mono text-[10px]">Esc</kbd> to cancel.
                </p>
              </div>
              <button
                type="button"
                class="inline-flex shrink-0 items-center gap-1 rounded-md border border-app-border px-2.5 py-1 text-xs text-app-muted hover:bg-app-hover hover:text-app-text"
                onclick={resetAllShortcuts}
              >
                <IconRotateCcw class="size-3" />
                <span>Reset shortcuts</span>
              </button>
            </div>

            {#if shortcutError}
              <div class="rounded-md border border-amber-800/60 bg-amber-950/30 px-3 py-2 text-xs text-amber-300">
                {shortcutError}
              </div>
            {/if}

            {#snippet shortcutSection(title: string, list: typeof SHORTCUT_METAS)}
              <div>
                <div class="mb-2 text-[11px] font-semibold tracking-wider text-app-muted uppercase">{title}</div>
                <div class="divide-y divide-app-border/70 rounded-md border border-app-border bg-app-bg/50">
                  {#each list as meta (meta.id)}
                    {@const isRecording = recordingId === meta.id}
                    <div class="flex items-center justify-between gap-3 px-3 py-2.5">
                      <div class="min-w-0">
                        <div class="text-xs font-medium text-app-text">{meta.label}</div>
                        <div class="text-[11px] text-app-muted">{meta.description}</div>
                      </div>
                      <div class="flex shrink-0 items-center gap-1.5">
                        <button
                          type="button"
                          class="min-w-20 rounded border px-2.5 py-1 text-center font-mono text-xs transition-colors {isRecording
                            ? 'border-app-accent bg-app-accent/20 text-app-accent ring-1 ring-app-accent/60'
                            : 'border-app-border bg-app-panel text-app-text hover:border-app-accent/70 hover:bg-app-hover'}"
                          onclick={() => {
                            shortcutError = "";
                            recordingId = isRecording ? null : meta.id;
                          }}
                        >
                          {isRecording ? "Press keys..." : formatShortcut(settings.shortcuts[meta.id], isMac)}
                        </button>
                        {#if !isDefaultShortcut(meta.id)}
                          <button
                            type="button"
                            class="rounded-md p-1 text-app-muted hover:bg-app-hover hover:text-app-text"
                            title="Reset to default ({formatShortcut(DEFAULT_SHORTCUTS[meta.id], isMac)})"
                            onclick={() => resetShortcut(meta.id)}
                          >
                            <IconRotateCcw class="size-3.5" />
                          </button>
                        {/if}
                      </div>
                    </div>
                  {/each}
                </div>
              </div>
            {/snippet}

            {@render shortcutSection("General", generalShortcuts)}
            {@render shortcutSection("Git Files Editor (.gitignore / .gitattributes)", editorShortcuts)}

            <!-- Built-in navigation cheatsheet -->
            <div>
              <div class="mb-2 text-[11px] font-semibold tracking-wider text-app-muted uppercase">
                Built-in Git Files Navigation
              </div>
              <div class="grid grid-cols-1 gap-1.5 rounded-md border border-app-border bg-app-bg/40 p-3 text-xs text-app-muted sm:grid-cols-2">
                <div class="flex items-center justify-between gap-2">
                  <span>Accept top suggestion</span>
                  <kbd class="rounded-md border border-app-border bg-app-panel px-1.5 py-0.5 font-mono text-[11px] text-app-text">Tab</kbd>
                </div>
                <div class="flex items-center justify-between gap-2">
                  <span>Browse suggestions bar</span>
                  <kbd class="rounded-md border border-app-border bg-app-panel px-1.5 py-0.5 font-mono text-[11px] text-app-text">Tab × 2</kbd>
                </div>
                <div class="flex items-center justify-between gap-2">
                  <span>Move inside suggestions bar</span>
                  <kbd class="rounded-md border border-app-border bg-app-panel px-1.5 py-0.5 font-mono text-[11px] text-app-text">← ↑ ↓ →</kbd>
                </div>
                <div class="flex items-center justify-between gap-2">
                  <span>Jump to row / column edge</span>
                  <kbd class="rounded-md border border-app-border bg-app-panel px-1.5 py-0.5 font-mono text-[11px] text-app-text">
                    {isMac ? "⌘ + Arrows" : "Home / End"}
                  </kbd>
                </div>
                <div class="flex items-center justify-between gap-2">
                  <span>Drill into highlighted folder</span>
                  <kbd class="rounded-md border border-app-border bg-app-panel px-1.5 py-0.5 font-mono text-[11px] text-app-text">/</kbd>
                </div>
                <div class="flex items-center justify-between gap-2">
                  <span>Insert selection / return</span>
                  <kbd class="rounded-md border border-app-border bg-app-panel px-1.5 py-0.5 font-mono text-[11px] text-app-text">Enter / Esc</kbd>
                </div>
              </div>
            </div>
          </div>
        {:else if activeTab === "editor"}
          <div class="space-y-4">
            <div>
              <h3 class="text-sm font-semibold text-app-text">Git Files Editor</h3>
              <p class="mt-0.5 text-xs text-app-muted">
                Configure completion and suggestion behavior for <span class="font-mono">.gitignore</span>,
                <span class="font-mono">.gitattributes</span>, and <span class="font-mono">.git/info/exclude</span>.
              </p>
            </div>

            <label class="flex cursor-pointer items-start justify-between gap-4 rounded-md border border-app-border bg-app-bg/50 px-3 py-2.5">
              <div>
                <div class="text-xs font-medium text-app-text">Show inline Tab completion preview</div>
                <div class="mt-0.5 text-[11px] text-app-muted">
                  Display the top matching file or folder badge in the top-right corner while typing a pattern.
                </div>
              </div>
              <input
                type="checkbox"
                checked={settings.editorShowInlineGhost}
                onchange={(e) => update({ editorShowInlineGhost: e.currentTarget.checked })}
                class="mt-1 size-4 accent-app-accent"
              />
            </label>

            <label class="flex cursor-pointer items-start justify-between gap-4 rounded-md border border-app-border bg-app-bg/50 px-3 py-2.5">
              <div>
                <div class="text-xs font-medium text-app-text">Open suggestions panel by default</div>
                <div class="mt-0.5 text-[11px] text-app-muted">
                  Start with the bottom path suggestions panel visible when opening a Git config file.
                </div>
              </div>
              <input
                type="checkbox"
                checked={settings.editorAutoOpenSuggestions}
                onchange={(e) => update({ editorAutoOpenSuggestions: e.currentTarget.checked })}
                class="mt-1 size-4 accent-app-accent"
              />
            </label>
          </div>
        {:else if activeTab === "terminal"}
          <div class="space-y-4">
            <div>
              <h3 class="text-sm font-semibold text-app-text">Embedded Terminal</h3>
              <p class="mt-0.5 text-xs text-app-muted">
                Changes apply immediately to all open repository terminals.
              </p>
            </div>

            <div class="rounded-md border border-app-border bg-app-bg/50 p-3.5">
              <div class="flex items-center justify-between">
                <div>
                  <div class="text-xs font-medium text-app-text">Font size</div>
                  <div class="text-[11px] text-app-muted">Monospace size in pixels (10–18 px)</div>
                </div>
                <div class="flex items-center gap-2">
                  <button
                    type="button"
                    class="rounded-md border border-app-border bg-app-panel px-2 py-0.5 text-xs hover:bg-app-hover disabled:opacity-40"
                    disabled={settings.terminalFontSize <= 10}
                    onclick={() => update({ terminalFontSize: Math.max(10, settings.terminalFontSize - 1) })}
                  >
                    -
                  </button>
                  <span class="w-11 text-center font-mono text-xs font-medium text-app-text">
                    {settings.terminalFontSize}px
                  </span>
                  <button
                    type="button"
                    class="rounded-md border border-app-border bg-app-panel px-2 py-0.5 text-xs hover:bg-app-hover disabled:opacity-40"
                    disabled={settings.terminalFontSize >= 18}
                    onclick={() => update({ terminalFontSize: Math.min(18, settings.terminalFontSize + 1) })}
                  >
                    +
                  </button>
                </div>
              </div>

              <input
                type="range"
                min="10"
                max="18"
                step="1"
                value={settings.terminalFontSize}
                oninput={(e) => update({ terminalFontSize: Number(e.currentTarget.value) })}
                class="mt-3 w-full accent-app-accent"
              />

              <div
                class="mt-3 rounded-md border border-app-border bg-app-bg px-3 py-2 font-mono text-app-text"
                style="font-size: {settings.terminalFontSize}px; line-height: 1.35;"
              >
                <span class="text-app-accent">~/GitGummy</span> $ git status --short
              </div>
            </div>
          </div>
        {:else if activeTab === "lfs"}
          <div class="space-y-4">
            <div class="flex items-start justify-between gap-3">
              <div>
                <h3 class="text-sm font-semibold text-app-text">Git LFS</h3>
                <p class="mt-0.5 text-xs text-app-muted">
                  Global Git LFS installation and transfer defaults. These apply to every repository on this machine.
                </p>
              </div>
              <button
                type="button"
                class="inline-flex shrink-0 items-center gap-1.5 rounded-md border border-app-border px-2.5 py-1 text-xs text-app-muted hover:bg-app-hover hover:text-app-text disabled:opacity-40"
                disabled={lfsLoading}
                title="Reload Git LFS settings"
                onclick={() => void loadLfsConfig()}
              >
                <IconRefresh class="size-3.5 {lfsLoading ? 'animate-spin' : ''}" />
                <span>Reload</span>
              </button>
            </div>

            {#if lfsError}
              <div class="rounded-md border border-red-900/60 bg-red-950/30 px-3 py-2 text-xs text-red-300">
                {lfsError}
              </div>
            {/if}

            {#if lfsLoading && !lfsConfig}
              <div class="rounded-md border border-app-border bg-app-bg/50 px-3 py-6 text-center text-xs text-app-muted">
                Loading Git LFS settings...
              </div>
            {:else if lfsConfig}
              {@const installed = lfsConfig.installed}
              {@const version = lfsConfig.version?.trim() || ""}
              <div class="rounded-md border border-app-border bg-app-bg/50 p-3.5">
                <div class="flex items-center gap-3">
                  <div
                    class="flex size-9 shrink-0 items-center justify-center rounded-full border border-app-border bg-app-panel {installed
                      ? 'text-emerald-400'
                      : 'text-app-muted'}"
                  >
                    <IconHardDrive class="size-4" />
                  </div>
                  <div class="min-w-0">
                    <div class="flex items-center gap-2">
                      <span class="text-xs font-medium text-app-text">Git LFS</span>
                      <span
                        class="rounded px-1.5 py-0.5 text-[10px] font-medium {installed
                          ? 'bg-emerald-500/15 text-emerald-300'
                          : 'bg-amber-500/15 text-amber-300'}"
                      >
                        {installed ? "Installed" : "Not installed"}
                      </span>
                    </div>
                    <div class="mt-0.5 truncate font-mono text-[11px] text-app-muted">
                      {installed ? (version || "git-lfs") : "Git LFS is not available on your PATH"}
                    </div>
                  </div>
                </div>
                {#if !installed}
                  <div
                    class="mt-3 rounded-md border border-amber-800/60 bg-amber-950/30 px-3 py-2 text-[11px] text-amber-300"
                  >
                    Git LFS was not found. Install it with
                    <code class="mx-1 rounded-md bg-app-bg px-1.5 py-0.5 font-mono text-app-text">brew install git-lfs</code>
                    then reload this tab.
                  </div>
                {/if}
              </div>

              <div class="space-y-3">
                <label
                  class="flex cursor-pointer items-start justify-between gap-4 rounded border border-app-border bg-app-bg/50 px-3 py-2.5 {installed
                    ? ''
                    : 'opacity-50'}"
                >
                  <div>
                    <div class="text-xs font-medium text-app-text">Auto-download LFS files on Pull / Checkout</div>
                    <div class="mt-0.5 text-[11px] text-app-muted">
                      Download LFS objects automatically instead of leaving pointer files in the working tree.
                    </div>
                  </div>
                  <input
                    type="checkbox"
                    checked={lfsAutoDownload}
                    disabled={!installed || lfsSaving}
                    onchange={(e) => {
                      lfsAutoDownload = e.currentTarget.checked;
                      lfsSaved = false;
                    }}
                    class="mt-1 size-4 accent-app-accent"
                  />
                </label>

                <div class="rounded-md border border-app-border bg-app-bg/50 p-3.5 {installed ? '' : 'opacity-50'}">
                  <div class="flex items-center justify-between gap-3">
                    <div>
                      <div class="text-xs font-medium text-app-text">Concurrent Transfers</div>
                      <div class="mt-0.5 text-[11px] text-app-muted">Parallel uploads/downloads per command (1–16).</div>
                    </div>
                    <div class="flex items-center gap-2">
                      <button
                        type="button"
                        class="rounded-md border border-app-border bg-app-panel px-2 py-0.5 text-xs hover:bg-app-hover disabled:opacity-40"
                        disabled={!installed || lfsSaving || lfsConcurrent <= 1}
                        onclick={() => {
                          lfsConcurrent = Math.max(1, lfsConcurrent - 1);
                          lfsSaved = false;
                        }}
                      >
                        -
                      </button>
                      <span class="w-9 text-center font-mono text-xs font-medium text-app-text">{lfsConcurrent}</span>
                      <button
                        type="button"
                        class="rounded-md border border-app-border bg-app-panel px-2 py-0.5 text-xs hover:bg-app-hover disabled:opacity-40"
                        disabled={!installed || lfsSaving || lfsConcurrent >= 16}
                        onclick={() => {
                          lfsConcurrent = Math.min(16, lfsConcurrent + 1);
                          lfsSaved = false;
                        }}
                      >
                        +
                      </button>
                    </div>
                  </div>
                  <input
                    type="range"
                    min="1"
                    max="16"
                    step="1"
                    value={lfsConcurrent}
                    disabled={!installed || lfsSaving}
                    oninput={(e) => {
                      lfsConcurrent = Number(e.currentTarget.value);
                      lfsSaved = false;
                    }}
                    class="mt-3 w-full accent-app-accent"
                  />
                </div>

                <div class="rounded-md border border-app-border bg-app-bg/50 p-3.5 {installed ? '' : 'opacity-50'}">
                  <div class="flex items-center justify-between gap-3">
                    <div>
                      <div class="text-xs font-medium text-app-text">Prune Retention Days</div>
                      <div class="mt-0.5 text-[11px] text-app-muted">
                        Keep recently used local LFS objects for this many days (0–30) before pruning.
                      </div>
                    </div>
                    <span class="w-16 text-right font-mono text-xs font-medium text-app-text">
                      {lfsPruneDays} {lfsPruneDays === 1 ? "day" : "days"}
                    </span>
                  </div>
                  <input
                    type="range"
                    min="0"
                    max="30"
                    step="1"
                    value={lfsPruneDays}
                    disabled={!installed || lfsSaving}
                    oninput={(e) => {
                      lfsPruneDays = Number(e.currentTarget.value);
                      lfsSaved = false;
                    }}
                    class="mt-3 w-full accent-app-accent"
                  />
                </div>
              </div>

              <div class="flex items-center justify-between gap-3">
                <div class="flex items-center gap-2 text-[11px] text-app-muted">
                  {#if lfsSaved}
                    <span class="inline-flex items-center gap-1 text-emerald-400">
                      <IconCheck class="size-3.5" /> Saved
                    </span>
                  {:else}
                    <span>Saved to global git config.</span>
                  {/if}
                </div>
                <button
                  type="button"
                  class="inline-flex items-center gap-1.5 rounded-md bg-app-primary px-3 py-1.5 text-xs font-medium text-white hover:brightness-110 disabled:opacity-40"
                  disabled={!installed || lfsSaving || lfsLoading}
                  onclick={() => void saveLfsConfig()}
                >
                  <IconHardDrive class="size-3.5" />
                  <span>{lfsSaving ? "Saving..." : "Save LFS Settings"}</span>
                </button>
              </div>

              <div class="border-t border-app-border pt-4">
                <h3 class="text-sm font-semibold text-app-text">Repository LFS Manager</h3>
                <p class="mt-0.5 text-xs text-app-muted">
                  Track patterns, download or offload files, and clean up the local LFS cache for a repository.
                </p>
                <button
                  type="button"
                  class="mt-3 inline-flex items-center gap-1.5 rounded-md border border-app-border bg-app-panel px-3 py-1.5 text-xs font-medium text-app-text hover:border-app-accent/60 hover:bg-app-hover disabled:cursor-not-allowed disabled:opacity-40"
                  disabled={!hasRepo}
                  title={hasRepo ? "Open the LFS manager for the active repository" : "Open a repository first"}
                  onclick={() => onOpenLfs()}
                >
                  <IconHardDrive class="size-3.5" />
                  <span>Open Repository LFS Manager...</span>
                </button>
              </div>
            {:else}
              <div class="rounded-md border border-app-border bg-app-bg/50 px-3 py-6 text-center text-xs text-app-muted">
                Could not load Git LFS settings.
              </div>
            {/if}

            <div class="border-t border-app-border pt-4">
              <div class="flex items-start justify-between gap-3">
                <div>
                  <h3 class="text-sm font-semibold text-app-text">Custom LFS Presets</h3>
                  <p class="mt-0.5 text-xs text-app-muted">
                    Your own tracking packs, shown beside the built-in presets in the Git LFS manager.
                    Each preset is a named list of extensions such as
                    <span class="font-mono text-app-text">*.glb, *.fbx</span>.
                  </p>
                </div>
                <button
                  type="button"
                  class="inline-flex shrink-0 items-center gap-1.5 rounded-md border border-app-border bg-app-panel px-2.5 py-1 text-xs font-medium text-app-text hover:border-app-accent/60 hover:bg-app-hover disabled:cursor-not-allowed disabled:opacity-40"
                  disabled={editingPresetId !== null || customPresets.length >= MAX_CUSTOM_PRESETS}
                  title="Create a new LFS preset"
                  onclick={startAddPreset}
                >
                  <IconPlus class="size-3.5" />
                  <span>New Preset</span>
                </button>
              </div>

              {#if editingPresetId !== null}
                <form
                  class="mt-3 space-y-2.5 rounded-md border border-app-border bg-app-bg/50 p-3"
                  onsubmit={(e) => {
                    e.preventDefault();
                    savePreset();
                  }}
                >
                  <div>
                    <label
                      class="mb-1 block text-[11px] font-medium text-app-muted"
                      for="lfs-preset-label"
                    >
                      Preset name
                    </label>
                    <input
                      id="lfs-preset-label"
                      type="text"
                      bind:value={presetLabel}
                      maxlength={MAX_PRESET_LABEL_LENGTH}
                      placeholder="e.g. Unreal Source Assets"
                      spellcheck="false"
                      autocomplete="off"
                      class="w-full rounded-md border border-app-border bg-app-panel px-2.5 py-1.5 text-xs text-app-text outline-none placeholder:text-app-muted focus:border-app-accent select-text"
                    />
                  </div>
                  <div>
                    <label
                      class="mb-1 block text-[11px] font-medium text-app-muted"
                      for="lfs-preset-patterns"
                    >
                      Patterns
                    </label>
                    <input
                      id="lfs-preset-patterns"
                      type="text"
                      bind:value={presetPatterns}
                      placeholder="*.fbx, *.glb, *.uasset"
                      spellcheck="false"
                      autocomplete="off"
                      class="w-full rounded-md border border-app-border bg-app-panel px-2.5 py-1.5 font-mono text-xs text-app-text outline-none placeholder:text-app-muted focus:border-app-accent select-text"
                    />
                    <p class="mt-1 text-[10px] text-app-muted">
                      Separate patterns with commas or spaces. Glob wildcards are supported
                      (<span class="font-mono text-app-text">*.usd*</span>,
                      <span class="font-mono text-app-text">*.tif*</span>).
                    </p>
                  </div>
                  {#if presetError}
                    <div class="rounded-md border border-red-900/60 bg-red-950/30 px-2.5 py-1.5 text-[11px] text-red-300">
                      {presetError}
                    </div>
                  {/if}
                  <div class="flex items-center justify-end gap-1.5">
                    <button
                      type="button"
                      class="rounded-md border border-app-border px-2.5 py-1 text-xs text-app-muted hover:bg-app-hover hover:text-app-text"
                      onclick={cancelPresetEdit}
                    >
                      Cancel
                    </button>
                    <button
                      type="submit"
                      class="inline-flex items-center gap-1.5 rounded-md bg-app-primary px-2.5 py-1 text-xs font-medium text-white hover:brightness-110"
                    >
                      <IconCheck class="size-3.5" />
                      <span>{editingPresetId ? "Save Preset" : "Create Preset"}</span>
                    </button>
                  </div>
                </form>
              {/if}

              {#if customPresets.length === 0}
                {#if editingPresetId === null}
                  <div
                    class="mt-3 rounded-md border border-dashed border-app-border bg-app-bg/40 px-3 py-4 text-center text-[11px] leading-relaxed text-app-muted"
                  >
                    No custom presets yet. Click <span class="text-app-text">New Preset</span> to bundle your
                    own extensions for one-click LFS tracking.
                  </div>
                {/if}
              {:else}
                <div class="mt-3 space-y-1.5">
                  {#each customPresets as preset (preset.id)}
                    <div
                      class="rounded-md border border-app-border bg-app-bg/50 px-3 py-2"
                      class:opacity-60={editingPresetId !== null && editingPresetId !== preset.id}
                    >
                      <div class="flex items-center justify-between gap-2">
                        <div class="min-w-0">
                          <div class="truncate text-xs font-medium text-app-text" title={preset.label}>
                            {preset.label}
                          </div>
                          <div class="mt-0.5 font-mono text-[10px] leading-relaxed break-words text-app-muted">
                            {preset.patterns.join(", ")}
                          </div>
                        </div>
                        <div class="flex shrink-0 items-center gap-1">
                          <button
                            type="button"
                            class="rounded-md border border-app-border bg-app-panel px-2 py-1 text-[11px] font-medium text-app-text hover:border-app-accent/60 hover:bg-app-hover disabled:cursor-not-allowed disabled:opacity-40"
                            disabled={editingPresetId !== null}
                            title="Edit this preset"
                            onclick={() => startEditPreset(preset)}
                          >
                            <IconPencil class="size-3.5" />
                          </button>
                          <button
                            type="button"
                            class="rounded-md border border-app-border px-2 py-1 text-[11px] text-red-300 hover:bg-app-hover disabled:cursor-not-allowed disabled:opacity-40"
                            disabled={editingPresetId !== null}
                            title="Delete this preset"
                            onclick={() => removePreset(preset.id)}
                          >
                            <IconTrash class="size-3.5" />
                          </button>
                        </div>
                      </div>
                    </div>
                  {/each}
                </div>
                <p class="mt-2 text-[10px] text-app-muted">
                  Custom presets are saved on this computer with your app settings. Built-in presets stay
                  unchanged.
                </p>
              {/if}
            </div>
          </div>
        {:else if activeTab === "notifications"}
          <div class="space-y-4">
            <div>
              <h3 class="text-sm font-semibold text-app-text">Notifications &amp; GitHub</h3>
              <p class="mt-0.5 text-xs text-app-muted">
                Control in-app toast popups, GitHub notification sync, and account connection.
              </p>
            </div>

            <label class="flex cursor-pointer items-start justify-between gap-4 rounded-md border border-app-border bg-app-bg/50 px-3 py-2.5">
              <div>
                <div class="text-xs font-medium text-app-text">Show popup toast alerts</div>
                <div class="mt-0.5 text-[11px] text-app-muted">
                  Show brief bottom-right alerts for Git operations, errors, and incoming GitHub notifications.
                </div>
              </div>
              <input
                type="checkbox"
                checked={settings.showToasts}
                onchange={(e) => update({ showToasts: e.currentTarget.checked })}
                class="mt-1 size-4 accent-app-accent"
              />
            </label>

            <div class="flex items-center justify-between gap-4 rounded-md border border-app-border bg-app-bg/50 px-3 py-2.5">
              <div>
                <div class="text-xs font-medium text-app-text">GitHub notifications refresh interval</div>
                <div class="mt-0.5 text-[11px] text-app-muted">
                  How often GitGummy checks GitHub for new pull requests, reviews, and mentions.
                </div>
              </div>
              <select
                value={settings.notificationPollSeconds}
                onchange={(e) => update({ notificationPollSeconds: Number(e.currentTarget.value) })}
                class="rounded-md border border-app-border bg-app-panel px-2.5 py-1 text-xs text-app-text outline-none focus:border-app-accent"
              >
                <option value={30}>Every 30 seconds</option>
                <option value={60}>Every 1 minute</option>
                <option value={300}>Every 5 minutes</option>
                <option value={0}>Manual only</option>
              </select>
            </div>

            <div class="rounded-md border border-app-border bg-app-bg/50">
              <div class="flex items-center justify-between gap-3 border-b border-app-border px-3 py-2.5">
                <div>
                  <div class="text-xs font-medium text-app-text">GitHub Accounts</div>
                  <div class="text-[11px] text-app-muted">
                    Used for releases, notifications, commit avatars, and embedded terminal <span class="font-mono">GH_TOKEN</span>.
                  </div>
                </div>
                <button
                  type="button"
                  class="inline-flex shrink-0 items-center gap-1.5 rounded-md bg-app-primary px-2.5 py-1 text-xs font-medium text-white hover:brightness-110"
                  onclick={() => {
                    onClose();
                    onOpenGitHubAuth();
                  }}
                >
                  <IconUserPlus class="size-3.5" />
                  <span>{savedAccounts.length > 0 ? "Add Account" : "Sign in"}</span>
                </button>
              </div>

              {#if savedAccounts.length === 0}
                <div class="flex items-center gap-2.5 px-3 py-3 text-xs text-app-muted">
                  <div class="flex size-7 shrink-0 items-center justify-center rounded-full border border-app-border bg-app-panel">
                    <IconGitHub class="size-4" />
                  </div>
                  <span>No GitHub accounts connected yet.</span>
                </div>
              {:else}
                <div class="divide-y divide-app-border/70">
                  {#each savedAccounts as acc (acc.login)}
                    <div class="flex items-center justify-between gap-3 px-3 py-2.5">
                      <div class="flex min-w-0 items-center gap-2.5">
                        {#if acc.avatarUrl}
                          <img src={acc.avatarUrl} alt={acc.login} class="size-7 shrink-0 rounded-full" />
                        {:else}
                          <div class="flex size-7 shrink-0 items-center justify-center rounded-full border border-app-border bg-app-panel text-app-muted">
                            <IconGitHub class="size-4" />
                          </div>
                        {/if}
                        <div class="min-w-0">
                          <div class="flex items-center gap-1.5">
                            <span class="truncate text-xs font-medium text-app-text">
                              {acc.name || `@${acc.login}`}
                            </span>
                            {#if acc.active}
                              <span class="inline-flex items-center gap-0.5 rounded-md bg-app-accent/15 px-1.5 py-0.5 text-[10px] font-medium text-app-accent">
                                <IconCheck class="size-2.5" />
                                Active
                              </span>
                            {/if}
                          </div>
                          <div class="truncate font-mono text-[11px] text-app-muted">@{acc.login}</div>
                        </div>
                      </div>
                      <div class="flex shrink-0 items-center gap-1.5">
                        {#if !acc.active}
                          <button
                            type="button"
                            class="rounded-md border border-app-border bg-app-panel px-2.5 py-1 text-xs font-medium text-app-text hover:border-app-accent/60 hover:bg-app-hover"
                            onclick={() => onSwitchGitHubAccount(acc.login)}
                          >
                            Switch
                          </button>
                        {/if}
                        <button
                          type="button"
                          class="rounded-md border border-app-border px-2 py-1 text-xs text-red-300 hover:bg-app-hover"
                          onclick={() => (acc.active ? onSignOutGitHub() : onRemoveGitHubAccount(acc.login))}
                        >
                          {acc.active && savedAccounts.length === 1 ? "Sign out" : "Remove"}
                        </button>
                      </div>
                    </div>
                  {/each}
                </div>
                {#if savedAccounts.length > 1}
                  <div class="flex justify-end border-t border-app-border px-3 py-2">
                    <button
                      type="button"
                      class="text-[11px] text-app-muted hover:text-red-300"
                      onclick={onSignOutAllGitHub}
                    >
                      Sign out of all accounts
                    </button>
                  </div>
                {/if}
              {/if}
            </div>
          </div>
        {/if}
      </div>
    </div>

    <!-- Footer -->
    <div class="flex h-12 shrink-0 items-center justify-between border-t border-app-border bg-app-bar px-4">
      <button
        type="button"
        class="inline-flex items-center gap-1.5 rounded-md px-2.5 py-1 text-xs text-app-muted hover:bg-app-hover hover:text-app-text"
        onclick={resetAllSettings}
      >
        <IconRotateCcw class="size-3.5" />
        <span>Reset all to defaults</span>
      </button>
      <button
        type="button"
        class="rounded-md bg-app-primary px-4 py-1.5 text-xs font-medium text-white hover:brightness-110"
        onclick={onClose}
      >
        Done
      </button>
    </div>
  </div>
</div>
