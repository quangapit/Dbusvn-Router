package shaper

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestConcurrencyLimitAndRelease(t *testing.T) {
	s := New(Config{Rate: 1000, Burst: 10, MaxConcurrent: 1, Jitter: 1 * time.Nanosecond})
	ctx := context.Background()
	lease, err := s.Acquire(ctx, "acc-1")
	if err != nil {
		t.Fatal(err)
	}
	if st := s.Status("acc-1"); st.InFlight != 1 {
		t.Fatalf("inFlight = %d, want 1", st.InFlight)
	}
	blocked, cancel := context.WithTimeout(ctx, 30*time.Millisecond)
	defer cancel()
	if _, err := s.Acquire(blocked, "acc-1"); err == nil {
		t.Fatal("second concurrent acquire should have waited for slot")
	}
	lease.Release()
	lease.Release() // idempotent
	again, err := s.Acquire(ctx, "acc-1")
	if err != nil {
		t.Fatal(err)
	}
	again.Release()
}

func TestRetryAfterBackoffThenRecovery(t *testing.T) {
	s := New(Config{Rate: 1000, Burst: 10, MaxConcurrent: 4, Jitter: 1 * time.Nanosecond})
	ctx := context.Background()
	s.Record(ctx, "acc-1", 429, 60*time.Millisecond, time.Time{})
	_, err := s.Acquire(ctx, "acc-1")
	if !errors.Is(err, ErrCooldown) {
		t.Fatalf("acquire during cooldown err = %v, want ErrCooldown", err)
	}
	time.Sleep(80 * time.Millisecond)
	lease, err := s.Acquire(ctx, "acc-1")
	if err != nil {
		t.Fatalf("acquire after cooldown: %v", err)
	}
	lease.Release()
	s.Record(ctx, "acc-1", 200, 0, time.Time{})
	if st := s.Status("acc-1"); !st.CooldownUntil.IsZero() || st.Backoff != 0 {
		t.Fatalf("success did not reset backoff: %+v", st)
	}
}
