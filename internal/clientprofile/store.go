package clientprofile

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"
)

type sqlDB struct {
	db *sql.DB
}

func asSQLDB(v interface{}) *sql.DB {
	if d, ok := v.(*sql.DB); ok {
		return d
	}
	return nil
}

func newSQLDB(d *sql.DB) *sqlDB { return &sqlDB{db: d} }

// NewManagerDB is the typed constructor for callers that already hold *sql.DB.
func NewManagerDB(d *sql.DB) *Manager {
	m := &Manager{profiles: make(map[string]Profile)}
	if d != nil {
		m.db = &sqlDB{db: d}
	}
	return m
}

func (s *sqlDB) getProfile(ctx context.Context, accountID string) (Profile, bool, error) {
	if s == nil || s.db == nil {
		return Profile{}, false, nil
	}
	var raw string
	err := s.db.QueryRowContext(ctx, `SELECT profile_json FROM account_client_profiles WHERE account_id = ?`, accountID).Scan(&raw)
	if err == sql.ErrNoRows {
		return Profile{}, false, nil
	}
	if err != nil {
		return Profile{}, false, fmt.Errorf("clientprofile get %s: %w", accountID, err)
	}
	var p Profile
	if err := json.Unmarshal([]byte(raw), &p); err != nil {
		return Profile{}, false, fmt.Errorf("clientprofile decode %s: %w", accountID, err)
	}
	if p.AccountID == "" {
		p.AccountID = accountID
	}
	return p, true, nil
}

func (s *sqlDB) upsertProfile(ctx context.Context, p Profile) error {
	if s == nil || s.db == nil {
		return nil
	}
	raw, err := json.Marshal(p)
	if err != nil {
		return fmt.Errorf("clientprofile encode %s: %w", p.AccountID, err)
	}
	now := time.Now().UTC().Format(time.RFC3339)
	_, err = s.db.ExecContext(ctx, `
INSERT INTO account_client_profiles(account_id, profile_id, profile_json, created_at, updated_at)
VALUES (?, ?, ?, ?, ?)
ON CONFLICT(account_id) DO UPDATE SET
  profile_id = excluded.profile_id,
  profile_json = excluded.profile_json,
  updated_at = excluded.updated_at`,
		p.AccountID, p.ProfileID, string(raw), p.CreatedAt.UTC().Format(time.RFC3339), now)
	if err != nil {
		return fmt.Errorf("clientprofile save %s: %w", p.AccountID, err)
	}
	return nil
}
