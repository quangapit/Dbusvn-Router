import { request } from '../runtime'

export interface TokenSaverPluginInfo {
  installed: boolean
  path?: string
  version?: string
  python?: string
}

export interface TokenLeanStatus {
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

const tokenSaverPluginsEndpoints = {
  getTokenSaverPluginsStatus: () =>
    request<{ llmtrim: TokenSaverPluginInfo; tooltrim: TokenSaverPluginInfo }>(
      '/api/tokensaver/plugins/status',
    ),
  installLLMTrim: () =>
    request<{ success: boolean; plugin: TokenSaverPluginInfo }>(
      '/api/tokensaver/plugins/llmtrim/install',
      { method: 'POST' },
    ),
  installToolTrim: () =>
    request<{ success: boolean; plugin: TokenSaverPluginInfo }>(
      '/api/tokensaver/plugins/tooltrim/install',
      { method: 'POST' },
    ),
  getTokenLeanStatus: (url: string) =>
    request<TokenLeanStatus>(
      `/api/tokensaver/plugins/tokenlean/status?url=${encodeURIComponent(url)}`,
    ),
  setupTokenLean: () =>
    request<{ success: boolean; installing: boolean }>(
      '/api/tokensaver/plugins/tokenlean/setup',
      { method: 'POST' },
    ),
  stopTokenLean: () =>
    request<{ success: boolean }>(
      '/api/tokensaver/plugins/tokenlean/stop',
      { method: 'POST' },
    ),
}

export default tokenSaverPluginsEndpoints
