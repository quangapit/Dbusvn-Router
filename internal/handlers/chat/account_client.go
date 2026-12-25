package chat

import (
	"context"
	"dbusvn/router/internal/accountguard"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"strings"
	"time"

	"dbusvn/router/internal/handlerutil"
	"dbusvn/router/internal/models"
	"dbusvn/router/internal/providers"
	internalproxy "dbusvn/router/internal/proxy"
	"dbusvn/router/internal/scheduler"
	"dbusvn/router/internal/shaper"
	"dbusvn/router/internal/toolguard"
)

// scheduleConnections runs the health-aware scheduler after the configured
// rotation strategy has ordered candidates. A bound session stays on its
// account; if that account is unavailable the scheduler refuses rather than
// leaking the session to another account.
func (h *ChatHandler) scheduleConnections(ctx context.Context, provider string, conns []*models.ProviderConnection, model, serviceKind string) ([]*models.ProviderConnection, error) {
	if h == nil || h.AccountScheduler == nil || len(conns) == 0 || handlerutil.IsProbeContext(ctx) {
		return conns, nil
	}
	now := time.Now().UTC()
	kind := warmupKind(serviceKind)
	accounts := make([]scheduler.Account, 0, len(conns))
	restrictedCount := 0
	for _, c := range conns {
		if c == nil {
			continue
		}
		health := 1.0
		if h.Sessions != nil {
			if v := h.Sessions.Health(ctx, c.ID); v > 0 {
				health = v
			}
		}
		inFlight := 0
		busy := false
		if h.Shaper != nil {
			st := h.Shaper.Status(c.ID)
			inFlight = st.InFlight
			busy = st.CooldownUntil.After(now)
		}
		restricted := false
		blockedByGuard := false
		if h.Guard != nil && guardableAccountID(c.ID) != "" {
			if ok, _ := h.Guard.Eligible(ctx, c.ID); !ok {
				restricted = true
				blockedByGuard = true
			}
		}
		if h.Warmup != nil {
			createdAt := parseConnTime(c.CreatedAt)
			lastUsed := parseConnTimePtr(c.LastUsedAt)
			if ok, _, err := h.Warmup.Allow(ctx, c.ID, createdAt, lastUsed, kind, now); err == nil && !ok {
				restricted = true
			}
		}
		if restricted {
			restrictedCount++
		}
		_ = blockedByGuard
		accounts = append(accounts, scheduler.Account{
			ID: c.ID, Provider: provider, Health: health, InFlight: inFlight,
			LastUsed: parseConnTimePtr(c.LastUsedAt), Disabled: c.IsActive != 1,
			Restricted: restricted, Busy: busy,
		})
	}
	sessionID := handlerutil.GetSessionID(ctx)
	ordered, err := h.AccountScheduler.SelectEx(provider, model, sessionID, accounts, providers.BindsConversations(provider))
	if err != nil {
		if errors.Is(err, scheduler.ErrSessionUnavailable) {
			return nil, guardUnavailableError("session account unavailable for provider " + provider)
		}
		// If accounts exist but are all guard-blocked or warmup-restricted, do
		// not fall back to the raw list: that would bypass the protection.
		if restrictedCount > 0 {
			return nil, guardUnavailableError("no eligible account for provider " + provider)
		}
		// NoAccount with no restriction: keep the legacy candidate list so the
		// existing cooldown reporting and forced-fallback logic remain in charge.
		return conns, nil
	}
	if len(ordered) == 0 {
		if restrictedCount > 0 {
			return nil, guardUnavailableError("no eligible account for provider " + provider)
		}
		return conns, nil
	}
	byID := make(map[string]*models.ProviderConnection, len(conns))
	for _, c := range conns {
		if c != nil {
			byID[c.ID] = c
		}
	}
	out := make([]*models.ProviderConnection, 0, len(ordered))
	for _, a := range ordered {
		if c := byID[a.ID]; c != nil {
			out = append(out, c)
		}
	}
	if len(out) == 0 {
		return conns, nil
	}
	return out, nil
}

func parseConnTime(raw string) time.Time {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return time.Time{}
	}
	for _, layout := range []string{time.RFC3339, time.RFC3339Nano, "2006-01-02 15:04:05", "2006-01-02T15:04:05Z"} {
		if t, err := time.Parse(layout, raw); err == nil {
			return t
		}
	}
	return time.Time{}
}

func parseConnTimePtr(raw *string) time.Time {
	if raw == nil {
		return time.Time{}
	}
	return parseConnTime(*raw)
}

func warmupKind(serviceKind string) string {
	k := strings.TrimSpace(serviceKind)
	if k == "" {
		return "chat"
	}
	return k
}

func endpointKind(endpoint string) string {
	e := strings.ToLower(endpoint)
	switch {
	case strings.Contains(e, "embed"):
		return "embedding"
	case strings.Contains(e, "image"):
		return "image"
	case strings.Contains(e, "audio") || strings.Contains(e, "speech") || strings.Contains(e, "tts") || strings.Contains(e, "sound"):
		return "audio"
	case strings.Contains(e, "video"):
		return "video"
	case strings.Contains(e, "search") || strings.Contains(e, "fetch"):
		return "search"
	default:
		return "chat"
	}
}

// finishAccountAttempt records health, pacing/backoff, egress audit and warmup
// progress. A 4xx/429 lowers health but never resets the fixed client profile
// or cookie jar.
func (h *ChatHandler) finishAccountAttempt(ctx context.Context, connData *ConnectionData, provider, model, accountID, sessionID, requestKind string, err error, started time.Time) accountguard.Decision {
	status := http.StatusOK
	var retryAfter time.Duration
	var guardUE *upstreamError
	if err != nil {
		var ue *upstreamError
		var zc *internalproxy.ZeroContentError
		if errors.Is(context.Cause(ctx), errComboResponseTimeout) {
			status = http.StatusGatewayTimeout
		} else if errors.As(err, &ue) {
			guardUE = ue
			status = ue.StatusCode
			retryAfter, _ = parseRetryAfterHeader(ue.Header.Get("Retry-After"))
		} else if errors.As(err, &zc) {
			status = http.StatusOK
		} else if errors.Is(err, context.Canceled) && ctx.Err() == context.Canceled {
			status = 499
		} else if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
			status = http.StatusGatewayTimeout
		} else {
			status = 0
		}
	}
	latency := time.Since(started)
	pctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
	defer cancel()

	egressURL := "direct"
	poolID := ""
	if connData != nil {
		if connData.ResolvedProxyURL != "" {
			egressURL = connData.ResolvedProxyURL
		}
		poolID = connData.ProxyPoolID
	}
	ev := accountguard.Event{
		AccountID:  guardableAccountID(accountID),
		Provider:   provider,
		Model:      model,
		SessionID:  sessionID,
		EgressURL:  egressURL,
		Status:     status,
		RetryAfter: retryAfter,
	}
	if err != nil {
		ev.ErrText = err.Error()
		var ue *upstreamError
		if errors.As(err, &ue) {
			ev.Body = ue.Body
			if ue.Local {
				ev.Local = true
			}
		}
		if _, refused := providerLimitRefusal(err); refused {
			ev.Local = true
		}
		if f, ok := toolguard.ClassifyError(status, ev.ErrText); ok {
			switch f.Signal {
			case toolguard.SignalToolSchema:
				ev.ToolSignal = accountguard.KindToolSchema
			case toolguard.SignalClientShape:
				ev.ToolSignal = accountguard.KindClientShape
			}
		}
	}
	if k := requestKeyFromContext(ctx); k != nil {
		ev.ClientKey = k.ID
	}
	decision := accountguard.Decision{Kind: accountguard.KindOK, Scope: accountguard.ScopeNone, Action: accountguard.ActionNone, State: accountguard.StateHealthy}
	if h.Guard != nil {
		decision = h.Guard.Record(pctx, ev)
	} else if status >= 400 || status == 0 {
		decision = accountguard.Classify(ev)
	}
	if guardUE != nil {
		guardUE.GuardScope = string(decision.Scope)
	}
	accountScope := decision.Scope == accountguard.ScopeAccount
	success := decision.Kind == accountguard.KindOK

	if h.Sessions != nil && accountID != "" && (success || accountScope) {
		h.Sessions.RecordStatus(pctx, accountID, status)
	}
	if h.Shaper != nil && accountID != "" && (success || accountScope) {
		h.Shaper.Record(pctx, accountID, status, retryAfter, time.Time{})
	}
	if h.Egress != nil && accountID != "" {
		h.Egress.ReportOutcome(pctx, accountID, sessionID, poolID, egressURL, provider, status, retryAfter, latency, time.Now(), decision.Scope == accountguard.ScopeEgress || ((status == 0 || status == http.StatusGatewayTimeout) && egressURL != "direct"))
	}
	if h.Warmup != nil && accountID != "" && success {
		kind := warmupKind(requestKind)
		var createdAt time.Time
		if connData != nil {
			createdAt = connData.AccountCreatedAt
		}
		_, _ = h.Warmup.Record(pctx, accountID, kind, createdAt, time.Now())
	}
	if h.AccountScheduler != nil && accountID != "" && success {
		h.AccountScheduler.BindSession(provider, model, sessionID, accountID)
	}
	return decision
}

func guardableAccountID(accountID string) string {
	if accountID == "" || accountID == "noauth" || accountID == "default" {
		return ""
	}
	return accountID
}

func guardUnavailableError(reason string) error {
	body, err := json.Marshal(map[string]any{
		"error": map[string]string{"type": "account_unavailable", "message": reason},
	})
	if err != nil {
		body = []byte(`{"error":{"type":"account_unavailable","message":"account unavailable"}}`)
	}
	return &upstreamError{StatusCode: http.StatusServiceUnavailable, Body: body, Local: true}
}

func (h *ChatHandler) recordClientReject(ctx context.Context, status int, model string) {
	if h == nil || h.Guard == nil {
		return
	}
	k := requestKeyFromContext(ctx)
	if k == nil || k.ID == "" {
		return
	}
	pctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
	defer cancel()
	h.Guard.Record(pctx, accountguard.Event{
		ClientKey: k.ID, Model: model, Status: status, ClientError: true,
		ErrText: "client request rejected before dispatch", Now: time.Now(),
	})
}

func (h *ChatHandler) guardClientThrottle(w http.ResponseWriter, r *http.Request) bool {
	if h == nil || h.Guard == nil || r == nil {
		return false
	}
	k := requestKeyFromContext(r.Context())
	if k == nil || k.ID == "" {
		return false
	}
	blocked, wait := h.Guard.ClientBlocked(k.ID)
	if !blocked {
		return false
	}
	secs := int(wait.Seconds())
	if secs < 1 {
		secs = 1
	}
	w.Header().Set("Retry-After", fmt.Sprintf("%d", secs))
	handlerutil.WriteJSONError(w, http.StatusTooManyRequests, "client temporarily throttled by account guard")
	return true
}

func shaperBackoffSeconds(level int) float64 {
	if level <= 0 {
		return 0
	}
	return math.Min(3600, math.Pow(2, float64(level-1)))
}

func shaperRetryAfterSeconds(err error) int {
	var ce *shaper.CooldownError
	if errors.As(err, &ce) && !ce.Until.IsZero() {
		secs := int(time.Until(ce.Until).Seconds())
		if secs < 1 {
			secs = 1
		}
		return secs
	}
	return 30
}
