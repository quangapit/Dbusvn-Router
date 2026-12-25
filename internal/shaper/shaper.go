// Package shaper enforces per-account request pacing: token-bucket rate with
// jitter, a concurrency ceiling, and backoff driven by Retry-After, 429/5xx or
// an explicit quota reset time. It is process-local and bounded by the number
// of upstream accounts.
package shaper

import (
	"context"
	"errors"
	"fmt"
	"math"
	"math/rand/v2"
	"sync"
	"time"
)

var ErrCooldown = errors.New("shaper: account cooling down")

// Config configures one shaper for all accounts. Zero values use safe defaults.
type Config struct {
	Rate          float64       // requests per second per account
	Burst         int           // token bucket capacity per account
	MaxConcurrent int           // concurrent requests per account
	Jitter        time.Duration // random extra delay after a token wait
	BaseBackoff   time.Duration
	MaxBackoff    time.Duration
}

func (c Config) defaults() Config {
	if c.Rate <= 0 {
		c.Rate = 20
	}
	if c.Burst <= 0 {
		c.Burst = 20
	}
	if c.MaxConcurrent <= 0 {
		c.MaxConcurrent = 4
	}
	if c.Jitter == 0 {
		c.Jitter = 25 * time.Millisecond
	}
	if c.Jitter < 0 {
		c.Jitter = 0
	}
	if c.BaseBackoff <= 0 {
		c.BaseBackoff = time.Second
	}
	if c.MaxBackoff <= 0 {
		c.MaxBackoff = 60 * time.Second
	}
	return c
}

type accountState struct {
	tokens        float64
	last          time.Time
	inFlight      int
	cooldownUntil time.Time
	backoff       int
}

// Status is a point-in-time view for the scheduler/dashboard.
type Status struct {
	InFlight      int       `json:"inFlight"`
	Tokens        float64   `json:"tokens"`
	CooldownUntil time.Time `json:"cooldownUntil,omitempty"`
	Backoff       int       `json:"backoff"`
}

// CooldownError carries when an account becomes usable again.
type CooldownError struct{ Until time.Time }

func (e *CooldownError) Error() string {
	return fmt.Sprintf("shaper: account cooling down until %s", e.Until.UTC().Format(time.RFC3339))
}
func (e *CooldownError) Unwrap() error { return ErrCooldown }

type Shaper struct {
	cfg      Config
	mu       sync.Mutex
	accounts map[string]*accountState
	now      func() time.Time
	sleep    func(context.Context, time.Duration) error
}

func New(cfg Config) *Shaper {
	return &Shaper{
		cfg:      cfg.defaults(),
		accounts: make(map[string]*accountState),
		now:      time.Now,
		sleep:    sleepCtx,
	}
}

func sleepCtx(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return ctx.Err()
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

func (s *Shaper) stateLocked(accountID string, now time.Time) *accountState {
	st, ok := s.accounts[accountID]
	if !ok {
		st = &accountState{tokens: float64(s.cfg.Burst), last: now}
		s.accounts[accountID] = st
	}
	if now.After(st.last) {
		st.tokens = math.Min(float64(s.cfg.Burst), st.tokens+now.Sub(st.last).Seconds()*s.cfg.Rate)
		st.last = now
	}
	return st
}

// Lease holds a concurrency slot; Release is idempotent.
type Lease struct {
	s       *Shaper
	account string
	once    sync.Once
}

func (l *Lease) Release() {
	if l == nil || l.s == nil {
		return
	}
	l.once.Do(func() {
		l.s.mu.Lock()
		if st, ok := l.s.accounts[l.account]; ok && st.inFlight > 0 {
			st.inFlight--
		}
		l.s.mu.Unlock()
	})
}

// Acquire waits for a token and concurrency slot, then returns a Lease.
// While the account is in backoff it fails fast with CooldownError so the
// caller can fail over to another account instead of hanging the client.
func (s *Shaper) Acquire(ctx context.Context, accountID string) (*Lease, error) {
	if accountID == "" {
		accountID = "default"
	}
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		now := s.now()
		s.mu.Lock()
		st := s.stateLocked(accountID, now)
		if st.cooldownUntil.After(now) {
			until := st.cooldownUntil
			s.mu.Unlock()
			return nil, &CooldownError{Until: until}
		}
		canToken := st.tokens >= 1
		canSlot := s.cfg.MaxConcurrent <= 0 || st.inFlight < s.cfg.MaxConcurrent
		if canToken && canSlot {
			st.tokens -= 1
			st.inFlight++
			s.mu.Unlock()
			if s.cfg.Jitter > 0 {
				wait := time.Duration(rand.Int64N(int64(s.cfg.Jitter)))
				if err := s.sleep(ctx, wait); err != nil {
					lease := &Lease{s: s, account: accountID}
					lease.Release()
					return nil, err
				}
			}
			return &Lease{s: s, account: accountID}, nil
		}
		var wait time.Duration
		if !canSlot {
			wait = 15 * time.Millisecond
		} else {
			need := (1 - st.tokens) / s.cfg.Rate
			if need < 0 {
				need = 0
			}
			wait = time.Duration(need * float64(time.Second))
			if wait < time.Millisecond {
				wait = time.Millisecond
			}
		}
		s.mu.Unlock()
		if err := s.sleep(ctx, wait); err != nil {
			return nil, err
		}
	}
}

// Record applies the upstream outcome. 429/5xx trigger exponential backoff
// unless Retry-After or quotaResetAt gives an explicit time to wait for.
func (s *Shaper) Record(ctx context.Context, accountID string, status int, retryAfter time.Duration, quotaResetAt time.Time) {
	if accountID == "" {
		return
	}
	now := s.now()
	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.stateLocked(accountID, now)
	switch {
	case status >= 200 && status < 400:
		st.backoff = 0
		st.cooldownUntil = time.Time{}
	case status == 429 || status >= 500 || status == 0:
		st.backoff++
		cool := s.cfg.BaseBackoff << min(st.backoff-1, 10)
		if cool > s.cfg.MaxBackoff {
			cool = s.cfg.MaxBackoff
		}
		if retryAfter > 0 {
			cool = retryAfter
		}
		if quotaResetAt.After(now) {
			cool = quotaResetAt.Sub(now)
		}
		if cool < 0 {
			cool = 0
		}
		st.cooldownUntil = now.Add(cool)
	default:
		// Other 4xx lower account health in clientprofile; they do not pace
		// the account out of rotation.
	}
}

// Status returns the live pacing state for an account.
func (s *Shaper) Status(accountID string) Status {
	s.mu.Lock()
	defer s.mu.Unlock()
	st, ok := s.accounts[accountID]
	if !ok {
		return Status{Tokens: float64(s.cfg.Burst)}
	}
	now := s.now()
	if now.After(st.last) {
		st.tokens = math.Min(float64(s.cfg.Burst), st.tokens+now.Sub(st.last).Seconds()*s.cfg.Rate)
		st.last = now
	}
	return Status{InFlight: st.inFlight, Tokens: st.tokens, CooldownUntil: st.cooldownUntil, Backoff: st.backoff}
}
