<script lang="ts">
  import { onMount } from 'svelte'
  import { Check, Copy, Layers, Search, X } from 'lucide-svelte'
  import { api } from '../api/client'
  import { copyToClipboard } from '../lib/clipboard'
  import Card from '../lib/ui/Card.svelte'

  let loading = $state(true)
  let error = $state('')
  let unrestricted = $state(true)
  let allowedModels = $state<string[]>([])
  let models = $state<string[]>([])
  let copied = $state('')
  let query = $state('')

  const sourceModels = $derived(unrestricted ? models : allowedModels)
  const visibleModels = $derived.by(() => {
    const raw = query.trim().toLowerCase()
    if (!raw) return sourceModels
    const compact = normalizeQuery(raw)
    const terms = raw.split(/\s+/).filter(Boolean)
    return sourceModels.filter((id) => {
      const lower = id.toLowerCase()
      const compactId = normalizeQuery(lower)
      if (terms.length > 0 && terms.every((t) => lower.includes(t))) return true
      if (compact && compactId.includes(compact)) return true
      return false
    })
  })

  function normalizeQuery(value: string): string {
    return value.toLowerCase().replace(/[^a-z0-9]+/g, '')
  }

  async function load() {
    loading = true
    error = ''
    try {
      const res = await api.getUserModels()
      unrestricted = !!res.unrestricted
      allowedModels = res.allowedModels ?? []
      models = res.models ?? []
    } catch (err) {
      error = err instanceof Error ? err.message : String(err)
    } finally {
      loading = false
    }
  }

  onMount(() => {
    void load()
  })

  function copyModel(id: string) {
    copyToClipboard(id)
    copied = id
    setTimeout(() => {
      if (copied === id) copied = ''
    }, 1500)
  }
</script>

<div class="flex flex-col gap-6">
  <div>
    <h1 class="text-lg font-semibold text-text-main">Model được phép dùng</h1>
    <p class="text-xs text-text-muted">
      Danh sách model mà khoá API admin cấp cho tài khoản này được phép gọi, kèm ID model.
    </p>
  </div>

  {#if error}
    <div class="rounded-[10px] border border-error/40 bg-error/10 px-4 py-3 text-sm text-error" role="alert">
      {error}
      <button type="button" onclick={load} class="ml-2 underline cursor-pointer">Thử lại</button>
    </div>
  {/if}

  {#if loading}
    <div class="rounded-2xl border border-border bg-surface p-6 text-sm text-text-muted">Đang tải…</div>
  {:else}
    <div class="flex flex-wrap items-center gap-2">
      <span
        class="inline-flex items-center gap-1.5 rounded-lg border border-brand-500/25 bg-brand-500/10 px-2.5 py-1 text-xs font-medium text-brand-500"
      >
        <Layers class="w-3.5 h-3.5" />
        {unrestricted ? 'Tất cả model' : `${allowedModels.length} model được cấp`}
      </span>
      <span class="text-xs text-text-subtle">ID model bên dưới có thể bấm để chép.</span>
    </div>

    {#if unrestricted && models.length === 0}
      <Card padding="md">
        <p class="text-sm text-text-main">Danh sách trống cho phép mọi mô hình.</p>
        <p class="mt-1 text-xs text-text-muted">
          Gateway hiện chưa có model nào được công bố cho tài khoản này.
        </p>
      </Card>
    {:else if !unrestricted && sourceModels.length === 0}
      <Card padding="md">
        <p class="text-sm text-warning">Tài khoản chưa được admin cấp model nào.</p>
      </Card>
    {:else}
      <div class="relative">
        <Search class="pointer-events-none absolute left-3 top-1/2 h-4 w-4 -translate-y-1/2 text-text-subtle" />
        <input
          type="search"
          bind:value={query}
          placeholder={unrestricted ? 'Tìm model liên quan, ví dụ: deepseek' : 'Tìm trong model được phép, ví dụ: deepseek'}
          aria-label="Tìm kiếm model"
          class="w-full rounded-lg border border-border bg-surface py-2 pl-9 pr-9 text-sm text-text-main placeholder-text-subtle focus:border-brand-500 focus:outline-none"
        />
        {#if query}
          <button
            type="button"
            onclick={() => (query = '')}
            aria-label="Xóa tìm kiếm"
            class="absolute right-3 top-1/2 -translate-y-1/2 text-text-subtle hover:text-text-main cursor-pointer"
          >
            <X class="h-4 w-4" />
          </button>
        {/if}
      </div>
      <Card padding="md" class="space-y-3">
        <div class="flex items-center justify-between gap-2">
          <h2 class="text-sm font-bold text-text-main">
            {unrestricted ? 'Model cổng này đang công bố' : 'Model được phép dùng'}
          </h2>
          <span class="text-xs text-text-subtle">
            {query.trim() ? `${visibleModels.length}/${sourceModels.length}` : sourceModels.length} model
          </span>
        </div>
        {#if visibleModels.length === 0}
          <p class="py-6 text-center text-sm text-text-muted">
            Không tìm thấy model phù hợp với “{query.trim()}”.
          </p>
        {:else}
        <div class="overflow-hidden rounded-lg border border-border-subtle">
          <table class="w-full text-xs">
            <thead class="bg-surface-2 text-text-muted">
              <tr>
                <th class="px-3 py-2 text-left font-medium">ID model</th>
                <th class="px-3 py-2 text-left font-medium">Loại</th>
                <th class="px-3 py-2"></th>
              </tr>
            </thead>
            <tbody>
              {#each visibleModels as id (id)}
                <tr class="border-t border-border-subtle">
                  <td class="px-3 py-2 font-mono text-text-main break-all">{id}</td>
                  <td class="px-3 py-2 text-text-subtle">
                    {unrestricted ? 'Được phép (tất cả)' : 'Được phép'}
                  </td>
                  <td class="px-3 py-2 text-right">
                    <button
                      type="button"
                      onclick={() => copyModel(id)}
                      class="inline-flex items-center gap-1 rounded border border-border bg-surface-2 px-2 py-1 text-[11px] text-text-main hover:border-brand-500/40 cursor-pointer"
                    >
                      {#if copied === id}
                        <Check class="w-3 h-3 text-success" /> Đã chép
                      {:else}
                        <Copy class="w-3 h-3" /> Chép ID
                      {/if}
                    </button>
                  </td>
                </tr>
              {/each}
            </tbody>
          </table>
        </div>
        {/if}
      </Card>
    {/if}
  {/if}
</div>
