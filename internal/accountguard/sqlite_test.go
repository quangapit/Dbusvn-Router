package accountguard

import (
	"database/sql"

	_ "modernc.org/sqlite"
)

func sqlOpenTest() (*sql.DB, error) {
	raw, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		return nil, err
	}
	raw.SetMaxOpenConns(1)
	for _, stmt := range []string{
		`CREATE TABLE guard_states (scope TEXT NOT NULL, key TEXT NOT NULL, kind TEXT NOT NULL DEFAULT '', state TEXT NOT NULL, reason TEXT NOT NULL DEFAULT '', evidence TEXT NOT NULL DEFAULT '', until TEXT NOT NULL DEFAULT '', permanent INTEGER NOT NULL DEFAULT 0, updated_at TEXT NOT NULL, PRIMARY KEY (scope, key))`,
		`CREATE TABLE guard_events (id INTEGER PRIMARY KEY AUTOINCREMENT, timestamp TEXT NOT NULL, account_id TEXT NOT NULL DEFAULT '', provider TEXT NOT NULL DEFAULT '', model TEXT NOT NULL DEFAULT '', session_id TEXT NOT NULL DEFAULT '', client_key TEXT NOT NULL DEFAULT '', egress_url TEXT NOT NULL DEFAULT '', kind TEXT NOT NULL, scope TEXT NOT NULL, action TEXT NOT NULL, status_code INTEGER NOT NULL DEFAULT 0, retry_after_ms INTEGER NOT NULL DEFAULT 0, evidence TEXT NOT NULL DEFAULT '')`,
	} {
		if _, err := raw.Exec(stmt); err != nil {
			raw.Close()
			return nil, err
		}
	}
	return raw, nil
}
