package db

import (
	"context"
	"database/sql"
	"fmt"
)

// clientSessionTables hold the per-account client profile, lifecycle, sticky
// egress binding/audit and warmup state. They are additive-only and kept in
// sync with clientSessionPGTables below so SQLite and PostgreSQL share one
// logical schema.
var clientSessionTables = []tableDef{
	{
		name: "account_client_profiles",
		columns: [][2]string{
			{"account_id", "TEXT PRIMARY KEY"},
			{"profile_id", "TEXT NOT NULL"},
			{"profile_json", "TEXT NOT NULL"},
			{"created_at", "TEXT NOT NULL"},
			{"updated_at", "TEXT NOT NULL"},
		},
	},
	{
		name: "account_client_sessions",
		columns: [][2]string{
			{"account_id", "TEXT NOT NULL"},
			{"session_id", "TEXT NOT NULL"},
			{"profile_id", "TEXT NOT NULL DEFAULT ''"},
			{"created_at", "TEXT NOT NULL"},
			{"last_used_at", "TEXT NOT NULL"},
			{"request_count", "INTEGER NOT NULL DEFAULT 0"},
			{"idle_ttl_seconds", "INTEGER NOT NULL DEFAULT 1800"},
			{"health_score", "REAL NOT NULL DEFAULT 1"},
			{"warmup_stage", "INTEGER NOT NULL DEFAULT 0"},
			{"updated_at", "TEXT NOT NULL"},
		},
		primaryKey: "PRIMARY KEY (account_id, session_id)",
		indexes: []string{
			"CREATE INDEX IF NOT EXISTS idx_acs_last_used ON account_client_sessions(account_id, last_used_at DESC)",
		},
	},
	{
		name: "account_health",
		columns: [][2]string{
			{"account_id", "TEXT PRIMARY KEY"},
			{"health_score", "REAL NOT NULL DEFAULT 1"},
			{"last_status", "INTEGER NOT NULL DEFAULT 0"},
			{"updated_at", "TEXT NOT NULL"},
		},
	},
	{
		name: "account_egress_bindings",
		columns: [][2]string{
			{"account_id", "TEXT NOT NULL"},
			{"session_id", "TEXT NOT NULL"},
			{"pool_id", "TEXT NOT NULL DEFAULT ''"},
			{"egress_url", "TEXT NOT NULL"},
			{"bound_at", "TEXT NOT NULL"},
			{"last_used_at", "TEXT NOT NULL"},
		},
		primaryKey: "PRIMARY KEY (account_id, session_id)",
		indexes: []string{
			"CREATE INDEX IF NOT EXISTS idx_aeb_pool ON account_egress_bindings(pool_id)",
		},
	},
	{
		name: "egress_health",
		columns: [][2]string{
			{"egress_url", "TEXT PRIMARY KEY"},
			{"health_score", "REAL NOT NULL DEFAULT 1"},
			{"cooldown_until", "TEXT NOT NULL DEFAULT ''"},
			{"last_success_at", "TEXT NOT NULL DEFAULT ''"},
			{"last_failure_at", "TEXT NOT NULL DEFAULT ''"},
			{"updated_at", "TEXT NOT NULL"},
		},
	},
	{
		name: "egress_requests",
		columns: [][2]string{
			{"id", "INTEGER PRIMARY KEY AUTOINCREMENT"},
			{"timestamp", "TEXT NOT NULL"},
			{"request_id", "TEXT NOT NULL DEFAULT ''"},
			{"account_id", "TEXT NOT NULL"},
			{"session_id", "TEXT NOT NULL DEFAULT ''"},
			{"pool_id", "TEXT NOT NULL DEFAULT ''"},
			{"egress_url", "TEXT NOT NULL"},
			{"egress_kind", "TEXT NOT NULL DEFAULT ''"},
			{"status_code", "INTEGER NOT NULL DEFAULT 0"},
			{"outcome", "TEXT NOT NULL DEFAULT ''"},
			{"latency_ms", "INTEGER NOT NULL DEFAULT 0"},
		},
		indexes: []string{
			"CREATE INDEX IF NOT EXISTS idx_er_ts ON egress_requests(timestamp DESC)",
			"CREATE INDEX IF NOT EXISTS idx_er_account ON egress_requests(account_id, timestamp DESC)",
		},
	},
	{
		name: "account_warmup",
		columns: [][2]string{
			{"account_id", "TEXT PRIMARY KEY"},
			{"stage", "INTEGER NOT NULL DEFAULT 0"},
			{"requests_today", "INTEGER NOT NULL DEFAULT 0"},
			{"day", "TEXT NOT NULL DEFAULT ''"},
			{"started_at", "TEXT NOT NULL"},
			{"promoted_at", "TEXT NOT NULL DEFAULT ''"},
			{"last_used_at", "TEXT NOT NULL DEFAULT ''"},
			{"updated_at", "TEXT NOT NULL"},
		},
	},
}

// EnsureClientSessionTables creates the SQLite tables for client profiles,
// sessions, egress bindings/audit and warmup.
func EnsureClientSessionTables(db *sql.DB) error {
	if db == nil {
		return fmt.Errorf("client session tables: nil db")
	}
	for _, t := range clientSessionTables {
		if err := ensureTable(db, t); err != nil {
			return err
		}
	}
	return nil
}

var clientSessionPGTables = []pgTableDef{
	{
		name: "account_client_profiles",
		columns: []pgColumn{
			{"account_id", "TEXT PRIMARY KEY"},
			{"profile_id", "TEXT NOT NULL"},
			{"profile_json", "TEXT NOT NULL"},
			{"created_at", "TEXT NOT NULL"},
			{"updated_at", "TEXT NOT NULL"},
		},
	},
	{
		name: "account_client_sessions",
		columns: []pgColumn{
			{"account_id", "TEXT NOT NULL"},
			{"session_id", "TEXT NOT NULL"},
			{"profile_id", "TEXT NOT NULL DEFAULT ''"},
			{"created_at", "TEXT NOT NULL"},
			{"last_used_at", "TEXT NOT NULL"},
			{"request_count", "BIGINT NOT NULL DEFAULT 0"},
			{"idle_ttl_seconds", "BIGINT NOT NULL DEFAULT 1800"},
			{"health_score", "DOUBLE PRECISION NOT NULL DEFAULT 1"},
			{"warmup_stage", "INTEGER NOT NULL DEFAULT 0"},
			{"updated_at", "TEXT NOT NULL"},
		},
		primaryKey: "PRIMARY KEY (account_id, session_id)",
		indexes: []string{
			"CREATE INDEX IF NOT EXISTS idx_acs_last_used ON account_client_sessions(account_id, last_used_at DESC)",
		},
	},
	{
		name: "account_health",
		columns: []pgColumn{
			{"account_id", "TEXT PRIMARY KEY"},
			{"health_score", "DOUBLE PRECISION NOT NULL DEFAULT 1"},
			{"last_status", "INTEGER NOT NULL DEFAULT 0"},
			{"updated_at", "TEXT NOT NULL"},
		},
	},
	{
		name: "account_egress_bindings",
		columns: []pgColumn{
			{"account_id", "TEXT NOT NULL"},
			{"session_id", "TEXT NOT NULL"},
			{"pool_id", "TEXT NOT NULL DEFAULT ''"},
			{"egress_url", "TEXT NOT NULL"},
			{"bound_at", "TEXT NOT NULL"},
			{"last_used_at", "TEXT NOT NULL"},
		},
		primaryKey: "PRIMARY KEY (account_id, session_id)",
		indexes: []string{
			"CREATE INDEX IF NOT EXISTS idx_aeb_pool ON account_egress_bindings(pool_id)",
		},
	},
	{
		name: "egress_health",
		columns: []pgColumn{
			{"egress_url", "TEXT PRIMARY KEY"},
			{"health_score", "DOUBLE PRECISION NOT NULL DEFAULT 1"},
			{"cooldown_until", "TEXT NOT NULL DEFAULT ''"},
			{"last_success_at", "TEXT NOT NULL DEFAULT ''"},
			{"last_failure_at", "TEXT NOT NULL DEFAULT ''"},
			{"updated_at", "TEXT NOT NULL"},
		},
	},
	{
		name: "egress_requests",
		columns: []pgColumn{
			{"id", "BIGINT GENERATED BY DEFAULT AS IDENTITY PRIMARY KEY"},
			{"timestamp", "TEXT NOT NULL"},
			{"request_id", "TEXT NOT NULL DEFAULT ''"},
			{"account_id", "TEXT NOT NULL"},
			{"session_id", "TEXT NOT NULL DEFAULT ''"},
			{"pool_id", "TEXT NOT NULL DEFAULT ''"},
			{"egress_url", "TEXT NOT NULL"},
			{"egress_kind", "TEXT NOT NULL DEFAULT ''"},
			{"status_code", "INTEGER NOT NULL DEFAULT 0"},
			{"outcome", "TEXT NOT NULL DEFAULT ''"},
			{"latency_ms", "BIGINT NOT NULL DEFAULT 0"},
		},
		indexes: []string{
			"CREATE INDEX IF NOT EXISTS idx_er_ts ON egress_requests(timestamp DESC)",
			"CREATE INDEX IF NOT EXISTS idx_er_account ON egress_requests(account_id, timestamp DESC)",
		},
	},
	{
		name: "account_warmup",
		columns: []pgColumn{
			{"account_id", "TEXT PRIMARY KEY"},
			{"stage", "INTEGER NOT NULL DEFAULT 0"},
			{"requests_today", "INTEGER NOT NULL DEFAULT 0"},
			{"day", "TEXT NOT NULL DEFAULT ''"},
			{"started_at", "TEXT NOT NULL"},
			{"promoted_at", "TEXT NOT NULL DEFAULT ''"},
			{"last_used_at", "TEXT NOT NULL DEFAULT ''"},
			{"updated_at", "TEXT NOT NULL"},
		},
	},
}

func ensureClientSessionTablesPG(ctx context.Context, db *sql.DB) error {
	for _, t := range clientSessionPGTables {
		if err := pgEnsureTable(ctx, db, t); err != nil {
			return err
		}
	}
	return nil
}
