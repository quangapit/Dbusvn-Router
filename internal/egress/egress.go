// Package egress binds each account+session to a sticky outbound egress,
// tracks per-egress health/cooldown, falls back only when the bound egress is
// unavailable, and records which egress served every request.
package egress

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sync"
	"time"
)

var ErrNoEgress = errors.New("egress: no available egress")

type SelectRequest struct {
	AccountID string
	SessionID string
	PoolID    string
	Provider  string
	URLs      []string
	Exclude   map[string]bool
	Now       time.Time
}

type healthState struct {
	Health        float64
	CooldownUntil time.Time
	LastSuccess   time.Time
	LastFailure   time.Time
}

type binding struct {
	PoolID    string
	EgressURL string
	BoundAt   time.Time
	LastUsed  time.Time
}

type Manager struct {
	db       *sql.DB
	mu       sync.Mutex
	bindings map[string]binding
	health   map[string]healthState
}

func NewManager(db *sql.DB) *Manager {
	return &Manager{db: db, bindings: make(map[string]binding), health: make(map[string]healthState)}
}

func bindKey(accountID, sessionID string) string {
	if sessionID == "" {
		sessionID = "default"
	}
	return accountID + "\x00" + sessionID
}

func (m *Manager) healthLocked(url string) healthState {
	if h, ok := m.health[url]; ok {
		return h
	}
	return healthState{Health: 1}
}

func (m *Manager) availableLocked(url string, now time.Time) bool {
	h := m.healthLocked(url)
	return h.Health > 0.2 && !h.CooldownUntil.After(now)
}

// Select returns the sticky egress for account+session. When the bound egress
// is excluded or unhealthy it falls back to the next healthy egress and makes
// that the new binding; it never switches while the bound one is healthy.
func (m *Manager) Select(ctx context.Context, req SelectRequest) (string, error) {
	if len(req.URLs) == 0 {
		return "", ErrNoEgress
	}
	if req.AccountID == "" {
		return "", ErrNoEgress
	}
	now := req.Now
	if now.IsZero() {
		now = time.Now().UTC()
	}
	key := bindKey(req.AccountID, req.SessionID)
	m.mu.Lock()
	b, ok := m.bindings[key]
	if !ok && m.db != nil {
		var poolID, urlStr, boundAt, lastUsed string
		err := m.db.QueryRowContext(ctx, `SELECT pool_id, egress_url, bound_at, last_used_at FROM account_egress_bindings WHERE account_id = ? AND session_id = ?`, req.AccountID, sessionKey(req.SessionID)).Scan(&poolID, &urlStr, &boundAt, &lastUsed)
		if err == nil {
			b = binding{PoolID: poolID, EgressURL: urlStr}
			b.BoundAt, _ = time.Parse(time.RFC3339, boundAt)
			b.LastUsed, _ = time.Parse(time.RFC3339, lastUsed)
			m.bindings[key] = b
			ok = true
		} else if err != sql.ErrNoRows {
			m.mu.Unlock()
			return "", fmt.Errorf("egress binding read: %w", err)
		}
	}
	if ok && req.Exclude[b.EgressURL] == false && contains(req.URLs, b.EgressURL) && m.availableLocked(b.EgressURL, now) {
		b.LastUsed = now
		m.bindings[key] = b
		m.mu.Unlock()
		return b.EgressURL, nil
	}
	// Pick a healthy unexcluded fallback, preserving pool order as tie-break.
	chosen := ""
	for _, u := range req.URLs {
		if req.Exclude[u] {
			continue
		}
		if m.availableLocked(u, now) {
			chosen = u
			break
		}
	}
	if chosen == "" {
		for _, u := range req.URLs {
			if !req.Exclude[u] {
				chosen = u
				break
			}
		}
	}
	if chosen == "" {
		m.mu.Unlock()
		return "", ErrNoEgress
	}
	nb := binding{PoolID: req.PoolID, EgressURL: chosen, BoundAt: now, LastUsed: now}
	m.bindings[key] = nb
	m.mu.Unlock()
	m.persistBinding(ctx, req, nb)
	return chosen, nil
}

func sessionKey(sessionID string) string {
	if sessionID == "" {
		return "default"
	}
	return sessionID
}

func contains(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

func (m *Manager) persistBinding(ctx context.Context, req SelectRequest, b binding) {
	if m.db == nil {
		return
	}
	now := time.Now().UTC().Format(time.RFC3339)
	boundAt := b.BoundAt.UTC().Format(time.RFC3339)
	if b.BoundAt.IsZero() {
		boundAt = now
	}
	_, _ = m.db.ExecContext(ctx, `
INSERT INTO account_egress_bindings(account_id, session_id, pool_id, egress_url, bound_at, last_used_at)
VALUES (?, ?, ?, ?, ?, ?)
ON CONFLICT(account_id, session_id) DO UPDATE SET
  pool_id = excluded.pool_id,
  egress_url = excluded.egress_url,
  last_used_at = excluded.last_used_at`,
		req.AccountID, sessionKey(req.SessionID), req.PoolID, b.EgressURL, boundAt, b.LastUsed.UTC().Format(time.RFC3339))
}

// Report records the result of a request that used egressURL and adjusts its
// health/cooldown. It also appends the reconciliation row.
func (m *Manager) Report(ctx context.Context, accountID, sessionID, poolID, egressURL, provider string, status int, retryAfter, latency time.Duration, now time.Time) {
	if now.IsZero() {
		now = time.Now().UTC()
	}
	m.mu.Lock()
	h := m.healthLocked(egressURL)
	switch {
	case status >= 200 && status < 400:
		h.Health += 0.05
		if h.Health > 1 {
			h.Health = 1
		}
		h.LastSuccess = now
		h.CooldownUntil = time.Time{}
	case status == 429:
		h.Health -= 0.25
		h.LastFailure = now
		cool := retryAfter
		if cool <= 0 {
			cool = 30 * time.Second
		}
		h.CooldownUntil = now.Add(cool)
	case status >= 500 || status == 0:
		h.Health -= 0.15
		h.LastFailure = now
		cool := retryAfter
		if cool <= 0 {
			cool = 10 * time.Second
		}
		h.CooldownUntil = now.Add(cool)
	default:
		h.Health -= 0.05
		h.LastFailure = now
	}
	if h.Health < 0.1 {
		h.Health = 0.1
	}
	m.health[egressURL] = h
	m.mu.Unlock()
	if m.db != nil {
		ts := now.UTC().Format(time.RFC3339)
		_, _ = m.db.ExecContext(ctx, `
INSERT INTO egress_health(egress_url, health_score, cooldown_until, last_success_at, last_failure_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?)
ON CONFLICT(egress_url) DO UPDATE SET
  health_score = excluded.health_score,
  cooldown_until = excluded.cooldown_until,
  last_success_at = excluded.last_success_at,
  last_failure_at = excluded.last_failure_at,
  updated_at = excluded.updated_at`, egressURL, h.Health, formatTime(h.CooldownUntil), formatTime(h.LastSuccess), formatTime(h.LastFailure), ts)
		_, _ = m.db.ExecContext(ctx, `
INSERT INTO egress_requests(timestamp, request_id, account_id, session_id, pool_id, egress_url, egress_kind, status_code, outcome, latency_ms)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, ts, "", accountID, sessionKey(sessionID), poolID, egressURL, egressKind(egressURL), int64(status), outcome(status), latency.Milliseconds())
	}
}

func formatTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}

func outcome(status int) string {
	switch {
	case status >= 200 && status < 400:
		return "ok"
	case status == 429:
		return "rate_limited"
	case status >= 500 || status == 0:
		return "upstream_error"
	default:
		return "client_error"
	}
}

func egressKind(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u == nil {
		return "direct"
	}
	if u.Scheme == "http" || u.Scheme == "https" {
		return "http"
	}
	return u.Scheme
}

// CheckHealth probes an egress against targetURL. It is exposed for operators
// and background checks; the hot path also updates health from real requests.
func (m *Manager) CheckHealth(ctx context.Context, egressURL, targetURL string, timeout time.Duration) error {
	if targetURL == "" {
		return fmt.Errorf("egress health check: empty target")
	}
	u, err := url.Parse(egressURL)
	if err != nil {
		return fmt.Errorf("egress health check: parse egress: %w", err)
	}
	tr := &http.Transport{Proxy: http.ProxyURL(u)}
	if timeout <= 0 {
		timeout = 5 * time.Second
	}
	client := &http.Client{Transport: tr, Timeout: timeout}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
	if err != nil {
		return fmt.Errorf("egress health check: request: %w", err)
	}
	resp, err := client.Do(req)
	if err != nil {
		m.Report(ctx, "healthcheck", "healthcheck", "", egressURL, "", 0, 0, 0, time.Now())
		return fmt.Errorf("egress health check: %w", err)
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	m.Report(ctx, "healthcheck", "healthcheck", "", egressURL, "", resp.StatusCode, 0, 0, time.Now())
	if resp.StatusCode >= 500 {
		return fmt.Errorf("egress health check: status %d", resp.StatusCode)
	}
	return nil
}

// Binding returns the current sticky egress for an account+session, if any.
func (m *Manager) Binding(accountID, sessionID string) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.bindings[bindKey(accountID, sessionID)].EgressURL
}
