// Package warmup gates new or long-idle accounts through graduated request
// stages so a fresh credential does not immediately receive its full mix of
// traffic. Existing healthy accounts start promoted.
package warmup

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"sync"
	"time"
)

const (
	StageNew      = 0
	StageRamping  = 1
	StagePromoted = 2
)

type Config struct {
	Stage1Requests int           // requests/day to leave stage 0
	Stage2Requests int           // requests/day to promote to full traffic
	NewAccountAge  time.Duration // accounts younger than this start at stage 0
	IdleReset      time.Duration // idle longer than this re-enters stage 0
}

func (c Config) defaults() Config {
	if c.Stage1Requests <= 0 {
		c.Stage1Requests = 20
	}
	if c.Stage2Requests <= 0 {
		c.Stage2Requests = 100
	}
	if c.NewAccountAge <= 0 {
		c.NewAccountAge = 24 * time.Hour
	}
	if c.IdleReset <= 0 {
		c.IdleReset = 7 * 24 * time.Hour
	}
	return c
}

type State struct {
	AccountID     string
	Stage         int
	RequestsToday int
	Day           string
	StartedAt     time.Time
	PromotedAt    time.Time
	LastUsedAt    time.Time
}

type Tracker struct {
	cfg   Config
	db    *sql.DB
	mu    sync.Mutex
	opMu  sync.Mutex
	cache map[string]State
}

func New(db *sql.DB, cfg Config) *Tracker {
	return &Tracker{cfg: cfg.defaults(), db: db, cache: make(map[string]State)}
}

// NormalizeKind maps endpoint/service labels onto coarse request kinds.
func NormalizeKind(kind string) string {
	k := strings.ToLower(strings.TrimSpace(kind))
	switch {
	case k == "", k == "chat", k == "completion", k == "completions", k == "messages", k == "responses", k == "text":
		if k == "" {
			return "chat"
		}
		return k
	case strings.Contains(k, "embed"):
		return "embedding"
	case strings.Contains(k, "image") || strings.Contains(k, "vision"):
		return "image"
	case strings.Contains(k, "audio") || strings.Contains(k, "tts") || strings.Contains(k, "stt") || strings.Contains(k, "speech") || strings.Contains(k, "music"):
		return "audio"
	case strings.Contains(k, "video"):
		return "video"
	case strings.Contains(k, "search") || strings.Contains(k, "fetch"):
		return "search"
	default:
		return k
	}
}

func allowed(stage int, kind string) bool {
	k := NormalizeKind(kind)
	if stage >= StagePromoted {
		return true
	}
	if stage == StageNew {
		return k == "chat" || k == "completion" || k == "completions" || k == "messages" || k == "responses" || k == "text"
	}
	// Ramping: text + embeddings allowed; media/video/search wait until promoted.
	return k == "chat" || k == "completion" || k == "completions" || k == "messages" || k == "responses" || k == "text" || k == "embedding"
}

func dayKey(now time.Time) string { return now.UTC().Format("2006-01-02") }

func (t *Tracker) load(ctx context.Context, accountID string, now time.Time) (State, error) {
	key := accountID
	t.mu.Lock()
	st, ok := t.cache[key]
	t.mu.Unlock()
	if ok {
		return st, nil
	}
	if t.db != nil {
		var started, promoted, lastUsed, day string
		var stage, today int
		err := t.db.QueryRowContext(ctx, `SELECT stage, requests_today, day, started_at, promoted_at, last_used_at FROM account_warmup WHERE account_id = ?`, accountID).Scan(&stage, &today, &day, &started, &promoted, &lastUsed)
		if err == nil {
			st = State{AccountID: accountID, Stage: stage, RequestsToday: today, Day: day}
			st.StartedAt, _ = time.Parse(time.RFC3339, started)
			st.PromotedAt, _ = time.Parse(time.RFC3339, promoted)
			st.LastUsedAt, _ = time.Parse(time.RFC3339, lastUsed)
			t.mu.Lock()
			t.cache[key] = st
			t.mu.Unlock()
			return st, nil
		}
		if err != sql.ErrNoRows {
			return State{}, fmt.Errorf("warmup read %s: %w", accountID, err)
		}
	}
	return State{}, sql.ErrNoRows
}

func (t *Tracker) persist(ctx context.Context, st State, now time.Time) error {
	if t.db == nil {
		return nil
	}
	started := st.StartedAt
	if started.IsZero() {
		started = now
	}
	promoted := ""
	if !st.PromotedAt.IsZero() {
		promoted = st.PromotedAt.UTC().Format(time.RFC3339)
	}
	lastUsed := ""
	if !st.LastUsedAt.IsZero() {
		lastUsed = st.LastUsedAt.UTC().Format(time.RFC3339)
	}
	_, err := t.db.ExecContext(ctx, `
INSERT INTO account_warmup(account_id, stage, requests_today, day, started_at, promoted_at, last_used_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(account_id) DO UPDATE SET
  stage = excluded.stage,
  requests_today = excluded.requests_today,
  day = excluded.day,
  started_at = excluded.started_at,
  promoted_at = excluded.promoted_at,
  last_used_at = excluded.last_used_at,
  updated_at = excluded.updated_at`,
		st.AccountID, st.Stage, st.RequestsToday, st.Day, started.UTC().Format(time.RFC3339), promoted, lastUsed, now.UTC().Format(time.RFC3339))
	if err != nil {
		return fmt.Errorf("warmup save %s: %w", st.AccountID, err)
	}
	return nil
}

func (t *Tracker) ensure(ctx context.Context, accountID string, createdAt, lastUsedAt, now time.Time) (State, error) {
	st, err := t.load(ctx, accountID, now)
	if err == nil {
		if st.Day != dayKey(now) {
			st.Day = dayKey(now)
			st.RequestsToday = 0
		}
		last := st.LastUsedAt
		if last.IsZero() {
			last = lastUsedAt
		}
		// A previously promoted account that sat idle past the reset window
		// re-enters warmup. LastUsedAt lives in account_warmup and is stamped
		// on Record, not on the rotation-only providerConnections column.
		if st.Stage == StagePromoted && !last.IsZero() && now.Sub(last) > t.cfg.IdleReset {
			st.Stage = StageNew
			st.RequestsToday = 0
			st.StartedAt = now
			st.PromotedAt = time.Time{}
			st.Day = dayKey(now)
			st.LastUsedAt = last
			t.mu.Lock()
			t.cache[accountID] = st
			t.mu.Unlock()
			_ = t.persist(ctx, st, now)
		}
		return st, nil
	}
	if err != sql.ErrNoRows {
		return State{}, err
	}
	// Existing healthy accounts (before this feature or created long ago) start
	// fully promoted so enabling warmup does not throttle current traffic.
	stage := StagePromoted
	if !createdAt.IsZero() && now.Sub(createdAt) < t.cfg.NewAccountAge {
		stage = StageNew
	} else if !lastUsedAt.IsZero() && now.Sub(lastUsedAt) > t.cfg.IdleReset {
		stage = StageNew
	}
	st = State{AccountID: accountID, Stage: stage, RequestsToday: 0, Day: dayKey(now), StartedAt: now, LastUsedAt: lastUsedAt}
	if stage == StagePromoted {
		st.PromotedAt = now
	}
	t.mu.Lock()
	t.cache[accountID] = st
	t.mu.Unlock()
	return st, t.persist(ctx, st, now)
}

// Allow reports whether an account may serve this kind of request right now.
func (t *Tracker) Allow(ctx context.Context, accountID string, createdAt, lastUsedAt time.Time, kind string, now time.Time) (bool, int, error) {
	if accountID == "" {
		return true, StagePromoted, nil
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	t.opMu.Lock()
	defer t.opMu.Unlock()
	st, err := t.ensure(ctx, accountID, createdAt, lastUsedAt, now)
	if err != nil {
		return true, StagePromoted, err
	}
	if st.Day != dayKey(now) {
		st.Day = dayKey(now)
		st.RequestsToday = 0
	}
	t.mu.Lock()
	t.cache[accountID] = st
	t.mu.Unlock()
	return allowed(st.Stage, kind), st.Stage, nil
}

// Record counts a completed request and promotes the account when the daily
// threshold is reached.
func (t *Tracker) Record(ctx context.Context, accountID, kind string, createdAt, now time.Time) (int, error) {
	if accountID == "" {
		return StagePromoted, nil
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	t.opMu.Lock()
	defer t.opMu.Unlock()
	st, err := t.ensure(ctx, accountID, createdAt, time.Time{}, now)
	if err == nil {
		if st.Day != dayKey(now) {
			st.Day = dayKey(now)
			st.RequestsToday = 0
		}
		st.RequestsToday++
		st.LastUsedAt = now
		if st.Stage == StageNew && st.RequestsToday >= t.cfg.Stage1Requests {
			st.Stage = StageRamping
		}
		if st.Stage == StageRamping && st.RequestsToday >= t.cfg.Stage2Requests {
			st.Stage = StagePromoted
			st.PromotedAt = now
		}
		t.mu.Lock()
		t.cache[accountID] = st
		t.mu.Unlock()
		err = t.persist(ctx, st, now)
	}
	return st.Stage, err
}

// Stage returns the account's warmup stage without changing it.
func (t *Tracker) Stage(ctx context.Context, accountID string, now time.Time) (int, error) {
	if accountID == "" {
		return StagePromoted, nil
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	st, err := t.load(ctx, accountID, now)
	if err == sql.ErrNoRows {
		return StagePromoted, nil
	}
	if err != nil {
		return StagePromoted, err
	}
	return st.Stage, nil
}
