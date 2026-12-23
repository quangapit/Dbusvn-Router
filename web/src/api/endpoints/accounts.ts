import { request } from '../runtime'

export interface UserAPIKeyInfo {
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

export interface AccountApiKeyPayload {
  name?: string
  allowedModels: string[]
  tokenQuota: number
  expiresAt: string
  refreshDays: number
  refreshHours?: number
  rotateNow?: boolean
}

export interface DashboardAccount {
  id: string
  username: string
  role: 'admin' | 'user'
  isActive: boolean
  createdAt: string
  updatedAt: string
  apiKey?: UserAPIKeyInfo | null
  apiKeyCount?: number
}

export interface AccountsResponse {
  enabled: boolean
  users: DashboardAccount[]
}

export interface UserEndpointResponse {
  success: boolean
  username: string
  role: 'admin' | 'user'
  endpointPath: string
  apiKey: UserAPIKeyInfo
}

export interface UserAnalyticsModelRow {
  model: string
  provider: string
  requests: number
  promptTokens: number
  completionTokens: number
  cost: number
}

export interface UserAnalyticsRecentRow {
  timestamp: string
  model: string
  provider: string
  status: string
  promptTokens: number
  completionTokens: number
  cost: number
}

export interface UserAnalyticsResponse {
  period: string
  username?: string
  requests: number
  errors: number
  promptTokens: number
  completionTokens: number
  totalTokens: number
  cost: number
  byModel: UserAnalyticsModelRow[]
  recent: UserAnalyticsRecentRow[]
}

const accountsEndpoints = {
  getAccounts: () => request<AccountsResponse>('/api/accounts'),
  enableAccounts: (username: string, password: string) =>
    request<{ success: boolean; account: DashboardAccount }>('/api/accounts/enable', {
      method: 'POST',
      body: JSON.stringify({ username, password }),
    }),
  disableAccounts: () =>
    request<{ success: boolean }>('/api/accounts/disable', { method: 'POST' }),
  createAccount: (username: string, password: string, role: 'admin' | 'user') =>
    request<{ success: boolean; account: DashboardAccount }>('/api/accounts', {
      method: 'POST',
      body: JSON.stringify({ username, password, role }),
    }),
  updateAccount: (id: string, patch: { role?: 'admin' | 'user'; isActive?: boolean; password?: string }) =>
    request<{ success: boolean; account: DashboardAccount }>(
      `/api/accounts/${encodeURIComponent(id)}`,
      { method: 'PATCH', body: JSON.stringify(patch) },
    ),
  deleteAccount: (id: string) =>
    request<{ success: boolean }>(`/api/accounts/${encodeURIComponent(id)}`, {
      method: 'DELETE',
    }),
  getAccountApiKey: (id: string) =>
    request<{ success: boolean; account: DashboardAccount; apiKey: UserAPIKeyInfo }>(
      `/api/accounts/${encodeURIComponent(id)}/api-key`,
    ),
  saveAccountApiKey: (
    id: string,
    payload: AccountApiKeyPayload,
  ) =>
    request<{ success: boolean; apiKey: UserAPIKeyInfo }>(
      `/api/accounts/${encodeURIComponent(id)}/api-key`,
      { method: 'PUT', body: JSON.stringify(payload) },
    ),
  listAccountApiKeys: (id: string) =>
    request<{ success: boolean; primaryKeyId: string; keys: UserAPIKeyInfo[] }>(
      `/api/accounts/${encodeURIComponent(id)}/api-keys`,
    ),
  createAccountApiKey: (id: string, payload: AccountApiKeyPayload) =>
    request<{ success: boolean; apiKey: UserAPIKeyInfo }>(
      `/api/accounts/${encodeURIComponent(id)}/api-keys`,
      { method: 'POST', body: JSON.stringify(payload) },
    ),
  updateAccountApiKey: (id: string, keyId: string, payload: AccountApiKeyPayload) =>
    request<{ success: boolean; apiKey: UserAPIKeyInfo }>(
      `/api/accounts/${encodeURIComponent(id)}/api-keys/${encodeURIComponent(keyId)}`,
      { method: 'PUT', body: JSON.stringify(payload) },
    ),
  deleteAccountApiKey: (id: string, keyId: string) =>
    request<{ success: boolean }>(
      `/api/accounts/${encodeURIComponent(id)}/api-keys/${encodeURIComponent(keyId)}`,
      { method: 'DELETE' },
    ),
  getAccountUsage: (id: string, period = '7d') =>
    request<UserAnalyticsResponse>(
      `/api/accounts/${encodeURIComponent(id)}/usage?period=${encodeURIComponent(period)}`,
    ),
  getUserEndpoint: () => request<UserEndpointResponse>('/api/user/endpoint'),
  getUserAnalytics: (period = '7d') =>
    request<UserAnalyticsResponse>(`/api/user/analytics?period=${encodeURIComponent(period)}`),
  getUserKeys: () =>
    request<{ success: boolean; primaryKeyId: string; keys: UserAPIKeyInfo[] }>('/api/user/keys'),
  createUserKey: (name: string, limits?: { tokenQuota?: number; contextLimit?: number }) =>
    request<{ success: boolean; apiKey: UserAPIKeyInfo }>('/api/user/keys', {
      method: 'POST',
      body: JSON.stringify({
        name,
        ...((limits?.tokenQuota ?? 0) > 0 ? { tokenQuota: limits?.tokenQuota } : {}),
        ...((limits?.contextLimit ?? 0) > 0 ? { contextLimit: limits?.contextLimit } : {}),
      }),
    }),
  deleteUserKey: (keyId: string) =>
    request<{ success: boolean }>(`/api/user/keys/${encodeURIComponent(keyId)}`, {
      method: 'DELETE',
    }),
  setBackupPassword: (currentPassword: string, newPassword: string) =>
    request<{ success: boolean; configured: boolean }>('/api/security/backup-password', {
      method: 'POST',
      body: JSON.stringify({ currentPassword, newPassword }),
    }),
}

export default accountsEndpoints
