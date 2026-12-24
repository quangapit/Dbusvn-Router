---
name: dbusvn-chat
description: Chat and code generation through Dbusvn Router via OpenAI Chat Completions or Anthropic Messages, including streaming, tools, and multimodal content.
---

# Dbusvn Router — Chat

Use this skill for text/code generation and tool calling.

## Endpoints

- `POST $DBUSVN_BASE_URL/chat/completions` — OpenAI Chat Completions format (recommended).
- `POST $DBUSVN_BASE_URL/messages` — Anthropic Messages format (if the gateway base ends in `/v1`, this is `/v1/messages`).
- `GET $DBUSVN_BASE_URL/models` — list available model IDs.

Headers:

```http
Authorization: Bearer $DBUSVN_API_KEY
Content-Type: application/json
```

## Basic OpenAI-format request

```bash
curl -sS "$DBUSVN_BASE_URL/chat/completions" \
  -H "Authorization: Bearer $DBUSVN_API_KEY" \
  -H "Content-Type: application/json" \
  -d '{
    "model": "<model-id>",
    "messages": [
      {"role":"system","content":"You are a concise assistant."},
      {"role":"user","content":"Explain what a semaphore is."}
    ],
    "temperature": 0.2
  }'
```

## Streaming (SSE)

```bash
curl -N -sS "$DBUSVN_BASE_URL/chat/completions" \
  -H "Authorization: Bearer $DBUSVN_API_KEY" \
  -H "Content-Type: application/json" \
  -d '{
    "model": "<model-id>",
    "messages": [{"role":"user","content":"Write a short poem."}],
    "stream": true
  }'
```

Streaming responses use Server-Sent Events (`data: ...` lines ending with `data: [DONE]`). Parse each JSON chunk and append `choices[0].delta.content` (OpenAI format) or the provider's streamed content blocks.

## Anthropic-format request

```bash
curl -sS "$DBUSVN_BASE_URL/messages" \
  -H "x-api-key: $DBUSVN_API_KEY" \
  -H "anthropic-version: 2023-06-01" \
  -H "Content-Type: application/json" \
  -d '{
    "model": "<model-id>",
    "max_tokens": 512,
    "messages": [{"role":"user","content":"Hello"}]
  }'
```

## Tools / function calling

Send standard `tools` and `tool_choice` in OpenAI format:

```json
{
  "model": "<model-id>",
  "messages": [{"role":"user","content":"What is the weather in Hanoi?"}],
  "tools": [{
    "type": "function",
    "function": {
      "name": "get_weather",
      "description": "Get current weather for a city",
      "parameters": {
        "type": "object",
        "properties": {"city": {"type": "string"}},
        "required": ["city"]
      }
    }
  }]
}
```

Append the model's tool call message and a `role: "tool"` message with the result, then call `/chat/completions` again.

## Multimodal input

For vision-capable models, use OpenAI content parts:

```json
{
  "role": "user",
  "content": [
    {"type": "text", "text": "Describe this image."},
    {"type": "image_url", "image_url": {"url": "https://example.com/image.png"}}
  ]
}
```

## Tips

- Keep `messages` alternating user/assistant where providers require it; system messages go first.
- Use `max_tokens` (or `max_completion_tokens` if the model requires it) to bound output.
- Large prompts may be buffered by the gateway's configured JSON body limit; if you receive a body-too-large style error, ask the operator to raise `MAX_JSON_BODY_SIZE_MB`.
- On `429`, back off exponentially and check the key's token/rate quotas in the dashboard.
