<script lang="ts">
  import { onMount } from "svelte";
  import { fade } from "svelte/transition";
  import lottie from "lottie-web/build/player/lottie_light";
  import splash from "../../assets/images/gitgummy-splash.json";

  const HOLD_MS = 350;
  const REDUCED_MOTION_MS = 900;
  const reduced = matchMedia("(prefers-reduced-motion: reduce)").matches;

  let stage = $state<HTMLDivElement>()!;
  let visible = $state(true);
  const dismiss = () => (visible = false);

  onMount(() => {
    let timer: ReturnType<typeof setTimeout> | undefined;

    const anim = lottie.loadAnimation({
      container: stage,
      renderer: "svg",
      loop: false,
      autoplay: !reduced,
      // lottie-web mutates its input, so hand it a copy.
      animationData: structuredClone(splash),
    });

    if (reduced) {
      anim.goToAndStop(splash.op - 1, true);
      timer = setTimeout(dismiss, REDUCED_MOTION_MS);
    } else {
      anim.addEventListener("complete", () => {
        timer = setTimeout(dismiss, HOLD_MS);
      });
    }

    return () => {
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
