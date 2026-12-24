---
name: dbusvn-embeddings
description: Create embeddings and rerank documents through Dbusvn Router's OpenAI-compatible /v1/embeddings, /v1/multimodal-embeddings and /v1/rerank endpoints.
---

# Dbusvn Router — Embeddings & Rerank

## Endpoints

- `POST $DBUSVN_BASE_URL/embeddings` — text embeddings.
- `POST $DBUSVN_BASE_URL/multimodal-embeddings` — embeddings for multimodal input where a provider supports it.
- `POST $DBUSVN_BASE_URL/rerank` — rerank documents against a query.
- `GET $DBUSVN_BASE_URL/models` — discover embedding/rerank model IDs.

## Create embeddings

```bash
curl -sS "$DBUSVN_BASE_URL/embeddings" \
  -H "Authorization: Bearer $DBUSVN_API_KEY" \
  -H "Content-Type: application/json" \
  -d '{
    "model": "<embedding-model-id>",
    "input": ["first document", "second document"],
    "encoding_format": "float"
  }'
```

`input` accepts a string or array of strings (some providers also accept token arrays). Optional `dimensions` requests a truncated vector size where the provider supports it.

Typical response:

```json
{
  "object": "list",
  "data": [
    {"object": "embedding", "index": 0, "embedding": [0.01, -0.02, "..."]}
  ],
  "model": "<model-id>",
  "usage": {"prompt_tokens": 12, "total_tokens": 12}
}
```

## Rerank

```bash
curl -sS "$DBUSVN_BASE_URL/rerank" \
  -H "Authorization: Bearer $DBUSVN_API_KEY" \
  -H "Content-Type: application/json" \
  -d '{
    "model": "<rerank-model-id>",
    "query": "how to reset my password",
    "documents": ["Reset password from Settings", "Pricing plans", "API reference"]
  }'
```

The response returns ranked results with relevance scores; field names follow the provider (typically `results: [{index, relevance_score}]`).

## Tips

- Batch inputs to reduce request overhead, but stay below the provider's per-request token/item limit.
- Normalize/truncate vectors only after receiving them; request `dimensions` when your vector store requires a fixed size and the model supports it.
- Use the exact model ID from the gateway; embedding-only and chat-only models are not interchangeable.
