# Changelog

All notable changes to Dbusvn Router are documented in this file.

## [1.0.15] - 2026-12-27

### Added
- Automatic Test Connection for connections currently showing an error. A background worker scans every provider: active connections with a visible error (lastError, testStatus error/failed, status error, rateLimitedUntil, modelLock_*, backoffLevel or errorCode) are probed 45 seconds after the error; clean and disabled connections are never probed. A passing probe clears the error markers and cooldown fields, while a failed probe retries with gradual backoff (45s, then 2m, 5m, 15m). `Provider test not supported` is not retried, and a newer error resets the delay to 45 seconds.

## [1.0.14] - 2026-12-26

### Fixed
- Connection test no longer borrows an unrelated active proxy pool. A connection
  with no proxy of its own is probed direct, exactly like the chat pipeline
  (`resolveProviderProxyPoolIDFrom` only uses a pool the provider strategy
  names). Borrowing made "Test connection" run through an egress production
  never uses, which surfaced unrelated upstream refusals (for example
  `Too many requests ... bad_response_status_code`) as if they belonged to the
  key, and made a connection with no proxy look like it had one.

## [1.0.13] - 2026-12-25

### Added
- Per-account client profiles with fixed coherent browser headers, separate cookie jars, and per-account session lifecycle/health tracking; 4xx/429 responses lower health without resetting the fixed profile.
- Sticky egress binding per account+session with egress health/cooldown, fallback, credential-safe hashed persistence, and per-request egress audit.
- Per-account request shaper with rate, burst, jitter, concurrency limit and Retry-After/429/5xx/quota-reset backoff.
- Graduated warm-up for new or long-idle accounts with daily request thresholds and request-kind restrictions.
- Health-aware scheduler with model-scoped sticky sessions, strict stickiness only for conversation-bound providers, and failover for ordinary providers.
- Account guard and tool guard: unified scope classification for ban, quota, re-auth/reconnect, egress/IP, provider, request, client-shape and tool-flow signals; persistent guard states/audit; client scan burst throttling; stalled tool-loop intervention and tool-model/credential-safe audit.
- SQLite and PostgreSQL schema for client profiles, sessions, egress bindings/audit, warm-up and guard state/events.

### Fixed
- Local/provider-limit refusals no longer park provider accounts; egress/IP errors no longer lock accounts.
- Proxy-profile transport preserves proxy and strict-proxy markers; proxy credentials are not stored in guard/egress audit rows.
- Sticky sessions no longer fail whole requests when a bound ordinary account is temporarily unavailable; combo timeout is reported as 504 instead of client-cancel 499.
- Warm-up, egress health persistence, client throttle false positives, tool-loop false intervention, and guard state escalation/overwrite edge cases fixed with regression tests.

## [1.0.12] - 2026-12-24

### Fixed
- Parse DeepSeek flat `prompt_cache_hit_tokens` (and flat `cache_read_input_tokens`) into `cached_tokens` during usage accounting, so cached tokens are stored, shown in Usage/Cache analytics and priced correctly.
- Align all cache readers (usage stats, request details, client-key grouping, cache analytics SQL) with the same `prompt_cache_hit_tokens` support.
- Existing historical rows are not rewritten retroactively; new requests record cached tokens correctly.

## [1.0.11] - 2026-12-23

### Fixed
- Self-update now uses the platform-specific binary asset URL from the GitHub release feed instead of downloading the generic `releases/latest` page, fixing `SHA256 mismatch` when running `dbusvn-router update`.
- `version.json` now publishes direct per-platform `downloadUrls` (`linux_amd64`, `windows_amd64`) so existing 1.0.9/1.0.10 installs can detect and install updates correctly.

## [1.0.10] - 2026-12-23

### Added
- Quick **Setup** action for the **llmtrim (fkiene)** and **ToolTrim (nac7)** compression plugins, matching the Headroom “Chưa cài đặt / Setup” flow. Clicking Setup installs the plugin and enables it automatically.
- User API key creation modal with **Tên khóa**, optional **Ngân sách token**, and optional **Giới hạn ngữ cảnh**. User-created keys are capped by the admin-issued primary key and keep their requested caps when the primary policy changes.
- **Test Connection** buttons for OIDC and SAML in Settings.
- Dedicated **level-2 backup password**: first setup needs only the new backup password (must differ from the login password); changing/removing it requires the current backup password, never the login password.

### Changed
- Settings page uses compact independent columns, removing stretched cards and large blank gaps.
- Saving SSO-only settings now runs the connection test automatically if needed and retries the save only after the test passes; incomplete or invalid configurations remain blocked to prevent lockout.
- Key settings display context limits for additional keys and clarify per-account analytics wording.

### Fixed
- `Failed to save settings: this SSO configuration has not passed a connection test` is resolved through the SSO Test Connection action and automatic test-before-retry save flow.
- OIDC login behind a TLS-terminating reverse proxy works when `BASE_URL` is configured, fixing `oidc_base_url_required`.
- Backup password setup and change flows no longer reuse the login password.
- Added `CHANGELOG.md` release history.

## [1.0.9] - 2026-12-23

### Added
- Optional username/password account login (off by default), configurable in first-run setup or Settings → Security & Password.
- Admin and user roles: admins keep full access; users see only Usage & Analytics, Endpoint & Key, and Models.
- Per-user API keys issued by admin with model allowlist, token quota, expiry and automatic refresh (days or hours).
- Multiple API keys per account: admin can create, edit and delete any number of keys; users can create named additional keys inheriting the admin-issued primary key's model, quota and expiry limits and following later policy changes.
- Per-user analytics aggregated across all account keys; admin can view each account's usage.
- User Models page listing allowed models with search and copy.

### Security & Fixes
- Key policy updates invalidate the API-key auth cache immediately.
- Session role gate validates account state and token version, including admin-only routes; demoted or disabled accounts lose access immediately.
- TOTP failures count toward login lockout instead of resetting it.
- Backup export/import strips the account login flag to avoid lockout on fresh restores.
- Account self password reset keeps the admin's current session signed in.

## [1.0.8] - 2026-12-22

### Fixed
- Uploaded Tray icon is applied as the browser/app favicon on the login page and dashboard.
- Local tray companion reads `trayAppName` / `trayIcon` from the public `/api/auth/status` endpoint, downloads the uploaded icon, converts PNG/JPEG to ICO for Windows, refreshes automatically every 5 seconds and falls back to the embedded tray icon on failure.
- Uploaded tray icon is served publicly for the local tray companion without requiring a dashboard session.
- Tray icon upload accepts PNG, JPEG and ICO formats.

Older releases are available on the [GitHub Releases](https://github.com/quangapit/Dbusvn-Router/releases) page.
