<script lang="ts">
  import IconFile from "~icons/lucide/file";
  import IconFileArchive from "~icons/lucide/file-archive";
  import IconFileBraces from "~icons/lucide/file-braces";
  import IconFileCode from "~icons/lucide/file-code";
  import IconFileCog from "~icons/lucide/file-cog";
  import IconFileImage from "~icons/lucide/file-image";
  import IconFileText from "~icons/lucide/file-text";

  let { path, class: extra = "" }: { path: string; class?: string } = $props();

  const CODE = new Set([
    "ts", "tsx", "js", "jsx", "mjs", "cjs", "svelte", "vue", "astro", "go", "py", "rb", "php", "rs",
    "java", "kt", "kts", "swift", "c", "h", "cc", "cpp", "hpp", "cs", "sh", "bash", "zsh", "fish", "ps1",
    "sql", "css", "scss", "sass", "less", "html", "htm", "graphql", "gql", "proto",
  ]);
  const DATA = new Set(["json", "jsonc", "yaml", "yml", "toml", "xml", "csv", "lock"]);
  const TEXT = new Set(["md", "mdx", "txt", "rst", "adoc", "log"]);
  const IMAGE = new Set(["png", "jpg", "jpeg", "gif", "webp", "svg", "ico", "bmp", "avif", "tiff"]);
  const ARCHIVE = new Set(["zip", "tar", "gz", "tgz", "bz2", "xz", "7z", "rar"]);

  const base = $derived(path.slice(path.lastIndexOf("/") + 1).toLowerCase());
  const ext = $derived(base.includes(".") ? base.slice(base.lastIndexOf(".") + 1) : "");
  const kind = $derived.by(() => {
    if (CODE.has(ext)) return "code";
    if (DATA.has(ext)) return "data";
    if (TEXT.has(ext) || ["readme", "license", "changelog"].some((n) => base.startsWith(n))) return "text";
    if (IMAGE.has(ext)) return "image";
    if (ARCHIVE.has(ext)) return "archive";
    if (base.startsWith(".") && base.length > 1) return "config";
    return "file";
  });
</script>

{#if kind === "code"}
  <IconFileCode class="size-4 shrink-0 {extra}" />
{:else if kind === "data"}
  <IconFileBraces class="size-4 shrink-0 {extra}" />
{:else if kind === "text"}
  <IconFileText class="size-4 shrink-0 {extra}" />
{:else if kind === "image"}
  <IconFileImage class="size-4 shrink-0 {extra}" />
{:else if kind === "archive"}
  <IconFileArchive class="size-4 shrink-0 {extra}" />
{:else if kind === "config"}
  <IconFileCog class="size-4 shrink-0 {extra}" />
{:else}
  <IconFile class="size-4 shrink-0 {extra}" />
{/if}
