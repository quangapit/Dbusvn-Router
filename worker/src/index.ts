import {
  getConfig,
  listedModels,
  resolveTargets,
  upstreamURL,
  type Env,
  type GatewayConfig,
  type ProviderConfig,
} from './config'
import {
  anthropicRequestToOpenAI,
  openAIToAnthropicResponse,
  streamOpenAIToAnthropic,
} from './translate'

const ROUTER_VERSION = '1.0.3'

const CORS: Record<string, string> = {
  'access-control-allow-origin': '*',
  'access-control-allow-methods': 'GET, POST, OPTIONS',
  'access-control-allow-headers':
    'authorization, content-type, x-api-key, anthropic-version, anthropic-beta, openai-beta',
  'access-control-max-age': '86400',
}

function jsonResponse(data: unknown, status = 200): Response {
  return new Response(JSON.stringify(data), {
    status,
    headers: { 'content-type': 'application/json; charset=utf-8', ...CORS },
  })
}

function openAIError(status: number, message: string, type = 'invalid_request_error', code?: string): Response {
  const error: Record<string, any> = { message, type }
  if (code) error.code = code
  return jsonResponse({ error }, status)
}

function anthropicError(status: number, message: string, type = 'invalid_request_error'): Response {
  return jsonResponse({ type: 'error', error: { type, message } }, status)
}

function extractErrorMessage(text: string, fallback: string): string {
  try {
    const parsed = JSON.parse(text)
    const msg = parsed?.error?.message ?? parsed?.message ?? (typeof parsed?.error === 'string' ? parsed.error : null)
    if (typeof msg === 'string' && msg.trim()) return msg.trim().slice(0, 2000)
  } catch {}
  const trimmed = text.trim()
  return trimmed ? trimmed.slice(0, 2000) : fallback
}

function upstreamClientError(path: string, status: number, text: string, statusText: string): Response {
  if (path.startsWith('/v1/messages')) {
    return anthropicError(status, extractErrorMessage(text, statusText || 'upstream error'), 'api_error')
  }
  try {
    const parsed = JSON.parse(text)
    if (parsed && typeof parsed === 'object') return jsonResponse(parsed, status)
  } catch {}
  return openAIError(status, extractErrorMessage(text, statusText || 'upstream error'), 'api_error')
}

function passthroughHeaders(upstream: Response): Headers {
  const headers = new Headers()
  const drop = new Set(['content-encoding', 'content-length', 'transfer-encoding', 'connection', 'keep-alive', 'set-cookie'])
  for (const [key, value] of upstream.headers) {
    if (!drop.has(key.toLowerCase())) headers.set(key, value)
  }
  for (const [key, value] of Object.entries(CORS)) headers.set(key, value)
  return headers
}

function safeEqual(a: string, b: string): boolean {
  const left = new TextEncoder().encode(a)
  const right = new TextEncoder().encode(b)
  const max = Math.max(left.length, right.length)
  let diff = left.length ^ right.length
  for (let i = 0; i < max; i++) diff |= (left[i] ?? 0) ^ (right[i] ?? 0)
  return diff === 0
}

function clientKey(request: Request): string | null {
  const auth = request.headers.get('authorization')?.trim()
  if (auth && /^bearer\s+/i.test(auth)) return auth.replace(/^bearer\s+/i, '').trim() || null
  const xKey = request.headers.get('x-api-key')?.trim()
  return xKey || null
}

function authenticate(request: Request, config: GatewayConfig, path: string): Response | null {
  const key = clientKey(request)
  if (!key) {
    return path.startsWith('/v1/messages')
      ? anthropicError(401, 'Missing API key', 'authentication_error')
      : openAIError(401, 'Missing API key', 'authentication_error', 'invalid_api_key')
  }
  if (!config.apiKeys.some((candidate) => safeEqual(key, candidate))) {
    return path.startsWith('/v1/messages')
      ? anthropicError(401, 'Invalid API key', 'authentication_error')
      : openAIError(401, 'Invalid API key', 'authentication_error', 'invalid_api_key')
  }
  return null
}

function shouldFallback(status: number): boolean {
  return status === 401 || status === 403 || status === 408 || status === 409 || status === 429 || status >= 500
}

function upstreamHeaders(
  provider: ProviderConfig,
  clientRequest: Request,
  kind: 'openai' | 'anthropic',
  stream: boolean
): Headers {
  const headers = new Headers()
  headers.set('content-type', 'application/json')
  headers.set('accept', stream ? 'text/event-stream' : 'application/json')
  headers.set('user-agent', `Dbusvn-Router-Worker/${ROUTER_VERSION}`)
  if (kind === 'anthropic') {
    headers.set('x-api-key', provider.apiKey)
    headers.set('anthropic-version', clientRequest.headers.get('anthropic-version') || '2023-06-01')
    const beta = clientRequest.headers.get('anthropic-beta')
    if (beta) headers.set('anthropic-beta', beta)
  } else {
    headers.set('authorization', `Bearer ${provider.apiKey}`)
  }
  for (const [key, value] of Object.entries(provider.headers)) headers.set(key, value)
  return headers
}

async function readJSONObject(request: Request): Promise<{ body?: Record<string, any>; error?: string }> {
  const length = Number(request.headers.get('content-length') || '0')
  if (length > 20 * 1024 * 1024) return { error: 'request body is too large' }
  let parsed: unknown
  try {
    parsed = await request.json()
  } catch {
    return { error: 'request body must be valid JSON' }
  }
  if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) {
    return { error: 'request body must be a JSON object' }
  }
  return { body: parsed as Record<string, any> }
}

async function handleModels(config: GatewayConfig): Promise<Response> {
  const data = listedModels(config).map((m) => ({
    id: m.id,
    object: 'model',
    created: 0,
    owned_by: m.owned_by,
  }))
  return jsonResponse({ object: 'list', data })
}

async function handleCountTokens(request: Request): Promise<Response> {
  const parsed = await readJSONObject(request)
  if (!parsed.body) return anthropicError(400, parsed.error || 'invalid request body')
  const chars = JSON.stringify({
    system: parsed.body.system ?? '',
    messages: parsed.body.messages ?? [],
    tools: parsed.body.tools ?? [],
  }).length
  return jsonResponse({ input_tokens: Math.max(1, Math.ceil(chars / 4)) })
}

async function handleChatCompletions(request: Request, config: GatewayConfig): Promise<Response> {
  const parsed = await readJSONObject(request)
  if (!parsed.body) return openAIError(400, parsed.error || 'invalid request body')
  const body = parsed.body
  if (typeof body.model !== 'string' || !body.model.trim()) return openAIError(400, 'model is required')
  const targets = resolveTargets(body.model, config)
  if (targets.length === 0) {
    return openAIError(404, `model not found or provider not configured: ${body.model}`, 'invalid_request_error', 'model_not_found')
  }
  const stream = body.stream === true
  let lastStatus = 502
  let lastText = 'no upstream candidates succeeded'
  let lastStatusText = 'Bad Gateway'

  for (let i = 0; i < targets.length; i++) {
    const target = targets[i]
    const isLast = i === targets.length - 1
    if (target.provider.type !== 'openai') {
      lastStatus = 400
      lastText = `provider ${target.provider.id} is type anthropic and does not serve /v1/chat/completions directly; use /v1/messages or configure an openai-compatible provider`
      lastStatusText = 'Bad Request'
      if (!isLast) continue
      return openAIError(400, lastText)
    }
    const payload = { ...body, model: target.model }
    let upstream: Response
    try {
      upstream = await fetch(upstreamURL(target.provider, 'chat'), {
        method: 'POST',
        headers: upstreamHeaders(target.provider, request, 'openai', stream),
        body: JSON.stringify(payload),
        signal: request.signal,
      })
    } catch (err) {
      lastStatus = 502
      lastText = err instanceof Error ? err.message : 'upstream network error'
      lastStatusText = 'Bad Gateway'
      if (!isLast) continue
      break
    }
    if (!upstream.ok) {
      lastStatus = upstream.status
      lastText = await upstream.text()
      lastStatusText = upstream.statusText
      if (!isLast && shouldFallback(upstream.status)) continue
      return upstreamClientError('/v1/chat/completions', upstream.status, lastText, upstream.statusText)
    }
    return new Response(upstream.body, { status: upstream.status, headers: passthroughHeaders(upstream) })
  }
  return upstreamClientError('/v1/chat/completions', lastStatus, lastText, lastStatusText)
}

async function handleMessages(request: Request, config: GatewayConfig): Promise<Response> {
  const parsed = await readJSONObject(request)
  if (!parsed.body) return anthropicError(400, parsed.error || 'invalid request body')
  const body = parsed.body
  if (typeof body.model !== 'string' || !body.model.trim()) return anthropicError(400, 'model is required')
  const targets = resolveTargets(body.model, config)
  if (targets.length === 0) {
    return anthropicError(404, `model not found or provider not configured: ${body.model}`, 'not_found_error')
  }
  const stream = body.stream === true
  let lastStatus = 502
  let lastText = 'no upstream candidates succeeded'
  let lastStatusText = 'Bad Gateway'

  for (let i = 0; i < targets.length; i++) {
    const target = targets[i]
    const isLast = i === targets.length - 1
    if (target.provider.type === 'anthropic') {
      const payload = { ...body, model: target.model }
      let upstream: Response
      try {
        upstream = await fetch(upstreamURL(target.provider, 'messages'), {
          method: 'POST',
          headers: upstreamHeaders(target.provider, request, 'anthropic', stream),
          body: JSON.stringify(payload),
          signal: request.signal,
        })
      } catch (err) {
        lastStatus = 502
        lastText = err instanceof Error ? err.message : 'upstream network error'
        lastStatusText = 'Bad Gateway'
        if (!isLast) continue
        break
      }
      if (!upstream.ok) {
        lastStatus = upstream.status
        lastText = await upstream.text()
        lastStatusText = upstream.statusText
        if (!isLast && shouldFallback(upstream.status)) continue
        return upstreamClientError('/v1/messages', upstream.status, lastText, upstream.statusText)
      }
      return new Response(upstream.body, { status: upstream.status, headers: passthroughHeaders(upstream) })
    }

    const openAIRequest = anthropicRequestToOpenAI(body, target.model)
    let upstream: Response
    try {
      upstream = await fetch(upstreamURL(target.provider, 'chat'), {
        method: 'POST',
        headers: upstreamHeaders(target.provider, request, 'openai', stream),
        body: JSON.stringify(openAIRequest),
        signal: request.signal,
      })
    } catch (err) {
      lastStatus = 502
      lastText = err instanceof Error ? err.message : 'upstream network error'
      lastStatusText = 'Bad Gateway'
      if (!isLast) continue
      break
    }
    if (!upstream.ok) {
      lastStatus = upstream.status
      lastText = await upstream.text()
      lastStatusText = upstream.statusText
      if (!isLast && shouldFallback(upstream.status)) continue
      return upstreamClientError('/v1/messages', upstream.status, lastText, upstream.statusText)
    }
    if (stream) {
      const translated = streamOpenAIToAnthropic(upstream, typeof body.model === 'string' ? body.model : target.model)
      const headers = new Headers(translated.headers)
      for (const [key, value] of Object.entries(CORS)) headers.set(key, value)
      return new Response(translated.body, { status: 200, headers })
    }
    let upstreamJSON: Record<string, any>
    try {
      upstreamJSON = await upstream.json()
    } catch {
      lastStatus = 502
      lastText = 'upstream returned an invalid JSON response'
      lastStatusText = 'Bad Gateway'
      if (!isLast) continue
      break
    }
    const anth = openAIToAnthropicResponse(upstreamJSON, typeof body.model === 'string' ? body.model : target.model)
    return jsonResponse(anth, 200)
  }
  return upstreamClientError('/v1/messages', lastStatus, lastText, lastStatusText)
}

function escapeHTML(value: string): string {
  return value
    .replace(/&/g, '&amp;')
    .replace(/</g, '&lt;')
    .replace(/>/g, '&gt;')
    .replace(/"/g, '&quot;')
    .replace(/'/g, '&#39;')
}

function healthResponse(env: Env): Response {
  const loaded = getConfig(env)
  const config = loaded.config
  return jsonResponse({
    status: 'ok',
    service: 'dbusvn-router-worker',
    version: env.DBUSVN_VERSION || ROUTER_VERSION,
    configured: !!config,
    providers: config?.providers.length ?? 0,
    combos: config?.combos.length ?? 0,
    models: config ? listedModels(config).length : 0,
    time: new Date().toISOString(),
  })
}

function landingPage(env: Env): Response {
  const loaded = getConfig(env)
  const config = loaded.config
  const version = env.DBUSVN_VERSION || ROUTER_VERSION
  const providerRows = config
    ? config.providers
        .map(
          (p) => `<tr>
            <td><strong>${escapeHTML(p.id)}</strong><span class="muted">${escapeHTML(p.name)}</span></td>
            <td><span class="pill">${escapeHTML(p.type)}</span></td>
            <td>${p.models.length} model${p.models.length === 1 ? '' : 's'}</td>
          </tr>`
        )
        .join('')
    : ''
  const comboRows = config
    ? config.combos
        .map((c) => `<li><code>${escapeHTML(c.name)}</code> → ${escapeHTML(c.models.join(' → '))}</li>`)
        .join('')
    : ''
  const statusClass = config ? 'ok' : 'warn'
  const statusText = config ? 'Configured' : 'Not configured'
  const setup = config
    ? `<p class="muted">Use one of the API keys configured in <code>DBUSVN_CONFIG</code> with the endpoints below.</p>`
    : `<p>Set the Worker secret <code>DBUSVN_CONFIG</code> with your API keys and providers:</p>
       <pre>cd worker
bunx wrangler secret put DBUSVN_CONFIG</pre>
       <p class="muted">Paste a JSON object containing <code>apiKeys</code> and <code>providers</code>; see README.md for the schema.</p>`

  const html = `<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>Dbusvn Router — Cloudflare Workers</title>
<style>
  :root { color-scheme: dark; --bg:#0a0e14; --surface:#11161f; --surface2:#161d28; --border:#1e2734; --text:#e8eef8; --muted:#93a1b5; --jade:#2dd4bf; }
  * { box-sizing: border-box; }
  body { margin:0; background: radial-gradient(900px 480px at 78% -12%, rgba(45,212,191,.10), transparent 64%), var(--bg); color:var(--text); font: 14px/1.55 Inter, system-ui, -apple-system, "Segoe UI", sans-serif; }
  main { max-width: 920px; margin: 0 auto; padding: 48px 20px 64px; }
  header { display:flex; align-items:center; gap:14px; margin-bottom: 30px; }
  .logo { width:42px; height:42px; border-radius:12px; background:linear-gradient(135deg,#0f766e,#2dd4bf); display:flex; align-items:center; justify-content:center; font-weight:800; color:#04110f; font-size:20px; }
  h1 { margin:0; font-size:26px; letter-spacing:-.02em; }
  h2 { margin:28px 0 10px; font-size:15px; }
  .sub { color:var(--muted); margin:2px 0 0; }
  .card { background:var(--surface); border:1px solid var(--border); border-radius:14px; padding:18px 20px; margin-top:14px; }
  .status { display:inline-flex; align-items:center; gap:7px; padding:3px 10px; border-radius:999px; font-size:12px; font-weight:600; }
  .status.ok { background:rgba(45,212,191,.13); color:#5eead4; }
  .status.warn { background:rgba(251,191,36,.13); color:#fbbf24; }
  .dot { width:7px; height:7px; border-radius:50%; background:currentColor; }
  code, pre { font-family: ui-monospace, SFMono-Regular, Menlo, Consolas, monospace; }
  code { color:#5eead4; }
  pre { background:var(--surface2); border:1px solid var(--border); border-radius:10px; padding:12px 14px; overflow:auto; font-size:12px; }
  .muted { color:var(--muted); }
  .grid { display:grid; grid-template-columns:1fr 1fr; gap:14px; }
  @media (max-width: 680px) { .grid { grid-template-columns:1fr; } }
  table { width:100%; border-collapse:collapse; }
  th, td { text-align:left; padding:8px 0; border-bottom:1px solid var(--border); vertical-align:top; }
  th { color:var(--muted); font-size:11px; text-transform:uppercase; letter-spacing:.06em; }
  tr:last-child td { border-bottom:0; }
  .pill { border:1px solid var(--border); border-radius:999px; padding:1px 8px; font-size:11px; color:var(--muted); }
  td .muted { display:block; font-size:12px; margin-top:1px; }
  ul { margin:8px 0 0; padding-left:18px; }
  a { color:#5eead4; }
  footer { margin-top:32px; color:var(--muted); font-size:12px; }
</style>
</head>
<body>
<main>
  <header>
    <div class="logo">D</div>
    <div>
      <h1>Dbusvn Router <span class="muted" style="font-weight:400">· Cloudflare Workers</span></h1>
      <p class="sub">Edge AI gateway — v${escapeHTML(version)}</p>
    </div>
  </header>

  <div class="card">
    <span class="status ${statusClass}"><span class="dot"></span>${statusText}</span>
    <span class="muted" style="margin-left:10px">OpenAI Chat Completions + Anthropic Messages compatible gateway</span>
    <div style="margin-top:14px">${setup}</div>
  </div>

  <div class="grid">
    <div class="card">
      <h2 style="margin-top:0">Endpoints</h2>
      <table>
        <tr><td><code>GET /health</code></td><td class="muted">Health &amp; config status</td></tr>
        <tr><td><code>GET /v1/models</code></td><td class="muted">Configured models &amp; combos</td></tr>
        <tr><td><code>POST /v1/chat/completions</code></td><td class="muted">OpenAI-compatible API</td></tr>
        <tr><td><code>POST /v1/messages</code></td><td class="muted">Anthropic-compatible API</td></tr>
      </table>
      <p class="muted" style="margin-bottom:0">Auth header: <code>Authorization: Bearer &lt;key&gt;</code> or <code>x-api-key: &lt;key&gt;</code></p>
    </div>
    <div class="card">
      <h2 style="margin-top:0">Client setup</h2>
      <pre>Base URL: https://&lt;worker&gt;.workers.dev/v1
API Key:  key from DBUSVN_CONFIG.apiKeys
Model:    provider/model  (or a combo name)</pre>
      <p class="muted" style="margin-bottom:0">Example: <code>deepseek/deepseek-chat</code></p>
    </div>
  </div>

  ${
    config
      ? `<div class="card">
    <h2 style="margin-top:0">Providers</h2>
    <table><thead><tr><th>Provider</th><th>Type</th><th>Catalog</th></tr></thead><tbody>${providerRows}</tbody></table>
    ${comboRows ? `<h2>Combos</h2><ul>${comboRows}</ul>` : ''}
  </div>`
      : ''
  }

  <footer>
    Source: <a href="https://github.com/quangapit/Dbusvn-Router">github.com/quangapit/Dbusvn-Router</a>
  </footer>
</main>
</body>
</html>`
  return new Response(html, {
    status: 200,
    headers: { 'content-type': 'text/html; charset=utf-8', 'cache-control': 'no-store', ...CORS },
  })
}

export default {
  async fetch(request: Request, env: Env, _ctx?: ExecutionContext): Promise<Response> {
    if (request.method === 'OPTIONS') {
      return new Response(null, { status: 204, headers: CORS })
    }
    const url = new URL(request.url)
    const path = url.pathname.replace(/\/+$/, '') || '/'

    if (path === '/health' && (request.method === 'GET' || request.method === 'HEAD')) {
      return healthResponse(env)
    }
    if (path === '/' && request.method === 'GET') {
      return landingPage(env)
    }
    if (!path.startsWith('/v1')) {
      return openAIError(404, 'not found')
    }

    const loaded = getConfig(env)
    if (!loaded.config) {
      const msg = loaded.error || 'gateway is not configured'
      return path.startsWith('/v1/messages')
        ? anthropicError(503, msg, 'api_error')
        : openAIError(503, msg, 'api_error')
    }
    const config = loaded.config
    const authError = authenticate(request, config, path)
    if (authError) return authError

    try {
      if (path === '/v1/models' && request.method === 'GET') return await handleModels(config)
      if (path === '/v1/chat/completions' && request.method === 'POST') return await handleChatCompletions(request, config)
      if (path === '/v1/messages' && request.method === 'POST') return await handleMessages(request, config)
      if (path === '/v1/messages/count_tokens' && request.method === 'POST') return await handleCountTokens(request)
      return path.startsWith('/v1/messages')
        ? anthropicError(404, `unknown endpoint: ${request.method} ${path}`, 'not_found_error')
        : openAIError(404, `unknown endpoint: ${request.method} ${path}`, 'not_found_error')
    } catch (err) {
      const message = err instanceof Error ? err.message : String(err)
      return path.startsWith('/v1/messages')
        ? anthropicError(500, message, 'api_error')
        : openAIError(500, message, 'api_error')
    }
  },
} satisfies ExportedHandler<Env>
