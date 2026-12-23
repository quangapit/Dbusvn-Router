<script lang="ts">
  import { onMount } from 'svelte'
  import { Check, Copy, Eye, EyeOff, Loader2, ShieldCheck, Users, X } from 'lucide-svelte'
  import {
    api,
    type Combo,
    type ProviderConnection,
    type ProviderNode,
    type Settings,
    type UserAnalyticsResponse,
    type UserAPIKeyInfo,
  } from '../../api/client'
  import { copyToClipboard } from '../../lib/clipboard'
  import Button from '../../lib/ui/Button.svelte'
  import Modal from '../../lib/ui/Modal.svelte'
  import Toggle from '../../lib/ui/Toggle.svelte'
  import ModelPickerModal from '../combos/ModelPickerModal.svelte'

  interface Props {
    settings?: Settings
    embedded?: boolean
  }
  let { settings = {}, embedded = false }: Props = $props()

  type Account = {
    id: string
    username: string
    role: 'admin' | 'user'
    isActive: boolean
    createdAt: string
    updatedAt: string
    apiKey?: UserAPIKeyInfo | null
  }

  let accountsEnabled = $state(false)
  let hasBackupPassword = $state(false)
  let accounts = $state<Account[]>([])
  let loading = $state(false)
  let error = $state('')
  let notice = $state('')

  let enableOpen = $state(false)
  let enableUsername = $state('admin')
  let enablePassword = $state('')
  let enableConfirm = $state('')
  let enableBusy = $state(false)

  let manageOpen = $state(false)
  let newUsername = $state('')
  let newPassword = $state('')
  let newRole = $state<'admin' | 'user'>('user')
  let createBusy = $state(false)
  let rowBusy = $state('')

  let keyOpen = $state(false)
  let keyAccount = $state<Account | null>(null)
  let keyLoading = $state(false)
  let keySaving = $state(false)
  let keyModels = $state<string[]>([])
  let keyModelDraft = $state('')
  let keyPatternOpen = $state(false)
  let keyModelsLoading = $state(false)
  let keyPickerOpen = $state(false)
  let pickerConnections = $state<ProviderConnection[]>([])
  let pickerProviderNodes = $state<ProviderNode[]>([])
  let pickerCombos = $state<Combo[]>([])
  let keyTokenQuota = $state(0)
  let keyExpiresLocal = $state('')
  let keyRefreshDays = $state(0)
  let keyRefreshHours = $state(0)
  let keySecret = $state('')
  let keyShowSecret = $state(false)
  let keyInfo = $state<UserAPIKeyInfo | null>(null)
  let copiedKey = $state(false)
  let keyList = $state<UserAPIKeyInfo[]>([])
  let keyPrimaryId = $state('')
  let keyEditingId = $state('')
  let keyName = $state('')
  let keyDeleting = $state('')

  let usageOpen = $state(false)
  let usageAccount = $state<Account | null>(null)
  let usageLoading = $state(false)
  let usagePeriod = $state('7d')
  let usageData = $state<UserAnalyticsResponse | null>(null)

  let backupOpen = $state(false)
  let backupCurrent = $state('')
  let backupNew = $state('')
  let backupConfirm = $state('')
  let backupBusy = $state(false)

  $effect(() => {
    if (typeof settings.accountsEnabled === 'boolean') accountsEnabled = settings.accountsEnabled
    if (typeof settings.hasBackupPassword === 'boolean') hasBackupPassword = settings.hasBackupPassword
  })

  onMount(() => {
    void refreshAccounts()
    if (typeof settings.hasBackupPassword !== 'boolean') {
      api
        .getSettings()
        .then((res) => {
          if (typeof res.hasBackupPassword === 'boolean') hasBackupPassword = res.hasBackupPassword
        })
        .catch(() => {})
    }
  })

  function fmtTokens(n: number): string {
    return new Intl.NumberFormat().format(n || 0)
  }

  function fmtDate(iso: string): string {
    if (!iso) return ''
    const d = new Date(iso)
    return Number.isNaN(d.getTime()) ? iso : d.toLocaleString()
  }

  function refreshLabel(days: number, hours: number): string {
    const parts: string[] = []
    if (days > 0) parts.push(`${days} ngày`)
    if (hours > 0) parts.push(`${hours} giờ`)
    return parts.join(' ')
  }

  function toLocalInput(iso: string): string {
    if (!iso) return ''
    const d = new Date(iso)
    if (Number.isNaN(d.getTime())) return ''
    const pad = (v: number) => String(v).padStart(2, '0')
    return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T${pad(d.getHours())}:${pad(d.getMinutes())}`
  }

  function fromLocalInput(value: string): string {
    if (!value) return ''
    const d = new Date(value)
    return Number.isNaN(d.getTime()) ? '' : d.toISOString()
  }

  async function refreshAccounts() {
    loading = true
    error = ''
    try {
      const res = await api.getAccounts()
      accountsEnabled = res.enabled
      accounts = (res.users ?? []) as Account[]
    } catch (err) {
      error = err instanceof Error ? err.message : String(err)
    } finally {
      loading = false
    }
  }

  function submitEnable() {
    error = ''
    if (enablePassword.length < 8) {
      error = 'Password must be at least 8 characters'
      return
    }
    if (enablePassword !== enableConfirm) {
      error = 'Passwords do not match'
      return
    }
    enableBusy = true
    api
      .enableAccounts(enableUsername.trim() || 'admin', enablePassword)
      .then(() => {
        accountsEnabled = true
        enableOpen = false
        enablePassword = ''
        enableConfirm = ''
        notice = 'Account login is enabled. Next login uses the admin account you just created.'
        void refreshAccounts()
      })
      .catch((err) => {
        error = err instanceof Error ? err.message : String(err)
      })
      .finally(() => {
        enableBusy = false
      })
  }

  function disableAccounts() {
    if (!window.confirm('Disable account login and remove ALL accounts and their issued API keys? Master-password login returns and every session is signed out.')) return
    error = ''
    api
      .disableAccounts()
      .then(() => {
        accountsEnabled = false
        accounts = []
        window.location.reload()
      })
      .catch((err) => {
        error = err instanceof Error ? err.message : String(err)
      })
  }

  function openManage() {
    error = ''
    notice = ''
    manageOpen = true
    void refreshAccounts()
  }

  function createAccount() {
    error = ''
    if (newPassword.length < 8) {
      error = 'Password must be at least 8 characters'
      return
    }
    createBusy = true
    api
      .createAccount(newUsername.trim(), newPassword, newRole)
      .then(() => {
        newUsername = ''
        newPassword = ''
        newRole = 'user'
        notice = 'Account created'
        void refreshAccounts()
      })
      .catch((err) => {
        error = err instanceof Error ? err.message : String(err)
      })
      .finally(() => {
        createBusy = false
      })
  }

  function toggleActive(account: Account) {
    error = ''
    rowBusy = account.id
    api
      .updateAccount(account.id, { isActive: !account.isActive })
      .then(() => refreshAccounts())
      .catch((err) => {
        error = err instanceof Error ? err.message : String(err)
      })
      .finally(() => {
        rowBusy = ''
      })
  }

  function changeRole(account: Account, event: Event) {
    const role = (event.currentTarget as HTMLSelectElement).value as 'admin' | 'user'
    if (role === account.role) return
    error = ''
    rowBusy = account.id
    api
      .updateAccount(account.id, { role })
      .then(() => refreshAccounts())
      .catch((err) => {
        error = err instanceof Error ? err.message : String(err)
      })
      .finally(() => {
        rowBusy = ''
      })
  }

  function resetPassword(account: Account) {
    const value = window.prompt(`New password for ${account.username} (at least 8 characters)`)
    if (!value) return
    if (value.length < 8) {
      error = 'Password must be at least 8 characters'
      return
    }
    error = ''
    rowBusy = account.id
    api
      .updateAccount(account.id, { password: value })
      .then(() => {
        notice = `Password updated for ${account.username}`
        void refreshAccounts()
      })
      .catch((err) => {
        error = err instanceof Error ? err.message : String(err)
      })
      .finally(() => {
        rowBusy = ''
      })
  }

  function removeAccount(account: Account) {
    if (!window.confirm(`Delete account "${account.username}" and its issued API key?`)) return
    error = ''
    rowBusy = account.id
    api
      .deleteAccount(account.id)
      .then(() => {
        notice = `Deleted ${account.username}`
        void refreshAccounts()
      })
      .catch((err) => {
        error = err instanceof Error ? err.message : String(err)
      })
      .finally(() => {
        rowBusy = ''
      })
  }

  function selectKeyForEdit(key: UserAPIKeyInfo) {
    keyEditingId = key.id
    keyInfo = key
    keyName = key.name || ''
    keySecret = key.key || ''
    keyShowSecret = false
    keyModels = [...(key.allowedModels || [])]
    keyModelDraft = ''
    keyPatternOpen = false
    keyTokenQuota = key.tokenQuota || 0
    keyExpiresLocal = toLocalInput(key.expiresAt || '')
    keyRefreshDays = key.refreshDays || 0
    keyRefreshHours = key.refreshHours || 0
  }

  function startNewKey() {
    keyEditingId = '__new__'
    keyInfo = null
    keyName = ''
    keySecret = ''
    keyShowSecret = false
    keyModels = []
    keyModelDraft = ''
    keyPatternOpen = false
    keyTokenQuota = 0
    keyExpiresLocal = ''
    keyRefreshDays = 0
    keyRefreshHours = 0
    error = ''
    notice = ''
  }

  async function loadKeyList(accountId: string, preferId = '') {
    const res = await api.listAccountApiKeys(accountId)
    keyList = res.keys || []
    keyPrimaryId = res.primaryKeyId || ''
    const target =
      keyList.find((k) => k.id === preferId) ||
      keyList.find((k) => k.id === keyPrimaryId) ||
      keyList.find((k) => k.isPrimary) ||
      keyList[0]
    if (target) selectKeyForEdit(target)
  }

  async function openKeySettings(account: Account) {
    keyAccount = account
    keyOpen = true
    keyLoading = true
    error = ''
    notice = ''
    keyList = []
    keyPrimaryId = ''
    keyEditingId = ''
    keyShowSecret = false
    keySecret = ''
    keyInfo = null
    try {
      await loadKeyList(account.id)
    } catch (err) {
      error = err instanceof Error ? err.message : String(err)
    } finally {
      keyLoading = false
      void refreshAccounts()
    }
  }

  async function loadKeyModels() {
    if (!keyAccount) return
    keyModelsLoading = true
    error = ''
    try {
      const res = await api.listAccountApiKeys(keyAccount.id)
      keyList = res.keys || []
      keyPrimaryId = res.primaryKeyId || ''
      const current = keyList.find((k) => k.id === keyEditingId)
      if (current) selectKeyForEdit(current)
    } catch (err) {
      error = err instanceof Error ? err.message : String(err)
    } finally {
      keyModelsLoading = false
    }
  }

  async function deleteKey(key: UserAPIKeyInfo) {
    if (!keyAccount || key.isPrimary) return
    if (!window.confirm(`Xoá khoá "${key.name || key.keyDisplay}"?`)) return
    keyDeleting = key.id
    error = ''
    notice = ''
    try {
      await api.deleteAccountApiKey(keyAccount.id, key.id)
      notice = `Đã xoá khoá ${key.name || key.keyDisplay}`
      const keep = keyEditingId === key.id ? '' : keyEditingId
      await loadKeyList(keyAccount.id, keep)
      void refreshAccounts()
    } catch (err) {
      error = err instanceof Error ? err.message : String(err)
    } finally {
      keyDeleting = ''
    }
  }

  async function openKeyPicker() {
    keyPickerOpen = true
    const [nodes, conns, combos] = await Promise.all([
      api.getProviderNodes().catch(() => [] as ProviderNode[]),
      api.getConnections().catch(() => [] as ProviderConnection[]),
      api.getCombos().catch(() => [] as Combo[]),
    ])
    pickerProviderNodes = nodes
    pickerConnections = conns
    pickerCombos = combos
  }

  function selectKeyModel(value: string) {
    if (!keyModels.includes(value)) keyModels = [...keyModels, value]
  }

  function deselectKeyModel(value: string) {
    keyModels = keyModels.filter((m) => m !== value)
  }

  function addKeyPattern() {
    const value = keyModelDraft.trim()
    if (!value || keyModels.includes(value)) return
    keyModels = [...keyModels, value]
    keyModelDraft = ''
  }

  async function saveKeySettings(rotateNow = false) {
    if (!keyAccount) return
    keySaving = true
    error = ''
    notice = ''
    try {
      const payload = {
        name: keyName.trim(),
        allowedModels: keyModels,
        tokenQuota: Math.max(0, Math.round(Number(keyTokenQuota) || 0)),
        expiresAt: fromLocalInput(keyExpiresLocal),
        refreshDays: Math.max(0, Math.round(Number(keyRefreshDays) || 0)),
        refreshHours: Math.max(0, Math.round(Number(keyRefreshHours) || 0)),
        rotateNow,
      }
      if (!payload.name) {
        error = 'Tên khoá là bắt buộc'
        return
      }
      const res =
        keyEditingId === '__new__'
          ? await api.createAccountApiKey(keyAccount.id, payload)
          : await api.updateAccountApiKey(keyAccount.id, keyEditingId, payload)
      const saved = res.apiKey
      notice =
        keyEditingId === '__new__'
          ? `Đã tạo khoá ${saved.name} cho ${keyAccount.username}`
          : rotateNow
            ? `Token rotated for ${keyAccount.username}`
            : `Key settings saved for ${keyAccount.username}`
      await loadKeyList(keyAccount.id, saved.id)
      void refreshAccounts()
    } catch (err) {
      error = err instanceof Error ? err.message : String(err)
    } finally {
      keySaving = false
    }
  }

  function copyIssuedKey() {
    if (!keySecret) return
    copyToClipboard(keySecret)
    copiedKey = true
    setTimeout(() => (copiedKey = false), 1500)
  }

  async function loadAccountUsage(period = usagePeriod) {
    if (!usageAccount) return
    usagePeriod = period
    usageLoading = true
    error = ''
    try {
      usageData = await api.getAccountUsage(usageAccount.id, period)
    } catch (err) {
      error = err instanceof Error ? err.message : String(err)
    } finally {
      usageLoading = false
    }
  }

  function openUsage(account: Account) {
    usageAccount = account
    usageData = null
    usageOpen = true
    void loadAccountUsage('7d')
  }

  function openBackupModal() {
    error = ''
    notice = ''
    backupCurrent = ''
    backupNew = ''
    backupConfirm = ''
    backupOpen = true
  }

  function saveBackupPassword() {
    error = ''
    if (hasBackupPassword && !backupCurrent) {
      error = 'Current backup password is required'
      return
    }
    if (backupNew.length < 8) {
      error = 'Backup password must be at least 8 characters'
      return
    }
    if (backupNew !== backupConfirm) {
      error = 'Backup passwords do not match'
      return
    }
    backupBusy = true
    api
      .setBackupPassword(hasBackupPassword ? backupCurrent : '', backupNew)
      .then((res) => {
        hasBackupPassword = !!res.configured
        backupOpen = false
        backupCurrent = ''
        backupNew = ''
        backupConfirm = ''
        notice = 'Backup password saved'
      })
      .catch((err) => {
        error = err instanceof Error ? err.message : String(err)
      })
      .finally(() => {
        backupBusy = false
      })
  }

  function removeBackupPassword() {
    error = ''
    if (!backupCurrent) {
      error = 'Current backup password is required'
      return
    }
    backupBusy = true
    api
      .setBackupPassword(backupCurrent, '')
      .then(() => {
        hasBackupPassword = false
        backupOpen = false
        backupCurrent = ''
        notice = 'Backup password removed'
      })
      .catch((err) => {
        error = err instanceof Error ? err.message : String(err)
      })
      .finally(() => {
        backupBusy = false
      })
  }
</script>

<div class={embedded ? 'space-y-4 pt-4 border-t border-border/60' : 'rounded-2xl border border-border bg-surface p-4 shadow-sm space-y-4'}>
  <div class="flex items-center justify-between pb-2 border-b border-border">
    <div class="flex items-center gap-2">
      <Users class="w-4 h-4 text-brand-500" />
      <h2 class="text-sm font-bold text-text-main">Account Login & Backup Password</h2>
    </div>
    <span class="text-[11px] px-2 py-0.5 rounded font-medium {accountsEnabled ? 'bg-success/15 text-success' : 'bg-surface-3 text-text-muted'}">
      {accountsEnabled ? 'Installed' : 'Not installed'}
    </span>
  </div>

  {#if error}
    <p class="text-xs text-red-500" role="alert">{error}</p>
  {/if}
  {#if notice}
    <p class="text-xs text-success">{notice}</p>
  {/if}

  <div class="space-y-2">
    <div class="flex items-start justify-between gap-3">
      <div class="min-w-0">
        <p class="text-xs font-semibold text-text-main">Username / password accounts</p>
        <p class="text-[11px] text-text-subtle leading-relaxed">
          Optional module — off by default. When enabled, dashboard login uses the admin/user
          accounts created below instead of the master password. Admin has every permission;
          user can only open Usage &amp; Analytics and their own Endpoint &amp; Key page.
        </p>
      </div>
    </div>
    {#if accountsEnabled}
      <div class="flex flex-wrap gap-2">
        <Button variant="primary" size="sm" onclick={openManage}>Manage accounts ({accounts.length})</Button>
        <Button variant="outline" size="sm" onclick={disableAccounts}>Disable &amp; remove accounts</Button>
      </div>
    {:else}
      <Button variant="primary" size="sm" onclick={() => (enableOpen = true)}>Enable account login</Button>
    {/if}
  </div>

  <div class="pt-3 border-t border-border/60 space-y-2">
    <div class="flex items-center justify-between gap-3">
      <div class="min-w-0">
        <p class="text-xs font-semibold text-text-main flex items-center gap-1.5">
          <ShieldCheck class="w-3.5 h-3.5 text-brand-500" />
          Backup password (level 2)
        </p>
        <p class="text-[11px] text-text-subtle leading-relaxed">
          Dedicated password required to download or import a database backup. When set, the
          master/account password alone cannot export the backup.
        </p>
      </div>
      <span class="text-[11px] px-2 py-0.5 rounded font-medium {hasBackupPassword ? 'bg-success/15 text-success' : 'bg-surface-3 text-text-muted'}">
        {hasBackupPassword ? 'Configured' : 'Not set'}
      </span>
    </div>
    <Button variant="outline" size="sm" onclick={openBackupModal}>
      {hasBackupPassword ? 'Change backup password' : 'Set backup password'}
    </Button>
  </div>
</div>

<Modal isOpen={enableOpen} title="Enable account login" onClose={() => (enableOpen = false)} size="sm">
  <form
    class="space-y-3"
    onsubmit={(e) => {
      e.preventDefault()
      submitEnable()
    }}
  >
    <p class="text-xs text-text-muted">
      This creates the first admin account. The master password remains as recovery for
      disabling accounts or CLI use.
    </p>
    <div class="space-y-1">
      <label for="enable-admin-username" class="block text-[11px] font-semibold text-text-muted">Admin username</label>
      <input
        id="enable-admin-username"
        type="text"
        bind:value={enableUsername}
        placeholder="admin"
        class="w-full px-3 py-1.5 rounded-lg bg-bg border border-border text-xs font-mono text-text-main focus:outline-none focus:border-brand-500"
        required
      />
    </div>
    <div class="space-y-1">
      <label for="enable-admin-password" class="block text-[11px] font-semibold text-text-muted">Admin password</label>
      <input
        id="enable-admin-password"
        type="password"
        bind:value={enablePassword}
        placeholder="At least 8 characters"
        class="w-full px-3 py-1.5 rounded-lg bg-bg border border-border text-xs font-mono text-text-main focus:outline-none focus:border-brand-500"
        required
      />
    </div>
    <div class="space-y-1">
      <label for="enable-admin-confirm" class="block text-[11px] font-semibold text-text-muted">Confirm password</label>
      <input
        id="enable-admin-confirm"
        type="password"
        bind:value={enableConfirm}
        placeholder="Repeat the password"
        class="w-full px-3 py-1.5 rounded-lg bg-bg border border-border text-xs font-mono text-text-main focus:outline-none focus:border-brand-500"
        required
      />
    </div>
    <div class="flex justify-end gap-2 pt-2">
      <Button variant="ghost" size="sm" onclick={() => (enableOpen = false)} disabled={enableBusy}>Cancel</Button>
      <Button variant="primary" size="sm" type="submit" loading={enableBusy}>Enable</Button>
    </div>
  </form>
</Modal>

<Modal isOpen={manageOpen} title="Accounts" onClose={() => (manageOpen = false)} size="xl">
  <div class="space-y-4">
    {#if error}
      <p class="text-xs text-red-500" role="alert">{error}</p>
    {/if}
    {#if notice}
      <p class="text-xs text-success">{notice}</p>
    {/if}
    <form
      class="grid grid-cols-1 gap-2 sm:grid-cols-4 sm:items-end"
      onsubmit={(e) => {
        e.preventDefault()
        createAccount()
      }}
    >
      <div class="space-y-1">
        <label for="new-account-username" class="block text-[11px] font-semibold text-text-muted">Username</label>
        <input
          id="new-account-username"
          type="text"
          bind:value={newUsername}
          placeholder="username"
          class="w-full px-2.5 py-1.5 rounded-lg bg-bg border border-border text-xs font-mono text-text-main focus:outline-none focus:border-brand-500"
          required
        />
      </div>
      <div class="space-y-1">
        <label for="new-account-password" class="block text-[11px] font-semibold text-text-muted">Password</label>
        <input
          id="new-account-password"
          type="password"
          bind:value={newPassword}
          placeholder="min 8 chars"
          class="w-full px-2.5 py-1.5 rounded-lg bg-bg border border-border text-xs font-mono text-text-main focus:outline-none focus:border-brand-500"
          required
        />
      </div>
      <div class="space-y-1">
        <label for="new-account-role" class="block text-[11px] font-semibold text-text-muted">Role</label>
        <select
          id="new-account-role"
          bind:value={newRole}
          class="w-full px-2.5 py-1.5 rounded-lg bg-bg border border-border text-xs text-text-main focus:outline-none focus:border-brand-500"
        >
          <option value="user">User (Usage &amp; Analytics + Endpoint &amp; Key)</option>
          <option value="admin">Admin (all permissions)</option>
        </select>
      </div>
      <Button variant="primary" size="sm" type="submit" loading={createBusy}>Add account</Button>
    </form>

    {#if loading}
      <p class="text-xs text-text-muted">Loading…</p>
    {:else if accounts.length === 0}
      <p class="text-xs text-text-muted">No accounts yet.</p>
    {:else}
      <div class="overflow-x-auto rounded-lg border border-border-subtle">
        <table class="w-full text-xs">
          <thead class="bg-surface-2 text-text-muted">
            <tr>
              <th class="px-3 py-2 text-left font-medium">Username</th>
              <th class="px-3 py-2 text-left font-medium">Role</th>
              <th class="px-3 py-2 text-left font-medium">Active</th>
              <th class="px-3 py-2 text-left font-medium">Issued key / usage</th>
              <th class="px-3 py-2 text-right font-medium">Actions</th>
            </tr>
          </thead>
          <tbody>
            {#each accounts as account (account.id)}
              <tr class="border-t border-border-subtle">
                <td class="px-3 py-2 font-mono text-text-main">{account.username}</td>
                <td class="px-3 py-2">
                  <select
                    value={account.role}
                    disabled={rowBusy === account.id}
                    onchange={(e) => changeRole(account, e)}
                    class="px-2 py-1 rounded border border-border bg-bg text-xs text-text-main"
                  >
                    <option value="user">User</option>
                    <option value="admin">Admin</option>
                  </select>
                </td>
                <td class="px-3 py-2">
                  <Toggle
                    size="sm"
                    checked={account.isActive}
                    disabled={rowBusy === account.id}
                    onChange={() => toggleActive(account)}
                  />
                </td>
                <td class="px-3 py-2">
                  {#if account.apiKey}
                    <div class="font-mono text-text-main">
                      {fmtTokens(account.apiKey.usedTokens)}/{account.apiKey.tokenQuota > 0 ? fmtTokens(account.apiKey.tokenQuota) : '∞'} tokens
                    </div>
                    <div class="text-[10px] text-text-subtle">
                      {account.apiKey.unrestricted ? 'Tất cả model' : `${account.apiKey.allowedModels.length} model`}{#if account.apiKey.expiresAt}
                        · hết hạn {fmtDate(account.apiKey.expiresAt)}{/if}{#if account.apiKey.refreshDays > 0 || account.apiKey.refreshHours > 0}
                        · làm mới/{refreshLabel(account.apiKey.refreshDays, account.apiKey.refreshHours || 0)}{/if}{#if (account.apiKeyCount || 1) > 1}
                        · {account.apiKeyCount} khoá{/if}
                    </div>
                  {:else if account.role === 'user'}
                    <span class="text-text-subtle">Chưa cấp khoá</span>
                  {:else}
                    <span class="text-text-subtle">—</span>
                  {/if}
                </td>
                <td class="px-3 py-2 text-right whitespace-nowrap">
                  <button
                    type="button"
                    onclick={() => openKeySettings(account)}
                    disabled={rowBusy === account.id}
                    class="text-brand-500 hover:underline disabled:opacity-50 cursor-pointer"
                  >
                    Key settings
                  </button>
                  <button
                    type="button"
                    onclick={() => openUsage(account)}
                    disabled={rowBusy === account.id || account.role !== 'user'}
                    class="ml-3 text-brand-500 hover:underline disabled:opacity-50 cursor-pointer"
                  >
                    Usage
                  </button>
                  <button
                    type="button"
                    onclick={() => resetPassword(account)}
                    disabled={rowBusy === account.id}
                    class="ml-3 text-text-muted hover:underline disabled:opacity-50 cursor-pointer"
                  >
                    Reset password
                  </button>
                  <button
                    type="button"
                    onclick={() => removeAccount(account)}
                    disabled={rowBusy === account.id}
                    class="ml-3 text-red-600 dark:text-red-400 hover:underline disabled:opacity-50 cursor-pointer"
                  >
                    Delete
                  </button>
                </td>
              </tr>
            {/each}
          </tbody>
        </table>
      </div>
    {/if}
    <p class="text-[11px] text-text-subtle">
      Users cannot open Providers or edit Settings. Admin can create multiple keys per account with
      “Key settings”; each key has its own allowed models, token limit, expiry and refresh. Users can
      also create named keys that inherit the limits of the admin-issued primary key.
    </p>
  </div>
</Modal>

<Modal isOpen={keyOpen} title={keyAccount ? `Key settings — ${keyAccount.username}` : 'Key settings'} onClose={() => (keyOpen = false)} size="lg">
  {#if keyLoading}
    <p class="text-xs text-text-muted">Loading…</p>
  {:else if keyAccount}
    <div class="mb-4 space-y-2">
      <div class="flex items-center justify-between gap-2">
        <p class="text-xs font-semibold text-text-main">Các khoá của tài khoản ({keyList.length})</p>
        <button
          type="button"
          onclick={startNewKey}
          class="rounded-lg border border-border bg-surface-2 px-2.5 py-1.5 text-[11px] text-text-main hover:border-brand-500/40 cursor-pointer"
        >
          + Thêm khoá mới
        </button>
      </div>
      <div class="space-y-1.5">
        {#each keyList as key (key.id)}
          <div
            class="flex flex-wrap items-center gap-2 rounded-lg border px-2.5 py-2 {keyEditingId === key.id
              ? 'border-brand-500/50 bg-brand-500/5'
              : 'border-border-subtle bg-surface-2'}"
          >
            <div class="min-w-0 flex-1">
              <div class="flex flex-wrap items-center gap-1.5">
                <span class="truncate text-xs font-semibold text-text-main">{key.name || '—'}</span>
                {#if key.isPrimary}
                  <span class="rounded bg-brand-500/15 px-1.5 py-0.5 text-[10px] font-medium text-brand-500">Chính</span>
                {/if}
                <span class="rounded bg-surface-3 px-1.5 py-0.5 text-[10px] text-text-muted">
                  {key.createdBy === 'user' ? 'User tạo' : 'Admin tạo'}
                </span>
                {#if !key.isActive}
                  <span class="rounded bg-warning/15 px-1.5 py-0.5 text-[10px] text-warning">Đã tắt</span>
                {/if}
              </div>
              <div class="mt-0.5 flex flex-wrap items-center gap-x-2 gap-y-0.5 text-[10px] text-text-subtle">
                <span class="font-mono">{key.keyDisplay}</span>
                <span>{key.unrestricted ? 'Tất cả model' : `${key.allowedModels.length} model`}</span>
                <span>{key.tokenQuota > 0 ? `${fmtTokens(key.usedTokens)}/${fmtTokens(key.tokenQuota)} tokens` : `${fmtTokens(key.usedTokens)} tokens`}</span>
                {#if key.expiresAt}<span>hết hạn {fmtDate(key.expiresAt)}</span>{/if}
                {#if key.refreshDays > 0 || (key.refreshHours || 0) > 0}
                  <span>làm mới/{refreshLabel(key.refreshDays, key.refreshHours || 0)}</span>
                {/if}
              </div>
            </div>
            <div class="flex shrink-0 items-center gap-2">
              <button
                type="button"
                onclick={() => selectKeyForEdit(key)}
                class="text-[11px] text-brand-500 hover:underline cursor-pointer"
              >
                Sửa
              </button>
              {#if !key.isPrimary}
                <button
                  type="button"
                  onclick={() => deleteKey(key)}
                  disabled={keyDeleting === key.id}
                  class="text-[11px] text-red-600 hover:underline disabled:opacity-50 dark:text-red-400 cursor-pointer"
                >
                  Xoá
                </button>
              {/if}
            </div>
          </div>
        {/each}
      </div>
    </div>

    <form
      class="space-y-4"
      onsubmit={(e) => {
        e.preventDefault()
        void saveKeySettings(false)
      }}
    >
      <div class="space-y-2 rounded-lg border border-border-subtle bg-surface-2 p-3">
        <p class="text-xs font-semibold text-text-main">
          {keyEditingId === '__new__' ? 'Khoá mới' : 'Endpoint & khoá đang chọn'}
        </p>
        {#if keyEditingId !== '__new__'}
        <p class="font-mono text-[11px] text-text-main break-all">{window.location.origin}/v1</p>
        <div class="flex items-center gap-2">
          <code class="flex-1 truncate rounded border border-border bg-bg px-2 py-1.5 font-mono text-[11px] text-text-main">
            {keyShowSecret && keySecret ? keySecret : keyInfo?.keyDisplay || keySecret || '—'}
          </code>
          <button
            type="button"
            onclick={() => (keyShowSecret = !keyShowSecret)}
            class="rounded border border-border bg-surface px-2 py-1.5 text-text-muted hover:text-text-main cursor-pointer"
            title={keyShowSecret ? 'Ẩn key' : 'Hiện key'}
          >
            {#if keyShowSecret}<EyeOff class="w-3.5 h-3.5" />{:else}<Eye class="w-3.5 h-3.5" />{/if}
          </button>
          <button
            type="button"
            onclick={copyIssuedKey}
            disabled={!keySecret}
            class="inline-flex items-center gap-1 rounded border border-border bg-surface px-2 py-1.5 text-xs text-text-main hover:border-brand-500/40 disabled:opacity-50 cursor-pointer"
          >
            {#if copiedKey}<Check class="w-3.5 h-3.5 text-success" />{:else}<Copy class="w-3.5 h-3.5" />{/if}
            {copiedKey ? 'Đã chép' : 'Chép'}
          </button>
        </div>
        {#if keyInfo}
          <p class="text-[11px] text-text-muted">
            Đã dùng {fmtTokens(keyInfo.usedTokens)}/{keyInfo.tokenQuota > 0 ? fmtTokens(keyInfo.tokenQuota) : '∞'} tokens
          </p>
        {/if}
        {:else}
        <p class="text-[11px] text-text-muted">Nhập tên khoá và cấu hình giới hạn, sau đó bấm tạo khoá.</p>
        {/if}
      </div>

      <div class="space-y-1">
        <label for="key-name" class="block text-[11px] font-semibold text-text-muted">Tên khoá (ghi nhớ)</label>
        <input
          id="key-name"
          type="text"
          maxlength="100"
          bind:value={keyName}
          placeholder="Ví dụ: khoá cho điện thoại"
          class="w-full rounded-lg border border-border bg-bg px-3 py-1.5 text-xs text-text-main focus:outline-none focus:border-brand-500"
          required
        />
      </div>

      <section class="space-y-3">
        <div class="flex items-start justify-between gap-3">
          <div>
            <h3 class="font-headline text-xs font-bold text-text-main">Model access</h3>
            <p class="text-text-subtle mt-0.5 text-[11px]">
              The models this key may call. An empty list allows every model.
            </p>
          </div>
          <button
            type="button"
            onclick={loadKeyModels}
            disabled={keyModelsLoading}
            class="shrink-0 px-2.5 py-1.5 rounded-lg border border-border text-[11px] text-text-muted hover:text-text-main hover:border-brand-500/40 transition cursor-pointer disabled:opacity-50"
          >
            {#if keyModelsLoading}
              <Loader2 class="w-3.5 h-3.5 animate-spin inline" />
            {:else}
              Reload
            {/if}
          </button>
        </div>

        <button
          type="button"
          onclick={openKeyPicker}
          class="w-full px-3 py-2 rounded-lg bg-surface-2 border border-border text-[11px] text-text-main hover:border-brand-500/40 transition cursor-pointer"
        >
          Choose from the models this gateway publishes
        </button>

        {#if keyModels.length > 0}
          <div class="flex flex-wrap gap-1.5">
            {#each keyModels as pattern, i (pattern)}
              <span
                class="inline-flex items-center gap-1.5 px-2 py-1 rounded-lg bg-brand-500/10 border border-brand-500/25 font-code text-[11px] text-brand-500"
              >
                {pattern}
                <button
                  type="button"
                  onclick={() => (keyModels = keyModels.filter((_, idx) => idx !== i))}
                  aria-label="Remove {pattern}"
                  class="hover:text-danger transition cursor-pointer"
                >
                  <X class="w-3 h-3" />
                </button>
              </span>
            {/each}
          </div>
        {:else}
          <p class="text-text-subtle font-code text-[11px]">
            {#if keyModelsLoading}Loading allowlist…{:else}No allowlist — every model is allowed.{/if}
          </p>
        {/if}

        <button
          type="button"
          onclick={() => (keyPatternOpen = !keyPatternOpen)}
          class="self-start text-[11px] text-text-subtle hover:text-text-main transition cursor-pointer"
        >
          {keyPatternOpen ? 'Hide pattern input' : 'Add a pattern instead'}
        </button>

        {#if keyPatternOpen}
          <div class="flex gap-2">
            <input
              type="text"
              bind:value={keyModelDraft}
              onkeydown={(e) => e.key === 'Enter' && (e.preventDefault(), addKeyPattern())}
              placeholder="e.g. gpt-4o or claude-*"
              class="flex-1 bg-surface border border-border rounded-lg px-3 py-2 font-code text-[11px] text-text-main focus:outline-none focus:border-brand-500"
            />
            <button
              type="button"
              onclick={addKeyPattern}
              class="px-3 py-2 rounded-lg bg-surface-3 border border-border text-[11px] text-text-main hover:border-brand-500/40 transition cursor-pointer"
            >
              Add
            </button>
          </div>
          <p class="text-text-subtle text-[11px]">
            Patterns may use <span class="font-code">*</span> per segment, and
            <span class="font-code">!</span> or <span class="font-code">-</span> denies a model.
          </p>
        {/if}
      </section>

      <div class="grid grid-cols-1 gap-3 sm:grid-cols-2">
        <div class="space-y-1">
          <label for="key-token-quota" class="block text-[11px] font-semibold text-text-muted">Giới hạn token (0 = không giới hạn)</label>
          <input
            id="key-token-quota"
            type="number"
            min="0"
            bind:value={keyTokenQuota}
            class="w-full rounded-lg border border-border bg-bg px-3 py-1.5 font-mono text-xs text-text-main focus:outline-none focus:border-brand-500"
          />
        </div>
        <div class="space-y-1">
          <label for="key-expires" class="block text-[11px] font-semibold text-text-muted">Ngày hết hạn (trống = không hết hạn)</label>
          <input
            id="key-expires"
            type="datetime-local"
            bind:value={keyExpiresLocal}
            class="w-full rounded-lg border border-border bg-bg px-3 py-1.5 text-xs text-text-main focus:outline-none focus:border-brand-500"
          />
        </div>
        <div class="space-y-1">
          <label for="key-refresh-days" class="block text-[11px] font-semibold text-text-muted">Tự làm mới token sau (ngày, 0 = không dùng)</label>
          <input
            id="key-refresh-days"
            type="number"
            min="0"
            max="3650"
            bind:value={keyRefreshDays}
            class="w-full rounded-lg border border-border bg-bg px-3 py-1.5 font-mono text-xs text-text-main focus:outline-none focus:border-brand-500"
          />
        </div>
        <div class="space-y-1">
          <label for="key-refresh-hours" class="block text-[11px] font-semibold text-text-muted">Tự làm mới token sau (giờ)</label>
          <input
            id="key-refresh-hours"
            type="number"
            min="0"
            max="87600"
            bind:value={keyRefreshHours}
            placeholder="Ví dụ: 1 = 1 giờ"
            class="w-full rounded-lg border border-border bg-bg px-3 py-1.5 font-mono text-xs text-text-main focus:outline-none focus:border-brand-500"
          />
        </div>
      </div>
      {#if keyInfo?.nextRefreshAt}
        <p class="text-[11px] text-text-subtle">Lần làm mới kế tiếp: {fmtDate(keyInfo.nextRefreshAt)}</p>
      {/if}
      {#if error}
        <p class="text-xs text-red-500" role="alert">{error}</p>
      {/if}
      {#if notice}
        <p class="text-xs text-success">{notice}</p>
      {/if}
      <div class="flex flex-wrap justify-end gap-2 pt-2">
        <Button variant="ghost" size="sm" onclick={() => (keyOpen = false)} disabled={keySaving}>Đóng</Button>
        {#if keyEditingId !== '__new__'}
          <Button variant="outline" size="sm" onclick={() => saveKeySettings(true)} disabled={keySaving}>Làm mới token ngay</Button>
        {/if}
        <Button variant="primary" size="sm" type="submit" loading={keySaving}>
          {keyEditingId === '__new__' ? 'Tạo khoá' : 'Lưu cấu hình khoá'}
        </Button>
      </div>
    </form>
  {/if}
</Modal>

<Modal isOpen={usageOpen} title={usageAccount ? `Usage — ${usageAccount.username}` : 'Usage'} onClose={() => (usageOpen = false)} size="xl">
  <div class="space-y-4">
    <div class="flex flex-wrap gap-1 rounded-lg border border-border bg-surface p-1 w-fit">
      {#each [['7d','7 ngày'],['30d','30 ngày'],['90d','90 ngày'],['all','Tất cả']] as [val, label] (val)}
        <button
          type="button"
          onclick={() => loadAccountUsage(val)}
          class="rounded-md px-2.5 py-1 text-xs font-medium cursor-pointer {usagePeriod === val ? 'bg-brand-500 text-white' : 'text-text-muted hover:text-text-main hover:bg-surface-2'}"
        >
          {label}
        </button>
      {/each}
    </div>
    {#if usageLoading}
      <p class="text-xs text-text-muted">Loading…</p>
    {:else if usageData}
      <div class="grid grid-cols-2 gap-3 sm:grid-cols-4">
        <div class="rounded-lg border border-border-subtle bg-surface-2 p-3">
          <p class="text-[10px] uppercase text-text-subtle">Requests</p>
          <p class="mt-1 text-lg font-semibold text-text-main">{fmtTokens(usageData.requests)}</p>
        </div>
        <div class="rounded-lg border border-border-subtle bg-surface-2 p-3">
          <p class="text-[10px] uppercase text-text-subtle">Tokens</p>
          <p class="mt-1 text-lg font-semibold text-text-main">{fmtTokens(usageData.totalTokens)}</p>
        </div>
        <div class="rounded-lg border border-border-subtle bg-surface-2 p-3">
          <p class="text-[10px] uppercase text-text-subtle">Chi phí</p>
          <p class="mt-1 text-lg font-semibold text-text-main">${(usageData.cost || 0).toFixed(4)}</p>
        </div>
        <div class="rounded-lg border border-border-subtle bg-surface-2 p-3">
          <p class="text-[10px] uppercase text-text-subtle">Lỗi</p>
          <p class="mt-1 text-lg font-semibold text-text-main">{fmtTokens(usageData.errors)}</p>
        </div>
      </div>
      {#if usageData.byModel.length > 0}
        <div class="overflow-x-auto rounded-lg border border-border-subtle">
          <table class="w-full text-xs">
            <thead class="bg-surface-2 text-text-muted">
              <tr>
                <th class="px-3 py-2 text-left font-medium">Model</th>
                <th class="px-3 py-2 text-right font-medium">Requests</th>
                <th class="px-3 py-2 text-right font-medium">Tokens</th>
                <th class="px-3 py-2 text-right font-medium">Chi phí</th>
              </tr>
            </thead>
            <tbody>
              {#each usageData.byModel as row (row.model + '|' + row.provider)}
                <tr class="border-t border-border-subtle">
                  <td class="px-3 py-2 font-mono text-text-main">{row.model}</td>
                  <td class="px-3 py-2 text-right font-mono">{fmtTokens(row.requests)}</td>
                  <td class="px-3 py-2 text-right font-mono">{fmtTokens(row.promptTokens + row.completionTokens)}</td>
                  <td class="px-3 py-2 text-right font-mono">${(row.cost || 0).toFixed(4)}</td>
                </tr>
              {/each}
            </tbody>
          </table>
        </div>
      {:else}
        <p class="text-xs text-text-muted">Chưa có request nào trong kỳ này.</p>
      {/if}
    {/if}
  </div>
</Modal>

<Modal isOpen={backupOpen} title={hasBackupPassword ? 'Change backup password' : 'Set backup password'} onClose={() => (backupOpen = false)} size="sm">
  <form
    class="space-y-3"
    onsubmit={(e) => {
      e.preventDefault()
      saveBackupPassword()
    }}
  >
    <p class="text-xs text-text-muted">
      {hasBackupPassword
        ? 'Enter your current backup password, then choose a new backup password. This password is separate from your login password.'
        : 'Set a dedicated backup password. It is used for database backup download/import and must be different from your login password.'}
    </p>
    {#if hasBackupPassword}
      <div class="space-y-1">
        <label for="backup-current-password" class="block text-[11px] font-semibold text-text-muted">Current backup password</label>
        <input
          id="backup-current-password"
          type="password"
          bind:value={backupCurrent}
          class="w-full px-3 py-1.5 rounded-lg bg-bg border border-border text-xs font-mono text-text-main focus:outline-none focus:border-brand-500"
          required
        />
      </div>
    {/if}
    <div class="space-y-1">
      <label for="backup-new-password" class="block text-[11px] font-semibold text-text-muted">New backup password</label>
      <input
        id="backup-new-password"
        type="password"
        bind:value={backupNew}
        placeholder="At least 8 characters, different from login password"
        class="w-full px-3 py-1.5 rounded-lg bg-bg border border-border text-xs font-mono text-text-main focus:outline-none focus:border-brand-500"
      />
    </div>
    <div class="space-y-1">
      <label for="backup-confirm-password" class="block text-[11px] font-semibold text-text-muted">Confirm backup password</label>
      <input
        id="backup-confirm-password"
        type="password"
        bind:value={backupConfirm}
        class="w-full px-3 py-1.5 rounded-lg bg-bg border border-border text-xs font-mono text-text-main focus:outline-none focus:border-brand-500"
      />
    </div>
    <div class="flex flex-wrap justify-end gap-2 pt-2">
      {#if hasBackupPassword}
        <Button variant="outline" size="sm" onclick={removeBackupPassword} disabled={backupBusy}>
          Remove backup password
        </Button>
      {/if}
      <Button variant="ghost" size="sm" onclick={() => (backupOpen = false)} disabled={backupBusy}>Cancel</Button>
      <Button variant="primary" size="sm" type="submit" loading={backupBusy}>
        {hasBackupPassword ? 'Change' : 'Set'}
      </Button>
    </div>
  </form>
</Modal>

<ModelPickerModal
  isOpen={keyPickerOpen}
  target="key"
  connections={pickerConnections}
  providerNodes={pickerProviderNodes}
  combos={pickerCombos}
  addedModelValues={keyModels}
  onSelect={selectKeyModel}
  onDeselect={deselectKeyModel}
  onClose={() => (keyPickerOpen = false)}
/>
