// Package scheduler selects an upstream account from eligible candidates by
// health score and least-recent/least-busy use, excludes restricted accounts,
// and keeps a session bound to its account instead of leaking it to another
// account while that account is temporarily unavailable.
package scheduler

import (
	"errors"
	"sort"
	"sync"
	"time"
)

var (
	ErrNoAccount          = errors.New("scheduler: no available account")
	ErrSessionUnavailable = errors.New("scheduler: session account unavailable")
)

type Config struct {
	SessionIdleTTL time.Duration
	MaxSessions    int
}

func (c Config) defaults() Config {
	if c.SessionIdleTTL <= 0 {
		c.SessionIdleTTL = 30 * time.Minute
	}
	if c.MaxSessions <= 0 {
		c.MaxSessions = 10000
	}
	return c
}

// Account is one scheduler candidate. Health is 0..1; Restricted covers
// warmup/operator policy, Busy covers concurrency caps or cooldown.
type Account struct {
	ID         string
	Provider   string
	Health     float64
	InFlight   int
	LastUsed   time.Time
	Disabled   bool
	Restricted bool
	Busy       bool
}

type sessionBinding struct {
	accountID string
	lastUsed  time.Time
}

type Scheduler struct {
	cfg      Config
	mu       sync.Mutex
	sessions map[string]sessionBinding
	now      func() time.Time
}

func New(cfg Config) *Scheduler {
	return &Scheduler{cfg: cfg.defaults(), sessions: make(map[string]sessionBinding), now: time.Now}
}

func key(provider, sessionID string) string { return provider + "\x00" + sessionID }

func (s *Scheduler) eligible(a Account) bool {
	return !a.Disabled && !a.Restricted && !a.Busy && a.Health > 0
}

func (s *Scheduler) purgeLocked(now time.Time) {
	for k, b := range s.sessions {
		if now.Sub(b.lastUsed) > s.cfg.SessionIdleTTL {
			delete(s.sessions, k)
		}
	}
	for len(s.sessions) >= s.cfg.MaxSessions {
		var oldestKey string
		var oldest time.Time
		for k, b := range s.sessions {
			if oldestKey == "" || b.lastUsed.Before(oldest) {
				oldestKey, oldest = k, b.lastUsed
			}
		}
		delete(s.sessions, oldestKey)
	}
}

// Select returns candidates in preference order. If sessionID is bound to an
// account, only that account is returned; if it is unavailable the scheduler
// returns ErrSessionUnavailable rather than leaking the session elsewhere.
// A new session is bound to the first candidate returned.
func (s *Scheduler) Select(provider, sessionID string, candidates []Account) ([]Account, error) {
	now := s.now()
	s.mu.Lock()
	defer s.mu.Unlock()
	s.purgeLocked(now)

	if sessionID != "" {
		if b, ok := s.sessions[key(provider, sessionID)]; ok {
			for _, a := range candidates {
				if a.ID != b.accountID {
					continue
				}
				if !s.eligible(a) {
					return nil, ErrSessionUnavailable
				}
				b.lastUsed = now
				s.sessions[key(provider, sessionID)] = b
				return []Account{a}, nil
			}
			return nil, ErrSessionUnavailable
		}
	}

	eligible := make([]Account, 0, len(candidates))
	for _, a := range candidates {
		if s.eligible(a) {
			eligible = append(eligible, a)
		}
	}
	if len(eligible) == 0 {
		return nil, ErrNoAccount
	}
	sort.SliceStable(eligible, func(i, j int) bool {
		a, b := eligible[i], eligible[j]
		if a.Health != b.Health {
			return a.Health > b.Health
		}
		if a.InFlight != b.InFlight {
			return a.InFlight < b.InFlight
		}
		if !a.LastUsed.Equal(b.LastUsed) {
			if a.LastUsed.IsZero() {
				return true
			}
			if b.LastUsed.IsZero() {
				return false
			}
			return a.LastUsed.Before(b.LastUsed)
		}
		return false
	})
	return eligible, nil
}

// BindSession pins a session to the account that actually served a request.
func (s *Scheduler) BindSession(provider, sessionID, accountID string) {
	if sessionID == "" || accountID == "" {
		return
	}
	s.mu.Lock()
	s.sessions[key(provider, sessionID)] = sessionBinding{accountID: accountID, lastUsed: s.now()}
	s.mu.Unlock()
}

// ClearSession drops a session binding so the next request selects anew.
func (s *Scheduler) ClearSession(provider, sessionID string) {
	if sessionID == "" {
		return
	}
	s.mu.Lock()
	delete(s.sessions, key(provider, sessionID))
	s.mu.Unlock()
}

// BoundAccount reports the account a session currently holds, if any.
func (s *Scheduler) BoundAccount(provider, sessionID string) string {
	if sessionID == "" {
		return ""
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.sessions[key(provider, sessionID)].accountID
}

// TouchSession refreshes the session's idle stamp after a successful request.
func (s *Scheduler) TouchSession(provider, sessionID, accountID string) {
	if sessionID == "" {
		return
	}
	s.mu.Lock()
	if b, ok := s.sessions[key(provider, sessionID)]; ok && (accountID == "" || b.accountID == accountID) {
		b.lastUsed = s.now()
		s.sessions[key(provider, sessionID)] = b
	}
	s.mu.Unlock()
}
