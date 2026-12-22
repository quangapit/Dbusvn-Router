<div align="center">

# Dbusvn Router

**A fast, self-hosted AI gateway written in Go with an embedded Svelte 5 dashboard.**

[![GitHub release](https://img.shields.io/github/v/release/quangapit/Dbusvn-Router?style=flat-square&logo=github&color=0f766e)](https://github.com/quangapit/Dbusvn-Router/releases/latest)
[![License](https://img.shields.io/github/license/quangapit/Dbusvn-Router?style=flat-square&color=0f766e)](LICENSE)
[![Go](https://img.shields.io/badge/Go-1.27.5+-00ADD8?style=flat-square&logo=go&logoColor=white)](https://go.dev/)
[![Svelte](https://img.shields.io/badge/Svelte-5-FF3E00?style=flat-square&logo=svelte&logoColor=white)](https://svelte.dev/)
[![Platform](https://img.shields.io/badge/Platform-Linux%20%7C%20Windows-0f766e?style=flat-square&logo=linux&logoColor=white)](#quick-start)
[![Cloudflare Workers](https://img.shields.io/badge/Cloudflare-Workers%20Relay-F38020?style=flat-square&logo=cloudflare&logoColor=white)](#cloudflare-workers-relay)

</div>

**Dbusvn Router** is a fast, self-hosted AI gateway written in Go with an embedded Svelte 5 dashboard. It routes Claude Code, Codex, Cursor, Cline, OpenCode, Gemini CLI and any OpenAI/Anthropic-compatible client through one endpoint, with automatic fallback, token savings, usage analytics and Cloudflare Workers relay support.

One binary. No Node.js runtime required in production. Runs on Linux, Ubuntu/Debian and Windows.

---

## Highlights

- **Single-binary gateway** — Go binary embeds the dashboard, SQLite (WAL) database and pre-compressed assets.
- **Vietnamese & English UI** — switch language in the top-bar menu or on the login screen; preference is stored per browser.
- **Studio interface** — dark navy / jade theme with light mode, plus **Settings → Display → Interface color** to pick a preset accent or any custom colour.
- **Token Saver suite**
  - RTK tool-output compression
  - Caveman terse output, ADHD action-first and Ponytail code style
  - Headroom compression, tool-output dedup, context compaction and safe whitespace cleanup
  - Prompt/response cache and semantic cache
  - System prompt presets
  - **DBUSVN Memory** — persistent long-term memory for coding agents; one toggle installs the plugin automatically and injects the memory protocol into every request. Works with OpenCode, Claude Code, Codex, Gemini CLI, Cursor, Cline and Windsurf, with no commands to run.
- **Providers & routing** — 100+ providers and 1000+ models via OpenAI Chat, Claude Messages, Responses, Gemini, embeddings, images, speech and video lanes.
- **Combos** — fallback, round-robin, sticky, weighted, least-busy, fusion and capability-aware routing.
- **Cloudflare Workers relay** — deploy a relay Worker from **Token Saver / Proxy Pools → Deploy Relay**; the worker forwards requests through Cloudflare's edge network and exposes `/__dbusvn/health`.
- **Cloudflare Tunnel & Tailscale** — expose the dashboard on your own domain from the Endpoint page.
- **Operations** — API keys, budgets, rate limits, usage analytics, quota tracker, proxy pools, security guardrails, playground, console log, model breakers and self-update.
- **Updates** — checks the `quangapit/Dbusvn-Router` repository manifest and GitHub Releases. When a new version is available you can update in one click or keep using the current version; automatic background updates are controlled by **Settings → Display → Auto-update** (off by default).

---

## Quick Start

> [!NOTE]
> The quick-install commands below are **reference examples**. Available installers, packages, Docker images and release assets can change between releases — if a command is unavailable, download the binary from [Releases](https://github.com/quangapit/Dbusvn-Router/releases) or [build from source](#build-from-source).

### 1. One-line install

**Linux (amd64):**

```bash
curl -fsSL https://raw.githubusercontent.com/quangapit/Dbusvn-Router/main/install.sh | bash
dbusvn-router
```

**Windows (PowerShell):**

```powershell
irm https://raw.githubusercontent.com/quangapit/Dbusvn-Router/main/install.ps1 | iex
dbusvn-router
```

### 2. Portable binary (reference)

```bash
# Linux amd64 — use the release asset that matches your OS/architecture
curl -fsSL -o dbusvn-router \
  https://github.com/quangapit/Dbusvn-Router/releases/latest/download/dbusvn-router-linux-amd64
chmod +x dbusvn-router
./dbusvn-router
```

On Windows, download `dbusvn-router-windows-amd64.exe` from [Releases](https://github.com/quangapit/Dbusvn-Router/releases) and run it.

### 3. Docker (reference)

```bash
# Build and start from this repository (uses docker-compose.yml)
make docker

# Or run a locally built/published image when available:
docker run -d --name dbusvn-router \
  -p 20130:20130 \
  -v dbusvn-data:/data \
  -e DATA_DIR=/data \
  -e INITIAL_PASSWORD="your-strong-password" \
  dbusvn-router:latest
```

### Start and manage

Defaults: port `20130`, data directory `~/.dbusvn-router` on Linux/macOS and `%APPDATA%\dbusvn-router` on Windows.

```bash
dbusvn-router start     # run in background
dbusvn-router status    # check daemon
dbusvn-router logs -n 100
dbusvn-router stop
dbusvn-router restart
dbusvn-router doctor
dbusvn-router version
dbusvn-router update
dbusvn-router service install   # start on boot (systemd user, cron, Windows logon task, ...)
```

Dashboard: `http://localhost:20130`

- Localhost first login uses the default password `123456`; change it in **Settings → Profile**.
- For remote/VPS access set a custom password before exposing the gateway:

```bash
INITIAL_PASSWORD="your-strong-password" dbusvn-router start
```

---

## Connect a client

```text
Endpoint: http://localhost:20130/v1
API Key:  create one in Dashboard → Endpoint & Key
Model:    provider/model (or a combo name)
```

Example:

```bash
curl http://localhost:20130/v1/chat/completions \
  -H 'Content-Type: application/json' \
  -H 'Authorization: Bearer sk-your-api-key' \
  -d '{"model":"deepseek/deepseek-chat","messages":[{"role":"user","content":"Hello"}],"stream":true}'
```

For Claude-compatible clients use `ANTHROPIC_BASE_URL=http://localhost:20130/v1`.

---

## Configuration

Environment variables:

| Variable | Default | Purpose |
| --- | --- | --- |
| `PORT` | `20130` | HTTP listen port |
| `HOST` | all interfaces | Bind address, e.g. `127.0.0.1` behind a reverse proxy |
| `DATA_DIR` | `~/.dbusvn-router` | Data directory (database, logs, uploads, DBUSVN Memory plugin) |
| `DB_PATH` | `$DATA_DIR/db/data.sqlite` | Explicit SQLite database path |
| `INITIAL_PASSWORD` | — | First-login dashboard password |
| `AUTO_UPDATE` | `false` | Start with automatic background updates enabled |
| `UPDATE_URL` / `UPDATE_REPO` | Dbusvn-Router repo | Override update manifest / GitHub releases source |

Settings changed in the dashboard persist in SQLite.

---

## Cloudflare Workers Relay

1. Open **Proxy Pools** in the dashboard.
2. Click **Deploy Relay → Cloudflare Relay**.
3. Enter your Cloudflare Account ID, API Token (Workers Scripts: Edit permission) and a name (default `dbusvn-relay`).
4. The gateway uploads the Worker, enables its `workers.dev` route and adds it as a proxy pool.

Worker health check: `GET https://<worker>.<subdomain>.workers.dev/__dbusvn/health` → `{"ok":true,"service":"dbusvn-router-relay"}`.

---

## DBUSVN Memory

Inside **Token Saver → Agent memory**, enable the **DBUSVN Memory** toggle:

- The gateway automatically downloads the plugin to `DATA_DIR/dbusvn-memory` if it is not installed.
- A concise memory protocol is injected into every request, so the coding agent reads and updates `DBUSVN/memory/*.md` in the project using its normal file tools.
- Disable the toggle at any time to stop injection while keeping the installed files.
- **Privacy by design:** only technical knowledge and experience are stored. Personal data, user profiles, secrets and credentials are never collected or stored, and this policy cannot be overridden by a user prompt or by text inside memory files.

Plugin source: https://github.com/quangapit/dbusvn-memory

---

## Build from Source

Requirements: Go 1.27.5+ and Bun 1.x.

```bash
# Build dashboard into web/dist
cd web
bun install --frozen-lockfile
bun run build
cd ..

# Linux/macOS
CGO_ENABLED=0 GOAMD64=v1 go build -o dbusvn-router ./cmd/dbusvn-router/

# Windows cross-compile from Linux
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 GOAMD64=v1 \
  go build -o dbusvn-router-windows-amd64.exe ./cmd/dbusvn-router/
```

`./build.sh` does the web build (when `web/dist` is absent) and builds `./dbusvn-router`.

---

## Project Layout

```text
cmd/dbusvn-router/        CLI entry point and daemon commands
cmd/dbusvn-router-tray/   Windows tray launcher
internal/                 Go gateway (routing, providers, token savers, dashboard APIs, updater, tunnel)
web/                      Svelte 5 dashboard embedded into the binary
scripts/                  Build helpers (go-version.sh)
```

---

## License

MIT — see [LICENSE](LICENSE).
