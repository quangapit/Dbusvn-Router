---
name: dbusvn-video
description: Generate or edit video through Dbusvn Router's video endpoints (/v1/videos/generations, /v1/videos/edits, /v1/videos/extensions).
---

# Dbusvn Router — Video Generation

## Endpoints

- `POST $DBUSVN_BASE_URL/videos/generations` — text/image-to-video generation.
- `POST $DBUSVN_BASE_URL/videos/edits` — edit an existing video.
- `POST $DBUSVN_BASE_URL/videos/extensions` — extend an existing video.
- `GET $DBUSVN_BASE_URL/models` — discover available video model IDs.

## Generate a video

```bash
curl -sS "$DBUSVN_BASE_URL/videos/generations" \
  -H "Authorization: Bearer $DBUSVN_API_KEY" \
  -H "Content-Type: application/json" \
  -d '{
    "model": "<video-model-id>",
    "prompt": "A slow aerial shot of a misty mountain valley at sunrise, cinematic",
    "duration": 5,
    "aspect_ratio": "16:9"
  }'
```

Field support varies by provider/model; common fields include `prompt`, `image` (start frame URL/data), `duration`/`seconds`, `aspect_ratio`, `resolution`, `fps`, and `seed`. Pass provider-specific fields through the JSON body when supported.

For image-to-video, include the start frame in the provider's expected field (commonly `image` as a URL or object depending on provider).

## Edit / extend video

Send JSON (or multipart when required by the chosen provider) with `model`, `prompt`, and `video` (video URL or uploaded file). For `/videos/edits` specify the edit prompt and source video; for `/videos/extensions` specify the source video and extension instruction/duration.

## Handling responses

Video providers may return either a completed `data`/video URL in the response or a job object (`id`, `status`, etc.). Inspect the JSON response and, if the provider returns a job, poll the provider's documented status endpoint or follow the returned URL. `GET /v1/videos/{id}` is also available for job-id lookups supported by the gateway.

## Tips

- Video generation is often slow and expensive; use short durations and one clip per request while testing.
- Check the model's provider capabilities via `/v1/models` and the dashboard before assuming a field is supported.
- Retry `429` with backoff; do not create duplicate jobs on timeout without checking status first.
