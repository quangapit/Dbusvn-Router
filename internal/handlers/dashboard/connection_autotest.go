package dashboard

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"dbusvn/router/internal/db"
	"dbusvn/router/internal/handlers/chat"
	"dbusvn/router/internal/handlerutil"
	"dbusvn/router/internal/log"
	"dbusvn/router/internal/models"
)

// Connection auto-test: any active connection currently showing an error gets
// one Test Connection probe 45 seconds after the error, so a recovered key
// clears its badge without the operator clicking Test. Connections without an
// error are never probed. A failed auto-test backs off (45s initial, then
// 2m/5m/15m) while a new external error resets the delay to 45s.
const (
	connectionAutoTestInitialDelay  = 45 * time.Second
	connectionAutoTestScanInterval  = 5 * time.Second
	connectionAutoTestMaxConcurrent = 3
	connectionAutoTestProbeTimeout  = 60 * time.Second
)

var connectionAutoTestBackoff = []time.Duration{
	2 * time.Minute,
	5 * time.Minute,
	15 * time.Minute,
}

// connectionErrorState is what the scheduler knows about one connection's
// visible error state.
type connectionErrorState struct {
	HasError    bool
	Fingerprint string
	At          time.Time
}

func parseConnectionErrorTime(v any) (time.Time, bool) {
	s, ok := v.(string)
	if !ok || strings.TrimSpace(s) == "" {
		return time.Time{}, false
	}
	t, err := time.Parse(time.RFC3339, strings.TrimSpace(s))
	if err != nil {
		return time.Time{}, false
	}
	return t.UTC(), true
}

func firstConnectionErrorText(m map[string]any, keys ...string) string {
	for _, k := range keys {
		if s, ok := m[k].(string); ok && strings.TrimSpace(s) != "" {
			return strings.TrimSpace(s)
		}
	}
	return ""
}

// connectionErrorStateFromData reports whether a connection's data blob shows
// an error and builds a fingerprint that changes when a new error lands.
// fallback is the connection's UpdatedAt (or now) used when no error timestamp
// is stored.
func connectionErrorStateFromData(raw map[string]any, fallback, now time.Time) connectionErrorState {
	if raw == nil {
		return connectionErrorState{}
	}
	var parts []string
	var at time.Time

	le, hasLE := raw["lastError"]
	if hasLE && le != nil {
		switch v := le.(type) {
		case string:
			if msg := strings.TrimSpace(v); msg != "" {
				parts = append(parts, "lastError:"+msg)
			}
		case map[string]any:
			msg := firstConnectionErrorText(v, "message", "error")
			_, hasStatus := v["status"]
			if msg != "" || hasStatus || len(v) > 0 {
				parts = append(parts, fmt.Sprintf("lastError:%s:%v", msg, v["status"]))
				if t, ok := parseConnectionErrorTime(v["timestamp"]); ok {
					at = t
					parts = append(parts, "ts:"+t.Format(time.RFC3339))
				}
			}
		}
	}
	if t, ok := parseConnectionErrorTime(raw["lastErrorAt"]); ok {
		if at.IsZero() {
			at = t
		}
		parts = append(parts, "lastErrorAt:"+t.Format(time.RFC3339))
	}
	if ts, ok := raw["testStatus"].(string); ok {
		switch strings.ToLower(strings.TrimSpace(ts)) {
		case "error", "failed":
			parts = append(parts, "testStatus:"+strings.ToLower(strings.TrimSpace(ts)))
		}
	}
	if st, ok := raw["status"].(string); ok && strings.EqualFold(strings.TrimSpace(st), "error") {
		parts = append(parts, "status:error")
	}
	if t, ok := parseConnectionErrorTime(raw["rateLimitedUntil"]); ok && t.After(now) {
		parts = append(parts, "rateLimitedUntil:"+t.Format(time.RFC3339))
	}
	if ec, ok := raw["errorCode"].(string); ok && strings.TrimSpace(ec) != "" {
		parts = append(parts, "errorCode:"+strings.TrimSpace(ec))
	}
	switch bl := raw["backoffLevel"].(type) {
	case float64:
		if bl > 0 {
			parts = append(parts, fmt.Sprintf("backoff:%v", bl))
		}
	case int:
		if bl > 0 {
			parts = append(parts, fmt.Sprintf("backoff:%d", bl))
		}
	case int64:
		if bl > 0 {
			parts = append(parts, fmt.Sprintf("backoff:%d", bl))
		}
	}
	var locks []string
	for k, v := range raw {
		if !strings.HasPrefix(k, "modelLock_") {
			continue
		}
		if t, ok := parseConnectionErrorTime(v); ok && t.After(now) {
			locks = append(locks, k+"="+t.Format(time.RFC3339))
		}
	}
	if len(locks) > 0 {
		sort.Strings(locks)
		parts = append(parts, "locks:"+strings.Join(locks, ","))
	}

	if len(parts) == 0 {
		return connectionErrorState{}
	}
	if at.IsZero() {
		at = fallback
	}
	if at.IsZero() {
		at = now
	}
	parts = append(parts, "at:"+at.Format(time.RFC3339))
	return connectionErrorState{
		HasError:    true,
		Fingerprint: strings.Join(parts, "|"),
		At:          at,
	}
}

func connectionErrorStateOf(conn *models.ProviderConnection, now time.Time) connectionErrorState {
	if conn == nil {
		return connectionErrorState{}
	}
	raw, _ := decodeConnectionData(conn.Data)
	fallback := now
	if t, err := time.Parse(time.RFC3339, conn.UpdatedAt); err == nil {
		fallback = t.UTC()
	}
	return connectionErrorStateFromData(raw, fallback, now)
}

// connectionAutoTestDueAt is the first probe time: 45s after the error, or 45s
// from now when the error predates the worker (startup, old stored error).
func connectionAutoTestDueAt(at, now time.Time) time.Time {
	if at.IsZero() || now.Sub(at) >= connectionAutoTestInitialDelay {
		return now.Add(connectionAutoTestInitialDelay)
	}
	return at.Add(connectionAutoTestInitialDelay)
}

// connectionAutoTestRetryDelay is the wait after the nth failed auto-test:
// 2m, 5m, then 15m capped.
func connectionAutoTestRetryDelay(attempt int) time.Duration {
	if attempt <= 0 {
		return connectionAutoTestInitialDelay
	}
	idx := attempt - 1
	if idx >= len(connectionAutoTestBackoff) {
		idx = len(connectionAutoTestBackoff) - 1
	}
	return connectionAutoTestBackoff[idx]
}

type connectionAutoTestEntry struct {
	stamp      string
	dueAt      time.Time
	attempts   int
	running    bool
	suppressed bool
}

type connectionAutoTester struct {
	h            *DashboardHandler
	mu           sync.Mutex
	entries      map[string]*connectionAutoTestEntry
	sem          chan struct{}
	now          func() time.Time
	scanInterval time.Duration
	probe        func(context.Context, *models.ProviderConnection, connectionProbeData, map[string]any) probeOutcome
	persist      func(context.Context, *models.ProviderConnection, map[string]any, probeOutcome)
}

func newConnectionAutoTester(h *DashboardHandler) *connectionAutoTester {
	return &connectionAutoTester{
		h:            h,
		entries:      make(map[string]*connectionAutoTestEntry),
		sem:          make(chan struct{}, connectionAutoTestMaxConcurrent),
		now:          time.Now,
		scanInterval: connectionAutoTestScanInterval,
		probe:        h.testSingleConnection,
		persist:      h.persistProbeResult,
	}
}

// StartConnectionAutoTest starts the background worker once for the process.
// A nil repo or context is a no-op.
func StartConnectionAutoTest(ctx context.Context, repo *db.Repo, chatH *chat.ChatHandler) {
	if ctx == nil || repo == nil {
		return
	}
	h := NewDashboardHandler(repo)
	h.ChatH = chatH
	t := newConnectionAutoTester(h)
	go t.run(ctx)
	log.Info("autotest", "connection auto-test worker started")
}

func (t *connectionAutoTester) run(ctx context.Context) {
	ticker := time.NewTicker(t.scanInterval)
	defer ticker.Stop()
	t.scanOnce(ctx, t.now())
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			now := t.now()
			t.scanOnce(ctx, now)
			t.dispatchDue(ctx, now)
		}
	}
}

// scanOnce reconciles the in-memory schedule against the current connection
// rows. Connections without an error are dropped from the schedule and never
// probed; inactive connections are skipped.
func (t *connectionAutoTester) scanOnce(ctx context.Context, now time.Time) {
	if t.h == nil || t.h.Repo == nil {
		return
	}
	conns, err := t.h.Repo.GetProviderConnections("", false)
	if err != nil {
		log.Warn("autotest", "connection scan failed", "error", err)
		return
	}
	seen := make(map[string]bool, len(conns))
	for _, conn := range conns {
		if conn == nil || conn.ID == "" {
			continue
		}
		seen[conn.ID] = true
		if conn.IsActive != 1 {
			t.drop(conn.ID)
			continue
		}
		state := connectionErrorStateOf(conn, now)
		if !state.HasError {
			t.drop(conn.ID)
			continue
		}
		t.mu.Lock()
		e, ok := t.entries[conn.ID]
		if !ok {
			e = &connectionAutoTestEntry{}
			t.entries[conn.ID] = e
		}
		if e.stamp != state.Fingerprint {
			e.stamp = state.Fingerprint
			e.attempts = 0
			e.suppressed = false
			if e.running {
				e.dueAt = time.Time{}
			} else {
				e.dueAt = connectionAutoTestDueAt(state.At, now)
			}
		}
		t.mu.Unlock()
	}
	t.mu.Lock()
	for id := range t.entries {
		if !seen[id] {
			delete(t.entries, id)
		}
	}
	t.mu.Unlock()
}

func (t *connectionAutoTester) drop(id string) {
	t.mu.Lock()
	if e, ok := t.entries[id]; ok && !e.running {
		delete(t.entries, id)
	}
	t.mu.Unlock()
}

func (t *connectionAutoTester) remove(id string) {
	t.mu.Lock()
	delete(t.entries, id)
	t.mu.Unlock()
}

// dueIDs returns the entry IDs whose timer elapsed, marks them running and
// takes a concurrency slot for each. A full semaphore leaves the entry due for
// the next tick.
func (t *connectionAutoTester) dueIDs(now time.Time) []string {
	t.mu.Lock()
	defer t.mu.Unlock()
	var due []string
	for id, e := range t.entries {
		if e == nil || e.running || e.suppressed || e.dueAt.IsZero() || now.Before(e.dueAt) {
			continue
		}
		select {
		case t.sem <- struct{}{}:
			e.running = true
			due = append(due, id)
		default:
			return due
		}
	}
	return due
}

func (t *connectionAutoTester) dispatchDue(ctx context.Context, now time.Time) {
	for _, id := range t.dueIDs(now) {
		go t.runEntry(ctx, id)
	}
}

func (t *connectionAutoTester) runEntry(ctx context.Context, id string) {
	defer func() {
		t.mu.Lock()
		if e, ok := t.entries[id]; ok {
			e.running = false
		}
		t.mu.Unlock()
		<-t.sem
	}()
	conn, err := t.h.Repo.GetProviderConnectionByID(id)
	if err != nil || conn == nil || conn.IsActive != 1 {
		t.drop(id)
		return
	}
	raw, _ := decodeConnectionData(conn.Data)
	if raw == nil {
		raw = map[string]any{}
	}
	now := t.now()
	fallback := connectionFallbackTime(conn, now)
	state := connectionErrorStateFromData(raw, fallback, now)
	t.mu.Lock()
	e := t.entries[id]
	same := e != nil && state.HasError && e.stamp == state.Fingerprint
	t.mu.Unlock()
	if !same {
		return
	}

	probeCtx, cancel := context.WithTimeout(handlerutil.WithProbeContext(ctx), connectionAutoTestProbeTimeout)
	defer cancel()
	data := parseConnectionProbeData(raw)
	out := t.probe(probeCtx, conn, data, raw)

	// If another writer changed the error state while the probe ran, discard
	// this verdict; the next scan schedules from the newer state.
	latest, lerr := t.h.Repo.GetProviderConnectionByID(id)
	if lerr != nil || latest == nil {
		return
	}
	latestRaw, _ := decodeConnectionData(latest.Data)
	if latestRaw == nil {
		latestRaw = map[string]any{}
	}
	latestNow := t.now()
	latestState := connectionErrorStateFromData(latestRaw, connectionFallbackTime(latest, latestNow), latestNow)
	t.mu.Lock()
	e = t.entries[id]
	stillSame := e != nil && latestState.HasError && e.stamp == latestState.Fingerprint
	t.mu.Unlock()
	if !stillSame {
		return
	}

	if out.valid {
		t.persist(probeCtx, conn, raw, out)
		clearConnectionAutoTestSuccess(raw)
		if encoded, merr := json.Marshal(raw); merr == nil {
			_ = t.h.Repo.UpdateConnectionData(probeCtx, conn.ID, string(encoded))
		}
		t.remove(id)
		log.Info("autotest", "connection auto test passed", "conn", id, "provider", conn.Provider)
		return
	}

	t.persist(probeCtx, conn, raw, out)
	after := connectionErrorStateFromData(raw, latestNow, latestNow)
	if out.message == "Provider test not supported" {
		t.mu.Lock()
		if e := t.entries[id]; e != nil {
			e.stamp = after.Fingerprint
			e.suppressed = true
			e.dueAt = time.Time{}
			e.attempts = 0
		}
		t.mu.Unlock()
		log.Info("autotest", "connection auto test unsupported, not retrying", "conn", id, "provider", conn.Provider)
		return
	}
	t.mu.Lock()
	if e := t.entries[id]; e != nil {
		e.attempts++
		if e.attempts > 100 {
			e.attempts = 100
		}
		e.stamp = after.Fingerprint
		e.suppressed = false
		e.dueAt = latestNow.Add(connectionAutoTestRetryDelay(e.attempts))
	}
	t.mu.Unlock()
	log.Warn("autotest", "connection auto test failed", "conn", id, "provider", conn.Provider,
		"message", out.message, "next_s", int(connectionAutoTestRetryDelay(1).Seconds()))
}

func connectionFallbackTime(conn *models.ProviderConnection, now time.Time) time.Time {
	if conn != nil {
		if t, err := time.Parse(time.RFC3339, conn.UpdatedAt); err == nil {
			return t.UTC()
		}
	}
	return now
}

// clearConnectionAutoTestSuccess drops every error marker a passed Test
// Connection proves stale: lastError/testStatus and the account/model cooldown
// fields. It mutates the raw blob before it is written back.
func clearConnectionAutoTestSuccess(raw map[string]any) {
	if raw == nil {
		return
	}
	raw["testStatus"] = "active"
	raw["lastError"] = nil
	raw["lastErrorAt"] = nil
	raw["status"] = "active"
	raw["rateLimitedUntil"] = nil
	raw["backoffLevel"] = 0
	raw["errorCode"] = nil
	raw["oauthLockedUntil"] = nil
	raw["oauthFailureCount"] = 0
	for k := range raw {
		if strings.HasPrefix(k, "modelLock_") {
			delete(raw, k)
		}
	}
}
