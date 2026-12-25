package chat

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/http"
	"strings"
	"time"

	"dbusvn/router/internal/handlerutil"
	"dbusvn/router/internal/models"
	"dbusvn/router/internal/scheduler"
	"dbusvn/router/internal/shaper"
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
		if h.Warmup != nil {
			createdAt := parseConnTime(c.CreatedAt)
			lastUsed := parseConnTimePtr(c.LastUsedAt)
			if ok, _, err := h.Warmup.Allow(ctx, c.ID, createdAt, lastUsed, kind, now); err == nil && !ok {
				restricted = true
			}
		}
		accounts = append(accounts, scheduler.Account{
			ID: c.ID, Provider: provider, Health: health, InFlight: inFlight,
			LastUsed: parseConnTimePtr(c.LastUsedAt), Disabled: c.IsActive != 1,
			Restricted: restricted, Busy: busy,
		})
	}
	sessionID := handlerutil.GetSessionID(ctx)
	ordered, err := h.AccountScheduler.Select(provider, sessionID, accounts)
	if err != nil {
		if errors.Is(err, scheduler.ErrSessionUnavailable) {
			return nil, fmt.Errorf("session account unavailable for provider %s", provider)
		}
		// NoAccount: keep the legacy candidate list so the existing cooldown
		// reporting and forced-fallback logic remain in charge.
		return conns, nil
	}
	if len(ordered) == 0 {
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
func (h *ChatHandler) finishAccountAttempt(ctx context.Context, connData *ConnectionData, provider, accountID, sessionID, requestKind string, err error, started time.Time) {
	status := http.StatusOK
	var retryAfter time.Duration
	if err != nil {
		var ue *upstreamError
		if errors.As(err, &ue) {
			status = ue.StatusCode
			retryAfter, _ = parseRetryAfterHeader(ue.Header.Get("Retry-After"))
		} else if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			status = 499
		} else {
			status = 0
		}
	}
	latency := time.Since(started)
	pctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
	defer cancel()
	if h.Sessions != nil && accountID != "" {
		h.Sessions.RecordStatus(pctx, accountID, status)
	}
	if h.Shaper != nil && accountID != "" {
		h.Shaper.Record(pctx, accountID, status, retryAfter, time.Time{})
	}
	if h.Egress != nil && accountID != "" {
		egressURL := "direct"
		poolID := ""
		if connData != nil {
			if connData.ResolvedProxyURL != "" {
				egressURL = connData.ResolvedProxyURL
			}
			poolID = connData.ProxyPoolID
		}
		h.Egress.Report(pctx, accountID, sessionID, poolID, egressURL, provider, status, retryAfter, latency, time.Now())
	}
	if h.Warmup != nil && accountID != "" && status >= 200 && status < 400 {
		kind := warmupKind(requestKind)
		_, _ = h.Warmup.Record(pctx, accountID, kind, time.Now())
	}
	if h.AccountScheduler != nil && accountID != "" && status >= 200 && status < 400 {
		h.AccountScheduler.BindSession(provider, sessionID, accountID)
	}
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
