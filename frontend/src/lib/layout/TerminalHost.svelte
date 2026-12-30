<script lang="ts">
  import { theme } from "../theme.svelte";
  import { onMount } from "svelte";
  import { Terminal } from "@xterm/xterm";
  import { FitAddon } from "@xterm/addon-fit";
  import "@xterm/xterm/css/xterm.css";
  import { Events } from "@wailsio/runtime";
  import { TerminalService } from "../../../bindings/gitgummy";

  // One shell session. It lives as long as this component: hiding it (another
  // tab is active) keeps the shell, its running command and its scrollback.
  let {
    id,
    dir,
    visible,
    fontSize = 12,
  }: {
    id: string;
    dir: string;
    visible: boolean;
    fontSize?: number;
  } = $props();

  // xterm paints a canvas, so it cannot use CSS variables. The light theme also
  // needs its own ANSI colours: the defaults are unreadable on white.
  const TERMINAL_THEMES = {
    dark: { background: "#000000", foreground: "#f0f6fc", cursor: "#5fed83", selectionBackground: "#23863655" },
    light: {
      background: "#ffffff", foreground: "#1f2328", cursor: "#08872b", cursorAccent: "#ffffff", selectionBackground: "#08872b33",
      black: "#1f2328", red: "#cf222e", green: "#116329", yellow: "#7d4e00", blue: "#0969da", magenta: "#8250df", cyan: "#1b7c83", white: "#6e7781",
      brightBlack: "#57606a", brightRed: "#a40e26", brightGreen: "#1a7f37", brightYellow: "#633c01", brightBlue: "#218bff", brightMagenta: "#a475f9", brightCyan: "#3192aa", brightWhite: "#8c959f",
    },
  };

  let host: HTMLDivElement;
  let term: Terminal | undefined;
  let fit: FitAddon | undefined;

  onMount(() => {
    const t = new Terminal({
      fontFamily: 'ui-monospace, "SF Mono", SFMono-Regular, Menlo, Monaco, monospace',
      fontSize,
      lineHeight: 1.2,
      cursorBlink: true,
      scrollback: 5000,
      theme: TERMINAL_THEMES[theme.resolved],
    });
    const f = new FitAddon();
    t.loadAddon(f);
    t.open(host);
    term = t;
    fit = f;
    if (visible) f.fit();

    let exited = false;
    const start = () =>
      TerminalService.Start(id, dir, t.cols, t.rows)
        .then(() => {
          exited = false;
          if (visible) t.focus();
        })
        .catch((e) => t.writeln(`\x1b[31m${e}\x1b[0m`));

    const offOutput = Events.On("terminal:output", (ev: { data: { id: string; data: string } }) => {
      if (ev.data.id !== id) return;
      const bin = atob(ev.data.data);
      t.write(Uint8Array.from(bin, (c) => c.charCodeAt(0)));
    });
    const offExit = Events.On("terminal:exit", (ev: { data: string }) => {
      if (ev.data !== id) return;
      exited = true;
      t.writeln("\r\n\x1b[2m[process exited, press any key to restart]\x1b[0m");
    });

    const input = t.onData((d) => {
      if (exited) void start();
      else void TerminalService.Write(id, d).catch(() => {});
    });
    const resize = t.onResize(({ cols, rows }) => void TerminalService.Resize(id, cols, rows));
    // A hidden terminal has no size; fitting it then would shrink the pty.
    const observer = new ResizeObserver(() => {
      if (host.offsetParent !== null) f.fit();
    });
    observer.observe(host);

    void start();

    return () => {
      offOutput();
      offExit();
      input.dispose();
      resize.dispose();
      observer.disconnect();
      void TerminalService.Stop(id);
      t.dispose();
      term = undefined;
    };
  });

  // Apply live font size changes to open terminals.
  $effect(() => {
    const size = fontSize;
    if (!term) return;
    term.options.fontSize = size;
    if (visible) {
      requestAnimationFrame(() => fit?.fit());
    }
  });

  $effect(() => {
    const colors = TERMINAL_THEMES[theme.resolved];
    if (term) term.options.theme = colors;
  });

  // Re-fit and focus when this tab's terminal is shown again.
  $effect(() => {
    if (!visible) return;
    requestAnimationFrame(() => {
      fit?.fit();
      term?.focus();
    });
  });
</script>

<div class="h-full min-h-0 px-2 py-1 {visible ? '' : 'hidden'}" bind:this={host}></div>
