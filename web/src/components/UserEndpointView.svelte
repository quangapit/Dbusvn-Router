<script lang="ts">
  import { onMount } from 'svelte'
  import { Check, Copy, Eye, EyeOff, KeyRound, Loader2, Plus, Radio, ShieldCheck, X } from 'lucide-svelte'
  import { api } from '../api/client'
  import { copyToClipboard } from '../lib/clipboard'
  import { parseTokenAmount } from '../lib/tokenUnits'
  import Card from '../lib/ui/Card.svelte'

  type KeyInfo = {
    id: string
    name: string
    key?: string
    keyDisplay: string
    isActive: boolean
    allowedModels: string[]
    unrestricted: boolean
    tokenQuota: number
    contextLimit?: number
    usedTokens: number
    expiresAt: string
    refreshDays: number
    refreshHours: number
    refreshedAt: string
    nextRefreshAt: string
    isPrimary?: boolean
    createdBy?: 'admin' | 'user'
  }

  let loading = $state(true)
  let error = $state('')
  let username = $state('')
  let apiKey = $state<KeyInfo | null>(null)
  let showKey = $state(false)
  let copiedUrl = $state(false)
  let copiedKey = $state(false)
  let keys = $state<KeyInfo[]>([])
  let newKeyName = $state('')
  let newKeyQuota = $state('')
  let newKeyContextLimit = $state('')
  let keyModalOpen = $state(false)
  let createError = $state('')
  let creatingKey = $state(false)
  let deletingKey = $state('')
  let keyNotice = $state('')
  let keyError = $state('')
  let revealed = $state<Record<string, boolean>>({})
  let copiedId = $state('')

  const origin = typeof window !== 'undefined' ? window.location.origin : 'http://localhost:20130'
  const endpointUrl = $derived(`${origin}/v1`)
  const extraKeys = $derived(keys.filter((k) => k.id !== apiKey?.id))

  async function load() {
    loading = true
    error = ''
    try {
      const [res, keysRes] = await Promise.all([api.getUserEndpoint(), api.getUserKeys()])
      username = res.username || ''
      apiKey = res.apiKey || null
      keys = keysRes.keys || []
    } catch (err) {
      error = err instanceof Error ? err.message : String(err)
    } finally {
      loading = false
    }
  }

  async function reloadKeys() {
    const res = await api.getUserKeys()
    keys = res.keys || []
  }

  function openCreateKeyModal() {
    newKeyName = ''
    newKeyQuota = ''
    newKeyContextLimit = ''
    createError = ''
    keyNotice = ''
    keyError = ''
    keyModalOpen = true
  }

  function closeCreateKeyModal() {
    if (creatingKey) return
    keyModalOpen = false
    createError = ''
  }

  async function createKey() {
    const name = newKeyName.trim()
    if (!name) {
      createError = 'Tên khóa là bắt buộc'
      return
    }
    const quota = newKeyQuota.trim() ? parseTokenAmount(newKeyQuota) : 0
    if (quota === null || quota < 0) {
      createError = 'Ngân sách token không phải số token hợp lệ. Dùng số, hoặc hậu tố như 500K, 2M hoặc 1B.'
      return
    }
    const context = newKeyContextLimit.trim() ? parseTokenAmount(newKeyContextLimit) : 0
    if (context === null || context < 0) {
      createError = 'Giới hạn ngữ cảnh không phải số token hợp lệ. Dùng số, hoặc hậu tố như 128K, 200K hoặc 1M.'
      return
    }
    creatingKey = true
    createError = ''
    keyError = ''
    keyNotice = ''
    try {
      const res = await api.createUserKey(name, { tokenQuota: quota, contextLimit: context })
      keyModalOpen = false
      newKeyName = ''
      newKeyQuota = ''
      newKeyContextLimit = ''
      keyNotice = `Đã tạo khoá "${res.apiKey.name}" — giới hạn theo khoá admin đã cấp`
      await reloadKeys()
    } catch (err) {
      createError = err instanceof Error ? err.message : String(err)
    } finally {
      creatingKey = false
    }
  }

  async function removeKey(key: KeyInfo) {
    if (key.isPrimary || key.createdBy !== 'user') return
    if (!window.confirm(`Xoá khoá "${key.name || key.keyDisplay}"?`)) return
    deletingKey = key.id
    keyError = ''
    keyNotice = ''
    try {
      await api.deleteUserKey(key.id)
      keyNotice = `Đã xoá khoá ${key.name || key.keyDisplay}`
      await reloadKeys()
    } catch (err) {
      keyError = err instanceof Error ? err.message : String(err)
    } finally {
      deletingKey = ''
    }
  }

  function toggleReveal(id: string) {
    revealed = { ...revealed, [id]: !revealed[id] }
  }

  function copyExtraKey(key: KeyInfo) {
    if (!key.key) return
    copyToClipboard(key.key)
    copiedId = key.id
    setTimeout(() => {
      if (copiedId === key.id) copiedId = ''
    }, 1500)
  }

  onMount(() => {
    void load()
  })

  function copy(text: string, which: 'url' | 'key') {
    copyToClipboard(text)
    if (which === 'url') {
      copiedUrl = true
      setTimeout(() => (copiedUrl = false), 1500)
    } else {
      copiedKey = true
      setTimeout(() => (copiedKey = false), 1500)
    }
  }

  function fmtTokens(n: number): string {
    return new Intl.NumberFormat().format(n || 0)
  }

  function fmtDate(iso: string): string {
    if (!iso) return ''
    const d = new Date(iso)
    if (Number.isNaN(d.getTime())) return iso
    return d.toLocaleString()
  }

  const expired = $derived(!!apiKey?.expiresAt && new Date(apiKey.expiresAt).getTime() < Date.now())
  const usedPercent = $derived(
    apiKey && apiKey.tokenQuota > 0 ? Math.min(100, Math.round((apiKey.usedTokens / apiKey.tokenQuota) * 100)) : 0,
  )
</script>

<div class="flex flex-col gap-6">
  {#if error}
    <div class="rounded-[10px] border border-error/40 bg-error/10 px-4 py-3 text-sm text-error" role="alert">
      {error}
      <button type="button" onclick={load} class="ml-2 underline cursor-pointer">Retry</button>
    </div>
  {/if}

  {#if loading}
    <div class="rounded-2xl border border-border bg-surface p-6 text-sm text-text-muted">Loading…</div>
  {:else if apiKey}
    <Card padding="md" class="space-y-4">
      <div class="flex items-center gap-2 pb-2 border-b border-border">
        <ShieldCheck class="w-4 h-4 text-brand-500" />
        <h2 class="text-sm font-bold text-text-main">Model được dùng</h2>
        {#if apiKey.unrestricted}
          <span class="text-[11px] px-2 py-0.5 rounded font-medium bg-warning/15 text-warning">Tất cả model</span>
        {:else}
          <span class="text-[11px] px-2 py-0.5 rounded font-medium bg-primary/10 text-primary">
            {apiKey.allowedModels.length} model
          </span>
        {/if}
      </div>
      {#if !apiKey.unrestricted && apiKey.allowedModels.length === 0}
        <p class="text-xs text-warning">
          Chưa được admin cấp model nào. Tài khoản của bạn sẽ bị từ chối cho tới khi admin chọn model được phép.
        </p>
      {:else if apiKey.allowedModels.length > 0}
        <div class="flex flex-wrap gap-1.5">
          {#each apiKey.allowedModels as model (model)}
            <span class="rounded-md border border-border bg-surface-2 px-2 py-1 font-mono text-[11px] text-text-main">
              {model}
            </span>
          {/each}
        </div>
      {/if}
    </Card>

    <Card padding="md" class="space-y-4">
      <div class="flex items-center gap-2 pb-2 border-b border-border">
        <Radio class="w-4 h-4 text-brand-500" />
        <h2 class="text-sm font-bold text-text-main">Endpoint &amp; khoá admin đã cấp</h2>
        <span
          class="text-[11px] px-2 py-0.5 rounded font-medium {apiKey.isActive && !expired
            ? 'bg-success/15 text-success'
            : 'bg-warning/15 text-warning'}"
        >
          {expired ? 'Hết hạn' : apiKey.isActive ? 'Đang hoạt động' : 'Đã tắt'}
        </span>
      </div>

      <div class="space-y-1">
        <p class="text-xs font-semibold text-text-muted">Endpoint (OpenAI-compatible)</p>
        <div class="flex items-center gap-2">
          <code class="flex-1 truncate rounded-lg border border-border bg-bg px-2.5 py-1.5 font-mono text-xs text-text-main">
            {endpointUrl}
          </code>
          <button
            type="button"
            onclick={() => copy(endpointUrl, 'url')}
            class="inline-flex items-center gap-1 rounded-lg border border-border bg-surface-2 px-2.5 py-1.5 text-xs text-text-main hover:border-brand-500/40 cursor-pointer"
          >
            {#if copiedUrl}<Check class="w-3.5 h-3.5 text-success" />{:else}<Copy class="w-3.5 h-3.5" />{/if}
            {copiedUrl ? 'Đã chép' : 'Chép'}
          </button>
        </div>
      </div>

      <div class="space-y-1">
        <p class="text-xs font-semibold text-text-muted">API key (do admin cấp)</p>
        <div class="flex items-center gap-2">
          <code class="flex-1 truncate rounded-lg border border-border bg-bg px-2.5 py-1.5 font-mono text-xs text-text-main">
            {showKey && apiKey.key ? apiKey.key : apiKey.keyDisplay}
          </code>
          <button
            type="button"
            onclick={() => (showKey = !showKey)}
            class="inline-flex items-center gap-1 rounded-lg border border-border bg-surface-2 px-2.5 py-1.5 text-xs text-text-main hover:border-brand-500/40 cursor-pointer"
            title={showKey ? 'Ẩn key' : 'Hiện key'}
          >
            {#if showKey}<EyeOff class="w-3.5 h-3.5" />{:else}<Eye class="w-3.5 h-3.5" />{/if}
          </button>
          <button
            type="button"
            onclick={() => apiKey?.key && copy(apiKey.key, 'key')}
            disabled={!apiKey.key}
            class="inline-flex items-center gap-1 rounded-lg border border-border bg-surface-2 px-2.5 py-1.5 text-xs text-text-main hover:border-brand-500/40 disabled:opacity-50 cursor-pointer"
          >
            {#if copiedKey}<Check class="w-3.5 h-3.5 text-success" />{:else}<Copy class="w-3.5 h-3.5" />{/if}
            {copiedKey ? 'Đã chép' : 'Chép'}
          </button>
        </div>
      </div>

      <div class="grid grid-cols-1 gap-3 border-t border-border-subtle pt-3 text-xs sm:grid-cols-2">
        <div>
          <p class="text-[11px] font-semibold text-text-muted">Giới hạn token</p>
          {#if apiKey.tokenQuota > 0}
            <p class="mt-1 text-text-main">
              Đã dùng <span class="font-mono">{fmtTokens(apiKey.usedTokens)}</span> /
              <span class="font-mono">{fmtTokens(apiKey.tokenQuota)}</span> tokens
            </p>
            <div class="mt-1.5 h-1.5 w-full overflow-hidden rounded-full bg-surface-3">
              <div class="h-full rounded-full bg-brand-500" style="width: {usedPercent}%"></div>
            </div>
          {:else}
            <p class="mt-1 text-text-main">Không giới hạn token</p>
            <p class="mt-0.5 text-text-subtle">Đã dùng <span class="font-mono">{fmtTokens(apiKey.usedTokens)}</span> tokens</p>
          {/if}
        </div>
        <div>
          <p class="text-[11px] font-semibold text-text-muted">Hết hạn</p>
          <p class="mt-1 text-text-main">{apiKey.expiresAt ? fmtDate(apiKey.expiresAt) : 'Không hết hạn'}</p>
        </div>
        <div>
          <p class="text-[11px] font-semibold text-text-muted">Tự động làm mới token</p>
          <p class="mt-1 text-text-main">
            {apiKey.refreshDays > 0 || (apiKey.refreshHours || 0) > 0
              ? `Sau mỗi ${[
                  apiKey.refreshDays > 0 ? `${apiKey.refreshDays} ngày` : '',
                  (apiKey.refreshHours || 0) > 0 ? `${apiKey.refreshHours} giờ` : '',
                ]
                  .filter(Boolean)
                  .join(' ')}`
              : 'Không tự động làm mới'}
          </p>
          {#if (apiKey.refreshDays > 0 || (apiKey.refreshHours || 0) > 0) && apiKey.nextRefreshAt}
            <p class="mt-0.5 text-text-subtle">Lần làm mới kế tiếp: {fmtDate(apiKey.nextRefreshAt)}</p>
          {/if}
        </div>
        <div>
          <p class="text-[11px] font-semibold text-text-muted">Cho phép dùng model</p>
          <p class="mt-1 text-text-main">
            {apiKey.unrestricted
              ? 'Tất cả model'
              : apiKey.allowedModels.length === 0
                ? 'Chưa cấp model nào'
                : `${apiKey.allowedModels.length} model admin cho phép`}
          </p>
        </div>
      </div>
      <p class="text-[11px] text-text-subtle flex items-center gap-1.5">
        <KeyRound class="w-3.5 h-3.5" />
        Đây là khoá chính do admin cấp. Bạn có thể tạo thêm khoá bên dưới; khoá mới tự động kế thừa
        model, giới hạn token và hạn dùng của khoá này và không thể xoá khoá chính.
      </p>
    </Card>

    <Card padding="md" class="space-y-4">
      <div class="flex flex-wrap items-center gap-2 pb-2 border-b border-border">
        <KeyRound class="w-4 h-4 text-brand-500" />
        <h2 class="text-sm font-bold text-text-main">Khoá bổ sung của tôi</h2>
        <span class="text-[11px] px-2 py-0.5 rounded font-medium bg-surface-2 text-text-muted">
          {extraKeys.length}
        </span>
        <button
          type="button"
          onclick={openCreateKeyModal}
          class="ml-auto inline-flex items-center gap-1.5 rounded-lg bg-brand-500 px-3 py-1.5 text-xs font-semibold text-white hover:bg-primary-hover cursor-pointer"
        >
          <Plus class="w-3.5 h-3.5" />
          Tạo khóa API
        </button>
      </div>

      {#if keyError}
        <p class="text-xs text-error" role="alert">{keyError}</p>
      {/if}
      {#if keyNotice}
        <p class="text-xs text-success">{keyNotice}</p>
      {/if}

      {#if extraKeys.length === 0}
        <p class="text-xs text-text-muted">Chưa có khoá bổ sung nào.</p>
      {:else}
        <div class="space-y-2">
          {#each extraKeys as key (key.id)}
            <div class="rounded-lg border border-border-subtle bg-surface-2 p-3 space-y-2">
              <div class="flex flex-wrap items-center gap-2">
                <span class="text-xs font-semibold text-text-main">{key.name || '—'}</span>
                <span class="rounded bg-surface-3 px-1.5 py-0.5 text-[10px] text-text-muted">
                  {key.createdBy === 'user' ? 'Bạn tạo' : 'Admin tạo'}
                </span>
                <span
                  class="rounded px-1.5 py-0.5 text-[10px] font-medium {key.isActive && !(key.expiresAt && new Date(key.expiresAt).getTime() < Date.now())
                    ? 'bg-success/15 text-success'
                    : 'bg-warning/15 text-warning'}"
                >
                  {key.isActive ? 'Đang hoạt động' : 'Đã tắt'}
                </span>
                {#if key.createdBy === 'user'}
                  <button
                    type="button"
                    onclick={() => removeKey(key)}
                    disabled={deletingKey === key.id}
                    class="ml-auto text-[11px] text-red-600 hover:underline disabled:opacity-50 dark:text-red-400 cursor-pointer"
                  >
                    {deletingKey === key.id ? 'Đang xoá…' : 'Xoá'}
                  </button>
                {/if}
              </div>
              <div class="flex items-center gap-2">
                <code class="flex-1 truncate rounded border border-border bg-bg px-2 py-1.5 font-mono text-[11px] text-text-main">
                  {revealed[key.id] && key.key ? key.key : key.keyDisplay}
                </code>
                <button
                  type="button"
                  onclick={() => toggleReveal(key.id)}
                  class="rounded border border-border bg-surface px-2 py-1.5 text-text-muted hover:text-text-main cursor-pointer"
                  title={revealed[key.id] ? 'Ẩn key' : 'Hiện key'}
                >
                  {#if revealed[key.id]}<EyeOff class="w-3.5 h-3.5" />{:else}<Eye class="w-3.5 h-3.5" />{/if}
                </button>
                <button
                  type="button"
                  onclick={() => copyExtraKey(key)}
                  disabled={!key.key}
                  class="inline-flex items-center gap-1 rounded border border-border bg-surface px-2 py-1.5 text-xs text-text-main hover:border-brand-500/40 disabled:opacity-50 cursor-pointer"
                >
                  {#if copiedId === key.id}<Check class="w-3.5 h-3.5 text-success" />{:else}<Copy class="w-3.5 h-3.5" />{/if}
                  {copiedId === key.id ? 'Đã chép' : 'Chép'}
                </button>
              </div>
              <div class="flex flex-wrap gap-x-3 gap-y-1 text-[11px] text-text-muted">
                <span>{key.unrestricted ? 'Tất cả model' : `${key.allowedModels.length} model`}</span>
                <span>
                  {key.tokenQuota > 0
                    ? `Đã dùng ${fmtTokens(key.usedTokens)}/${fmtTokens(key.tokenQuota)} tokens`
                    : `Đã dùng ${fmtTokens(key.usedTokens)} tokens`}
                </span>
                {#if (key.contextLimit || 0) > 0}
                  <span>Ngữ cảnh {fmtTokens(key.contextLimit || 0)} tokens</span>
                {/if}
                <span>{key.expiresAt ? `Hết hạn ${fmtDate(key.expiresAt)}` : 'Không hết hạn'}</span>
              </div>
            </div>
          {/each}
        </div>
      {/if}
    </Card>
  {:else}
    <div class="rounded-2xl border border-border bg-surface p-6 text-sm text-text-muted">
      Tài khoản này chưa được cấp endpoint/khoá.
    </div>
  {/if}
</div>

{#if keyModalOpen}
  <div
    class="fixed inset-0 z-[100] flex items-center justify-center bg-black/75 backdrop-blur-sm p-4"
    onclick={(e) => {
      if (e.target === e.currentTarget) closeCreateKeyModal()
    }}
  >
    <div class="w-full max-w-md p-6 rounded-2xl bg-surface border border-border shadow-2xl space-y-4">
      <div class="flex items-center justify-between pb-3 border-b border-border">
        <h3 class="text-base font-bold text-text-main">Tạo khóa API</h3>
        <button
          type="button"
          onclick={closeCreateKeyModal}
          class="text-text-muted hover:text-text-main cursor-pointer"
          aria-label="Đóng"
        >
          <X class="w-4 h-4" />
        </button>
      </div>
      <form
        class="space-y-4"
        onsubmit={(e) => {
          e.preventDefault()
          void createKey()
        }}
      >
        <div class="space-y-1">
          <label for="new-user-key-name" class="block text-xs font-semibold text-text-muted">Tên khóa</label>
          <input
            id="new-user-key-name"
            type="text"
            maxlength="100"
            bind:value={newKeyName}
            placeholder="Khóa production"
            class="w-full px-3 py-2 rounded-lg bg-bg border border-border text-sm text-text-main focus:outline-none focus:border-brand-500"
            required
          />
        </div>

        <div class="space-y-1">
          <label for="new-user-key-quota" class="block text-xs font-semibold text-text-muted">Ngân sách token (tùy chọn)</label>
          <input
            id="new-user-key-quota"
            type="text"
            bind:value={newKeyQuota}
            placeholder="10M"
            class="w-full px-3 py-2 rounded-lg bg-bg border border-border text-sm text-text-main focus:outline-none focus:border-brand-500"
          />
          <p class="text-[10px] text-text-subtle">
            Tổng token trọn đời khóa này được dùng. Khi hết, yêu cầu bị từ chối với 429.
          </p>
        </div>

        <div class="space-y-1">
          <label for="new-user-key-context" class="block text-xs font-semibold text-text-muted">Giới hạn ngữ cảnh (tùy chọn)</label>
          <input
            id="new-user-key-context"
            type="text"
            bind:value={newKeyContextLimit}
            placeholder="200K"
            class="w-full px-3 py-2 rounded-lg bg-bg border border-border text-sm text-text-main focus:outline-none focus:border-brand-500"
          />
          <p class="text-[10px] text-text-subtle">
            Cửa sổ ngữ cảnh một yêu cầu được dùng. Hội thoại dài hơn sẽ bị cắt bớt thay vì từ chối.
          </p>
        </div>

        <p class="rounded-lg border border-border-subtle bg-surface-2 px-3 py-2 text-[11px] text-text-muted">
          Có thể để trống. Khóa tạo ra sẽ được giới hạn theo khóa admin đã cấp (model, ngân sách token,
          giới hạn ngữ cảnh và hạn dùng).
        </p>

        {#if createError}
          <p class="text-xs text-red-500" role="alert">{createError}</p>
        {/if}

        <div class="flex gap-2 pt-2">
          <button
            type="submit"
            disabled={!newKeyName.trim() || creatingKey}
            class="flex-1 py-2 px-4 rounded-lg bg-brand-500 hover:bg-brand-600 disabled:opacity-50 text-white font-semibold text-xs transition cursor-pointer flex items-center justify-center gap-1.5"
          >
            {#if creatingKey}
              <Loader2 class="w-3.5 h-3.5 animate-spin" />
              <span>Đang tạo...</span>
            {:else}
              <span>Tạo khóa</span>
            {/if}
          </button>
          <button
            type="button"
            onclick={closeCreateKeyModal}
            disabled={creatingKey}
            class="flex-1 py-2 px-4 rounded-lg bg-surface-2 hover:bg-surface-3 disabled:opacity-50 text-text-main font-semibold text-xs transition cursor-pointer border border-border"
          >
            Hủy
          </button>
        </div>
      </form>
    </div>
  </div>
{/if}
