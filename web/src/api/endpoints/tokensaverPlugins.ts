import { request } from '../runtime'

export interface TokenSaverPluginInfo {
  installed: boolean
  path?: string
  version?: string
  python?: string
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
}

export default tokenSaverPluginsEndpoints
