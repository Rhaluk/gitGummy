<script lang="ts">
  import { onMount } from "svelte";
  import { Terminal } from "@xterm/xterm";
  import { FitAddon } from "@xterm/addon-fit";
  import "@xterm/xterm/css/xterm.css";
  import { Events } from "@wailsio/runtime";
  import { TerminalService } from "../../../bindings/gitgummy";
  import IconX from "~icons/lucide/x";
  import IconTerminal from "~icons/lucide/square-terminal";

  let { dir, onClose }: { dir: string; onClose: () => void } = $props();

  let host: HTMLDivElement;
  let height = $state(280);

  onMount(() => {
    const term = new Terminal({
      fontFamily: 'ui-monospace, "SF Mono", SFMono-Regular, Menlo, Monaco, monospace',
      fontSize: 12,
      lineHeight: 1.2,
      cursorBlink: true,
      theme: { background: "#1b1d23", foreground: "#d7dae0" },
    });
    const fit = new FitAddon();
    term.loadAddon(fit);
    term.open(host);
    fit.fit();

    const off = Events.On("terminal:output", (ev: { data: string }) => {
      const bin = atob(ev.data);
      const bytes = Uint8Array.from(bin, (c) => c.charCodeAt(0));
      term.write(bytes);
    });

    const input = term.onData((d) => void TerminalService.Write(d).catch(() => {}));
    const resize = term.onResize(({ cols, rows }) => void TerminalService.Resize(cols, rows));
    const observer = new ResizeObserver(() => fit.fit());
    observer.observe(host);

    TerminalService.Start(dir, term.cols, term.rows)
      .then(() => term.focus())
      .catch((e) => term.writeln(`\x1b[31m${e}\x1b[0m`));

    return () => {
      off();
      input.dispose();
      resize.dispose();
      observer.disconnect();
      void TerminalService.Stop();
      term.dispose();
    };
  });

  function startDrag(e: PointerEvent) {
    const startY = e.clientY;
    const startH = height;
    const move = (m: PointerEvent) => {
      height = Math.min(Math.max(startH + (startY - m.clientY), 120), window.innerHeight - 200);
    };
    const up = () => {
      window.removeEventListener("pointermove", move);
      window.removeEventListener("pointerup", up);
    };
    window.addEventListener("pointermove", move);
    window.addEventListener("pointerup", up);
  }
</script>

<div class="flex shrink-0 flex-col border-t border-app-border bg-app-bg" style="height: {height}px">
  <!-- svelte-ignore a11y_no_static_element_interactions -->
  <div class="h-1 shrink-0 cursor-row-resize hover:bg-app-accent/60" onpointerdown={startDrag}></div>
  <div class="flex h-8 shrink-0 items-center gap-2 border-b border-app-border bg-app-bar px-3 text-xs text-app-muted">
    <IconTerminal class="size-3.5" />
    <span class="flex-1 truncate">Terminal - {dir}</span>
    <button class="rounded p-1 hover:bg-app-hover hover:text-app-text" title="Close terminal" onclick={onClose}>
      <IconX class="size-3.5" />
    </button>
  </div>
  <div class="min-h-0 flex-1 px-2 py-1" bind:this={host}></div>
</div>
