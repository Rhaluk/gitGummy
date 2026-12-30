<script lang="ts">
  import { onMount } from "svelte";
  import { fade } from "svelte/transition";
  import lottie from "lottie-web/build/player/lottie_light";
  import splash from "../../assets/images/gitgummy-splash.json";
  import { theme } from "../theme.svelte";

  const HOLD_MS = 350;
  const REDUCED_MOTION_MS = 900;
  const reduced = matchMedia("(prefers-reduced-motion: reduce)").matches;

  /**
   * A copy to hand to lottie-web, which mutates its input. "Git" is drawn in
   * near-white, so light themes repaint those letters dark.
   */
  function splashForTheme() {
    const data = structuredClone(splash);
    if (theme.current.mode === "dark") return data;
    const repaint = (node: unknown) => {
      if (!node || typeof node !== "object") return;
      const shape = node as { ty?: unknown; c?: { k: number[] } };
      if ((shape.ty === "fl" || shape.ty === "st") && shape.c) shape.c.k = [0.122, 0.137, 0.157, 1];
      Object.values(node).forEach(repaint);
    };
    for (const layer of data.layers) {
      if (["w-G1", "w-i", "w-t"].includes(layer.nm)) repaint(layer.shapes);
    }
    return data;
  }

  let stage = $state<HTMLDivElement>()!;
  let visible = $state(true);
  const dismiss = () => (visible = false);

  onMount(() => {
    let timer: ReturnType<typeof setTimeout> | undefined;
    let started = false;

    const anim = lottie.loadAnimation({
      container: stage,
      renderer: "svg",
      loop: false,
      autoplay: false,
      animationData: splashForTheme(),
    });

    const startPlayback = () => {
      if (started) return;
      started = true;
      anim.play();
    };

    if (reduced) {
      anim.goToAndStop(splash.op - 1, true);
      timer = setTimeout(dismiss, REDUCED_MOTION_MS);
    } else {
      anim.goToAndStop(0, true);
      anim.addEventListener("complete", () => {
        timer = setTimeout(dismiss, HOLD_MS);
      });
      if ((window as unknown as { __gitgummyWindowShown?: boolean }).__gitgummyWindowShown) {
        startPlayback();
      } else {
        window.addEventListener("gitgummy:window-shown", startPlayback, { once: true });
      }
    }

    return () => {
      window.removeEventListener("gitgummy:window-shown", startPlayback);
      clearTimeout(timer);
      anim.destroy();
    };
  });
</script>

<svelte:window onkeydown={visible ? dismiss : undefined} />

{#if visible}
  <!-- Click or press any key to skip. -->
  <div class="splash drag" role="presentation" onclick={dismiss} out:fade={{ duration: 260 }}>
    <div class="stage" role="img" aria-label="GitGummy" bind:this={stage}></div>
  </div>
{/if}

<style>
  .splash {
    position: fixed;
    inset: 0;
    z-index: 100;
    display: grid;
    place-items: center;
    overflow: hidden;
    background: var(--color-app-bg);
  }

  .stage {
    height: min(62vh, 560px);
    aspect-ratio: 1024 / 1240;
  }

  /* The bear drops in from above the stage, so its canvas must not clip. */
  .stage :global(svg) {
    overflow: visible;
  }

  /* lottie-web also clips the root group to the canvas. */
  .stage :global(svg > g) {
    clip-path: none;
  }
</style>
