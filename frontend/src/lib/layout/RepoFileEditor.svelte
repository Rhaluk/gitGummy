<script lang="ts">
  import { tick, untrack } from "svelte";
  import { GitService } from "../../../bindings/gitgummy";
  import type { PathSuggestion } from "../../../bindings/gitgummy/internal/git/models";
  import { tooltip } from "../tooltip";
  import {
    DEFAULT_SHORTCUTS,
    formatShortcut,
    matchesShortcut,
    type ShortcutBinding,
    type ShortcutId,
  } from "../settings";
  import IconFolder from "~icons/lucide/folder";
  import IconFile from "~icons/lucide/file";
  import IconTag from "~icons/lucide/file-code";
  import IconSave from "~icons/lucide/save";
  import IconRotateCcw from "~icons/lucide/rotate-ccw";
  import IconRefresh from "~icons/lucide/refresh-cw";
  import IconCheck from "~icons/lucide/check";
  import IconPanelClose from "~icons/lucide/panel-bottom-close";
  import IconPanelOpen from "~icons/lucide/panel-bottom-open";
  import IconChevronDown from "~icons/lucide/chevron-down";
  import IconHardDrive from "~icons/lucide/hard-drive";
  import IconAlertTriangle from "~icons/lucide/alert-triangle";

  let {
    repoPath,
    fileName,
    isMac = true,
    active = true,
    revision = 0,
    shortcuts = DEFAULT_SHORTCUTS,
    showInlineGhost = true,
    defaultPanelOpen = true,
    onDirtyChange,
    onSaved,
    onManageLfs,
  }: {
    repoPath: string;
    fileName: string;
    isMac?: boolean;
    active?: boolean;
    revision?: number;
    shortcuts?: Record<ShortcutId, ShortcutBinding>;
    showInlineGhost?: boolean;
    defaultPanelOpen?: boolean;
    onDirtyChange?: (dirty: boolean) => void;
    onSaved?: () => void;
    onManageLfs?: () => void;
  } = $props();

  const saveShortcut = $derived(formatShortcut(shortcuts.editorSave, isMac));
  const toggleShortcut = $derived(formatShortcut(shortcuts.editorToggleSuggestions, isMac));
  const jumpBarShortcut = $derived(formatShortcut(shortcuts.editorFocusSuggestions, isMac));

  type CycleState = {
    replaceStart: number;
    replaceEnd: number;
    rawQuery: string;
    items: PathSuggestion[];
    index: number;
    barFocused: boolean;
  };

  const PANEL_HEIGHT_KEY = "gitgummy.suggestionsHeight";
  const PANEL_OPEN_KEY = "gitgummy.suggestionsOpen";
  const MIN_PANEL_H = 64;
  const MAX_PANEL_H = 420;

  const GITATTRIBUTES_ATTRS: { attr: string; lower: string; hint: string }[] = [
    { attr: "text=auto", lower: "text=auto", hint: "auto normalize text" },
    { attr: "text=auto eol=lf", lower: "text=auto eol=lf", hint: "LF line endings" },
    { attr: "binary", lower: "binary", hint: "no diff or line-ending conversion" },
    { attr: "filter=lfs diff=lfs merge=lfs -text", lower: "filter=lfs diff=lfs merge=lfs -text", hint: "Git LFS" },
    { attr: "text eol=lf", lower: "text eol=lf", hint: "force LF" },
    { attr: "text eol=crlf", lower: "text eol=crlf", hint: "force CRLF" },
    { attr: "-text", lower: "-text", hint: "disable text conversion" },
    { attr: "linguist-generated", lower: "linguist-generated", hint: "mark generated in diffs/stats" },
    { attr: "linguist-vendored", lower: "linguist-vendored", hint: "mark vendored dependency" },
    { attr: "export-ignore", lower: "export-ignore", hint: "omit from git archive" },
    { attr: "-diff", lower: "-diff", hint: "treat as binary in git diff" },
    { attr: "merge=union", lower: "merge=union", hint: "keep lines from both sides" },
  ];

  const savedH = Number(localStorage.getItem(PANEL_HEIGHT_KEY));
  let panelHeight = $state(
    Number.isFinite(savedH) && savedH >= MIN_PANEL_H && savedH <= MAX_PANEL_H ? savedH : 150,
  );
  const savedOpen = localStorage.getItem(PANEL_OPEN_KEY);
  let panelOpen = $state(savedOpen !== null ? savedOpen !== "false" : untrack(() => defaultPanelOpen));

  let content = $state("");
  let savedContent = $state("");
  let fileExists = $state(false);
  let totalIndexedPaths = $state(0);
  let remoteSuggestions = $state.raw<PathSuggestion[]>([]);
  let loading = $state(true);
  let saving = $state(false);
  let saveFlash = $state(false);
  let error = $state("");
  // Set when the file changed on disk while the buffer holds unsaved edits.
  // The buffer is never silently replaced in that case.
  let externalChange = $state(false);

  let rootEl: HTMLDivElement | undefined = $state();
  let textareaEl: HTMLTextAreaElement | undefined = $state();
  let gutterEl: HTMLDivElement | undefined = $state();
  let pillsEl: HTMLDivElement | undefined = $state();
  let cursorPos = $state(0);
  let cycle = $state<CycleState | null>(null);
  let querySeq = 0;
  let pendingQuery: Promise<PathSuggestion[]> | null = null;

  const isAttributesFile = $derived(fileName.endsWith(".gitattributes"));
  const dirty = $derived(content !== savedContent);
  const barFocused = $derived(cycle?.barFocused ?? false);

  $effect(() => {
    onDirtyChange?.(dirty);
  });

  function togglePanel(force?: boolean) {
    const next = force ?? !panelOpen;
    panelOpen = next;
    localStorage.setItem(PANEL_OPEN_KEY, String(next));
    if (!next && cycle?.barFocused) {
      cycle = { ...cycle, barFocused: false };
    }
    textareaEl?.focus();
  }

  async function loadAll() {
    loading = true;
    error = "";
    externalChange = false;
    cycle = null;
    remoteSuggestions = [];
    try {
      const [text, filesMeta, count] = await Promise.all([
        GitService.ReadRepoConfigFile(repoPath, fileName),
        GitService.GetRepoConfigFiles(repoPath),
        GitService.GetRepoPathCount(repoPath),
      ]);
      content = text ?? "";
      savedContent = content;
      fileExists = filesMeta?.find((f) => f.name === fileName)?.exists ?? content.length > 0;
      totalIndexedPaths = count ?? 0;
      cursorPos = content.length;
    } catch (err) {
      error = err instanceof Error ? err.message : String(err);
    } finally {
      loading = false;
    }
  }

  /**
   * Re-read the file from disk. Called when this (always-mounted) tab becomes
   * visible again or when another view reports that .gitattributes changed
   * (e.g. Git LFS added a tracked pattern). Unsaved edits are never discarded
   * silently: a conflicting external change raises a warning banner instead.
   */
  async function syncFromDisk(force = false): Promise<void> {
    if (loading || saving) return;
    try {
      const text = (await GitService.ReadRepoConfigFile(repoPath, fileName)) ?? "";
      if (!force) {
        if (text === savedContent) {
          externalChange = false;
          return;
        }
        if (dirty) {
          externalChange = true;
          return;
        }
      }
      content = text;
      savedContent = text;
      fileExists = true;
      externalChange = false;
      cycle = null;
      cursorPos = Math.min(cursorPos, content.length);
    } catch {
      // Keep the current buffer on transient read errors.
    }
  }

  function reloadFromDisk() {
    void syncFromDisk(true);
  }

  async function refreshPaths() {
    try {
      totalIndexedPaths = (await GitService.RefreshRepoSuggestions(repoPath)) ?? 0;
      // Re-run current line query if non-empty.
      if (tokenContext.mode === "path" && tokenContext.query.trim()) {
        await fetchSuggestions(tokenContext.query);
      }
    } catch {
      // Keep previous state on transient error.
    }
  }

  $effect(() => {
    void repoPath;
    void fileName;
    void loadAll();
  });

  // Re-read when the tab becomes visible again or when the app reports that
  // .gitattributes changed outside this editor (Git LFS track/untrack/presets).
  let wasActive = false;
  let lastRevision: number | null = null;
  $effect(() => {
    const isActive = active;
    const rev = revision;
    untrack(() => {
      const becameActive = isActive && !wasActive;
      wasActive = isActive;
      const revisionChanged = lastRevision !== null && rev !== lastRevision;
      lastRevision = rev;
      if (!isActive || loading) return;
      if (becameActive || revisionChanged) void syncFromDisk();
    });
  });

  const existingLines = $derived.by(() => {
    const s = new Set<string>();
    for (const raw of content.split("\n")) {
      const t = raw.trim();
      if (!t || t.startsWith("#")) continue;
      s.add(t);
      if (t.startsWith("/")) s.add(t.slice(1));
      if (isAttributesFile) {
        const firstToken = t.split(/\s+/)[0];
        if (firstToken) s.add(firstToken);
      }
    }
    return s;
  });

  /**
   * Evaluate the ENTIRE current line (not just text before cursor!) so wherever the
   * cursor sits on a line, the bottom panel opens that line's directory or glob matches.
   */
  const tokenContext = $derived.by(() => {
    const pos = Math.max(0, Math.min(cursorPos, content.length));
    const lineStart = content.lastIndexOf("\n", pos - 1) + 1;
    const nextNl = content.indexOf("\n", pos);
    const lineEnd = nextNl === -1 ? content.length : nextNl;
    const fullLine = content.slice(lineStart, lineEnd);

    if (fullLine.trimStart().startsWith("#")) {
      return { mode: "comment" as const, query: "", tokenStart: pos, tokenEnd: pos, lineIndex: lineStart };
    }

    if (isAttributesFile) {
      const leadWs = fullLine.length - fullLine.trimStart().length;
      const trimmedLine = fullLine.slice(leadWs);
      if (!trimmedLine) {
        return { mode: "path" as const, query: "", tokenStart: lineStart + leadWs, tokenEnd: lineEnd, lineIndex: lineStart };
      }

      const firstTokenMatch = trimmedLine.match(/^(\S+)(\s+|$)/);
      const firstToken = firstTokenMatch ? firstTokenMatch[1] : trimmedLine;
      const patternStart = lineStart + leadWs;
      const patternEnd = patternStart + firstToken.length;

      // If there are no attributes yet OR the cursor is inside/at the pattern token, inspect the whole pattern token.
      if (!firstTokenMatch?.[2] || pos <= patternEnd) {
        return {
          mode: "path" as const,
          query: firstToken,
          tokenStart: patternStart,
          tokenEnd: patternEnd,
          lineIndex: lineStart,
        };
      }

      // Cursor is in the attributes area after `<pattern> `: extract the whole attribute token around `pos`.
      let aStart = pos;
      while (aStart > patternEnd && !/\s/.test(content[aStart - 1])) aStart--;
      let aEnd = pos;
      while (aEnd < lineEnd && !/\s/.test(content[aEnd])) aEnd++;
      return {
        mode: "attr" as const,
        query: content.slice(aStart, aEnd),
        tokenStart: aStart,
        tokenEnd: aEnd,
        lineIndex: lineStart,
      };
    }

    // .gitignore / .git/info/exclude: inspect the ENTIRE line (preserving optional leading `!` or `/`).
    const m = fullLine.match(/^(\s*!?\/?)(.*?)(\s*)$/);
    const prefix = m ? m[1] : "";
    const wholePattern = m ? m[2] : fullLine.trim();
    const trailing = m ? m[3] : "";
    return {
      mode: "path" as const,
      query: wholePattern,
      tokenStart: lineStart + prefix.length,
      tokenEnd: lineEnd - trailing.length,
      lineIndex: lineStart,
    };
  });

  async function fetchSuggestions(rawQuery: string): Promise<PathSuggestion[]> {
    const trimmed = rawQuery.trim();
    if (!trimmed) {
      remoteSuggestions = [];
      return [];
    }
    const seq = ++querySeq;
    const req = GitService.QueryRepoSuggestions(repoPath, trimmed)
      .then((res) => {
        const list = res ?? [];
        if (seq === querySeq) {
          remoteSuggestions = list;
        }
        return list;
      })
      .catch(() => {
        if (seq === querySeq) remoteSuggestions = [];
        return [];
      })
      .finally(() => {
        if (pendingQuery === req) pendingQuery = null;
      });
    pendingQuery = req;
    return req;
  }

  // Live-fetch suggestions from Go whenever the active line's query changes (while not actively Tab-cycling).
  $effect(() => {
    const mode = tokenContext.mode;
    const q = tokenContext.query.trim();
    const isCycling = cycle !== null;
    if (isCycling) return;

    if (mode !== "path" || !q) {
      querySeq++;
      remoteSuggestions = [];
      return;
    }
    untrack(() => {
      void fetchSuggestions(q);
    });
  });

  const attrSuggestions = $derived.by((): PathSuggestion[] => {
    if (tokenContext.mode !== "attr") return [];
    const q = tokenContext.query.trim().toLowerCase();
    return GITATTRIBUTES_ATTRS.filter((a) => !q || a.lower.includes(q))
      .sort((a, b) => Number(b.lower.startsWith(q)) - Number(a.lower.startsWith(q)))
      .map((a) => ({
        label: a.attr,
        insertText: a.attr,
        kind: "attr",
        untracked: false,
        ignored: false,
        hint: a.hint,
      }));
  });

  const computedSuggestions = $derived.by((): PathSuggestion[] => {
    if (tokenContext.mode === "comment") return [];
    if (tokenContext.mode === "attr") return attrSuggestions;
    if (!tokenContext.query.trim()) return [];
    // Keep items not already on OTHER lines prioritized ahead of exact duplicates.
    const curTrimmed = tokenContext.query.trim();
    return [...remoteSuggestions].sort((a, b) => {
      const aDup = a.insertText !== curTrimmed && existingLines.has(a.insertText);
      const bDup = b.insertText !== curTrimmed && existingLines.has(b.insertText);
      return Number(aDup) - Number(bDup);
    });
  });

  const displayedSuggestions = $derived(cycle ? cycle.items : computedSuggestions);
  const activeSuggestionIndex = $derived(cycle ? cycle.index : displayedSuggestions.length > 0 ? 0 : -1);

  const inlineGhost = $derived.by(() => {
    if (cycle || !tokenContext.query.trim()) return "";
    const top = displayedSuggestions[0];
    if (!top) return "";
    const q = tokenContext.query;
    if (top.insertText === q) return "";
    if (top.insertText.toLowerCase().startsWith(q.toLowerCase()) && top.insertText.length > q.length) {
      return top.insertText.slice(q.length);
    }
    return ` → ${top.insertText}`;
  });

  function syncCursor() {
    if (!textareaEl) return;
    const pos = textareaEl.selectionStart ?? 0;
    cursorPos = pos;
    if (cycle && (pos !== cycle.replaceEnd || textareaEl.selectionEnd !== cycle.replaceEnd)) {
      cycle = null;
    }
  }

  function onInput(e: Event) {
    const el = e.currentTarget as HTMLTextAreaElement;
    content = el.value;
    cursorPos = el.selectionStart ?? 0;
    cycle = null;
  }

  async function scrollActivePillIntoView(index: number) {
    await tick();
    pillsEl
      ?.querySelector<HTMLElement>(`[data-pill-idx="${index}"]`)
      ?.scrollIntoView({ inline: "nearest", block: "nearest" });
  }

  async function applyReplacement(start: number, end: number, replacement: string, newCycle: CycleState | null) {
    const nextContent = content.slice(0, start) + replacement + content.slice(end);
    const nextCursor = start + replacement.length;
    content = nextContent;
    cursorPos = nextCursor;
    cycle = newCycle;
    if (textareaEl) {
      textareaEl.value = nextContent;
      textareaEl.focus();
      textareaEl.setSelectionRange(nextCursor, nextCursor);
    }
    await tick();
    if (textareaEl) {
      textareaEl.setSelectionRange(nextCursor, nextCursor);
    }
    if (newCycle) {
      void scrollActivePillIntoView(newCycle.index);
    }
  }

  type PillRowItem = { idx: number; midX: number };
  type PillRow = { y: number; items: PillRowItem[] };

  function measurePillGrid(currentIdx: number): { rows: PillRow[]; curRowIdx: number; curMidX: number } | null {
    const len = cycle?.items.length ?? 0;
    if (len === 0 || !pillsEl) return null;
    const els = [...pillsEl.querySelectorAll<HTMLElement>("[data-pill-idx]")];
    const curEl = els[currentIdx];
    if (!curEl) return null;

    const rows: PillRow[] = [];
    let curMidX = curEl.offsetLeft + curEl.offsetWidth / 2;

    for (let i = 0; i < els.length; i++) {
      const el = els[i];
      const midY = el.offsetTop + el.offsetHeight / 2;
      const midX = el.offsetLeft + el.offsetWidth / 2;
      if (i === currentIdx) curMidX = midX;
      let row = rows.find((rw) => Math.abs(rw.y - midY) < 12);
      if (!row) {
        row = { y: midY, items: [] };
        rows.push(row);
      }
      row.items.push({ idx: i, midX });
    }
    rows.sort((a, b) => a.y - b.y);
    for (const rw of rows) rw.items.sort((a, b) => a.midX - b.midX);

    let curRowIdx = rows.findIndex((rw) => rw.items.some((it) => it.idx === currentIdx));
    if (curRowIdx === -1) curRowIdx = 0;
    return { rows, curRowIdx, curMidX };
  }

  function closestInRow(row: PillRow, targetMidX: number): number {
    let best = row.items[0].idx;
    let bestDist = Infinity;
    for (const candidate of row.items) {
      const dist = Math.abs(candidate.midX - targetMidX);
      if (dist < bestDist) {
        bestDist = dist;
        best = candidate.idx;
      }
    }
    return best;
  }

  function findVerticalPillIndex(currentIdx: number, dir: -1 | 1): number {
    const len = cycle?.items.length ?? 0;
    if (len <= 1) return currentIdx;
    const grid = measurePillGrid(currentIdx);
    if (!grid || grid.rows.length <= 1) {
      return (currentIdx + dir + len) % len;
    }
    const targetRow = grid.rows[(grid.curRowIdx + dir + grid.rows.length) % grid.rows.length];
    return closestInRow(targetRow, grid.curMidX);
  }

  function findRowBoundaryIndex(currentIdx: number, edge: "start" | "end"): number {
    const len = cycle?.items.length ?? 0;
    if (len <= 1) return currentIdx;
    const grid = measurePillGrid(currentIdx);
    if (!grid) return edge === "start" ? 0 : len - 1;
    const items = grid.rows[grid.curRowIdx].items;
    return edge === "start" ? items[0].idx : items[items.length - 1].idx;
  }

  function findColumnBoundaryIndex(currentIdx: number, edge: "top" | "bottom"): number {
    const len = cycle?.items.length ?? 0;
    if (len <= 1) return currentIdx;
    const grid = measurePillGrid(currentIdx);
    if (!grid || grid.rows.length <= 1) {
      return edge === "top" ? 0 : len - 1;
    }
    const targetRow = edge === "top" ? grid.rows[0] : grid.rows[grid.rows.length - 1];
    return closestInRow(targetRow, grid.curMidX);
  }

  // Move only the highlight selection in the bottom bar without mutating editor text until Enter (or /) is pressed.
  function moveInBar(nextIdx: number) {
    if (!cycle || cycle.items.length === 0) return;
    if (!panelOpen) togglePanel(true);
    const len = cycle.items.length;
    const bounded = ((nextIdx % len) + len) % len;
    cycle = {
      ...cycle,
      index: bounded,
      barFocused: true,
    };
    void scrollActivePillIntoView(bounded);
  }

  function completionSuffix(item: PathSuggestion): string {
    if (isAttributesFile && item.kind !== "attr" && !item.insertText.includes(" ")) {
      return " ";
    }
    return "\n";
  }

  async function confirmBarSelection(item: PathSuggestion, start: number, end: number) {
    const suffix = completionSuffix(item);
    await applyReplacement(start, end, item.insertText + suffix, null);
  }

  async function ensureSuggestionsLoaded(): Promise<PathSuggestion[]> {
    if (tokenContext.mode === "attr") return attrSuggestions;
    if (tokenContext.mode === "comment" || !tokenContext.query.trim()) return [];
    if (pendingQuery) await pendingQuery;
    if (remoteSuggestions.length === 0) {
      await fetchSuggestions(tokenContext.query);
    }
    return computedSuggestions;
  }

  async function onKeyDown(e: KeyboardEvent) {
    // Focus suggestions bar shortcut (customizable in Settings, default ⌥↓ / Alt+↓)
    if (
      matchesShortcut(e, shortcuts.editorFocusSuggestions, isMac) ||
      (e.key === "ArrowDown" && e.ctrlKey && !e.metaKey && !e.altKey)
    ) {
      if (tokenContext.mode !== "comment" && (cycle || tokenContext.query.trim())) {
        e.preventDefault();
        if (!panelOpen) togglePanel(true);
        if (cycle) {
          if (!cycle.barFocused) {
            await applyReplacement(cycle.replaceStart, cycle.replaceEnd, cycle.rawQuery, {
              ...cycle,
              replaceEnd: cycle.replaceStart + cycle.rawQuery.length,
              index: 0,
              barFocused: true,
            });
          } else {
            moveInBar(cycle.index + 1);
          }
        } else {
          const start = tokenContext.tokenStart;
          const end = tokenContext.tokenEnd;
          const rawQ = tokenContext.query;
          const list = await ensureSuggestionsLoaded();
          if (list.length > 0) {
            cycle = {
              replaceStart: start,
              replaceEnd: end,
              rawQuery: rawQ,
              items: list,
              index: 0,
              barFocused: true,
            };
            void scrollActivePillIntoView(0);
          }
        }
        return;
      }
    }

    // Active Bottom Suggestions Bar navigation mode (entered via Tab-Tab or ⌥↓):
    if (cycle && cycle.barFocused) {
      if (e.key === "ArrowRight") {
        e.preventDefault();
        moveInBar(e.metaKey ? findRowBoundaryIndex(cycle.index, "end") : cycle.index + 1);
        return;
      }
      if (e.key === "ArrowLeft") {
        e.preventDefault();
        moveInBar(e.metaKey ? findRowBoundaryIndex(cycle.index, "start") : cycle.index - 1);
        return;
      }
      if (e.key === "ArrowDown") {
        e.preventDefault();
        moveInBar(e.metaKey ? findColumnBoundaryIndex(cycle.index, "bottom") : findVerticalPillIndex(cycle.index, 1));
        return;
      }
      if (e.key === "ArrowUp") {
        e.preventDefault();
        moveInBar(e.metaKey ? findColumnBoundaryIndex(cycle.index, "top") : findVerticalPillIndex(cycle.index, -1));
        return;
      }
      if (e.key === "Home") {
        e.preventDefault();
        moveInBar(findRowBoundaryIndex(cycle.index, "start"));
        return;
      }
      if (e.key === "End") {
        e.preventDefault();
        moveInBar(findRowBoundaryIndex(cycle.index, "end"));
        return;
      }
      if (e.key === "Tab") {
        e.preventDefault();
        moveInBar(e.shiftKey ? cycle.index - 1 : cycle.index + 1);
        return;
      }
      // Pressing "/" on a directory suggestion drills straight inside that directory!
      if (e.key === "/") {
        const item = cycle.items[cycle.index];
        if (item && item.kind === "dir") {
          e.preventDefault();
          const dirText = item.insertText.endsWith("/") ? item.insertText : item.insertText + "/";
          await applyReplacement(cycle.replaceStart, cycle.replaceEnd, dirText, null);
          return;
        }
      }
      if (e.key === "Enter") {
        e.preventDefault();
        const item = cycle.items[cycle.index];
        await confirmBarSelection(item, cycle.replaceStart, cycle.replaceEnd);
        return;
      }
      if (e.key === "Escape") {
        e.preventDefault();
        cycle = null;
        return;
      }
    }

    // Normal Editor Mode: Arrow keys & Enter belong 100% to the text editor!
    if (e.key === "Tab") {
      // 2nd Tab ("Tab-Tab"): undo the 1st Tab's inline completion back to rawQuery and move focus into the bottom bar at index 0!
      if (cycle && !cycle.barFocused) {
        e.preventDefault();
        if (!panelOpen) togglePanel(true);
        await applyReplacement(cycle.replaceStart, cycle.replaceEnd, cycle.rawQuery, {
          ...cycle,
          replaceEnd: cycle.replaceStart + cycle.rawQuery.length,
          index: 0,
          barFocused: true,
        });
        return;
      }

      if (tokenContext.mode === "comment" || !tokenContext.query.trim()) {
        return;
      }

      e.preventDefault();
      const start = tokenContext.tokenStart;
      const end = tokenContext.tokenEnd;
      const rawQ = tokenContext.query;
      const list = await ensureSuggestionsLoaded();
      if (list.length === 0) return;

      // 1st Tab completes top match inline, while keeping cycle armed so a 2nd Tab (Tab-Tab)
      // reverts rawQ and enters the bottom suggestions bar without double-accepting!
      const idx = e.shiftKey ? list.length - 1 : list[0].insertText === rawQ && list.length > 1 ? 1 : 0;
      const chosen = list[idx].insertText;
      await applyReplacement(start, end, chosen, {
        replaceStart: start,
        replaceEnd: start + chosen.length,
        rawQuery: rawQ,
        items: list,
        index: idx,
        barFocused: false,
      });
      return;
    }

    if (e.key === "Escape" && cycle) {
      e.preventDefault();
      await applyReplacement(cycle.replaceStart, cycle.replaceEnd, cycle.rawQuery, null);
      return;
    }

    if (cycle && !cycle.barFocused) {
      if (
        e.key === "Enter" ||
        e.key === "ArrowUp" ||
        e.key === "ArrowDown" ||
        e.key === "ArrowLeft" ||
        e.key === "ArrowRight"
      ) {
        cycle = null;
      }
    }
  }

  async function pickSuggestion(item: PathSuggestion) {
    if (cycle) {
      // Clicking a directory while browsing opens/places that directory on the line; clicking a file finishes the line.
      if (item.kind === "dir") {
        await applyReplacement(cycle.replaceStart, cycle.replaceEnd, item.insertText, null);
      } else {
        await confirmBarSelection(item, cycle.replaceStart, cycle.replaceEnd);
      }
      return;
    }
    if (tokenContext.mode !== "comment" && tokenContext.query.trim().length > 0) {
      if (item.kind === "dir" && item.insertText !== tokenContext.query.trim()) {
        // Putting a directory on the line immediately opens its children in the bottom panel!
        await applyReplacement(tokenContext.tokenStart, tokenContext.tokenEnd, item.insertText, null);
      } else {
        await confirmBarSelection(item, tokenContext.tokenStart, tokenContext.tokenEnd);
      }
      return;
    }
    const needsLeadingNl = content.length > 0 && !content.endsWith("\n");
    const prefix = needsLeadingNl ? "\n" : "";
    const suffix = completionSuffix(item);
    await applyReplacement(content.length, content.length, prefix + item.insertText + suffix, null);
  }

  function startResize(e: PointerEvent) {
    e.preventDefault();
    const startY = e.clientY;
    const startH = panelHeight;
    const maxAllowed = rootEl ? Math.min(MAX_PANEL_H, Math.max(MIN_PANEL_H, rootEl.clientHeight - 140)) : MAX_PANEL_H;

    const move = (m: PointerEvent) => {
      panelHeight = Math.round(Math.min(Math.max(startH + (startY - m.clientY), MIN_PANEL_H), maxAllowed));
    };
    const up = () => {
      window.removeEventListener("pointermove", move);
      window.removeEventListener("pointerup", up);
      localStorage.setItem(PANEL_HEIGHT_KEY, String(panelHeight));
    };
    window.addEventListener("pointermove", move);
    window.addEventListener("pointerup", up);
  }

  async function save() {
    if (saving) return;
    // Never overwrite a copy of the file that changed on disk behind our back
    // (e.g. Git LFS added rules): the user must Reload or keep their edits first.
    if (externalChange) {
      error = "File changed on disk — Reload or choose Keep mine before saving.";
      return;
    }
    saving = true;
    error = "";
    try {
      await GitService.WriteRepoConfigFile(repoPath, fileName, content);
      savedContent = content;
      fileExists = true;
      externalChange = false;
      cycle = null;
      saveFlash = true;
      setTimeout(() => (saveFlash = false), 1500);
      onSaved?.();
      void refreshPaths();
    } catch (err) {
      error = err instanceof Error ? err.message : String(err);
    } finally {
      saving = false;
    }
  }

  function revert() {
    // Reverting means "discard my edits". When the file also changed on disk,
    // adopt the on-disk version (instead of keeping a stale buffer that a later
    // Save would write over the external change).
    if (externalChange) {
      externalChange = false;
      void syncFromDisk(true);
      return;
    }
    content = savedContent;
    cycle = null;
    cursorPos = content.length;
  }

  function onRootKeyDown(e: KeyboardEvent) {
    if (matchesShortcut(e, shortcuts.editorSave, isMac)) {
      e.preventDefault();
      e.stopPropagation();
      void save();
      return;
    }
    if (
      matchesShortcut(e, shortcuts.editorToggleSuggestions, isMac) ||
      (e.code === "Space" && e.ctrlKey && !e.metaKey && !e.altKey)
    ) {
      e.preventDefault();
      e.stopPropagation();
      togglePanel();
    }
  }

  const lineCount = $derived(Math.max(1, content.split("\n").length));
  const lineNumbersText = $derived(Array.from({ length: lineCount }, (_, i) => i + 1).join("\n"));
</script>

<!-- svelte-ignore a11y_no_static_element_interactions -->
<div
  bind:this={rootEl}
  onkeydown={onRootKeyDown}
  class="@container flex min-h-0 min-w-0 flex-1 flex-col overflow-hidden bg-app-bg"
>
  <!-- Editor toolbar -->
  <div class="flex h-9 min-w-0 shrink-0 items-center justify-between gap-2 border-b border-app-border bg-app-panel px-3 text-xs">
    <div class="flex min-w-0 flex-1 items-center gap-1.5 overflow-hidden">
      <span class="truncate font-mono font-semibold text-app-text" title={fileName}>{fileName}</span>
      {#if !fileExists && !loading}
        <span
          class="shrink-0 whitespace-nowrap rounded-md bg-amber-500/15 px-1.5 py-0.5 text-[10px] text-amber-300"
          title="New file — created on save"
        >
          New file<span class="hidden @3xl:inline">, created on save</span>
        </span>
      {/if}
      {#if dirty}
        <span class="shrink-0 whitespace-nowrap rounded-md bg-app-accent/20 px-1.5 py-0.5 text-[10px] text-app-accent">
          Unsaved
        </span>
      {:else if saveFlash}
        <span class="inline-flex shrink-0 items-center gap-1 whitespace-nowrap text-[11px] text-emerald-400">
          <IconCheck class="size-3.5" />Saved
        </span>
      {/if}
    </div>

    <div class="flex shrink-0 items-center gap-1.5">
      <button
        type="button"
        class="inline-flex shrink-0 items-center gap-1.5 whitespace-nowrap rounded px-2 py-1 {panelOpen
          ? 'bg-app-hover text-app-text'
          : 'text-app-muted hover:bg-app-hover hover:text-app-text'}"
        use:tooltip={{ label: "Toggle suggestions panel", shortcut: toggleShortcut }}
        onclick={() => togglePanel()}
      >
        {#if panelOpen}
          <IconPanelClose class="size-3.5 shrink-0" />
        {:else}
          <IconPanelOpen class="size-3.5 shrink-0" />
        {/if}
        <span class="hidden @3xl:inline">Suggestions</span>
        <kbd
          class="hidden rounded-md border border-app-border bg-app-bg px-1 font-mono text-[10px] text-app-muted @[560px]:inline"
        >{toggleShortcut}</kbd>
      </button>

      <button
        type="button"
        class="inline-flex shrink-0 items-center gap-1 whitespace-nowrap rounded-md px-2 py-1 text-app-muted hover:bg-app-hover hover:text-app-text"
        use:tooltip={{ label: "Rescan repository files" }}
        onclick={refreshPaths}
      >
        <IconRefresh class="size-3.5 shrink-0" />
        <span class="hidden @3xl:inline">Refresh</span>
      </button>

      {#if fileName === ".gitattributes" && onManageLfs}
        <button
          type="button"
          class="inline-flex shrink-0 items-center gap-1 whitespace-nowrap rounded-md px-2 py-1 text-app-muted hover:bg-app-hover hover:text-app-text"
          use:tooltip={{ label: "Manage Git LFS tracking" }}
          onclick={() => onManageLfs?.()}
        >
          <IconHardDrive class="size-3.5 shrink-0" />
          <span class="hidden @[560px]:inline">Manage Git LFS</span>
        </button>
      {/if}

      {#if dirty}
        <button
          type="button"
          class="inline-flex shrink-0 items-center gap-1 whitespace-nowrap rounded-md border border-app-border px-2 py-1 text-app-muted hover:bg-app-hover hover:text-app-text"
          use:tooltip={{ label: "Discard unsaved edits" }}
          onclick={revert}
        >
          <IconRotateCcw class="size-3.5 shrink-0" />
          <span class="hidden @[380px]:inline">Revert</span>
        </button>
      {/if}

      <button
        type="button"
        disabled={saving || loading || (!dirty && fileExists)}
        class="inline-flex shrink-0 items-center gap-1.5 whitespace-nowrap rounded-md bg-app-primary px-3 py-1 font-medium text-app-on-primary hover:brightness-110 disabled:opacity-40"
        use:tooltip={{ label: "Save file", shortcut: saveShortcut }}
        onclick={save}
      >
        <IconSave class="size-3.5 shrink-0" />
        <span>{saving ? "Saving..." : "Save"}</span>
      </button>
    </div>
  </div>

  {#if error}
    <div class="border-b border-red-900/60 bg-red-950/40 px-3 py-1.5 text-xs text-red-300">{error}</div>
  {/if}

  {#if externalChange}
    <div
      class="flex flex-wrap items-center gap-x-2 gap-y-1 border-b border-amber-900/60 bg-amber-950/40 px-3 py-1.5 text-xs text-amber-200"
      role="status"
    >
      <IconAlertTriangle class="size-3.5 shrink-0" />
      <span class="min-w-0 flex-1">
        This file changed on disk (for example Git LFS added new rules). Reload so saving does not overwrite
        those changes.
      </span>
      <button
        type="button"
        class="shrink-0 rounded-md border border-amber-700/70 px-2 py-0.5 font-medium hover:bg-amber-900/40"
        onclick={reloadFromDisk}
      >
        Reload
      </button>
      <button
        type="button"
        class="shrink-0 rounded-md px-2 py-0.5 text-amber-300/80 hover:bg-amber-900/40 hover:text-amber-200"
        onclick={() => (externalChange = false)}
      >
        Keep mine
      </button>
    </div>
  {/if}

  <!-- Main editor area with synchronized line numbers -->
  <div class="relative flex min-h-0 flex-1 overflow-hidden">
    <div
      bind:this={gutterEl}
      aria-hidden="true"
      class="w-11 shrink-0 overflow-hidden border-r border-app-border/60 bg-app-panel/50 py-3 pr-2.5 text-right font-mono text-xs leading-6 whitespace-pre text-app-muted/60 select-none"
    >{lineNumbersText}</div>

    <textarea
      bind:this={textareaEl}
      value={content}
      disabled={loading}
      spellcheck="false"
      autocomplete="off"
      autocapitalize="off"
      placeholder={isAttributesFile
        ? `# Add path attributes, e.g.:\n* text=auto eol=lf\n*.png binary\n# Type a path or glob (*, **/*.ext); Tab completes, Tab×2 / ${jumpBarShortcut} navigates bar, ${toggleShortcut} toggles panel`
        : `# Add files, folders, or glob patterns (*, *.ext, **/folder/)\n# Tab completes, Tab×2 / ${jumpBarShortcut} navigates bar, ${toggleShortcut} toggles panel`}
      oninput={onInput}
      onkeydown={onKeyDown}
      onclick={syncCursor}
      onkeyup={(e) => {
        if (
          cycle?.barFocused ||
          e.key === "Tab" ||
          e.key === "Shift" ||
          e.key === "Alt" ||
          e.key === "Control" ||
          e.key === "Meta" ||
          e.key === "Escape"
        ) {
          return;
        }
        syncCursor();
      }}
      onscroll={() => {
        if (gutterEl && textareaEl) gutterEl.scrollTop = textareaEl.scrollTop;
      }}
      class="min-h-0 flex-1 resize-none bg-transparent px-3 py-3 font-mono text-xs leading-6 text-app-text outline-none placeholder:text-app-muted/45 select-text"
    ></textarea>

    {#if showInlineGhost && tokenContext.query.trim() && inlineGhost && displayedSuggestions[0]}
      <div
        class="pointer-events-none absolute top-2 right-3 flex max-w-[calc(100%-3.5rem)] items-center gap-1.5 rounded-md border border-app-border bg-app-panel/95 px-2.5 py-1 font-mono text-[11px] text-app-muted shadow-md"
      >
        <span class="min-w-0 truncate">
          <span class="text-app-text">{tokenContext.query}</span><span class="text-app-accent">{inlineGhost}</span>
        </span>
        <kbd class="ml-1 shrink-0 rounded-md border border-app-border bg-app-bg px-1.5 py-0.5 font-sans text-[10px] text-app-muted">
          Tab
        </kbd>
      </div>
    {/if}
  </div>

  <!-- Toggleable & resizable bottom suggestions panel -->
  {#if panelOpen}
    <div
      class="flex shrink-0 flex-col border-t bg-app-panel transition-colors {barFocused
        ? 'border-app-accent'
        : 'border-app-border'}"
      style={displayedSuggestions.length > 0 || cycle ? `height: ${panelHeight}px` : ""}
    >
      <!-- svelte-ignore a11y_no_static_element_interactions -->
      <div
        class="h-1 shrink-0 cursor-row-resize hover:bg-app-accent/60"
        title="Drag to resize suggestions panel"
        onpointerdown={startResize}
      ></div>

      <div
        class="flex h-7 min-w-0 shrink-0 items-center justify-between gap-2 border-b border-app-border/70 px-3 text-[11px] text-app-muted {barFocused
          ? 'bg-app-accent/10'
          : ''}"
      >
        <div class="flex min-w-0 flex-1 items-center gap-2 overflow-hidden">
          <span class="shrink-0 font-semibold tracking-wide uppercase {barFocused ? 'text-app-accent' : 'text-app-text'}">
            {barFocused ? "Suggestions Bar Active" : "Suggestions"}
          </span>
          {#if barFocused && cycle}
            <span class="min-w-0 truncate text-app-text">
              ({cycle.index + 1}/{cycle.items.length})
              <kbd class="rounded-md border border-app-border bg-app-bg px-1 font-mono text-[10px]">← ↑ ↓ →</kbd>
              {#if isMac}
                <kbd class="rounded-md border border-app-border bg-app-bg px-1 font-mono text-[10px]">⌘←/→/↑/↓</kbd>
              {/if}
              / <kbd class="rounded-md border border-app-border bg-app-bg px-1 font-mono text-[10px]">Tab</kbd> move ·
              <kbd class="rounded-md border border-app-border bg-app-bg px-1 font-mono text-[10px]">/</kbd> open dir ·
              <kbd class="rounded-md border border-app-border bg-app-bg px-1 font-mono text-[10px]">Enter</kbd> add ·
              <kbd class="rounded-md border border-app-border bg-app-bg px-1 font-mono text-[10px]">Esc</kbd> editor
            </span>
          {:else if cycle && !barFocused}
            <span class="min-w-0 truncate">
              Completed — press
              <kbd class="rounded-md border border-app-border bg-app-bg px-1 font-mono text-[10px]">Tab</kbd> again to browse bar with arrows, or
              <kbd class="rounded-md border border-app-border bg-app-bg px-1 font-mono text-[10px]">Enter</kbd> to keep
            </span>
          {:else if displayedSuggestions.length > 0}
            <span class="min-w-0 truncate">
              Line: <span class="font-mono text-app-text">{tokenContext.query}</span> —
              <kbd class="rounded-md border border-app-border bg-app-bg px-1 font-mono text-[10px]">Tab</kbd> complete ·
              <kbd class="rounded-md border border-app-border bg-app-bg px-1 font-mono text-[10px]">Tab×2</kbd> /
              <kbd class="rounded-md border border-app-border bg-app-bg px-1 font-mono text-[10px]">{jumpBarShortcut}</kbd> browse bar
            </span>
          {:else}
            <span class="min-w-0 truncate text-app-muted/80">
              Type a path or pattern to see matching files
            </span>
          {/if}
        </div>

        <div class="flex shrink-0 items-center gap-2">
          <span class="whitespace-nowrap text-[10px] text-app-muted">{totalIndexedPaths.toLocaleString()} paths</span>
          <button
            type="button"
            class="rounded-md p-0.5 text-app-muted hover:bg-app-hover hover:text-app-text"
            use:tooltip={{ label: "Hide suggestions panel", shortcut: toggleShortcut, placement: "top" }}
            onclick={() => togglePanel(false)}
          >
            <IconChevronDown class="size-3.5" />
          </button>
        </div>
      </div>

      <div bind:this={pillsEl} class="{displayedSuggestions.length > 0 || tokenContext.query.trim() ? 'flex' : 'hidden'} min-h-0 flex-1 flex-wrap content-start gap-1.5 overflow-y-auto p-2.5">
        {#if displayedSuggestions.length > 0}
          {#each displayedSuggestions as item, idx (item.kind + ":" + item.insertText)}
            {@const active = idx === activeSuggestionIndex}
            <button
              type="button"
              data-pill-idx={idx}
              onpointerdown={(e) => e.preventDefault()}
              onclick={() => void pickSuggestion(item)}
              class="inline-flex max-w-[min(20rem,100%)] items-center gap-1.5 rounded border px-2 py-1 font-mono text-xs transition-colors {active && barFocused
                ? 'border-app-accent bg-app-accent/25 text-app-text ring-1 ring-app-accent/60'
                : active
                  ? 'border-app-accent/70 bg-app-accent/10 text-app-text'
                  : 'border-app-border bg-app-bg text-app-text hover:border-app-muted/60 hover:bg-app-hover'}"
              title={item.hint ? `${item.label} (${item.hint})` : item.label}
            >
              {#if item.kind === "dir"}
                <IconFolder class="size-3.5 shrink-0 text-app-accent" />
              {:else if item.kind === "file"}
                <IconFile class="size-3.5 shrink-0 text-app-muted" />
              {:else}
                <IconTag class="size-3.5 shrink-0 text-amber-400/80" />
              {/if}
              <span class="truncate">{item.label}</span>
              {#if item.untracked}
                <span class="shrink-0 rounded-md bg-amber-500/15 px-1 py-0.2 font-sans text-[10px] text-amber-300">
                  untracked
                </span>
              {:else if item.hint}
                <span class="shrink-0 font-sans text-[10px] text-app-muted">{item.hint}</span>
              {/if}
              {#if active}
                <kbd
                  class="ml-0.5 shrink-0 rounded-md border border-app-accent/50 bg-app-bg px-1 py-0.2 font-sans text-[9px] text-app-accent"
                >
                  {barFocused ? "Enter" : "Tab"}
                </kbd>
              {/if}
            </button>
          {/each}
        {:else if tokenContext.query.trim()}
          <span class="px-1 py-1 text-xs text-app-muted">
            No repository files matching "{tokenContext.query.trim()}"
          </span>
        {/if}
      </div>
    </div>
  {/if}
</div>
