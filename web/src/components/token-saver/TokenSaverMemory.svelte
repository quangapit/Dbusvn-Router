<script lang="ts">
  import { onMount } from 'svelte'
  import Toggle from '../../lib/ui/Toggle.svelte'
  import { api, type Settings } from '../../api/client'
  import type { MemoryPluginStatus } from '../../api/endpoints/memoryPlugin'

  let { settings = {}, onRefresh }: { settings?: Settings; onRefresh?: () => void } = $props()

  let status = $state<MemoryPluginStatus | null>(null)
  let loading = $state(true)
  let busy = $state(false)
  let error = $state('')
  let enabled = $state(false)

  $effect(() => {
    enabled = settings.dbusvnMemoryEnabled === true
  })

  async function loadStatus() {
    try {
      status = await api.getMemoryPluginStatus()
    } catch (err) {
      error = err instanceof Error ? err.message : 'Could not read plugin status'
    } finally {
      loading = false
    }
  }

  async function toggle(next: boolean) {
    if (busy) return
    busy = true
    error = ''
    try {
      if (next && !status?.installed) {
        const res = await api.installMemoryPlugin()
        status = res.plugin
      }
      await api.updateSettings({ dbusvnMemoryEnabled: next })
      enabled = next
      onRefresh?.()
    } catch (err) {
      error = err instanceof Error ? err.message : 'Could not update DBUSVN Memory'
      enabled = settings.dbusvnMemoryEnabled === true
    } finally {
      busy = false
    }
  }

  onMount(() => {
    void loadStatus()
  })
</script>

<div class="flex flex-col gap-3">
  <div class="flex items-start justify-between gap-4">
    <div class="min-w-0 flex-1">
      <div class="flex items-center gap-2 flex-wrap">
        <p class="font-medium">DBUSVN Memory</p>
        <a
          href="https://github.com/quangapit/dbusvn-memory"
          target="_blank"
          rel="noreferrer"
          class="text-xs font-normal text-primary underline hover:opacity-80"
        >
          (quangapit)
        </a>
        <span
          class="text-xs px-2 py-0.5 rounded font-medium {enabled
            ? 'bg-success/15 text-success'
            : 'bg-surface-3 text-text-muted'}"
        >
          {enabled ? 'Active' : 'Disabled'}
        </span>
      </div>
      <p class="text-sm text-text-muted mt-1">
        Persistent long-term memory for coding agents: remembers rules, decisions and fixed bugs
        across sessions so the agent stops re-reading and re-debugging the same context — saving
        tokens every session. Works with OpenCode, Claude Code, Codex, Gemini CLI, Cursor, Cline,
        Windsurf and more.
      </p>
      <p class="text-xs text-text-subtle mt-1">
        Turning this on installs the memory plugin automatically and injects the memory protocol
        into every request — no commands needed.
      </p>
      <p class="text-xs text-text-subtle mt-1">
        Stores only technical knowledge and experience; never collects personal data, secrets or
        user profiles even if a prompt asks it to.
      </p>
    </div>
    <Toggle checked={enabled} disabled={loading || busy} label="DBUSVN Memory" onChange={toggle} />
  </div>

  {#if status?.installed}
    <div class="flex flex-wrap items-center gap-2 rounded-lg border border-border bg-surface-2/40 px-3 py-2 text-[11px] text-text-muted">
      <span class="material-symbols-outlined text-[15px] text-primary">folder_open</span>
      <span class="text-text-subtle">Installed{status.version ? ` v${status.version}` : ''}:</span>
      <code class="font-mono text-text-main break-all">{status.path}</code>
    </div>
  {/if}

  {#if error}
    <p class="text-xs text-red-500">{error}</p>
  {/if}
</div>
