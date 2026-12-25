// Package accountguard decides what an upstream failure means and protects
// provider accounts from being burned by retries, quota locks, lost OAuth
// reconnects, IP restrictions or malformed tool/IDE turns.
//
// It is deliberately not a request-evasion layer: it never tries to make a
// request look like a human. Its job is to classify the event, assign the
// correct scope (account, egress, provider, request, client, tool), apply a
// bounded state/cooldown and leave an audit trail so the scheduler can skip
// the right thing and keep the wrong thing healthy.
package accountguard

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

type Scope string

const (
	ScopeNone     Scope = ""
	ScopeAccount  Scope = "account"
	ScopeEgress   Scope = "egress"
	ScopeModel    Scope = "model"
	ScopeProvider Scope = "provider"
	ScopeRequest  Scope = "request"
	ScopeClient   Scope = "client"
	ScopeTool     Scope = "tool"
)

type Kind string

const (
	KindOK          Kind = "ok"
	KindBan         Kind = "account_ban"
	KindQuota       Kind = "quota_locked"
	KindRateLimit   Kind = "rate_limited"
	KindReauth      Kind = "reauth_required"
	KindEgress      Kind = "egress_failure"
	KindClientShape Kind = "client_shape"
	KindProvider    Kind = "provider_failure"
	KindRequest     Kind = "request_error"
	KindToolLoop    Kind = "tool_loop"
	KindToolSchema  Kind = "tool_schema"
	KindStream      Kind = "stream_broken"
	KindClientAbuse Kind = "client_abuse"
)

type Action string

const (
	ActionNone             Action = "none"
	ActionCooldown         Action = "cooldown"
	ActionQuotaLock        Action = "quota_lock"
	ActionReauthLock       Action = "reauth_lock"
	ActionBanLock          Action = "ban_lock"
	ActionEgressCooldown   Action = "egress_cooldown"
	ActionRepairClient     Action = "repair_client"
	ActionToolIntervention Action = "tool_intervention"
	ActionThrottleClient   Action = "throttle_client"
	ActionRetrySame        Action = "retry_same"
	ActionRotateAccount    Action = "rotate_account"
	ActionRotateEgress     Action = "rotate_egress"
	ActionStop             Action = "stop"
)

type State string

const (
	StateHealthy         State = "healthy"
	StateRateLimited     State = "rate_limited"
	StateQuotaLocked     State = "quota_locked"
	StateReauthRequired  State = "reauth_required"
	StateBanned          State = "banned"
	StateEgressCooldown  State = "egress_cooldown"
	StateClientThrottled State = "client_throttled"
)

// Event is one upstream result or tool/IDE signal. Body is optional; when
// present the classifier reads it for provider-specific ban/quota/client text.
type Event struct {
	AccountID    string
	Provider     string
	Model        string
	SessionID    string
	ClientKey    string
	EgressURL    string
	Status       int
	ErrText      string
	Body         []byte
	RetryAfter   time.Duration
	QuotaResetAt time.Time
	ToolSignal   Kind
	Local        bool
	ClientError  bool
	Now          time.Time
}

// Decision is the complete policy verdict for one event.
type Decision struct {
	Kind       Kind          `json:"kind"`
	Scope      Scope         `json:"scope"`
	Action     Action        `json:"action"`
	State      State         `json:"state"`
	Cooldown   time.Duration `json:"cooldown"`
	Permanent  bool          `json:"permanent"`
	Reason     string        `json:"reason"`
	Evidence   string        `json:"evidence,omitempty"`
	RetryAfter time.Duration `json:"retryAfter,omitempty"`
}

const (
	defaultRateCooldown   = 30 * time.Second
	defaultQuotaCooldown  = 30 * time.Minute
	defaultReauthCooldown = 30 * time.Minute
	defaultBanCooldown    = 24 * time.Hour
	defaultEgressCooldown = 60 * time.Second
	defaultClientThrottle = 2 * time.Minute
	maxBanCooldown        = 7 * 24 * time.Hour
	maxReauthCooldown     = 24 * time.Hour
)

func containsAny(s string, subs ...string) bool {
	for _, sub := range subs {
		if strings.Contains(s, sub) {
			return true
		}
	}
	return false
}

func guardDBTime(t time.Time) string {
	return t.UTC().Format("2006-01-02T15:04:05.000000000Z")
}

func egressKey(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

func redactText(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	// Never persist a proxy credential in evidence/audit rows.
	if u, err := url.Parse(s); err == nil && u.User != nil {
		u.User = url.User("***")
		s = u.String()
	}
	if len(s) > 512 {
		s = s[:512] + "..."
	}
	return s
}

// Classify maps one event to kind/scope/action. It is pure and table-testable.
func Classify(ev Event) Decision {
	status := ev.Status
	if ev.Now.IsZero() {
		ev.Now = time.Now().UTC()
	}
	if status >= 200 && status < 400 && ev.ErrText == "" && len(ev.Body) == 0 {
		return Decision{Kind: KindOK, Scope: ScopeNone, Action: ActionNone, State: StateHealthy, Reason: "success"}
	}
	text := strings.ToLower(strings.TrimSpace(ev.ErrText + " " + string(ev.Body)))

	// A cancellation by the caller is not the provider's fault.
	if status == 499 || containsAny(text, "context canceled", "context deadline exceeded", "client canceled", "client closed request") && status == 0 {
		return Decision{Kind: KindRequest, Scope: ScopeRequest, Action: ActionNone, State: StateHealthy, Reason: "client canceled"}
	}

	// Gateway-generated refusals (provider limits, queue full, breaker) are
	// never account verdicts.
	if ev.Local {
		return Decision{Kind: KindRequest, Scope: ScopeRequest, Action: ActionNone, State: StateHealthy, Reason: "local admission refusal"}
	}
	if ev.ClientError {
		return Decision{Kind: KindRequest, Scope: ScopeClient, Action: ActionNone, State: StateHealthy, Reason: "client request rejected"}
	}

	// Permanent/severe account verdicts first: a ban must never be treated as a
	// transient rate limit.
	if containsAny(text,
		"tos_violation", "account_deactivated", "account has been deactivated",
		"account has been disabled", "account has been suspended", "account is banned",
		"user_is_banned", "user is banned", "this service has been disabled in this account",
		"account disabled", "banned account", "account banned",
	) {
		return Decision{Kind: KindBan, Scope: ScopeAccount, Action: ActionBanLock, State: StateBanned, Cooldown: defaultBanCooldown, Permanent: true, Reason: "provider account ban/deactivation"}
	}

	// Egress/IP verdicts belong to the egress, not the account.
	if containsAny(text,
		"ip_access_restricted", "ip restricted", "ip is restricted", "address is restricted",
		"ip address is restricted", "ip_restricted", "proxy required but failed",
		"connect tunnel failed", "blocked-by-allowlist", "proxy connect", "proxy dial",
		"proxyconnect", "socks connect", "socks5", "socks ", "proxy authentication required",
	) {
		return Decision{Kind: KindEgress, Scope: ScopeEgress, Action: ActionEgressCooldown, State: StateEgressCooldown, Cooldown: defaultEgressCooldown, Reason: "egress/IP refusal"}
	}

	if ev.ToolSignal != "" {
		switch ev.ToolSignal {
		case KindToolLoop:
			return Decision{Kind: KindToolLoop, Scope: ScopeTool, Action: ActionToolIntervention, State: StateHealthy, Reason: "tool loop detected", Evidence: "tool loop"}
		case KindToolSchema:
			return Decision{Kind: KindToolSchema, Scope: ScopeTool, Action: ActionToolIntervention, State: StateHealthy, Reason: "tool schema rejected", Evidence: "tool schema"}
		case KindClientShape:
			return Decision{Kind: KindClientShape, Scope: ScopeClient, Action: ActionRepairClient, State: StateHealthy, Reason: "client shape rejected", Evidence: "client shape"}
		}
	}
	// Quota exhaustion is account-scoped and must respect reset time.
	if status == http.StatusPaymentRequired || containsAny(text,
		"quota_exhausted", "quota exhausted", "insufficient_quota", "insufficient quota",
		"exceeded your current quota", "credits exhausted", "billing_error", "billing hard limit",
		"insufficient balance", "quota exceeded",
	) {
		cool := defaultQuotaCooldown
		if ev.QuotaResetAt.After(ev.Now) {
			cool = ev.QuotaResetAt.Sub(ev.Now)
		} else if ev.RetryAfter > 0 {
			cool = ev.RetryAfter
		}
		return Decision{Kind: KindQuota, Scope: ScopeAccount, Action: ActionQuotaLock, State: StateQuotaLocked, Cooldown: cool, Reason: "quota exhausted"}
	}

	// Client shape/version failures mean the request must be repaired, not the
	// account punished.
	if containsAny(text,
		"unsupported_client", "unsupported client", "client version", "update to the latest",
		"claude_code_version_too_old", "waf challenge", "attention required", "challenge required",
		"invalid_client", "client_rejected", "client rejected",
	) {
		return Decision{Kind: KindClientShape, Scope: ScopeClient, Action: ActionRepairClient, State: StateHealthy, Reason: "client shape/version rejected"}
	}

	// Tool/schema failures stay in the tool/session lane.
	if containsAny(text,
		"invalid tool", "tool schema", "tools schema", "function name", "tool name",
		"tool_choice", "tool choice", "invalid parameter", "malformed tool",
	) && status >= 400 && status < 500 {
		return Decision{Kind: KindToolSchema, Scope: ScopeTool, Action: ActionToolIntervention, State: StateHealthy, Reason: "tool schema rejected"}
	}

	// Reconnect/OAuth grant failures are account-scoped but repairable only by
	// reconnecting; do not turn them into a quota lock.
	if status == http.StatusUnauthorized || containsAny(text,
		"invalid_grant", "refresh_token_reused", "refresh token", "invalid token",
		"revoked", "reauth", "reconnect the account", "missing accesstoken",
	) {
		return Decision{Kind: KindReauth, Scope: ScopeAccount, Action: ActionReauthLock, State: StateReauthRequired, Cooldown: defaultReauthCooldown, Reason: "oauth credential rejected"}
	}

	// Rate limit: account-scoped short cooldown, rotate to another account.
	if status == http.StatusTooManyRequests || containsAny(text,
		"rate limit", "rate_limit", "too many requests", "resource exhausted", "throttl",
	) {
		cool := defaultRateCooldown
		if ev.RetryAfter > 0 {
			cool = ev.RetryAfter
		}
		return Decision{Kind: KindRateLimit, Scope: ScopeAccount, Action: ActionRotateAccount, State: StateRateLimited, Cooldown: cool, Reason: "account rate limit"}
	}

	// Provider/server faults are not the account's fault.
	if status == 0 || status == http.StatusRequestTimeout || status == http.StatusInternalServerError ||
		status == http.StatusBadGateway || status == http.StatusServiceUnavailable || status == http.StatusGatewayTimeout ||
		status == 520 || status == 524 || containsAny(text, "upstream timeout", "connection reset", "tls handshake timeout", "overloaded") {
		return Decision{Kind: KindProvider, Scope: ScopeProvider, Action: ActionRetrySame, State: StateHealthy, Reason: "provider/transport failure"}
	}

	// Other 4xx are request/model errors. A generic 403 is treated as a
	// short account permission park, not a ban.
	if status == http.StatusForbidden {
		return Decision{Kind: KindReauth, Scope: ScopeAccount, Action: ActionCooldown, State: StateRateLimited, Cooldown: 5 * time.Minute, Reason: "account forbidden (short park)"}
	}
	if status >= 400 && status < 500 {
		return Decision{Kind: KindRequest, Scope: ScopeRequest, Action: ActionNone, State: StateHealthy, Reason: "request/model error"}
	}

	return Decision{Kind: KindProvider, Scope: ScopeProvider, Action: ActionRetrySame, State: StateHealthy, Reason: "unclassified upstream failure"}
}

type record struct {
	Scope     Scope
	Key       string
	Kind      Kind
	State     State
	Reason    string
	Evidence  string
	Until     time.Time
	Permanent bool
	UpdatedAt time.Time
}

type clientWindow struct {
	start    time.Time
	models   map[string]bool
	sessions map[string]bool
	errors   int
	total    int
}

// Guard holds persistent account/egress/client guard states and an audit log.
// DB may be nil for tests/memory-only operation.
type Guard struct {
	db     *sql.DB
	mu     sync.Mutex
	states map[string]record
	client map[string]*clientWindow
	now    func() time.Time
	writes int
}

func stateKey(scope Scope, key string) string { return string(scope) + "\x00" + key }

// New loads existing guard states from db (if present) and returns a Guard.
func New(db *sql.DB) *Guard {
	g := &Guard{db: db, states: make(map[string]record), client: make(map[string]*clientWindow), now: func() time.Time { return time.Now().UTC() }}
	if db != nil {
		rows, err := db.Query(`SELECT scope, key, kind, state, reason, evidence, until, permanent, updated_at FROM guard_states`)
		if err == nil {
			defer rows.Close()
			for rows.Next() {
				var scope, key, kind, state, reason, evidence, untilRaw, updatedRaw string
				var permanent int
				if err := rows.Scan(&scope, &key, &kind, &state, &reason, &evidence, &untilRaw, &permanent, &updatedRaw); err != nil {
					continue
				}
				until, _ := time.Parse(time.RFC3339, untilRaw)
				updated, _ := time.Parse(time.RFC3339, updatedRaw)
				g.states[stateKey(Scope(scope), key)] = record{Scope: Scope(scope), Key: key, Kind: Kind(kind), State: State(state), Reason: reason, Evidence: evidence, Until: until, Permanent: permanent != 0, UpdatedAt: updated}
			}
		}
	}
	return g
}

func (g *Guard) persistState(ctx context.Context, rec record) {
	if g.db == nil {
		return
	}
	until := ""
	if !rec.Until.IsZero() {
		until = rec.Until.UTC().Format(time.RFC3339)
	}
	perm := 0
	if rec.Permanent {
		perm = 1
	}
	updated := rec.UpdatedAt
	if updated.IsZero() {
		updated = time.Now().UTC()
	}
	_, _ = g.db.ExecContext(ctx, `
INSERT INTO guard_states(scope, key, kind, state, reason, evidence, until, permanent, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(scope, key) DO UPDATE SET
  kind = excluded.kind,
  state = excluded.state,
  reason = excluded.reason,
  evidence = excluded.evidence,
  until = excluded.until,
  permanent = excluded.permanent,
  updated_at = excluded.updated_at
WHERE excluded.updated_at >= guard_states.updated_at`,
		string(rec.Scope), rec.Key, string(rec.Kind), string(rec.State), rec.Reason, rec.Evidence, until, perm, guardDBTime(updated))
}

func (g *Guard) insertEvent(ctx context.Context, ev Event, d Decision, now time.Time) {
	if g.db == nil || d.Kind == KindOK {
		return
	}
	status := ev.Status
	retryMs := d.Cooldown.Milliseconds()
	if d.RetryAfter > 0 {
		retryMs = d.RetryAfter.Milliseconds()
	}
	evidence := d.Evidence
	if evidence == "" {
		evidence = d.Reason
	}
	_, _ = g.db.ExecContext(ctx, `
INSERT INTO guard_events(timestamp, account_id, provider, model, session_id, client_key, egress_url, kind, scope, action, status_code, retry_after_ms, evidence)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		now.UTC().Format(time.RFC3339), ev.AccountID, ev.Provider, ev.Model, ev.SessionID, ev.ClientKey,
		redactText(ev.EgressURL), string(d.Kind), string(d.Scope), string(d.Action), status, retryMs, redactText(evidence))
}

func (g *Guard) observeClientLocked(ev Event, d Decision, now time.Time) bool {
	if ev.ClientKey == "" {
		return false
	}
	key := stateKey(ScopeClient, ev.ClientKey)
	if rec, ok := g.states[key]; ok && rec.Until.After(now) {
		return true
	}
	w := g.client[ev.ClientKey]
	if w == nil || now.Sub(w.start) > time.Minute {
		w = &clientWindow{start: now, models: make(map[string]bool), sessions: make(map[string]bool)}
		g.client[ev.ClientKey] = w
	}
	w.total++
	suspiciousScope := d.Scope == ScopeRequest || d.Scope == ScopeTool || d.Scope == ScopeClient
	if !ev.Local && suspiciousScope && ev.Status >= 400 && ev.Status < 500 && ev.Status != 499 {
		w.errors++
		if ev.Model != "" {
			w.models[ev.Model] = true
		}
		if ev.SessionID != "" {
			w.sessions[ev.SessionID] = true
		}
	}
	if len(w.models) >= 10 || len(w.sessions) >= 30 || w.errors >= 20 {
		rec := record{Scope: ScopeClient, Key: ev.ClientKey, State: StateClientThrottled, Reason: "client probing/error burst", Evidence: fmt.Sprintf("models=%d sessions=%d errors=%d", len(w.models), len(w.sessions), w.errors), Until: now.Add(defaultClientThrottle), UpdatedAt: now}
		g.states[key] = rec
		return true
	}
	return false
}

// Record classifies ev, updates the correct scope state and writes the audit
// event. It returns the policy decision the caller should apply.
func (g *Guard) Record(ctx context.Context, ev Event) Decision {
	if ev.Now.IsZero() {
		ev.Now = g.now()
	}
	d := Classify(ev)
	now := ev.Now
	var persist []record
	var clientBlocked bool

	g.mu.Lock()
	if d.Kind == KindOK {
		if ev.AccountID != "" {
			key := stateKey(ScopeAccount, ev.AccountID)
			if rec, ok := g.states[key]; ok {
				if !rec.Permanent && (rec.Until.IsZero() || !rec.Until.After(now)) {
					delete(g.states, key)
					persist = append(persist, record{Scope: ScopeAccount, Key: ev.AccountID, State: StateHealthy, Reason: "recovered", UpdatedAt: now})
				}
			}
		}
		if ev.EgressURL != "" {
			ek := egressKey(ev.EgressURL)
			key := stateKey(ScopeEgress, ek)
			if rec, ok := g.states[key]; ok && !rec.Until.After(now) {
				delete(g.states, key)
				persist = append(persist, record{Scope: ScopeEgress, Key: ek, State: StateHealthy, Reason: "recovered", UpdatedAt: now})
			}
		}
	} else if d.Scope == ScopeAccount && ev.AccountID != "" {
		key := stateKey(ScopeAccount, ev.AccountID)
		prev, hadPrev := g.states[key]
		until := now.Add(d.Cooldown)
		if d.Kind == KindQuota && ev.QuotaResetAt.After(now) {
			until = ev.QuotaResetAt
		}
		if d.Kind == KindBan || d.Kind == KindReauth {
			if hadPrev && prev.Kind == d.Kind && !prev.Until.IsZero() && prev.Until.After(now) {
				// Escalate repeated same-kind ban/reauth events, never shorten them.
				base := d.Cooldown
				esc := prev.Until.Sub(now) * 2
				if esc < base {
					esc = base
				}
				if d.Kind == KindBan && esc > maxBanCooldown {
					esc = maxBanCooldown
				}
				if d.Kind == KindReauth && esc > maxReauthCooldown {
					esc = maxReauthCooldown
				}
				d.Cooldown = esc
				until = now.Add(esc)
			}
		}
		keepPrev := false
		if hadPrev && !prev.Until.IsZero() && prev.Until.After(now) {
			switch {
			case prev.Permanent && !d.Permanent:
				keepPrev = true
			case !d.Permanent && !until.After(prev.Until):
				keepPrev = true
			}
		}
		if keepPrev {
			d.State = prev.State
			d.Kind = prev.Kind
			d.Cooldown = prev.Until.Sub(now)
			d.RetryAfter = d.Cooldown
		} else {
			rec := record{Scope: ScopeAccount, Key: ev.AccountID, Kind: d.Kind, State: d.State, Reason: d.Reason, Evidence: d.Reason, Until: until, Permanent: d.Permanent, UpdatedAt: now}
			g.states[key] = rec
			persist = append(persist, rec)
			d.Cooldown = until.Sub(now)
			d.RetryAfter = d.Cooldown
		}
	} else if d.Scope == ScopeEgress && ev.EgressURL != "" {
		ek := egressKey(ev.EgressURL)
		key := stateKey(ScopeEgress, ek)
		rec := record{Scope: ScopeEgress, Key: ek, Kind: d.Kind, State: StateEgressCooldown, Reason: d.Reason, Evidence: d.Reason, Until: now.Add(d.Cooldown), UpdatedAt: now}
		g.states[key] = rec
		persist = append(persist, rec)
		d.RetryAfter = d.Cooldown
	}
	clientBlocked = g.observeClientLocked(ev, d, now)
	if clientBlocked {
		if rec, ok := g.states[stateKey(ScopeClient, ev.ClientKey)]; ok {
			persist = append(persist, rec)
		}
	}
	g.mu.Unlock()

	for _, rec := range persist {
		g.persistState(ctx, rec)
	}
	if d.Kind != KindOK {
		g.insertEvent(ctx, ev, d, now)
		g.mu.Lock()
		g.writes++
		prune := g.writes%500 == 0
		g.mu.Unlock()
		if prune && g.db != nil {
			cutoff := now.Add(-7 * 24 * time.Hour).UTC().Format(time.RFC3339)
			_, _ = g.db.ExecContext(ctx, `DELETE FROM guard_events WHERE timestamp < ?`, cutoff)
		}
	}
	if clientBlocked && d.Kind != KindClientAbuse {
		d.Reason += "; client throttled"
	}
	return d
}

// Eligible reports whether an account may serve normal traffic now. Expired
// transient states clear automatically; permanent states stay until Reset.
func (g *Guard) Eligible(ctx context.Context, accountID string) (bool, Decision) {
	if g == nil || accountID == "" {
		return true, Decision{Kind: KindOK, Scope: ScopeNone, Action: ActionNone, State: StateHealthy}
	}
	now := g.now()
	key := stateKey(ScopeAccount, accountID)
	g.mu.Lock()
	rec, ok := g.states[key]
	if !ok {
		g.mu.Unlock()
		return true, Decision{Kind: KindOK, Scope: ScopeNone, Action: ActionNone, State: StateHealthy}
	}
	if !rec.Permanent && (rec.Until.IsZero() || !rec.Until.After(now)) {
		delete(g.states, key)
		g.mu.Unlock()
		g.persistState(ctx, record{Scope: ScopeAccount, Key: accountID, State: StateHealthy, Reason: "expired", UpdatedAt: now})
		return true, Decision{Kind: KindOK, Scope: ScopeNone, Action: ActionNone, State: StateHealthy}
	}
	g.mu.Unlock()
	kind, action := KindRateLimit, ActionCooldown
	switch rec.State {
	case StateBanned:
		kind, action = KindBan, ActionBanLock
	case StateReauthRequired:
		kind, action = KindReauth, ActionReauthLock
	case StateQuotaLocked:
		kind, action = KindQuota, ActionQuotaLock
	}
	var cd time.Duration
	if rec.Until.After(now) {
		cd = rec.Until.Sub(now)
	}
	return false, Decision{Kind: kind, Scope: ScopeAccount, Action: action, State: rec.State, Cooldown: cd, Permanent: rec.Permanent, Reason: rec.Reason, Evidence: rec.Evidence}
}

// EgressEligible reports whether an egress URL is not in guard cooldown.
func (g *Guard) EgressEligible(egressURL string) (bool, time.Duration) {
	if g == nil || egressURL == "" {
		return true, 0
	}
	now := g.now()
	key := stateKey(ScopeEgress, egressKey(egressURL))
	g.mu.Lock()
	defer g.mu.Unlock()
	rec, ok := g.states[key]
	if !ok {
		return true, 0
	}
	if !rec.Until.After(now) {
		delete(g.states, key)
		return true, 0
	}
	return false, rec.Until.Sub(now)
}

// ClientBlocked reports whether a client key is currently throttled.
func (g *Guard) ClientBlocked(clientKey string) (bool, time.Duration) {
	if g == nil || clientKey == "" {
		return false, 0
	}
	now := g.now()
	key := stateKey(ScopeClient, clientKey)
	g.mu.Lock()
	defer g.mu.Unlock()
	rec, ok := g.states[key]
	if !ok {
		return false, 0
	}
	if !rec.Until.After(now) {
		delete(g.states, key)
		return false, 0
	}
	return true, rec.Until.Sub(now)
}

// Reset clears one account's guard state (operator reconnect/test success).
func (g *Guard) Reset(ctx context.Context, accountID string) {
	if g == nil || accountID == "" {
		return
	}
	key := stateKey(ScopeAccount, accountID)
	g.mu.Lock()
	delete(g.states, key)
	g.mu.Unlock()
	if g.db != nil {
		_, _ = g.db.ExecContext(ctx, `DELETE FROM guard_states WHERE scope = ? AND key = ?`, string(ScopeAccount), accountID)
	}
}

// ResetTransient clears a non-permanent account state (for example after an
// OAuth reconnect) without erasing a concurrent permanent ban.
func (g *Guard) ResetTransient(ctx context.Context, accountID string) {
	if g == nil || accountID == "" {
		return
	}
	key := stateKey(ScopeAccount, accountID)
	g.mu.Lock()
	rec, ok := g.states[key]
	if ok && rec.Permanent {
		g.mu.Unlock()
		return
	}
	delete(g.states, key)
	g.mu.Unlock()
	if g.db != nil {
		_, _ = g.db.ExecContext(ctx, `DELETE FROM guard_states WHERE scope = ? AND key = ? AND permanent = 0`, string(ScopeAccount), accountID)
	}
}

// State returns the current account state and expiry, if any.
func (g *Guard) State(accountID string) (State, time.Time) {
	if g == nil || accountID == "" {
		return StateHealthy, time.Time{}
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	rec, ok := g.states[stateKey(ScopeAccount, accountID)]
	if !ok {
		return StateHealthy, time.Time{}
	}
	return rec.State, rec.Until
}

// ErrGuardUnavailable is returned by callers when no eligible account exists.
var ErrGuardUnavailable = errors.New("accountguard: no eligible account")
