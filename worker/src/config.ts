export type ProviderType = 'openai' | 'anthropic'

export interface ProviderConfig {
  id: string
  name: string
  type: ProviderType
  baseUrl: string
  apiKey: string
  models: string[]
  modelMap: Record<string, string>
  headers: Record<string, string>
  aliases: string[]
}

export interface ComboConfig {
  name: string
  models: string[]
}

export interface GatewayConfig {
  apiKeys: string[]
  providers: ProviderConfig[]
  combos: ComboConfig[]
}

export interface Env {
  DBUSVN_CONFIG?: string
  DBUSVN_VERSION?: string
}

export interface ResolvedTarget {
  provider: ProviderConfig
  /** Model id sent to the upstream provider. */
  model: string
}

const str = (v: unknown): string => (typeof v === 'string' ? v.trim() : '')
const arr = (v: unknown): unknown[] => (Array.isArray(v) ? v : [])
const obj = (v: unknown): Record<string, any> =>
  v && typeof v === 'object' && !Array.isArray(v) ? (v as Record<string, any>) : {}

function parseKeys(value: unknown): string[] {
  if (Array.isArray(value)) return value.map(str).filter(Boolean)
  if (typeof value === 'string') return value.split(',').map((s) => s.trim()).filter(Boolean)
  return []
}

export function parseConfig(raw: string | undefined): { config?: GatewayConfig; error?: string } {
  if (!raw || !raw.trim()) {
    return {
      error:
        'gateway is not configured: set the DBUSVN_CONFIG secret (JSON with apiKeys and providers)',
    }
  }
  let parsed: unknown
  try {
    parsed = JSON.parse(raw)
  } catch {
    return { error: 'DBUSVN_CONFIG is not valid JSON' }
  }
  const data = obj(parsed)
  const apiKeys = parseKeys(data.apiKeys)
  if (apiKeys.length === 0) return { error: 'DBUSVN_CONFIG.apiKeys must contain at least one API key' }

  const providers: ProviderConfig[] = []
  const seenIds = new Set<string>()
  for (const item of arr(data.providers)) {
    const p = obj(item)
    const id = str(p.id)
    const baseUrl = str(p.baseUrl).replace(/\/+$/, '')
    const apiKey = str(p.apiKey)
    if (!id) return { error: 'each provider needs an id' }
    if (seenIds.has(id.toLowerCase())) return { error: `duplicate provider id: ${id}` }
    if (!/^https?:\/\//i.test(baseUrl)) return { error: `provider ${id}: baseUrl must start with http(s)://` }
    if (!apiKey) return { error: `provider ${id}: apiKey is required` }
    const rawType = str(p.type).toLowerCase() || 'openai'
    if (rawType !== 'openai' && rawType !== 'anthropic') {
      return { error: `provider ${id}: type must be "openai" or "anthropic"` }
    }
    const models = arr(p.models).map(str).filter(Boolean)
    const modelMap: Record<string, string> = {}
    for (const [k, v] of Object.entries(obj(p.modelMap))) {
      const key = str(k)
      const val = str(v)
      if (key && val) modelMap[key] = val
    }
    const headers: Record<string, string> = {}
    for (const [k, v] of Object.entries(obj(p.headers))) {
      const key = str(k)
      if (key && typeof v === 'string') headers[key] = v
    }
    const aliases = arr(p.aliases).map((a) => str(a).toLowerCase()).filter(Boolean)
    providers.push({
      id,
      name: str(p.name) || id,
      type: rawType as ProviderType,
      baseUrl,
      apiKey,
      models,
      modelMap,
      headers,
      aliases,
    })
    seenIds.add(id.toLowerCase())
  }
  if (providers.length === 0) return { error: 'DBUSVN_CONFIG.providers must contain at least one provider' }

  const combos: ComboConfig[] = []
  for (const item of arr(data.combos)) {
    const c = obj(item)
    const name = str(c.name)
    const models = arr(c.models).map(str).filter(Boolean)
    if (!name || models.length === 0) continue
    combos.push({ name, models })
  }

  return { config: { apiKeys, providers, combos } }
}

let cachedRaw: string | undefined
let cachedResult: { config?: GatewayConfig; error?: string } | undefined

export function getConfig(env: Env): { config?: GatewayConfig; error?: string } {
  const raw = env.DBUSVN_CONFIG
  if (cachedResult && cachedRaw === raw) return cachedResult
  const result = parseConfig(raw)
  cachedRaw = raw
  cachedResult = result
  return result
}

export function providerAliases(provider: ProviderConfig): string[] {
  return [provider.id.toLowerCase(), ...provider.aliases]
}

function makeTarget(provider: ProviderConfig, rawModel: string): ResolvedTarget {
  return { provider, model: provider.modelMap[rawModel] || rawModel }
}

function resolveSingle(model: string, config: GatewayConfig): ResolvedTarget[] {
  const modelStr = model.trim()
  if (!modelStr) return []
  const slash = modelStr.indexOf('/')
  if (slash > 0) {
    const prefix = modelStr.slice(0, slash).toLowerCase()
    const provider = config.providers.find((p) => providerAliases(p).includes(prefix))
    if (provider) return [makeTarget(provider, modelStr.slice(slash + 1))]
  }
  const matches = config.providers.filter(
    (p) => p.models.includes(modelStr) || Object.prototype.hasOwnProperty.call(p.modelMap, modelStr)
  )
  if (matches.length > 0) return matches.map((p) => makeTarget(p, modelStr))
  // A full model id may itself contain a slash (e.g. openrouter/anthropic/claude);
  // if the first segment is not a provider, try matching the complete configured id.
  return config.providers
    .filter((p) => p.models.includes(modelStr))
    .map((p) => makeTarget(p, modelStr))
}

export function resolveTargets(model: string, config: GatewayConfig): ResolvedTarget[] {
  const name = model.trim()
  const combo = config.combos.find((c) => c.name === name)
  if (combo) {
    const targets: ResolvedTarget[] = []
    for (const item of combo.models) targets.push(...resolveSingle(item, config))
    return targets
  }
  return resolveSingle(name, config)
}

export function listedModels(config: GatewayConfig): Array<{ id: string; owned_by: string; provider: string }> {
  const out: Array<{ id: string; owned_by: string; provider: string }> = []
  for (const p of config.providers) {
    for (const m of p.models) out.push({ id: `${p.id}/${m}`, owned_by: p.id, provider: p.name })
  }
  for (const c of config.combos) out.push({ id: c.name, owned_by: 'dbusvn-router', provider: 'Combo' })
  return out
}

function openAIChatURL(baseUrl: string): string {
  if (baseUrl.endsWith('/chat/completions')) return baseUrl
  if (baseUrl.endsWith('/v1')) return `${baseUrl}/chat/completions`
  return `${baseUrl}/v1/chat/completions`
}

export function upstreamURL(provider: ProviderConfig, kind: 'chat' | 'messages'): string {
  const base = provider.baseUrl.replace(/\/+$/, '')
  if (kind === 'chat') return openAIChatURL(base)
  if (base.endsWith('/v1/messages')) return base
  if (base.endsWith('/v1')) return `${base}/messages`
  return `${base}/v1/messages`
}
