/**
 * Git LFS tracking presets: named bundles of `.gitattributes` patterns.
 *
 * The built-in packs ship with GitGummy; users can create their own bundles in
 * Settings → Git LFS. Custom presets are stored in AppSettings (localStorage),
 * so this module stays free of runtime imports and can be used by both the
 * settings window and the LFS manager view.
 */
export type LfsPreset = {
  id: string;
  label: string;
  patterns: string[];
};

/** Built-in preset packs. Their ids are stable and never persisted as custom. */
export const BUILTIN_LFS_PRESETS: LfsPreset[] = [
  {
    id: "3d",
    label: "3D Assets",
    patterns: ["*.blend", "*.fbx", "*.glb", "*.obj", "*.usd*", "*.ma", "*.mb", "*.max", "*.c4d"],
  },
  {
    id: "design",
    label: "Design & Textures",
    patterns: ["*.psd", "*.psb", "*.ai", "*.tga", "*.exr", "*.hdr", "*.tif*"],
  },
  {
    id: "engines",
    label: "Game Engines",
    patterns: ["*.uasset", "*.umap", "*.unity", "*.pak"],
  },
  {
    id: "media",
    label: "Audio & Video",
    patterns: ["*.wav", "*.aiff", "*.mp4", "*.mov"],
  },
];

export const MAX_CUSTOM_PRESETS = 50;
export const MAX_PRESET_PATTERNS = 100;
export const MAX_PRESET_LABEL_LENGTH = 60;
export const MAX_PATTERN_LENGTH = 200;

/** Splits a comma/space/newline separated pattern string into unique patterns. */
export function parsePresetPatterns(raw: string): string[] {
  const patterns: string[] = [];
  const seen = new Set<string>();
  for (const token of raw.split(/[\s,]+/)) {
    const pattern = token.trim().replace(/^["']|["']$/g, "");
    if (!pattern || seen.has(pattern)) continue;
    seen.add(pattern);
    patterns.push(pattern);
    if (patterns.length >= MAX_PRESET_PATTERNS) break;
  }
  return patterns;
}

/**
 * A usable LFS glob: non-empty, no leading "-" (git would read it as a flag) and
 * no whitespace or control characters (the bytes are written to .gitattributes).
 */
export function isValidPresetPattern(pattern: string): boolean {
  return (
    pattern.length > 0 &&
    pattern.length <= MAX_PATTERN_LENGTH &&
    !pattern.startsWith("-") &&
    !/[\x00-\x20\x7f]/.test(pattern)
  );
}

export function createPresetId(): string {
  const random = Math.random().toString(36).slice(2, 8);
  return `custom-${Date.now().toString(36)}-${random}`;
}

/**
 * Validates settings loaded from disk: drops malformed entries, dedupes ids,
 * clamps lengths and guarantees unique patterns so the LFS view can render
 * keyed lists safely.
 */
export function normalizeCustomPresets(value: unknown): LfsPreset[] {
  if (!Array.isArray(value)) return [];
  const presets: LfsPreset[] = [];
  const seenIds = new Set<string>(BUILTIN_LFS_PRESETS.map((preset) => preset.id));
  for (const entry of value) {
    if (!entry || typeof entry !== "object") continue;
    const record = entry as Partial<LfsPreset>;
    const label = typeof record.label === "string" ? record.label.trim().slice(0, MAX_PRESET_LABEL_LENGTH) : "";
    const rawPatterns = Array.isArray(record.patterns) ? record.patterns : [];
    const patterns: string[] = [];
    const seenPatterns = new Set<string>();
    for (const rawPattern of rawPatterns) {
      if (typeof rawPattern !== "string") continue;
      const pattern = rawPattern.trim();
      if (!isValidPresetPattern(pattern) || seenPatterns.has(pattern)) continue;
      seenPatterns.add(pattern);
      patterns.push(pattern);
      if (patterns.length >= MAX_PRESET_PATTERNS) break;
    }
    if (!label || patterns.length === 0) continue;

    let id = typeof record.id === "string" ? record.id.trim() : "";
    if (!id || seenIds.has(id)) id = createPresetId();
    seenIds.add(id);
    presets.push({ id, label, patterns });
    if (presets.length >= MAX_CUSTOM_PRESETS) break;
  }
  return presets;
}
