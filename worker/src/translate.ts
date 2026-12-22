// Minimal Anthropic Messages <-> OpenAI Chat Completions translation for the
// Cloudflare Worker gateway. Native providers are proxied without touching the
// payload; these helpers only run for cross-protocol routes.

export function randomId(prefix: string): string {
  const uuid =
    typeof crypto !== 'undefined' && typeof crypto.randomUUID === 'function'
      ? crypto.randomUUID()
      : `${Date.now().toString(36)}${Math.random().toString(36).slice(2)}`
  return `${prefix}_${uuid.replace(/-/g, '')}`
}

export function mapFinishReason(reason: string | null | undefined): string {
  switch (reason) {
    case 'length':
      return 'max_tokens'
    case 'tool_calls':
    case 'function_call':
      return 'tool_use'
    case 'stop':
    case null:
    case undefined:
      return 'end_turn'
    default:
      return 'end_turn'
  }
}

function contentToText(content: unknown): string {
  if (typeof content === 'string') return content
  if (!Array.isArray(content)) return ''
  const parts: string[] = []
  for (const block of content) {
    if (typeof block === 'string') {
      parts.push(block)
      continue
    }
    const b = block as Record<string, any>
    if (!b || typeof b !== 'object') continue
    if (b.type === 'text' && typeof b.text === 'string') parts.push(b.text)
    else if (b.type === 'tool_result') parts.push(contentToText(b.content))
  }
  return parts.join('\n')
}

function convertImageBlock(b: Record<string, any>): any | null {
  const source = b.source
  if (!source || typeof source !== 'object') return null
  if (source.type === 'base64' && source.data) {
    const mediaType = typeof source.media_type === 'string' ? source.media_type : 'image/png'
    return { type: 'image_url', image_url: { url: `data:${mediaType};base64,${source.data}` } }
  }
  if (source.type === 'url' && source.url) {
    return { type: 'image_url', image_url: { url: source.url } }
  }
  return null
}

function convertUserBlocks(
  blocks: unknown[]
): Array<{ role: 'user'; content: any } | { role: 'tool'; tool_call_id: string; content: string }> {
  const messages: Array<{ role: 'user'; content: any } | { role: 'tool'; tool_call_id: string; content: string }> = []
  const toolResults: Array<{ role: 'tool'; tool_call_id: string; content: string }> = []
  const parts: any[] = []
  for (const raw of blocks) {
    if (typeof raw === 'string') {
      parts.push({ type: 'text', text: raw })
      continue
    }
    const b = raw as Record<string, any>
    if (!b || typeof b !== 'object') continue
    if (b.type === 'text' && typeof b.text === 'string') {
      parts.push({ type: 'text', text: b.text })
    } else if (b.type === 'image') {
      const image = convertImageBlock(b)
      if (image) parts.push(image)
    } else if (b.type === 'tool_result') {
      toolResults.push({
        role: 'tool',
        tool_call_id: typeof b.tool_use_id === 'string' ? b.tool_use_id : '',
        content: contentToText(b.content),
      })
    }
  }
  for (const tr of toolResults) messages.push(tr)
  if (parts.length > 0) {
    const onlyText = parts.every((p) => p.type === 'text')
    messages.push({
      role: 'user',
      content: onlyText ? parts.map((p) => p.text).join('\n') : parts,
    })
  }
  return messages
}

function convertAssistantBlocks(blocks: unknown[]): { role: 'assistant'; content: any; tool_calls?: any[] } {
  const textParts: string[] = []
  const toolCalls: any[] = []
  for (const raw of blocks) {
    const b = raw as Record<string, any>
    if (!b || typeof b !== 'object') continue
    if (b.type === 'text' && typeof b.text === 'string') {
      textParts.push(b.text)
    } else if (b.type === 'tool_use') {
      toolCalls.push({
        id: typeof b.id === 'string' && b.id ? b.id : randomId('call'),
        type: 'function',
        function: {
          name: typeof b.name === 'string' ? b.name : '',
          arguments: JSON.stringify(b.input ?? {}),
        },
      })
    }
  }
  const text = textParts.join('')
  const out: { role: 'assistant'; content: any; tool_calls?: any[] } = {
    role: 'assistant',
    content: toolCalls.length > 0 && text === '' ? null : text,
  }
  if (toolCalls.length > 0) out.tool_calls = toolCalls
  return out
}

export function anthropicRequestToOpenAI(req: Record<string, any>, upstreamModel: string): Record<string, any> {
  const messages: any[] = []
  if (req.system != null) {
    const system = contentToText(req.system)
    if (system) messages.push({ role: 'system', content: system })
  }
  for (const raw of Array.isArray(req.messages) ? req.messages : []) {
    const msg = raw as Record<string, any>
    if (!msg || typeof msg !== 'object') continue
    if (msg.role === 'assistant') {
      const blocks = Array.isArray(msg.content) ? msg.content : [{ type: 'text', text: String(msg.content ?? '') }]
      messages.push(convertAssistantBlocks(blocks))
    } else {
      const blocks = Array.isArray(msg.content) ? msg.content : [String(msg.content ?? '')]
      for (const m of convertUserBlocks(blocks)) messages.push(m)
    }
  }

  const out: Record<string, any> = { model: upstreamModel, messages }
  if (typeof req.max_tokens === 'number') out.max_tokens = req.max_tokens
  if (typeof req.temperature === 'number') out.temperature = req.temperature
  if (typeof req.top_p === 'number') out.top_p = req.top_p
  if (Array.isArray(req.stop_sequences)) out.stop = req.stop_sequences
  if (req.stream === true) out.stream = true

  if (Array.isArray(req.tools)) {
    const tools = req.tools
      .map((t: any) => {
        if (!t || typeof t !== 'object' || typeof t.name !== 'string') return null
        return {
          type: 'function',
          function: {
            name: t.name,
            description: typeof t.description === 'string' ? t.description : '',
            parameters: t.input_schema && typeof t.input_schema === 'object' ? t.input_schema : { type: 'object', properties: {} },
          },
        }
      })
      .filter(Boolean)
    if (tools.length > 0) out.tools = tools
  }

  const choice = req.tool_choice
  if (choice && typeof choice === 'object') {
    if (choice.type === 'auto') out.tool_choice = 'auto'
    else if (choice.type === 'any') out.tool_choice = 'required'
    else if (choice.type === 'none') out.tool_choice = 'none'
    else if (choice.type === 'tool' && typeof choice.name === 'string') {
      out.tool_choice = { type: 'function', function: { name: choice.name } }
    }
  }
  return out
}

function parseToolInput(args: unknown): unknown {
  if (typeof args !== 'string' || args.trim() === '') return {}
  try {
    return JSON.parse(args)
  } catch {
    return { _raw: args }
  }
}

export function openAIToAnthropicResponse(resp: Record<string, any>, requestedModel: string): Record<string, any> {
  const choice = (Array.isArray(resp?.choices) ? resp.choices[0] : undefined) || {}
  const message = choice.message || {}
  const content: any[] = []
  const text = typeof message.content === 'string' ? message.content : contentToText(message.content)
  if (text) content.push({ type: 'text', text })
  for (const tc of Array.isArray(message.tool_calls) ? message.tool_calls : []) {
    const fn = tc?.function || {}
    content.push({
      type: 'tool_use',
      id: typeof tc?.id === 'string' && tc.id ? tc.id : randomId('toolu'),
      name: typeof fn.name === 'string' ? fn.name : '',
      input: parseToolInput(fn.arguments),
    })
  }
  if (content.length === 0) content.push({ type: 'text', text: '' })
  const usage = resp?.usage || {}
  return {
    id: typeof resp?.id === 'string' && resp.id ? resp.id : randomId('msg'),
    type: 'message',
    role: 'assistant',
    model: typeof resp?.model === 'string' && resp.model ? resp.model : requestedModel,
    content,
    stop_reason: mapFinishReason(choice.finish_reason),
    stop_sequence: null,
    usage: {
      input_tokens: typeof usage.prompt_tokens === 'number' ? usage.prompt_tokens : 0,
      output_tokens: typeof usage.completion_tokens === 'number' ? usage.completion_tokens : 0,
    },
  }
}

interface ToolBlock {
  index: number
  id: string
  name: string
  open: boolean
}

export function streamOpenAIToAnthropic(upstream: Response, requestedModel: string): Response {
  const encoder = new TextEncoder()
  const decoder = new TextDecoder()
  const body = new ReadableStream<Uint8Array>({
    async start(controller) {
      const reader = upstream.body?.getReader()
      if (!reader) {
        controller.close()
        return
      }
      let buffer = ''
      let dataLines: string[] = []
      let messageStarted = false
      let nextBlockIndex = 0
      let textBlockIndex = -1
      let textOpen = false
      const toolBlocks = new Map<number, ToolBlock>()
      let stopReason = 'end_turn'
      let outputChars = 0
      let inputTokens = 0
      let outputTokens = 0
      let messageId = randomId('msg')
      let model = requestedModel

      const send = (event: string, data: Record<string, any>) => {
        controller.enqueue(encoder.encode(`event: ${event}\ndata: ${JSON.stringify(data)}\n\n`))
      }
      const ensureMessageStart = () => {
        if (messageStarted) return
        messageStarted = true
        send('message_start', {
          type: 'message_start',
          message: {
            id: messageId,
            type: 'message',
            role: 'assistant',
            model,
            content: [],
            stop_reason: null,
            stop_sequence: null,
            usage: { input_tokens: inputTokens, output_tokens: 0 },
          },
        })
      }
      const closeOpenBlocks = () => {
        if (textOpen) {
          send('content_block_stop', { type: 'content_block_stop', index: textBlockIndex })
          textOpen = false
        }
        for (const tb of toolBlocks.values()) {
          if (tb.open) {
            send('content_block_stop', { type: 'content_block_stop', index: tb.index })
            tb.open = false
          }
        }
      }
      const handleData = (raw: string) => {
        const trimmed = raw.trim()
        if (!trimmed || trimmed === '[DONE]') return
        let chunk: Record<string, any>
        try {
          chunk = JSON.parse(trimmed)
        } catch {
          return
        }
        if (chunk.error) {
          ensureMessageStart()
          const msg =
            typeof chunk.error?.message === 'string' ? chunk.error.message : JSON.stringify(chunk.error)
          send('error', { type: 'error', error: { type: 'api_error', message: msg } })
          return
        }
        if (typeof chunk.id === 'string' && chunk.id) messageId = chunk.id
        if (typeof chunk.model === 'string' && chunk.model) model = chunk.model
        if (chunk.usage && typeof chunk.usage === 'object') {
          if (typeof chunk.usage.prompt_tokens === 'number') inputTokens = chunk.usage.prompt_tokens
          if (typeof chunk.usage.completion_tokens === 'number') outputTokens = chunk.usage.completion_tokens
        }
        const choice = Array.isArray(chunk.choices) ? chunk.choices[0] : undefined
        if (!choice) return
        ensureMessageStart()
        const delta = choice.delta && typeof choice.delta === 'object' ? choice.delta : {}
        if (typeof delta.content === 'string' && delta.content.length > 0) {
          if (!textOpen) {
            textBlockIndex = nextBlockIndex++
            textOpen = true
            send('content_block_start', {
              type: 'content_block_start',
              index: textBlockIndex,
              content_block: { type: 'text', text: '' },
            })
          }
          outputChars += delta.content.length
          send('content_block_delta', {
            type: 'content_block_delta',
            index: textBlockIndex,
            delta: { type: 'text_delta', text: delta.content },
          })
        }
        if (Array.isArray(delta.tool_calls)) {
          for (const tc of delta.tool_calls) {
            const openAIIdx = typeof tc?.index === 'number' ? tc.index : 0
            let tb = toolBlocks.get(openAIIdx)
            if (!tb) {
              tb = {
                index: nextBlockIndex++,
                id: typeof tc?.id === 'string' && tc.id ? tc.id : randomId('toolu'),
                name: typeof tc?.function?.name === 'string' ? tc.function.name : '',
                open: true,
              }
              toolBlocks.set(openAIIdx, tb)
              send('content_block_start', {
                type: 'content_block_start',
                index: tb.index,
                content_block: { type: 'tool_use', id: tb.id, name: tb.name, input: {} },
              })
            }
            const args = tc?.function?.arguments
            if (typeof args === 'string' && args.length > 0) {
              outputChars += args.length
              send('content_block_delta', {
                type: 'content_block_delta',
                index: tb.index,
                delta: { type: 'input_json_delta', partial_json: args },
              })
            }
          }
        }
        if (typeof choice.finish_reason === 'string') stopReason = mapFinishReason(choice.finish_reason)
      }

      try {
        while (true) {
          const { value, done } = await reader.read()
          if (done) break
          buffer += decoder.decode(value, { stream: true })
          let newline = buffer.indexOf('\n')
          while (newline >= 0) {
            let line = buffer.slice(0, newline)
            buffer = buffer.slice(newline + 1)
            if (line.endsWith('\r')) line = line.slice(0, -1)
            if (line === '') {
              if (dataLines.length > 0) {
                handleData(dataLines.join('\n'))
                dataLines = []
              }
            } else if (line.startsWith('data:')) {
              dataLines.push(line.slice(5).trimStart())
            }
            newline = buffer.indexOf('\n')
          }
        }
        buffer += decoder.decode()
        if (buffer.length > 0) {
          const line = buffer.replace(/\r$/, '')
          if (line.startsWith('data:')) dataLines.push(line.slice(5).trimStart())
        }
        if (dataLines.length > 0) handleData(dataLines.join('\n'))
        ensureMessageStart()
        closeOpenBlocks()
        if (!outputTokens) outputTokens = Math.max(1, Math.ceil(outputChars / 4))
        send('message_delta', {
          type: 'message_delta',
          delta: { stop_reason: stopReason, stop_sequence: null },
          usage: { output_tokens: outputTokens },
        })
        send('message_stop', { type: 'message_stop' })
        controller.close()
      } catch (err) {
        try {
          ensureMessageStart()
          closeOpenBlocks()
          send('error', {
            type: 'error',
            error: { type: 'api_error', message: err instanceof Error ? err.message : String(err) },
          })
          controller.close()
        } catch {
          try {
            controller.error(err)
          } catch {}
        }
      } finally {
        try {
          reader.releaseLock()
        } catch {}
      }
    },
  })
  return new Response(body, {
    status: 200,
    headers: { 'content-type': 'text/event-stream; charset=utf-8', 'cache-control': 'no-cache' },
  })
}
