<script lang="ts">
  import { onMount } from "svelte";
  import { Events } from "@wailsio/runtime";
  import { GitHubService } from "../../../bindings/gitgummy";
  import type { AccountStatus, DeviceCodeChallenge } from "../../../bindings/gitgummy/internal/github/models";
  import IconGitHub from "~icons/codicon/github-inverted";
  import IconKey from "~icons/lucide/key-round";
  import IconExternal from "~icons/lucide/external-link";
  import IconCopy from "~icons/lucide/copy";
  import IconCheck from "~icons/lucide/check";
  import IconX from "~icons/lucide/x";

  let {
    status,
    onAuthenticated,
    onClose,
  }: {
    status: AccountStatus | null;
    onAuthenticated: (next: AccountStatus) => void;
    onClose: () => void;
  } = $props();

  let tab = $state<"device" | "token">("device");
  let clientId = $state("");
  let editingClientId = $state(false);
  let token = $state("");
  let busy = $state(false);
  let error = $state("");
  let challenge = $state<DeviceCodeChallenge | null>(null);
  let copied = $state(false);

  $effect(() => {
    if (!clientId && status?.clientId) {
      clientId = status.clientId;
    }
  });

  onMount(() => {
    const off = Events.On("github:auth", (ev: { data: { status: AccountStatus; error: string } }) => {
      busy = false;
      if (ev.data.error) {
        challenge = null;
        error = ev.data.error;
        return;
      }
      if (ev.data.status?.signedIn) {
        challenge = null;
        onAuthenticated(ev.data.status);
      }
    });

    return () => {
      off();
      void GitHubService.CancelDeviceAuth();
    };
  });

  async function startDeviceFlow(e?: SubmitEvent) {
    e?.preventDefault();
    const cid = clientId.trim();
    if (!cid || busy) return;

    busy = true;
    error = "";
    try {
      challenge = await GitHubService.StartDeviceAuth(cid);
      editingClientId = false;
      copied = true;
      setTimeout(() => (copied = false), 2000);
    } catch (err) {
      challenge = null;
      error = err instanceof Error ? err.message : String(err);
    } finally {
      busy = false;
    }
  }

  function cancelPolling() {
    void GitHubService.CancelDeviceAuth();
    challenge = null;
    error = "";
  }

  async function copyUserCode() {
    if (!challenge) return;
    await GitHubService.CopyCode(challenge.userCode);
    copied = true;
    setTimeout(() => (copied = false), 1800);
  }

  async function submitToken(e: SubmitEvent) {
    e.preventDefault();
    const trimmed = token.trim();
    if (!trimmed || busy) return;

    busy = true;
    error = "";
    try {
      const next = await GitHubService.SignInWithToken(trimmed);
      token = "";
      onAuthenticated(next);
    } catch (err) {
      error = err instanceof Error ? err.message : String(err);
    } finally {
      busy = false;
    }
  }

  const needsClientIdInput = $derived(!status?.clientId || editingClientId);
</script>

<svelte:window
  onkeydown={(e) => {
    if (e.key === "Escape") onClose();
  }}
/>

<div class="fixed inset-0 z-50 flex items-center justify-center bg-black/65 p-4">
  <div class="w-full max-w-md rounded-md border border-app-border bg-app-panel shadow-2xl">
    <!-- Header -->
    <div class="flex items-center justify-between border-b border-app-border px-4 py-3">
      <div class="flex items-center gap-2.5">
        <IconGitHub class="size-5 text-app-text" />
        <div>
          <h2 class="text-sm font-semibold text-app-text">Connect GitHub Account</h2>
          <p class="text-[11px] text-app-muted">Sign in to publish releases, upload builds, and manage PRs</p>
        </div>
      </div>
      <button
        type="button"
        class="rounded p-1 text-app-muted hover:bg-app-hover hover:text-app-text"
        title="Close"
        onclick={onClose}
      >
        <IconX class="size-4" />
      </button>
    </div>

    <!-- Mode switcher -->
    <div class="flex border-b border-app-border bg-app-bg/50 text-xs">
      <button
        type="button"
        class="flex flex-1 items-center justify-center gap-1.5 py-2 font-medium {tab === 'device'
          ? 'border-b-2 border-app-accent text-app-text'
          : 'text-app-muted hover:text-app-text'}"
        onclick={() => {
          tab = "device";
          error = "";
        }}
      >
        <IconGitHub class="size-3.5" />
        <span>Authorize in Browser</span>
      </button>
      <button
        type="button"
        class="flex flex-1 items-center justify-center gap-1.5 py-2 font-medium {tab === 'token'
          ? 'border-b-2 border-app-accent text-app-text'
          : 'text-app-muted hover:text-app-text'}"
        onclick={() => {
          cancelPolling();
          tab = "token";
          error = "";
        }}
      >
        <IconKey class="size-3.5" />
        <span>Personal Access Token</span>
      </button>
    </div>

    <div class="space-y-3 p-4">
      {#if error}
        <div class="rounded border border-red-900 bg-red-950/40 px-3 py-2 text-xs break-words text-red-300">
          {error}
        </div>
      {/if}

      {#if tab === "device"}
        {#if challenge}
          <div class="space-y-3 rounded border border-app-border bg-app-bg p-4 text-center">
            <div class="text-xs text-app-muted">Enter this one-time code on GitHub to authorize GitGummy:</div>
            <div class="flex items-center justify-center gap-2">
              <code class="rounded border border-app-border bg-app-panel px-4 py-2 font-mono text-xl font-bold tracking-widest text-app-text select-text">
                {challenge.userCode}
              </code>
              <button
                type="button"
                class="inline-flex items-center gap-1 rounded border border-app-border bg-app-panel px-2.5 py-2 text-xs text-app-text hover:bg-app-hover"
                title="Copy one-time code"
                onclick={copyUserCode}
              >
                {#if copied}
                  <IconCheck class="size-3.5 text-emerald-400" />
                  <span class="text-emerald-400">Copied</span>
                {:else}
                  <IconCopy class="size-3.5" />
                  <span>Copy</span>
                {/if}
              </button>
            </div>

            <button
              type="button"
              class="inline-flex w-full items-center justify-center gap-1.5 rounded bg-app-accent px-4 py-2 text-xs font-medium text-white hover:brightness-110"
              onclick={() => void GitHubService.OpenGitHubURL(challenge!.verificationUri)}
            >
              <span>Open {challenge.verificationUri.replace("https://", "")}</span>
              <IconExternal class="size-3.5" />
            </button>

            <div class="flex items-center justify-center gap-2 pt-1 text-[11px] text-app-muted">
              <span class="size-2 animate-pulse rounded-full bg-app-accent"></span>
              <span>Waiting for authorization in your browser...</span>
            </div>
          </div>

          <button
            type="button"
            class="w-full rounded border border-app-border py-1.5 text-xs text-app-muted hover:bg-app-hover hover:text-app-text"
            onclick={cancelPolling}
          >
            Cancel
          </button>
        {:else}
          <form class="space-y-3" onsubmit={startDeviceFlow}>
            {#if needsClientIdInput}
              <div class="space-y-1.5">
                <div class="flex items-center justify-between text-xs">
                  <label for="gh-client-id" class="font-medium text-app-text">GitHub OAuth App Client ID</label>
                  <button
                    type="button"
                    class="inline-flex items-center gap-1 text-[11px] text-app-accent hover:underline"
                    onclick={() => void GitHubService.OpenGitHubURL("https://github.com/settings/developers")}
                  >
                    <span>Open Developer Settings</span>
                    <IconExternal class="size-3" />
                  </button>
                </div>
                <input
                  id="gh-client-id"
                  bind:value={clientId}
                  class="w-full rounded border border-app-border bg-app-bg px-2.5 py-1.5 font-mono text-xs text-app-text outline-none placeholder:text-app-muted focus:border-app-accent select-text"
                  placeholder="Ov23li..."
                  spellcheck="false"
                  autocomplete="off"
                />
                <p class="text-[11px] leading-relaxed text-app-muted">
                  Enable <span class="text-app-text">Device Flow</span> in your GitHub OAuth App settings and paste its public Client ID once (no Client Secret needed).
                </p>
              </div>
            {:else}
              <div class="space-y-1 rounded border border-app-border bg-app-bg px-3 py-2.5 text-xs text-app-muted">
                <p>
                  GitGummy will open <span class="text-app-text">github.com/login/device</span> in your browser and copy a one-time verification code automatically.
                </p>
              </div>
            {/if}

            <button
              type="submit"
              disabled={busy || !clientId.trim()}
              class="inline-flex w-full items-center justify-center gap-2 rounded bg-app-accent px-4 py-2 text-sm font-medium text-white hover:brightness-110 disabled:opacity-50"
            >
              <IconGitHub class="size-4" />
              <span>{busy ? "Starting..." : "Authorize with GitHub"}</span>
            </button>
          </form>
        {/if}
      {:else}
        <form class="space-y-3" onsubmit={submitToken}>
          <div class="space-y-1.5">
            <div class="flex items-center justify-between text-xs">
              <label for="gh-pat" class="font-medium text-app-text">Personal Access Token</label>
              <button
                type="button"
                class="inline-flex items-center gap-1 text-[11px] text-app-accent hover:underline"
                onclick={() =>
                  void GitHubService.OpenGitHubURL(
                    "https://github.com/settings/tokens/new?scopes=repo,read:user&description=GitGummy",
                  )}
              >
                <span>Generate token on GitHub</span>
                <IconExternal class="size-3" />
              </button>
            </div>
            <input
              id="gh-pat"
              type="password"
              bind:value={token}
              class="w-full rounded border border-app-border bg-app-bg px-2.5 py-1.5 font-mono text-xs text-app-text outline-none placeholder:text-app-muted focus:border-app-accent select-text"
              placeholder="ghp_... or github_pat_..."
              spellcheck="false"
              autocomplete="off"
            />
            <p class="text-[11px] text-app-muted">
              Include <span class="font-mono text-app-text">repo</span> and <span class="font-mono text-app-text">read:user</span> scopes for releases and asset uploads. Stored locally with owner-only permissions.
            </p>
          </div>

          <button
            type="submit"
            disabled={busy || !token.trim()}
            class="inline-flex w-full items-center justify-center gap-2 rounded bg-app-accent px-4 py-2 text-sm font-medium text-white hover:brightness-110 disabled:opacity-50"
          >
            <IconKey class="size-4" />
            <span>{busy ? "Verifying..." : "Sign in with Token"}</span>
          </button>
        </form>
      {/if}
    </div>

    <div class="flex items-center justify-between border-t border-app-border px-4 py-2.5 text-xs">
      <span class="text-[11px] text-app-muted">You can sign in anytime from the top-right bar</span>
      <button
        type="button"
        class="rounded px-2.5 py-1 text-app-muted hover:bg-app-hover hover:text-app-text"
        onclick={onClose}
      >
        Skip for now
      </button>
    </div>
  </div>
</div>
