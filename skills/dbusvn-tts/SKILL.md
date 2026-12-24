---
name: dbusvn-tts
description: Convert text to speech through Dbusvn Router's OpenAI-compatible audio endpoint (/v1/audio/speech), plus music and sound-generation where configured.
---

# Dbusvn Router — Text-to-Speech

## Endpoint

`POST $DBUSVN_BASE_URL/audio/speech`

Required JSON fields: `model`, `input` (non-empty text). Common optional fields: `voice`, `response_format` (`mp3`, `opus`, `aac`, `flac`, `wav`, `pcm` depending on provider), `speed`.

```bash
curl -sS "$DBUSVN_BASE_URL/audio/speech" \
  -H "Authorization: Bearer $DBUSVN_API_KEY" \
  -H "Content-Type: application/json" \
  -d '{
    "model": "<tts-model-or-voice-id>",
    "input": "Xin chào, đây là bản thử nghiệm giọng nói.",
    "voice": "alloy",
    "response_format": "mp3"
  }" \
  --output speech.mp3
```

The success response is binary audio (not JSON). Check the HTTP status and content type before saving; if an error occurs the gateway returns a JSON error body instead.

## Discover models

`GET $DBUSVN_BASE_URL/models` lists the gateway's published models. TTS-capable entries may include voice/language in the model ID depending on the provider (for example `edge-tts`, `google-tts`, or provider-native voice models). Use the ID as returned.

## Extra audio endpoints

Where the gateway has configured providers for them:

- `POST /v1/audio/music` — music generation.
- `POST /v1/audio/sound-generation` — sound effects.

Send JSON with `model` and the provider's expected fields; consult `/models` for available IDs.

## Tips

- Keep `input` within the model's text limit; split long scripts into chunks and concatenate audio.
- If `voice` is omitted, many providers use their default voice. A voice embedded in the model ID (`provider/voice`) may be used when no `voice` field is supplied.
- Write the response to a file; do not try to parse audio bytes as JSON.
