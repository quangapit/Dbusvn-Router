<script lang="ts">
  import { onMount } from 'svelte'
  import { api, type Settings } from '../../api/client'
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

  $effect(() => {
    if (!settings) return
    if (typeof settings.llmtrimEnabled === 'boolean') llmtrimEnabled = settings.llmtrimEnabled
    if (typeof settings.tooltrimEnabled === 'boolean') tooltrimEnabled = settings.tooltrimEnabled
    if (typeof settings.tooltrimMaxTokens === 'number' && settings.tooltrimMaxTokens > 0) {
      tooltrimMaxTokens = settings.tooltrimMaxTokens
    }
  })

  type PluginStatus = {
    installed: boolean
    path?: string
    version?: string
    python?: string
  }
  let llmtrimStatus = $state<PluginStatus>({ installed: false })
  let tooltrimStatus = $state<PluginStatus>({ installed: false })
  let statusLoading = $state(true)
  let installing = $state('')
  let errors = $state<Record<string, string>>({})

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

  onMount(() => {
    void refreshStatus()
  })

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
</div>
