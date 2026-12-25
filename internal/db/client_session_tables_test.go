package db

import (
	"database/sql"
	"testing"

	_ "modernc.org/sqlite"
)

func TestEnsureClientSessionTablesCreatesAllTables(t *testing.T) {
	raw, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	raw.SetMaxOpenConns(1)
	if err := EnsureClientSessionTables(raw); err != nil {
		t.Fatalf("EnsureClientSessionTables: %v", err)
	}
	for _, name := range []string{
		"account_client_profiles", "account_client_sessions", "account_health",
		"account_egress_bindings", "egress_health", "egress_requests", "account_warmup",
	} {
		var got string
		if err := raw.QueryRow(`SELECT name FROM sqlite_master WHERE type='table' AND name=?`, name).Scan(&got); err != nil {
			t.Fatalf("table %s missing: %v", name, err)
		}
	}
}
