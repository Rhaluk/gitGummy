<script lang="ts" module>
  const LABELS: Record<string, string> = {
    M: "Modified",
    A: "Added",
    D: "Deleted",
    R: "Renamed",
    C: "Copied",
    U: "Untracked",
    "?": "Untracked",
    T: "Type changed",
    "!": "Conflict",
  };

  const TONES: Record<string, string> = {
    M: "border-amber-400/25 bg-amber-400/10 text-amber-400",
    A: "border-emerald-400/25 bg-emerald-400/10 text-emerald-400",
    D: "border-red-400/25 bg-red-400/10 text-red-400",
    R: "border-sky-400/25 bg-sky-400/10 text-sky-400",
    C: "border-sky-400/25 bg-sky-400/10 text-sky-400",
    U: "border-emerald-400/25 bg-emerald-400/10 text-emerald-400",
    "?": "border-emerald-400/25 bg-emerald-400/10 text-emerald-400",
    "!": "border-amber-400/25 bg-amber-400/10 text-amber-400",
  };

  const ICON_TONES: Record<string, string> = {
    M: "text-amber-400",
    A: "text-emerald-400",
    D: "text-red-400",
    R: "text-sky-400",
    C: "text-sky-400",
    U: "text-emerald-400",
    "?": "text-emerald-400",
    "!": "text-amber-400",
  };

  export function statusLabel(status: string): string {
    return LABELS[status] ?? "Changed";
  }

  export function statusToneClass(status: string): string {
    return TONES[status] ?? "border-app-border bg-app-bg text-app-muted";
  }

  export function statusIconClass(status: string): string {
    return ICON_TONES[status] ?? "text-app-muted";
  }

  export function statusGlyph(status: string): string {
    if (status === "?" || status === "U") return "U";
    return status.slice(0, 1) || "?";
  }
</script>

<script lang="ts">
  let { status, class: extra = "" }: { status: string; class?: string } = $props();
</script>

<span
  class="inline-flex h-[18px] w-[18px] shrink-0 items-center justify-center rounded-[5px] border font-mono text-[10px] leading-none font-semibold {status === 'U' ||
  status === '?'
    ? 'border-dashed'
    : ''} {statusToneClass(status)} {extra}"
  title={statusLabel(status)}
  aria-label={statusLabel(status)}
>
  {statusGlyph(status)}
</span>
