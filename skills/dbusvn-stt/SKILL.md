---
name: dbusvn-stt
description: Transcribe or translate audio to text through Dbusvn Router's OpenAI-compatible transcription endpoints (/v1/audio/transcriptions and /v1/audio/translations).
---

# Dbusvn Router — Speech-to-Text

## Endpoints

- `POST $DBUSVN_BASE_URL/audio/transcriptions` — transcribe audio in its original language.
- `POST $DBUSVN_BASE_URL/audio/translations` — translate audio to English (provider permitting).

Both use `multipart/form-data`.

## Transcribe an audio file

```bash
curl -sS "$DBUSVN_BASE_URL/audio/transcriptions" \
  -H "Authorization: Bearer $DBUSVN_API_KEY" \
  -F "model=<stt-model-id>" \
  -F "file=@recording.mp3" \
  -F "language=vi" \
  -F "response_format=json"
```

Form fields:

- `file` — required audio file (mp3, wav, m4a, webm, etc. depending on provider).
- `model` — required model ID from `/v1/models`.
- `language` — optional ISO-639-1 hint (e.g. `vi`, `en`) for better accuracy.
- `response_format` — `json`, `text`, `srt`, `vtt`, or provider-supported verbosity.
- `prompt` — optional context to guide transcription.

Typical JSON response:

```json
{"text": "Nội dung bản ghi âm..."}
```

## Translate to English

```bash
curl -sS "$DBUSVN_BASE_URL/audio/translations" \
  -H "Authorization: Bearer $DBUSVN_API_KEY" \
  -F "model=<stt-model-id>" \
  -F "file=@recording.mp3" \
  -F "response_format=json"
```

## Tips

- Use a model published by the gateway; whisper-style IDs and provider-specific STT models are routed by the gateway.
- Keep uploads reasonable size; media uploads have their own larger ceiling than JSON requests.
- For long recordings, chunk the audio and transcribe sequentially.
- Check error status: failures return JSON error bodies rather than a `text` result.
