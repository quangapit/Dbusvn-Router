package chat

import (
	"context"
	"testing"
	"time"

	"dbusvn/router/internal/accountguard"
	"dbusvn/router/internal/db"
	"dbusvn/router/internal/egress"
)

func TestGuardEgressFilterFailsClosed(t *testing.T) {
	now := time.Now().UTC()
	h := &ChatHandler{
		Guard:  accountguard.New(nil),
		Egress: egress.NewManager(nil),
	}
	h.Guard.Record(context.Background(), accountguard.Event{
		AccountID: "other", EgressURL: "http://a:1", Status: 0, ErrText: "proxyconnect tcp: refused", Now: now,
	})
	pool := &db.ProxyPool{ID: "pool", IsActive: true, URLs: []string{"http://a:1", "http://b:1"}}
	connData := &ConnectionData{ConnectionID: "acc", Provider: "p", ProxyPoolID: "pool"}
	got := h.selectProxyURL(connData, pool, false)
	if got != "http://b:1" {
		t.Fatalf("guard-blocked egress not skipped: %q", got)
	}
	// Spend B for this turn as well; A is still guard-blocked, so selection
	// must fail closed instead of falling back to A.
	connData.RefusedProxies = map[string]map[string]bool{"pool": {"http://b:1": true}}
	if got := h.selectProxyURL(connData, pool, false); got != "" {
		t.Fatalf("guard-blocked egress reached via legacy fallback: %q", got)
	}
}

func TestFinishAccountAttemptTimeoutVsClientCancel(t *testing.T) {
	h := &ChatHandler{Guard: accountguard.New(nil)}
	// Gateway combo timeout must be treated as a timeout/provider scope, not
	// client cancellation.
	ctx, cancel := context.WithCancelCause(context.Background())
	cancel(errComboResponseTimeout)
	dec := h.finishAccountAttempt(ctx, &ConnectionData{}, "p", "m", "acc-timeout", "s", "chat", context.Canceled, time.Now())
	if dec.Scope == accountguard.ScopeAccount {
		t.Fatalf("combo timeout penalized account: %+v", dec)
	}
	// Real client cancellation is request-scoped and not an account penalty.
	ctx2, cancel2 := context.WithCancel(context.Background())
	cancel2()
	dec2 := h.finishAccountAttempt(ctx2, &ConnectionData{}, "p", "m", "acc-cancel", "s", "chat", context.Canceled, time.Now())
	if dec2.Kind != accountguard.KindRequest || dec2.Scope != accountguard.ScopeRequest {
		t.Fatalf("client cancel decision = %+v", dec2)
	}
}
