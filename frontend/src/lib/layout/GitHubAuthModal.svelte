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
    onSwitchAccount = () => {},
    onClose,
  }: {
    status: AccountStatus | null;
    onAuthenticated: (next: AccountStatus) => void;
    onSwitchAccount?: (login: string) => void;
    onClose: () => void;
  } = $props();

  let tab = $state<"browser" | "token">("browser");
  let clientId = $state("");
  let editingClientId = $state(false);
  let token = $state("");
  let busy = $state(false);
  let error = $state("");
  let webAuthUrl = $state("");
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
        webAuthUrl = "";
        challenge = null;
        error = ev.data.error;
        return;
      }
      if (ev.data.status?.signedIn) {
        webAuthUrl = "";
        challenge = null;
        onAuthenticated(ev.data.status);
      }
    });

    return () => {
      off();
      void GitHubService.CancelDeviceAuth();
    };
  });

  async function startBrowserAuth(e?: SubmitEvent) {
    e?.preventDefault();
    const cid = clientId.trim();
    if (!cid || busy) return;

    busy = true;
    error = "";
    try {
      // Prefer code-free loopback + PKCE flow; fall back to Device Flow only if no Client Secret is configured.
      try {
        webAuthUrl = await GitHubService.StartWebAuth(cid);
        challenge = null;
        editingClientId = false;
        return;
      } catch (webErr) {
        const msg = webErr instanceof Error ? webErr.message : String(webErr);
        if (!msg.includes("Client Secret is not configured")) {
          throw webErr;
        }
      }

      challenge = await GitHubService.StartDeviceAuth(cid);
      webAuthUrl = "";
      editingClientId = false;
      copied = true;
      setTimeout(() => (copied = false), 2000);
    } catch (err) {
      webAuthUrl = "";
      challenge = null;
      error = err instanceof Error ? err.message : String(err);
    } finally {
      busy = false;
    }
  }

  function cancelPending() {
    void GitHubService.CancelDeviceAuth();
    webAuthUrl = "";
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
  const savedAccounts = $derived(status?.accounts ?? []);
  const isAddingAccount = $derived(!!status?.signedIn || savedAccounts.length > 0);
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
          <h2 class="text-sm font-semibold text-app-text">
            {isAddingAccount ? "Add GitHub Account" : "Connect GitHub Account"}
          </h2>
          <p class="text-[11px] text-app-muted">
            {isAddingAccount
              ? "Connect another GitHub account and switch anytime in one click"
              : "Sign in to publish releases, upload builds, and manage PRs"}
          </p>
        </div>
      </div>
      <button
        type="button"
        class="rounded-md p-1 text-app-muted hover:bg-app-hover hover:text-app-text"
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
        class="flex flex-1 items-center justify-center gap-1.5 py-2 font-medium {tab === 'browser'
          ? 'border-b-2 border-app-accent text-app-text'
          : 'text-app-muted hover:text-app-text'}"
        onclick={() => {
          tab = "browser";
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
          cancelPending();
          tab = "token";
          error = "";
        }}
      >
        <IconKey class="size-3.5" />
        <span>Personal Access Token</span>
      </button>
    </div>

    <div class="space-y-3 p-4">
      {#if savedAccounts.length > 0}
        <div class="flex flex-wrap items-center gap-1.5 rounded-md border border-app-border bg-app-bg/60 px-2.5 py-2 text-[11px]">
          <span class="text-app-muted">Connected:</span>
          {#each savedAccounts as acc (acc.login)}
            <button
              type="button"
              class="inline-flex items-center gap-1.5 rounded-full border px-2 py-0.5 transition-colors {acc.active
                ? 'border-app-accent/50 bg-app-accent/15 text-app-text'
                : 'border-app-border bg-app-panel text-app-muted hover:bg-app-hover hover:text-app-text'}"
              title={acc.active ? `Active (@${acc.login})` : `Switch to @${acc.login}`}
              onclick={() => {
                if (!acc.active) {
                  onSwitchAccount(acc.login);
                  onClose();
                }
              }}
            >
              {#if acc.avatarUrl}
                <img src={acc.avatarUrl} alt={acc.login} class="size-3.5 rounded-full" />
              {/if}
              <span class="font-mono">@{acc.login}</span>
              {#if acc.active}
                <IconCheck class="size-3 text-app-accent" />
              {/if}
            </button>
          {/each}
        </div>
      {/if}

      {#if error}
        <div class="rounded-md border border-red-900 bg-red-950/40 px-3 py-2 text-xs break-words text-red-300">
          {error}
        </div>
      {/if}

      {#if tab === "browser"}
        {#if webAuthUrl}
          <div class="space-y-3 rounded-md border border-app-border bg-app-bg p-4 text-center">
            <div class="flex items-center justify-center gap-2 text-xs font-medium text-app-text">
              <span class="size-2 animate-pulse rounded-full bg-app-primary"></span>
              <span>Waiting for confirmation in your browser...</span>
            </div>
            <p class="text-[11px] leading-relaxed text-app-muted">
              Click <span class="font-medium text-app-text">Authorize GitGummy</span> on the GitHub page that opened. No verification code is required.
            </p>
            <button
              type="button"
              class="inline-flex w-full items-center justify-center gap-1.5 rounded-md bg-app-primary px-4 py-2 text-xs font-medium text-app-on-primary hover:brightness-110"
              onclick={() => void GitHubService.OpenGitHubURL(webAuthUrl)}
            >
              <span>Re-open GitHub Authorization Page</span>
              <IconExternal class="size-3.5" />
            </button>
          </div>

          <button
            type="button"
            class="w-full rounded-md border border-app-border py-1.5 text-xs text-app-muted hover:bg-app-hover hover:text-app-text"
            onclick={cancelPending}
          >
            Cancel
          </button>
        {:else if challenge}
          <div class="space-y-3 rounded-md border border-app-border bg-app-bg p-4 text-center">
            <div class="text-xs text-app-muted">Enter this one-time code on GitHub to authorize GitGummy:</div>
            <div class="flex items-center justify-center gap-2">
              <code class="rounded-md border border-app-border bg-app-panel px-4 py-2 font-mono text-xl font-bold tracking-widest text-app-text select-text">
                {challenge.userCode}
              </code>
              <button
                type="button"
                class="inline-flex items-center gap-1 rounded-md border border-app-border bg-app-panel px-2.5 py-2 text-xs text-app-text hover:bg-app-hover"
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
              class="inline-flex w-full items-center justify-center gap-1.5 rounded-md bg-app-primary px-4 py-2 text-xs font-medium text-app-on-primary hover:brightness-110"
              onclick={() => void GitHubService.OpenGitHubURL(challenge!.verificationUri)}
            >
              <span>Open {challenge.verificationUri.replace("https://", "")}</span>
              <IconExternal class="size-3.5" />
            </button>

            <div class="flex items-center justify-center gap-2 pt-1 text-[11px] text-app-muted">
              <span class="size-2 animate-pulse rounded-full bg-app-primary"></span>
              <span>Waiting for authorization in your browser...</span>
            </div>
          </div>

          <button
            type="button"
            class="w-full rounded-md border border-app-border py-1.5 text-xs text-app-muted hover:bg-app-hover hover:text-app-text"
            onclick={cancelPending}
          >
            Cancel
          </button>
        {:else}
          <form class="space-y-3" onsubmit={startBrowserAuth}>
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
                  class="w-full rounded-md border border-app-border bg-app-bg px-2.5 py-1.5 font-mono text-xs text-app-text outline-none placeholder:text-app-muted focus:border-app-accent select-text"
                  placeholder="Ov23li..."
                  spellcheck="false"
                  autocomplete="off"
                />
              </div>
            {:else}
              <div class="space-y-1 rounded-md border border-app-border bg-app-bg px-3 py-2.5 text-xs text-app-muted">
                {#if isAddingAccount}
                  <p>
                    Opens GitHub's account chooser in your browser so you can select or sign in to another GitHub account.
                  </p>
                {:else}
                  <p>
                    Opens GitHub in your browser so you can click <span class="text-app-text">Authorize GitGummy</span> in one step.
                  </p>
                {/if}
              </div>
            {/if}

            <button
              type="submit"
              disabled={busy || !clientId.trim()}
              class="inline-flex w-full items-center justify-center gap-2 rounded-md bg-app-primary px-4 py-2 text-sm font-medium text-app-on-primary hover:brightness-110 disabled:opacity-50"
            >
              <IconGitHub class="size-4" />
              <span>
                {busy
                  ? "Opening browser..."
                  : isAddingAccount
                    ? "Choose Account on GitHub"
                    : "Authorize with GitHub"}
              </span>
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
              class="w-full rounded-md border border-app-border bg-app-bg px-2.5 py-1.5 font-mono text-xs text-app-text outline-none placeholder:text-app-muted focus:border-app-accent select-text"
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
            class="inline-flex w-full items-center justify-center gap-2 rounded-md bg-app-primary px-4 py-2 text-sm font-medium text-app-on-primary hover:brightness-110 disabled:opacity-50"
          >
            <IconKey class="size-4" />
            <span>{busy ? "Verifying..." : "Sign in with Token"}</span>
          </button>
        </form>
      {/if}
    </div>

    <div class="flex items-center justify-between border-t border-app-border px-4 py-2.5 text-xs">
      <span class="text-[11px] text-app-muted">
        {isAddingAccount
          ? "Switch between connected accounts anytime from the top-right bar"
          : "You can sign in anytime from the top-right bar"}
      </span>
      <button
        type="button"
        class="rounded-md px-2.5 py-1 text-app-muted hover:bg-app-hover hover:text-app-text"
        onclick={onClose}
      >
        {isAddingAccount ? "Cancel" : "Skip for now"}
      </button>
    </div>
  </div>
</div>
