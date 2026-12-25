package egress

import (
	"context"
	"database/sql"
	"strings"
	"testing"
	"time"

	_ "modernc.org/sqlite"
)

func TestStickyPerAccountSessionAndFallbackOnCooldown(t *testing.T) {
	m := NewManager(nil)
	ctx := context.Background()
	req := SelectRequest{AccountID: "acc-1", SessionID: "s-1", PoolID: "pool-1", URLs: []string{"http://p1:8080", "http://p2:8080"}}
	first, err := m.Select(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	if first != "http://p1:8080" {
		t.Fatalf("first egress = %q", first)
	}
	for i := 0; i < 3; i++ {
		again, err := m.Select(ctx, req)
		if err != nil || again != first {
			t.Fatalf("egress not sticky: got %q err=%v", again, err)
		}
	}
	other, err := m.Select(ctx, SelectRequest{AccountID: "acc-2", SessionID: "s-1", PoolID: "pool-1", URLs: req.URLs})
	if err != nil || other == "" {
		t.Fatalf("other account failed: %q %v", other, err)
	}
	m.Report(ctx, "acc-1", "s-1", "pool-1", first, "test", 429, time.Minute, 10*time.Millisecond, time.Now())
	fallback, err := m.Select(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	if fallback == first {
		t.Fatalf("cooldown egress was reused")
	}
	if fallback != "http://p2:8080" {
		t.Fatalf("fallback egress = %q", fallback)
	}
}

func TestExcludedEgressFallsBack(t *testing.T) {
	m := NewManager(nil)
	ctx := context.Background()
	req := SelectRequest{AccountID: "acc-1", SessionID: "s-1", URLs: []string{"http://p1:8080", "http://p2:8080"}}
	if _, err := m.Select(ctx, req); err != nil {
		t.Fatal(err)
	}
	req.Exclude = map[string]bool{"http://p1:8080": true}
	got, err := m.Select(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	if got != "http://p2:8080" {
		t.Fatalf("excluded egress not skipped: %q", got)
	}
}

func TestAccountErrorDoesNotCoolEgress(t *testing.T) {
	m := NewManager(nil)
	ctx := context.Background()
	urls := []string{"http://p1:8080", "http://p2:8080"}
	req := SelectRequest{AccountID: "acc-1", SessionID: "s-1", URLs: urls}
	first, err := m.Select(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	m.ReportOutcome(ctx, "acc-1", "s-1", "pool", first, "p", 429, time.Minute, time.Millisecond, time.Now(), false)
	again, err := m.Select(ctx, req)
	if err != nil || again != first {
		t.Fatalf("account-scoped 429 cooled egress: first=%q again=%q err=%v", first, again, err)
	}
	m.ReportOutcome(ctx, "acc-1", "s-1", "pool", first, "p", 0, 0, time.Millisecond, time.Now(), true)
	after, err := m.Select(ctx, req)
	if err != nil || after == first {
		t.Fatalf("egress failure did not cool egress: first=%q after=%q err=%v", first, after, err)
	}
}

func TestBindingPersistsHashNotCredentials(t *testing.T) {
	raw, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	raw.SetMaxOpenConns(1)
	for _, stmt := range []string{
		`CREATE TABLE account_egress_bindings (account_id TEXT NOT NULL, session_id TEXT NOT NULL, pool_id TEXT NOT NULL DEFAULT '', egress_url TEXT NOT NULL, bound_at TEXT NOT NULL, last_used_at TEXT NOT NULL, PRIMARY KEY (account_id, session_id))`,
		`CREATE TABLE egress_health (egress_url TEXT PRIMARY KEY, health_score REAL NOT NULL DEFAULT 1, cooldown_until TEXT NOT NULL DEFAULT '', last_success_at TEXT NOT NULL DEFAULT '', last_failure_at TEXT NOT NULL DEFAULT '', updated_at TEXT NOT NULL)`,
		`CREATE TABLE egress_requests (id INTEGER PRIMARY KEY AUTOINCREMENT, timestamp TEXT NOT NULL, request_id TEXT NOT NULL DEFAULT '', account_id TEXT NOT NULL, session_id TEXT NOT NULL DEFAULT '', pool_id TEXT NOT NULL DEFAULT '', egress_url TEXT NOT NULL, egress_kind TEXT NOT NULL DEFAULT '', status_code INTEGER NOT NULL DEFAULT 0, outcome TEXT NOT NULL DEFAULT '', latency_ms INTEGER NOT NULL DEFAULT 0)`,
	} {
		if _, err := raw.Exec(stmt); err != nil {
			t.Fatal(err)
		}
	}
	m := NewManager(raw)
	ctx := context.Background()
	urls := []string{"http://user:pass@same-host:8080", "http://same-host:8080"}
	req := SelectRequest{AccountID: "acc-db", SessionID: "s", PoolID: "pool", URLs: urls}
	first, err := m.Select(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	var stored string
	if err := raw.QueryRow(`SELECT egress_url FROM account_egress_bindings WHERE account_id='acc-db'`).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if stored != hashURL(urls[0]) {
		t.Fatalf("binding key = %q, want hash %q", stored, hashURL(urls[0]))
	}
	if strings.Contains(stored, "pass") {
		t.Fatalf("credential stored in binding: %q", stored)
	}
	// New manager simulates restart; it must resolve the exact bound candidate.
	m2 := NewManager(raw)
	again, err := m2.Select(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	if again != first {
		t.Fatalf("binding changed after restart: first=%q again=%q", first, again)
	}
}

func TestEgressHealthPersistsAcrossRestart(t *testing.T) {
	raw, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	raw.SetMaxOpenConns(1)
	for _, stmt := range []string{
		`CREATE TABLE account_egress_bindings (account_id TEXT NOT NULL, session_id TEXT NOT NULL, pool_id TEXT NOT NULL DEFAULT '', egress_url TEXT NOT NULL, bound_at TEXT NOT NULL, last_used_at TEXT NOT NULL, PRIMARY KEY (account_id, session_id))`,
		`CREATE TABLE egress_health (egress_url TEXT PRIMARY KEY, health_score REAL NOT NULL DEFAULT 1, cooldown_until TEXT NOT NULL DEFAULT '', last_success_at TEXT NOT NULL DEFAULT '', last_failure_at TEXT NOT NULL DEFAULT '', updated_at TEXT NOT NULL)`,
		`CREATE TABLE egress_requests (id INTEGER PRIMARY KEY AUTOINCREMENT, timestamp TEXT NOT NULL, request_id TEXT NOT NULL DEFAULT '', account_id TEXT NOT NULL, session_id TEXT NOT NULL DEFAULT '', pool_id TEXT NOT NULL DEFAULT '', egress_url TEXT NOT NULL, egress_kind TEXT NOT NULL DEFAULT '', status_code INTEGER NOT NULL DEFAULT 0, outcome TEXT NOT NULL DEFAULT '', latency_ms INTEGER NOT NULL DEFAULT 0)`,
	} {
		if _, err := raw.Exec(stmt); err != nil {
			t.Fatal(err)
		}
	}
	ctx := context.Background()
	urls := []string{"http://p1:8080", "http://p2:8080"}
	m := NewManager(raw)
	m.ReportOutcome(ctx, "acc", "s", "pool", urls[0], "p", 0, 0, time.Millisecond, time.Now(), true)
	m2 := NewManager(raw)
	got, err := m2.Select(ctx, SelectRequest{AccountID: "acc", SessionID: "s", URLs: urls})
	if err != nil {
		t.Fatal(err)
	}
	if got == urls[0] {
		t.Fatalf("persisted cooldown lost after restart: picked %q", got)
	}
}
