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

func key(provider, model, sessionID string) string {
	return provider + "\x00" + model + "\x00" + sessionID
}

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

// Select is the strict form: a bound session only returns its bound account
// and refuses rather than leaking when that account is unavailable.
func (s *Scheduler) Select(provider, model, sessionID string, candidates []Account) ([]Account, error) {
	return s.SelectEx(provider, model, sessionID, candidates, true)
}

// SelectEx selects candidates. For strict (conversation-bound) providers a
// bound session never leaks to another account. For ordinary providers the
// bound account is still first while eligible, but a temporary restriction or
// failure may fall through to another eligible account instead of failing the
// whole session.
func (s *Scheduler) SelectEx(provider, model, sessionID string, candidates []Account, strict bool) ([]Account, error) {
	now := s.now()
	s.mu.Lock()
	defer s.mu.Unlock()
	s.purgeLocked(now)

	if sessionID != "" {
		if b, ok := s.sessions[key(provider, model, sessionID)]; ok {
			var bound *Account
			for i := range candidates {
				if candidates[i].ID == b.accountID {
					bound = &candidates[i]
					break
				}
			}
			if bound != nil && s.eligible(*bound) {
				b.lastUsed = now
				s.sessions[key(provider, model, sessionID)] = b
				if strict {
					return []Account{*bound}, nil
				}
				ordered := eligibleSorted(candidates)
				// Keep the bound account first, then the rest in normal order.
				out := make([]Account, 0, len(ordered))
				for _, a := range ordered {
					if a.ID == bound.ID {
						out = append([]Account{a}, out...)
					} else {
						out = append(out, a)
					}
				}
				if len(out) > 0 {
					return out, nil
				}
			}
			if strict {
				return nil, ErrSessionUnavailable
			}
			delete(s.sessions, key(provider, model, sessionID))
		}
	}

	eligible := eligibleSorted(candidates)
	if len(eligible) == 0 {
		return nil, ErrNoAccount
	}
	return eligible, nil
}

func eligibleSorted(candidates []Account) []Account {
	eligible := make([]Account, 0, len(candidates))
	for _, a := range candidates {
		if !a.Disabled && !a.Restricted && !a.Busy && a.Health > 0 {
			eligible = append(eligible, a)
		}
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
	return eligible
}

// BindSession pins a session to the account that actually served a request.
func (s *Scheduler) BindSession(provider, model, sessionID, accountID string) {
	if sessionID == "" || accountID == "" {
		return
	}
	s.mu.Lock()
	s.sessions[key(provider, model, sessionID)] = sessionBinding{accountID: accountID, lastUsed: s.now()}
	s.mu.Unlock()
}

// ClearSession drops a session binding so the next request selects anew.
func (s *Scheduler) ClearSession(provider, model, sessionID string) {
	if sessionID == "" {
		return
	}
	s.mu.Lock()
	delete(s.sessions, key(provider, model, sessionID))
	s.mu.Unlock()
}

// BoundAccount reports the account a session currently holds, if any.
func (s *Scheduler) BoundAccount(provider, model, sessionID string) string {
	if sessionID == "" {
		return ""
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.sessions[key(provider, model, sessionID)].accountID
}

// TouchSession refreshes the session's idle stamp after a successful request.
func (s *Scheduler) TouchSession(provider, model, sessionID, accountID string) {
	if sessionID == "" {
		return
	}
	s.mu.Lock()
	if b, ok := s.sessions[key(provider, model, sessionID)]; ok && (accountID == "" || b.accountID == accountID) {
		b.lastUsed = s.now()
		s.sessions[key(provider, model, sessionID)] = b
	}
	s.mu.Unlock()
}
