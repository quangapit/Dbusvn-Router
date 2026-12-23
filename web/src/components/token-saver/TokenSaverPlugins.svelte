<script lang="ts">
  import { onMount, onDestroy } from 'svelte'
  import { api, type Settings } from '../../api/client'
  import { copyToClipboard } from '../../lib/clipboard'
  import Button from '../../lib/ui/Button.svelte'
  import Modal from '../../lib/ui/Modal.svelte'
  import Toggle from '../../lib/ui/Toggle.svelte'

  interface Props {
    settings?: Settings
    onRefresh?: () => void
    patchSetting: (patch: Partial<Settings>) => Promise<void>
  }

  let { settings = {}, onRefresh, patchSetting }: Props = $props()

  let llmtrimEnabled = $state(false)
  let tooltrimEnabled = $state(false)
  let tooltrimMaxTokens = $state(512)
  let tokenleanUrl = $state('http://localhost:4000')

  $effect(() => {
    if (!settings) return
    if (typeof settings.llmtrimEnabled === 'boolean') llmtrimEnabled = settings.llmtrimEnabled
    if (typeof settings.tooltrimEnabled === 'boolean') tooltrimEnabled = settings.tooltrimEnabled
    if (typeof settings.tooltrimMaxTokens === 'number' && settings.tooltrimMaxTokens > 0) {
      tooltrimMaxTokens = settings.tooltrimMaxTokens
    }
    if (typeof settings.tokenleanUrl === 'string') tokenleanUrl = settings.tokenleanUrl || 'http://localhost:4000'
  })

  type PluginStatus = {
    installed: boolean
    path?: string
    version?: string
    python?: string
  }
  type TokenLeanStatus = {
    url: string
    reachable: boolean
    status?: number
    error?: string
    installed: boolean
    installing: boolean
    setupError?: string
    apiKey?: string
    dockerAvailable: boolean
    log?: string
  }
  let llmtrimStatus = $state<PluginStatus>({ installed: false })
  let tooltrimStatus = $state<PluginStatus>({ installed: false })
  let tokenLeanStatus = $state<TokenLeanStatus>({
    url: 'http://localhost:4000',
    reachable: false,
    installed: false,
    installing: false,
    dockerAvailable: false,
  })
  let statusLoading = $state(true)
  let installing = $state('')
  let tokenLeanLoading = $state(true)
  let tokenLeanActionLoading = $state(false)
  let tokenLeanModalOpen = $state(false)
  let copiedTokenLeanKey = $state(false)
  let tokenLeanPoll: ReturnType<typeof setInterval> | null = null
  let errors = $state<Record<string, string>>({})

  const tokenLeanBadge = $derived(
    tokenLeanLoading
      ? 'Checking…'
      : tokenLeanStatus.installing
        ? 'Installing…'
        : tokenLeanStatus.reachable
          ? 'Running'
          : tokenLeanStatus.installed
            ? 'Stopped'
            : 'Not installed',
  )

  async function refreshStatus() {
    try {
      const data = await api.getTokenSaverPluginsStatus()
      llmtrimStatus = data.llmtrim
      tooltrimStatus = data.tooltrim
    } catch {
      // status stays at last known values
    } finally {
      statusLoading = false
    }
  }

  function startTokenLeanPolling() {
    if (tokenLeanPoll) return
    tokenLeanPoll = setInterval(() => {
      void refreshTokenLeanStatus(false)
    }, 2000)
  }

  function stopTokenLeanPolling() {
    if (tokenLeanPoll) {
      clearInterval(tokenLeanPoll)
      tokenLeanPoll = null
    }
  }

  async function refreshTokenLeanStatus(showLoading = true) {
    if (showLoading) tokenLeanLoading = true
    try {
      const data = await api.getTokenLeanStatus(tokenleanUrl.trim() || 'http://localhost:4000')
      tokenLeanStatus = {
        url: data.url || tokenleanUrl.trim(),
        reachable: !!data.reachable,
        status: data.status,
        error: data.error,
        installed: !!data.installed,
        installing: !!data.installing,
        setupError: data.setupError,
        apiKey: data.apiKey,
        dockerAvailable: !!data.dockerAvailable,
        log: data.log,
      }
      if (tokenLeanStatus.installing) startTokenLeanPolling()
      else stopTokenLeanPolling()
    } catch (err) {
      tokenLeanStatus = {
        ...tokenLeanStatus,
        reachable: false,
        error: err instanceof Error ? err.message : String(err),
      }
    } finally {
      if (showLoading) tokenLeanLoading = false
    }
  }

  onMount(() => {
    void refreshStatus()
    void refreshTokenLeanStatus(false)
  })

  onDestroy(() => {
    stopTokenLeanPolling()
  })

  function openTokenLeanModal() {
    tokenLeanModalOpen = true
    void refreshTokenLeanStatus(false)
  }

  async function installLLMTrim() {
    if (installing) return
    installing = 'llmtrim'
    errors = { ...errors, llmtrim: '' }
    try {
      const res = await api.installLLMTrim()
      if (res.plugin) llmtrimStatus = res.plugin
    } catch (err) {
      errors = { ...errors, llmtrim: err instanceof Error ? err.message : String(err) }
    } finally {
      installing = ''
    }
  }

  async function installToolTrim() {
    if (installing) return
    installing = 'tooltrim'
    errors = { ...errors, tooltrim: '' }
    try {
      const res = await api.installToolTrim()
      if (res.plugin) tooltrimStatus = res.plugin
    } catch (err) {
      errors = { ...errors, tooltrim: err instanceof Error ? err.message : String(err) }
    } finally {
      installing = ''
    }
  }

  async function toggleLLMTrim(value: boolean) {
    llmtrimEnabled = value
    await patchSetting({ llmtrimEnabled: value })
  }

  async function toggleToolTrim(value: boolean) {
    tooltrimEnabled = value
    await patchSetting({ tooltrimEnabled: value })
  }

  async function saveToolTrimBudget() {
    const raw = Math.round(Number(tooltrimMaxTokens))
    const next = Number.isFinite(raw) ? Math.max(64, Math.min(4096, raw)) : 512
    tooltrimMaxTokens = next
    await patchSetting({ tooltrimMaxTokens: next })
  }

  async function saveTokenLeanUrl() {
    const next = tokenleanUrl.trim() || 'http://localhost:4000'
    tokenleanUrl = next
    await patchSetting({ tokenleanUrl: next })
    void refreshTokenLeanStatus(false)
  }

  async function checkTokenLean() {
    await refreshTokenLeanStatus(true)
  }

  async function setupTokenLean() {
    if (tokenLeanActionLoading || tokenLeanStatus.installing) return
    tokenLeanActionLoading = true
    errors = { ...errors, tokenlean: '' }
    try {
      await api.setupTokenLean()
      tokenLeanStatus = { ...tokenLeanStatus, installing: true, setupError: '' }
      startTokenLeanPolling()
      void refreshTokenLeanStatus(false)
    } catch (err) {
      errors = { ...errors, tokenlean: err instanceof Error ? err.message : String(err) }
    } finally {
      tokenLeanActionLoading = false
    }
  }

  async function stopTokenLean() {
    tokenLeanActionLoading = true
    errors = { ...errors, tokenlean: '' }
    try {
      await api.stopTokenLean()
      await refreshTokenLeanStatus(false)
    } catch (err) {
      errors = { ...errors, tokenlean: err instanceof Error ? err.message : String(err) }
    } finally {
      tokenLeanActionLoading = false
    }
  }

  function copyTokenLeanKey() {
    if (!tokenLeanStatus.apiKey) return
    copyToClipboard(tokenLeanStatus.apiKey)
    copiedTokenLeanKey = true
    setTimeout(() => (copiedTokenLeanKey = false), 2000)
  }

  function badgeClass(active: boolean, installed: boolean): string {
    if (active && installed) return 'bg-success/15 text-success'
    if (active) return 'bg-warning/15 text-warning'
    if (installed) return 'bg-primary/10 text-primary'
    return 'bg-surface-3 text-text-muted'
  }

  function badgeText(enabled: boolean, installed: boolean, loading: boolean): string {
    if (loading) return 'Checking…'
    if (enabled && installed) return 'Active'
    if (enabled) return 'Enabled · not installed'
    if (installed) return 'Installed'
    return 'Disabled'
  }
</script>

<div class="divide-y divide-border">
  <!-- llmtrim -->
  <div class="flex items-start justify-between gap-4 py-4 first:pt-0">
    <div class="min-w-0 flex-1">
      <div class="flex items-center gap-2 flex-wrap">
        <p class="font-medium">
          llmtrim{' '}
          <a
            href="https://github.com/fkiene/llmtrim"
            target="_blank"
            rel="noreferrer"
            class="text-xs font-normal text-primary underline hover:opacity-80"
          >
            (fkiene)
          </a>
        </p>
        <span class="text-xs px-2 py-0.5 rounded font-medium {badgeClass(llmtrimEnabled, llmtrimStatus.installed)}">
          {badgeText(llmtrimEnabled, llmtrimStatus.installed, statusLoading)}
        </span>
        {#if llmtrimStatus.version}
          <span class="text-[11px] text-text-subtle font-mono">{llmtrimStatus.version}</span>
        {/if}
      </div>
      <p class="text-sm text-text-muted mt-1">
        Rust request compressor that trims prompts, history, tool output, tool schemas and code before
        they are sent upstream — provider auto-detected, fails open to the original request.
      </p>
      {#if errors.llmtrim}
        <p class="text-[11px] font-medium text-error mt-1">{errors.llmtrim}</p>
      {/if}
    </div>
    <div class="flex shrink-0 items-center gap-2">
      {#if !llmtrimStatus.installed}
        <button
          type="button"
          onclick={installLLMTrim}
          disabled={installing === 'llmtrim'}
          class="rounded-lg border border-border-subtle bg-surface-2 px-2.5 py-1.5 text-xs font-medium text-text-main transition-colors hover:border-brand-500/40 disabled:opacity-50 cursor-pointer"
        >
          {installing === 'llmtrim' ? 'Installing…' : 'Install'}
        </button>
      {/if}
      <Toggle
        checked={llmtrimEnabled}
        size="sm"
        label="llmtrim"
        onChange={(value) => toggleLLMTrim(value)}
      />
    </div>
  </div>

  <!-- ToolTrim -->
  <div class="flex items-start justify-between gap-4 py-4">
    <div class="min-w-0 flex-1">
      <div class="flex items-center gap-2 flex-wrap">
        <p class="font-medium">
          ToolTrim{' '}
          <a
            href="https://github.com/nac7/tooltrim"
            target="_blank"
            rel="noreferrer"
            class="text-xs font-normal text-primary underline hover:opacity-80"
          >
            (nac7)
          </a>
        </p>
        <span class="text-xs px-2 py-0.5 rounded font-medium {badgeClass(tooltrimEnabled, tooltrimStatus.installed)}">
          {badgeText(tooltrimEnabled, tooltrimStatus.installed, statusLoading)}
        </span>
        {#if tooltrimStatus.version}
          <span class="text-[11px] text-text-subtle font-mono">{tooltrimStatus.version}</span>
        {/if}
      </div>
      <p class="text-sm text-text-muted mt-1">
        Content-aware compressor for agent tool outputs (JSON, HTML, tables, logs, text). Uses the
        latest user message as the relevance query and keeps tool messages under the token budget.
      </p>
      {#if tooltrimEnabled}
        <div class="mt-2 flex items-center gap-2 text-xs text-text-muted">
          <label for="tooltrim-budget">Budget per tool output</label>
          <input
            id="tooltrim-budget"
            type="number"
            min="64"
            max="4096"
            bind:value={tooltrimMaxTokens}
            onchange={saveToolTrimBudget}
            class="w-20 rounded border border-border bg-bg px-2 py-1 text-xs text-text-main focus:outline-none focus:border-primary"
          />
          <span class="text-text-subtle">tokens</span>
        </div>
      {/if}
      {#if errors.tooltrim}
        <p class="text-[11px] font-medium text-error mt-1">{errors.tooltrim}</p>
      {/if}
    </div>
    <div class="flex shrink-0 items-center gap-2">
      {#if !tooltrimStatus.installed}
        <button
          type="button"
          onclick={installToolTrim}
          disabled={installing === 'tooltrim'}
          class="rounded-lg border border-border-subtle bg-surface-2 px-2.5 py-1.5 text-xs font-medium text-text-main transition-colors hover:border-brand-500/40 disabled:opacity-50 cursor-pointer"
        >
          {installing === 'tooltrim' ? 'Installing…' : 'Install'}
        </button>
      {/if}
      <Toggle
        checked={tooltrimEnabled}
        size="sm"
        label="ToolTrim"
        onChange={(value) => toggleToolTrim(value)}
      />
    </div>
  </div>

  <!-- TokenLean (external proxy) -->
  <div class="py-4">
    <div class="flex items-center gap-2 flex-wrap">
      <p class="font-medium">
        TokenLean{' '}
        <a
          href="https://github.com/cbeyondcloud/TokenLean"
          target="_blank"
          rel="noreferrer"
          class="text-xs font-normal text-primary underline hover:opacity-80"
        >
          (cbeyondcloud)
        </a>
      </p>
      <span
        class="text-xs px-2 py-0.5 rounded font-medium {tokenLeanStatus.reachable
          ? 'bg-success/15 text-success'
          : tokenLeanStatus.installing
            ? 'bg-warning/15 text-warning'
            : tokenLeanStatus.installed
              ? 'bg-primary/10 text-primary'
              : 'bg-surface-3 text-text-muted'}"
      >
        {tokenLeanBadge}
      </span>
      <button
        type="button"
        onclick={openTokenLeanModal}
        class="text-xs text-primary underline hover:opacity-80 cursor-pointer"
      >
        {tokenLeanStatus.reachable ? 'Manage' : 'Setup'}
      </button>
    </div>
    <p class="text-sm text-text-muted mt-1">
      Full token-optimisation proxy with caching, routing, compression and prefix-cache alignment.
      TokenLean runs its own Docker Compose stack alongside the gateway; place it in front of
      Dbusvn Router (or point clients at it) to use its optimisation pipeline.
    </p>
    <div class="mt-2 flex flex-wrap items-center gap-2">
      <input
        type="text"
        aria-label="TokenLean URL"
        bind:value={tokenleanUrl}
        onblur={saveTokenLeanUrl}
        placeholder="http://localhost:4000"
        class="min-w-0 flex-1 rounded-lg border border-border bg-bg px-2.5 py-1.5 text-xs text-text-main focus:outline-none focus:border-primary"
      />
      <button
        type="button"
        onclick={checkTokenLean}
        disabled={tokenLeanLoading}
        class="rounded-lg border border-border-subtle bg-surface-2 px-3 py-1.5 text-xs font-medium text-text-main transition-colors hover:border-brand-500/40 disabled:opacity-50 cursor-pointer"
      >
        {tokenLeanLoading ? 'Checking…' : 'Check status'}
      </button>
    </div>
    {#if tokenLeanStatus.error && !tokenLeanStatus.reachable && !tokenLeanStatus.setupError}
      <p class="text-[11px] text-text-subtle mt-1">
        {tokenLeanStatus.error || 'TokenLean proxy did not answer on /health.'}
      </p>
    {/if}
    {#if errors.tokenlean}
      <p class="text-[11px] font-medium text-error mt-1">{errors.tokenlean}</p>
    {/if}
  </div>
</div>

<Modal
  isOpen={tokenLeanModalOpen}
  title={tokenLeanStatus.reachable ? 'TokenLean' : 'Setup TokenLean'}
  onClose={() => (tokenLeanModalOpen = false)}
>
  <div class="flex flex-col gap-4">
    <div class="flex items-center justify-between text-sm">
      <span>Status</span>
      <span class={tokenLeanStatus.reachable ? 'text-success font-medium' : 'text-warning font-medium'}>
        {tokenLeanBadge}
      </span>
    </div>

    <p class="text-sm text-text-muted">
      One-click setup installs Docker if missing (Linux with sudo), clones TokenLean, builds and
      starts the LITE stack at http://localhost:4000. The first build can take several minutes.
    </p>

    {#if tokenLeanStatus.setupError}
      <p class="text-sm text-warning">{tokenLeanStatus.setupError}</p>
    {/if}

    {#if tokenLeanStatus.installing}
      <Button fullWidth disabled>
        Installing…
      </Button>
    {:else if tokenLeanStatus.reachable}
      <p class="text-sm text-success">TokenLean is running.</p>
      <Button variant="ghost" fullWidth onclick={stopTokenLean} disabled={tokenLeanActionLoading}>
        {tokenLeanActionLoading ? 'Stopping…' : 'Stop TokenLean'}
      </Button>
    {:else}
      <Button fullWidth onclick={setupTokenLean} disabled={tokenLeanActionLoading}>
        {tokenLeanActionLoading
          ? 'Starting setup…'
          : tokenLeanStatus.installed
            ? 'Start TokenLean'
            : 'Setup TokenLean'}
      </Button>
    {/if}

    {#if tokenLeanStatus.apiKey}
      <div class="flex flex-col gap-1">
        <p class="text-sm font-medium">Proxy API key</p>
        <div class="flex items-center gap-2">
          <pre
            class="flex-1 rounded bg-black/5 dark:bg-white/5 p-2 text-xs font-mono overflow-x-auto text-text-main"
          >{tokenLeanStatus.apiKey}</pre>
          <Button size="sm" variant="ghost" onclick={copyTokenLeanKey}>
            {copiedTokenLeanKey ? 'Copied' : 'Copy'}
          </Button>
        </div>
      </div>
    {/if}

    {#if tokenLeanStatus.log}
      <div class="flex flex-col gap-1">
        <p class="text-sm font-medium">Setup log</p>
        <pre
          class="text-[10px] font-mono p-2 rounded bg-black/5 dark:bg-white/5 max-h-48 overflow-auto whitespace-pre-wrap"
        >{tokenLeanStatus.log}</pre>
      </div>
    {/if}

    <div class="flex gap-2 pt-2">
      <Button fullWidth variant="ghost" onclick={() => refreshTokenLeanStatus(true)} disabled={tokenLeanLoading}>
        {tokenLeanLoading ? 'Checking…' : 'Check status'}
      </Button>
    </div>
  </div>
</Modal>
