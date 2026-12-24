---
name: dbusvn-image
description: Generate and edit images through Dbusvn Router's OpenAI-compatible image endpoints (/v1/images/generations and /v1/images/edits).
---

# Dbusvn Router — Image Generation

## Endpoints

- `POST $DBUSVN_BASE_URL/images/generations` — text-to-image.
- `POST $DBUSVN_BASE_URL/images/edits` — image edit / variation (multipart form-data).
- `GET $DBUSVN_BASE_URL/models` — discover available image model IDs (provider/model names as published by the gateway).

## Generate an image

```bash
curl -sS "$DBUSVN_BASE_URL/images/generations" \
  -H "Authorization: Bearer $DBUSVN_API_KEY" \
  -H "Content-Type: application/json" \
  -d '{
    "model": "<image-model-id>",
    "prompt": "A minimal product photo of a ceramic coffee cup on a wooden desk, soft window light",
    "n": 1,
    "size": "1024x1024",
    "response_format": "url"
  }'
```

Common optional fields (provider support varies):

- `n` — number of images.
- `size` — e.g. `1024x1024`, `1024x1792`, `1792x1024`, or provider-specific sizes.
- `quality`, `style` — where the model supports them.
- `response_format` — `url` or `b64_json` depending on provider; if omitted the provider default applies.
- `seed` — where supported for reproducibility.

The response typically follows OpenAI's shape:

```json
{
  "created": 1700000000,
  "data": [{"url": "https://..."}]
}
```

or `{"data":[{"b64_json":"..."}]}` for base64 responses.

## Edit an image (multipart)

```bash
curl -sS "$DBUSVN_BASE_URL/images/edits" \
  -H "Authorization: Bearer $DBUSVN_API_KEY" \
  -F "model=<image-model-id>" \
  -F "prompt=Make the background a clean light grey studio" \
  -F "image=@input.png" \
  -F "size=1024x1024"
```

Use the exact field names and supported inputs for the chosen model/provider. For edits, keep the input image reasonably small (PNG/JPEG/WebP as required by the provider).

## Tips

- Pick an image-capable model from the gateway; chat-only model IDs will fail.
- Save `b64_json` images by base64-decoding the value to a file yourself.
- On `429`/`403`, check the key's quota and model allowlist.
- Provider-specific options can usually be passed through in the JSON body if the model supports them.
