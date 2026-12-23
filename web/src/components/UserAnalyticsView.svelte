<script lang="ts">
  import { onMount } from 'svelte'
  import { api, type UserAnalyticsResponse } from '../api/client'
  import Card from '../lib/ui/Card.svelte'

  let period = $state('7d')
  let data = $state<UserAnalyticsResponse | null>(null)
  let loading = $state(true)
  let error = $state('')

  const periods = [
    { value: '7d', label: '7 ngày' },
    { value: '30d', label: '30 ngày' },
    { value: '90d', label: '90 ngày' },
    { value: 'today', label: 'Hôm nay' },
    { value: 'all', label: 'Tất cả' },
  ]

  async function load(nextPeriod = period) {
    period = nextPeriod
    loading = true
    error = ''
    try {
      data = await api.getUserAnalytics(period)
    } catch (err) {
      error = err instanceof Error ? err.message : String(err)
    } finally {
      loading = false
    }
  }

  onMount(() => {
    void load()
  })

  function fmtTokens(n: number): string {
    return new Intl.NumberFormat().format(n || 0)
  }

  function fmtCost(n: number): string {
    return '$' + (Number.isFinite(n) ? n : 0).toFixed(4)
  }

  function fmtTime(iso: string): string {
    const d = new Date(iso)
    if (Number.isNaN(d.getTime())) return iso
    return d.toLocaleString()
  }
</script>

<div class="flex flex-col gap-6">
  <div class="flex flex-wrap items-center justify-between gap-3">
    <div>
      <h1 class="text-lg font-semibold text-text-main">Sử dụng &amp; Phân tích của tôi</h1>
      <p class="text-xs text-text-muted">Chỉ tính các request gửi bằng khoá API của tài khoản này.</p>
    </div>
    <div class="flex gap-1 rounded-lg border border-border bg-surface p-1">
      {#each periods as p (p.value)}
        <button
          type="button"
          onclick={() => load(p.value)}
          class="rounded-md px-2.5 py-1 text-xs font-medium transition-colors cursor-pointer {period === p.value
            ? 'bg-brand-500 text-white'
            : 'text-text-muted hover:text-text-main hover:bg-surface-2'}"
        >
          {p.label}
        </button>
      {/each}
    </div>
  </div>

  {#if error}
    <div class="rounded-[10px] border border-error/40 bg-error/10 px-4 py-3 text-sm text-error" role="alert">{error}</div>
  {/if}

  {#if loading}
    <div class="rounded-2xl border border-border bg-surface p-6 text-sm text-text-muted">Đang tải…</div>
  {:else if data}
    <div class="grid grid-cols-2 gap-4 lg:grid-cols-4">
      <Card padding="md">
        <p class="font-code text-[10px] uppercase tracking-wider text-text-subtle">Requests</p>
        <p class="mt-2 text-2xl font-semibold text-text-main">{fmtTokens(data.requests)}</p>
        <p class="mt-1 text-xs text-text-muted">{fmtTokens(data.errors)} lỗi</p>
      </Card>
      <Card padding="md">
        <p class="font-code text-[10px] uppercase tracking-wider text-text-subtle">Tokens</p>
        <p class="mt-2 text-2xl font-semibold text-text-main">{fmtTokens(data.totalTokens)}</p>
        <p class="mt-1 text-xs text-text-muted">
          {fmtTokens(data.promptTokens)} vào · {fmtTokens(data.completionTokens)} ra
        </p>
      </Card>
      <Card padding="md">
        <p class="font-code text-[10px] uppercase tracking-wider text-text-subtle">Chi phí</p>
        <p class="mt-2 text-2xl font-semibold text-text-main">{fmtCost(data.cost)}</p>
        <p class="mt-1 text-xs text-text-muted">Trong kỳ {data.period}</p>
      </Card>
      <Card padding="md">
        <p class="font-code text-[10px] uppercase tracking-wider text-text-subtle">Model đã dùng</p>
        <p class="mt-2 text-2xl font-semibold text-text-main">{data.byModel.length}</p>
        <p class="mt-1 text-xs text-text-muted">Model khác nhau</p>
      </Card>
    </div>

    <Card padding="md" class="space-y-3">
      <h2 class="text-sm font-bold text-text-main">Theo model</h2>
      {#if data.byModel.length === 0}
        <p class="text-xs text-text-muted">Chưa có request nào trong kỳ này.</p>
      {:else}
        <div class="overflow-x-auto rounded-lg border border-border-subtle">
          <table class="w-full text-xs">
            <thead class="bg-surface-2 text-text-muted">
              <tr>
                <th class="px-3 py-2 text-left font-medium">Model</th>
                <th class="px-3 py-2 text-left font-medium">Nhà cung cấp</th>
                <th class="px-3 py-2 text-right font-medium">Requests</th>
                <th class="px-3 py-2 text-right font-medium">Tokens vào</th>
                <th class="px-3 py-2 text-right font-medium">Tokens ra</th>
                <th class="px-3 py-2 text-right font-medium">Chi phí</th>
              </tr>
            </thead>
            <tbody>
              {#each data.byModel as row (row.model + '|' + row.provider)}
                <tr class="border-t border-border-subtle">
                  <td class="px-3 py-2 font-mono text-text-main">{row.model}</td>
                  <td class="px-3 py-2 text-text-muted">{row.provider}</td>
                  <td class="px-3 py-2 text-right font-mono">{fmtTokens(row.requests)}</td>
                  <td class="px-3 py-2 text-right font-mono">{fmtTokens(row.promptTokens)}</td>
                  <td class="px-3 py-2 text-right font-mono">{fmtTokens(row.completionTokens)}</td>
                  <td class="px-3 py-2 text-right font-mono">{fmtCost(row.cost)}</td>
                </tr>
              {/each}
            </tbody>
          </table>
        </div>
      {/if}
    </Card>

    <Card padding="md" class="space-y-3">
      <h2 class="text-sm font-bold text-text-main">Request gần đây</h2>
      {#if data.recent.length === 0}
        <p class="text-xs text-text-muted">Chưa có request nào.</p>
      {:else}
        <div class="overflow-x-auto rounded-lg border border-border-subtle">
          <table class="w-full text-xs">
            <thead class="bg-surface-2 text-text-muted">
              <tr>
                <th class="px-3 py-2 text-left font-medium">Thời gian</th>
                <th class="px-3 py-2 text-left font-medium">Model</th>
                <th class="px-3 py-2 text-left font-medium">Trạng thái</th>
                <th class="px-3 py-2 text-right font-medium">Tokens</th>
                <th class="px-3 py-2 text-right font-medium">Chi phí</th>
              </tr>
            </thead>
            <tbody>
              {#each data.recent as row (row.timestamp + '|' + row.model + '|' + row.promptTokens + '|' + row.completionTokens)}
                <tr class="border-t border-border-subtle">
                  <td class="whitespace-nowrap px-3 py-2 font-mono text-text-subtle">{fmtTime(row.timestamp)}</td>
                  <td class="px-3 py-2 font-mono text-text-main">{row.model}</td>
                  <td class="px-3 py-2 text-text-muted">{row.status || 'ok'}</td>
                  <td class="px-3 py-2 text-right font-mono">{fmtTokens(row.promptTokens + row.completionTokens)}</td>
                  <td class="px-3 py-2 text-right font-mono">{fmtCost(row.cost)}</td>
                </tr>
              {/each}
            </tbody>
          </table>
        </div>
      {/if}
    </Card>
  {/if}
</div>
