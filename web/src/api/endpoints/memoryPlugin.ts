import { request } from '../runtime'

export interface MemoryPluginStatus {
  installed: boolean
  path: string
  version?: string
  repo: string
  opencodeCommand: string
  dataOnlyCommand: string
}

const memoryPluginEndpoints = {
  getMemoryPluginStatus: () =>
    request<MemoryPluginStatus>('/api/tokensaver/memory/status'),
  installMemoryPlugin: () =>
    request<{ success: boolean; alreadyInstalled?: boolean; plugin: MemoryPluginStatus }>(
      '/api/tokensaver/memory/install',
      { method: 'POST' },
    ),
}

export default memoryPluginEndpoints
