---
name: dbusvn
description: Entry skill for Dbusvn Router — setup, authentication, model discovery, and links to every capability skill (chat, image, TTS, STT, video, embeddings, web search, web fetch).
---

# Dbusvn Router — Entry Skill

Dbusvn Router is an OpenAI-compatible AI gateway: one base URL and one API key route chat, media, embeddings and web tools to many upstream providers. Use this skill first, then load the capability skill you need.

## Setup

Set two environment variables in your shell or tool config:

```bash
export DBUSVN_BASE_URL="https://your-gateway.example/v1"
export DBUSVN_API_KEY="sk-your-key"
```

- If your gateway is local, a typical base URL is `http://localhost:20130/v1`.
- Every request authenticates with `Authorization: Bearer $DBUSVN_API_KEY`.
- OpenAI SDKs: set `base_url` to `$DBUSVN_BASE_URL` and `api_key` to `$DBUSVN_API_KEY`.
- Anthropic SDKs: use the same origin as base URL; Dbusvn Router also serves `/v1/messages`.

## Verify access and discover models

Always discover model IDs from the gateway instead of guessing them:

```bash
curl -sS "$DBUSVN_BASE_URL/models" \
  -H "Authorization: Bearer $DBUSVN_API_KEY"
```

Use an ID returned by `/models` (or one allowed for your key) in the `model` field of every request. If a key is restricted to an allowlist, models outside it return an error.

## Minimal chat check

```bash
curl -sS "$DBUSVN_BASE_URL/chat/completions" \
  -H "Authorization: Bearer $DBUSVN_API_KEY" \
  -H "Content-Type: application/json" \
  -d '{"model":"<model-id-from-/models>","messages":[{"role":"user","content":"Say hello"}]}'
```

## Capability skills

Load the matching skill for full request/response details:

| Capability | Endpoint | Skill |
|---|---|---|
| Chat / code generation | `/v1/chat/completions`, `/v1/messages` | [https://raw.githubusercontent.com/quangapit/Dbusvn-Router/refs/heads/main/skills/dbusvn-chat/SKILL.md](https://raw.githubusercontent.com/quangapit/Dbusvn-Router/refs/heads/main/skills/dbusvn-chat/SKILL.md) |
| Image generation & edits | `/v1/images/generations`, `/v1/images/edits` | [https://raw.githubusercontent.com/quangapit/Dbusvn-Router/refs/heads/main/skills/dbusvn-image/SKILL.md](https://raw.githubusercontent.com/quangapit/Dbusvn-Router/refs/heads/main/skills/dbusvn-image/SKILL.md) |
| Text-to-speech | `/v1/audio/speech` | [https://raw.githubusercontent.com/quangapit/Dbusvn-Router/refs/heads/main/skills/dbusvn-tts/SKILL.md](https://raw.githubusercontent.com/quangapit/Dbusvn-Router/refs/heads/main/skills/dbusvn-tts/SKILL.md) |
| Speech-to-text | `/v1/audio/transcriptions` | [https://raw.githubusercontent.com/quangapit/Dbusvn-Router/refs/heads/main/skills/dbusvn-stt/SKILL.md](https://raw.githubusercontent.com/quangapit/Dbusvn-Router/refs/heads/main/skills/dbusvn-stt/SKILL.md) |
| Video generation | `/v1/videos/generations` | [https://raw.githubusercontent.com/quangapit/Dbusvn-Router/refs/heads/main/skills/dbusvn-video/SKILL.md](https://raw.githubusercontent.com/quangapit/Dbusvn-Router/refs/heads/main/skills/dbusvn-video/SKILL.md) |
| Embeddings & rerank | `/v1/embeddings`, `/v1/rerank` | [https://raw.githubusercontent.com/quangapit/Dbusvn-Router/refs/heads/main/skills/dbusvn-embeddings/SKILL.md](https://raw.githubusercontent.com/quangapit/Dbusvn-Router/refs/heads/main/skills/dbusvn-embeddings/SKILL.md) |
| Web search | `/v1/search` | [https://raw.githubusercontent.com/quangapit/Dbusvn-Router/refs/heads/main/skills/dbusvn-web-search/SKILL.md](https://raw.githubusercontent.com/quangapit/Dbusvn-Router/refs/heads/main/skills/dbusvn-web-search/SKILL.md) |
| Web fetch / scrape | `/v1/web/fetch`, `/v1/scrape` | [https://raw.githubusercontent.com/quangapit/Dbusvn-Router/refs/heads/main/skills/dbusvn-web-fetch/SKILL.md](https://raw.githubusercontent.com/quangapit/Dbusvn-Router/refs/heads/main/skills/dbusvn-web-fetch/SKILL.md) |

## General rules

1. Read model IDs from `/v1/models` (or ask the gateway) before calling a capability.
2. Send JSON with `Content-Type: application/json` unless the skill says multipart.
3. Respect `429` (rate/quota) and `401`/`403` (key/model access) responses; do not loop-hammer a refused key.
4. Use streaming only when the skill/endpoint supports it and your client can consume SSE.
5. Never print or commit `$DBUSVN_API_KEY`; pass it only in headers.
