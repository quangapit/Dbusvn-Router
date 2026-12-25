package accountguard

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestClassifyScopeMatrix(t *testing.T) {
	now := time.Now().UTC()
	tests := []struct {
		name   string
		ev     Event
		kind   Kind
		scope  Scope
		action Action
	}{
		{"ban", Event{Status: 403, Body: []byte(`{"error":{"details":[{"reason":"TOS_VIOLATION"}]}}`), Now: now}, KindBan, ScopeAccount, ActionBanLock},
		{"reauth", Event{Status: 401, Body: []byte(`{"error":"invalid_grant"}`), Now: now}, KindReauth, ScopeAccount, ActionReauthLock},
		{"quota", Event{Status: 402, Body: []byte(`insufficient_quota`), Now: now}, KindQuota, ScopeAccount, ActionQuotaLock},
		{"rate", Event{Status: 429, RetryAfter: 10 * time.Second, Now: now}, KindRateLimit, ScopeAccount, ActionRotateAccount},
		{"egress ip", Event{Status: 403, Body: []byte(`IP_ACCESS_RESTRICTED`), Now: now}, KindEgress, ScopeEgress, ActionEgressCooldown},
		{"provider 503", Event{Status: 503, Now: now}, KindProvider, ScopeProvider, ActionRetrySame},
		{"request 400", Event{Status: 400, Body: []byte(`bad request`), Now: now}, KindRequest, ScopeRequest, ActionNone},
		{"client shape", Event{Status: 400, Body: []byte(`unsupported_client_by_model`), Now: now}, KindClientShape, ScopeClient, ActionRepairClient},
		{"tool schema", Event{Status: 400, Body: []byte(`invalid tool schema`), Now: now}, KindToolSchema, ScopeTool, ActionToolIntervention},
		{"cancel", Event{Status: 499, Now: now}, KindRequest, ScopeRequest, ActionNone},
		{"success", Event{Status: 200, Now: now}, KindOK, ScopeNone, ActionNone},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Classify(tt.ev)
			if got.Kind != tt.kind || got.Scope != tt.scope || got.Action != tt.action {
				t.Fatalf("Classify = %+v, want kind=%s scope=%s action=%s", got, tt.kind, tt.scope, tt.action)
			}
		})
	}
}

func TestGuardStateAndExpiry(t *testing.T) {
	now := time.Now().UTC()
	g := New(nil)
	g.now = func() time.Time { return now }
	ctx := context.Background()

	if ok, _ := g.Eligible(ctx, "acc-1"); !ok {
		t.Fatal("new account should be eligible")
	}
	d := g.Record(ctx, Event{AccountID: "acc-1", Provider: "p", Status: 429, RetryAfter: 2 * time.Second, Now: now})
	if d.Scope != ScopeAccount || d.Kind != KindRateLimit {
		t.Fatalf("decision = %+v", d)
	}
	if ok, _ := g.Eligible(ctx, "acc-1"); ok {
		t.Fatal("rate-limited account should be blocked")
	}
	now = now.Add(3 * time.Second)
	if ok, _ := g.Eligible(ctx, "acc-1"); !ok {
		t.Fatal("expired rate limit should clear")
	}

	// Provider 503 must not penalize the account.
	g.Record(ctx, Event{AccountID: "acc-2", Provider: "p", Status: 503, Now: now})
	if ok, _ := g.Eligible(ctx, "acc-2"); !ok {
		t.Fatal("provider failure must not block account")
	}

	// Ban stays blocked until Reset, while a success never clears a ban.
	g.Record(ctx, Event{AccountID: "acc-3", Provider: "p", Status: 403, Body: []byte("account has been suspended"), Now: now})
	if ok, _ := g.Eligible(ctx, "acc-3"); ok {
		t.Fatal("banned account should be blocked")
	}
	g.Record(ctx, Event{AccountID: "acc-3", Provider: "p", Status: 200, Now: now})
	if ok, _ := g.Eligible(ctx, "acc-3"); ok {
		t.Fatal("success must not clear permanent ban")
	}
	g.Reset(ctx, "acc-3")
	if ok, _ := g.Eligible(ctx, "acc-3"); !ok {
		t.Fatal("reset should release account")
	}
}

func TestClientThrottleOnScanBurst(t *testing.T) {
	now := time.Now().UTC()
	g := New(nil)
	g.now = func() time.Time { return now }
	ctx := context.Background()
	for i := 0; i < 10; i++ {
		g.Record(ctx, Event{ClientKey: "key-1", Provider: "p", Model: "m" + strings.Repeat("x", i+1), Status: 404, Now: now})
	}
	if blocked, _ := g.ClientBlocked("key-1"); !blocked {
		t.Fatal("client probing many models should be throttled")
	}
	if blocked, _ := g.ClientBlocked("key-2"); blocked {
		t.Fatal("other client must not be throttled")
	}
}

func TestGuardPersistsStateAndEvents(t *testing.T) {
	raw, err := sqlOpenTest()
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	ctx := context.Background()
	g := New(raw)
	now := time.Now().UTC()
	g.Record(ctx, Event{AccountID: "acc-db", Provider: "p", Model: "m", SessionID: "s", ClientKey: "k", EgressURL: "http://user:pass@proxy:8080", Status: 429, RetryAfter: time.Second, Now: now})
	g2 := New(raw)
	if ok, _ := g2.Eligible(ctx, "acc-db"); ok {
		t.Fatal("persisted guard state was not loaded")
	}
	var n int
	if err := raw.QueryRow(`SELECT COUNT(*) FROM guard_events WHERE account_id='acc-db'`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("guard event count = %d err=%v", n, err)
	}
	var urlStored string
	_ = raw.QueryRow(`SELECT egress_url FROM guard_events WHERE account_id='acc-db'`).Scan(&urlStored)
	if strings.Contains(urlStored, "pass") {
		t.Fatalf("proxy credential leaked in audit: %q", urlStored)
	}
	_ = http.StatusOK
}

func TestLocalRefusalAndToolOrdering(t *testing.T) {
	now := time.Now().UTC()
	g := New(nil)
	g.now = func() time.Time { return now }
	ctx := context.Background()

	// Gateway-generated quota/rate refusal must not lock the account.
	d := g.Record(ctx, Event{AccountID: "acc-local", Provider: "p", Status: 402, Body: []byte("provider_token_quota_exhausted"), Local: true, Now: now})
	if d.Scope != ScopeRequest {
		t.Fatalf("local refusal scope = %s, want request", d.Scope)
	}
	if ok, _ := g.Eligible(ctx, "acc-local"); !ok {
		t.Fatal("local refusal blocked account")
	}

	// A tool schema error containing 'invalid token' must stay tool-scoped.
	d = Classify(Event{Status: 400, Body: []byte("invalid tool: function name contains invalid token"), Now: now})
	if d.Kind != KindToolSchema || d.Scope != ScopeTool {
		t.Fatalf("tool schema classify = %+v", d)
	}

	// Dead proxy transport error must be egress-scoped.
	d = Classify(Event{Status: 0, ErrText: "proxyconnect tcp: dial tcp 1.2.3.4:8080: connectex refused", EgressURL: "http://u:p@1.2.3.4:8080", Now: now})
	if d.Kind != KindEgress || d.Scope != ScopeEgress {
		t.Fatalf("proxyconnect classify = %+v", d)
	}
}

func TestClientSuccessDoesNotThrottle(t *testing.T) {
	now := time.Now().UTC()
	g := New(nil)
	g.now = func() time.Time { return now }
	ctx := context.Background()
	for i := 0; i < 15; i++ {
		g.Record(ctx, Event{ClientKey: "normal", Provider: "p", Model: "m" + strings.Repeat("x", i+1), SessionID: "s" + strings.Repeat("y", i+1), Status: 200, Now: now})
	}
	if blocked, _ := g.ClientBlocked("normal"); blocked {
		t.Fatal("normal successful model/session usage was throttled")
	}
}

func TestLocalRefusalDoesNotThrottleClient(t *testing.T) {
	now := time.Now().UTC()
	g := New(nil)
	g.now = func() time.Time { return now }
	ctx := context.Background()
	for i := 0; i < 25; i++ {
		g.Record(ctx, Event{ClientKey: "normal-local", Provider: "p", Model: "m" + strings.Repeat("x", i+1), Status: 429, Body: []byte("queue full"), Local: true, Now: now})
	}
	if blocked, _ := g.ClientBlocked("normal-local"); blocked {
		t.Fatal("local refusal throttled client")
	}
}

func TestPermanentBanNotDowngradedAndEscalation(t *testing.T) {
	now := time.Now().UTC()
	g := New(nil)
	g.now = func() time.Time { return now }
	ctx := context.Background()
	g.Record(ctx, Event{AccountID: "acc-ban", Provider: "p", Status: 403, Body: []byte("account has been suspended"), Now: now})
	g.Record(ctx, Event{AccountID: "acc-ban", Provider: "p", Status: 429, RetryAfter: 30 * time.Second, Now: now})
	if ok, _ := g.Eligible(ctx, "acc-ban"); ok {
		t.Fatal("transient 429 downgraded permanent ban")
	}
	if st, _ := g.State("acc-ban"); st != StateBanned {
		t.Fatalf("state = %s, want banned", st)
	}

	// Reauth transient state must not be shortened by a later 429.
	now2 := now.Add(time.Hour)
	g.now = func() time.Time { return now2 }
	g.Record(ctx, Event{AccountID: "acc-reauth", Provider: "p", Status: 401, Body: []byte("invalid_grant"), Now: now2})
	ok, dec := g.Eligible(ctx, "acc-reauth")
	if ok || dec.Kind != KindReauth || dec.Action != ActionReauthLock {
		t.Fatalf("reauth eligible=%v decision=%+v", ok, dec)
	}
	g.Record(ctx, Event{AccountID: "acc-reauth", Provider: "p", Status: 429, RetryAfter: 30 * time.Second, Now: now2.Add(5 * time.Second)})
	if st, _ := g.State("acc-reauth"); st != StateReauthRequired {
		t.Fatalf("transient 429 overwrote reauth: %s", st)
	}
	g.ResetTransient(ctx, "acc-reauth")
	if ok, _ := g.Eligible(ctx, "acc-reauth"); !ok {
		t.Fatal("ResetTransient did not clear reauth")
	}
	g.ResetTransient(ctx, "acc-ban")
	if ok, _ := g.Eligible(ctx, "acc-ban"); ok {
		t.Fatal("ResetTransient cleared permanent ban")
	}
}
