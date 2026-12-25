package clientprofile

import (
	"context"
	"database/sql"
	"fmt"
	"sync"
	"time"
)

// Session is the lifecycle record for one account+client session. The client
// profile and cookie jar survive 429/4xx responses; only health changes.
type Session struct {
	AccountID    string        `json:"accountId"`
	SessionID    string        `json:"sessionId"`
	ProfileID    string        `json:"profileId"`
	CreatedAt    time.Time     `json:"createdAt"`
	LastUsedAt   time.Time     `json:"lastUsedAt"`
	RequestCount int64         `json:"requestCount"`
	IdleTTL      time.Duration `json:"idleTtl"`
	HealthScore  float64       `json:"healthScore"`
	WarmupStage  int           `json:"warmupStage"`
}

// Sessions stores session lifecycle and account health. It is intentionally
// independent of the profile table so lowering health never rewrites a profile.
type Sessions struct {
	db     *sql.DB
	mu     sync.Mutex
	cache  map[string]Session
	health map[string]float64
}

func NewSessions(db *sql.DB) *Sessions {
	return &Sessions{db: db, cache: make(map[string]Session), health: make(map[string]float64)}
}

func sessionKey(accountID, sessionID string) string { return accountID + "\x00" + sessionID }

func (s *Sessions) Touch(ctx context.Context, accountID, sessionID, profileID string, idleTTL time.Duration) (Session, error) {
	if accountID == "" {
		accountID = "default"
	}
	if sessionID == "" {
		sessionID = "default"
	}
	if idleTTL <= 0 {
		idleTTL = 30 * time.Minute
	}
	now := time.Now().UTC()
	key := sessionKey(accountID, sessionID)
	s.mu.Lock()
	sess, ok := s.cache[key]
	if !ok && s.db != nil {
		var createdAt, lastUsed string
		var reqCount int64
		var health float64
		var stage int
		err := s.db.QueryRowContext(ctx, `SELECT created_at, last_used_at, request_count, health_score, warmup_stage FROM account_client_sessions WHERE account_id = ? AND session_id = ?`, accountID, sessionID).Scan(&createdAt, &lastUsed, &reqCount, &health, &stage)
		if err == nil {
			sess = Session{AccountID: accountID, SessionID: sessionID, ProfileID: profileID, RequestCount: reqCount, IdleTTL: idleTTL, HealthScore: health, WarmupStage: stage}
			sess.CreatedAt, _ = time.Parse(time.RFC3339, createdAt)
			sess.LastUsedAt, _ = time.Parse(time.RFC3339, lastUsed)
			ok = true
		} else if err != sql.ErrNoRows {
			s.mu.Unlock()
			return Session{}, fmt.Errorf("clientprofile session read %s/%s: %w", accountID, sessionID, err)
		}
	}
	if !ok {
		sess = Session{AccountID: accountID, SessionID: sessionID, ProfileID: profileID, CreatedAt: now, LastUsedAt: now, RequestCount: 0, IdleTTL: idleTTL, HealthScore: s.healthScoreLocked(accountID), WarmupStage: 0}
	} else if !sess.LastUsedAt.IsZero() && now.Sub(sess.LastUsedAt) > idleTTL {
		// Idle TTL expired: start a fresh session lifecycle for the same
		// account, keeping the fixed profile and cookie jar.
		sess.CreatedAt = now
		sess.LastUsedAt = now
		sess.RequestCount = 0
	}
	sess.ProfileID = profileID
	sess.LastUsedAt = now
	sess.RequestCount++
	sess.IdleTTL = idleTTL
	if sess.HealthScore <= 0 {
		sess.HealthScore = 1
	}
	s.cache[key] = sess
	s.mu.Unlock()

	if s.db != nil {
		_, err := s.db.ExecContext(ctx, `
INSERT INTO account_client_sessions(session_id, account_id, profile_id, created_at, last_used_at, request_count, idle_ttl_seconds, health_score, warmup_stage, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(account_id, session_id) DO UPDATE SET
  profile_id = excluded.profile_id,
  last_used_at = excluded.last_used_at,
  created_at = excluded.created_at,
  request_count = excluded.request_count,
  idle_ttl_seconds = excluded.idle_ttl_seconds,
  health_score = excluded.health_score,
  warmup_stage = excluded.warmup_stage,
  updated_at = excluded.updated_at`,
			sess.SessionID, sess.AccountID, sess.ProfileID,
			sess.CreatedAt.Format(time.RFC3339), sess.LastUsedAt.Format(time.RFC3339),
			sess.RequestCount, int64(idleTTL/time.Second), sess.HealthScore, sess.WarmupStage, now.Format(time.RFC3339))
		if err != nil {
			return sess, fmt.Errorf("clientprofile session save %s/%s: %w", accountID, sessionID, err)
		}
	}
	return sess, nil
}

func (s *Sessions) healthScoreLocked(accountID string) float64 {
	if v, ok := s.health[accountID]; ok {
		return v
	}
	return 1
}

// Health returns the account health score, loading any persisted value.
func (s *Sessions) Health(ctx context.Context, accountID string) float64 {
	s.mu.Lock()
	if v, ok := s.health[accountID]; ok {
		s.mu.Unlock()
		return v
	}
	s.mu.Unlock()
	if s.db != nil {
		var v float64
		if err := s.db.QueryRowContext(ctx, `SELECT health_score FROM account_health WHERE account_id = ?`, accountID).Scan(&v); err == nil {
			s.mu.Lock()
			s.health[accountID] = v
			s.mu.Unlock()
			return v
		}
	}
	return 1
}

// RecordStatus adjusts account health from an upstream result. 4xx/429 lower
// the score without touching the fixed profile, headers, TLS/H2 settings or jar.
func (s *Sessions) RecordStatus(ctx context.Context, accountID string, status int) float64 {
	if accountID == "" {
		return 1
	}
	s.mu.Lock()
	cur := s.healthScoreLocked(accountID)
	delta := 0.02
	if status == 429 {
		delta = -0.15
	} else if status >= 400 && status < 500 {
		delta = -0.05
	} else if status >= 500 || status == 0 {
		delta = -0.10
	}
	cur += delta
	if cur < 0.1 {
		cur = 0.1
	}
	if cur > 1 {
		cur = 1
	}
	s.health[accountID] = cur
	s.mu.Unlock()
	if s.db != nil {
		now := time.Now().UTC().Format(time.RFC3339)
		_, _ = s.db.ExecContext(ctx, `
INSERT INTO account_health(account_id, health_score, last_status, updated_at)
VALUES (?, ?, ?, ?)
ON CONFLICT(account_id) DO UPDATE SET
  health_score = excluded.health_score,
  last_status = excluded.last_status,
  updated_at = excluded.updated_at`, accountID, cur, int64(status), now)
	}
	return cur
}
