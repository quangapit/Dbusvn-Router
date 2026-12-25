package egress

import (
	"context"
	"testing"
	"time"
)

func TestStickyPerAccountSessionAndFallbackOnCooldown(t *testing.T) {
	m := NewManager(nil)
	ctx := context.Background()
	req := SelectRequest{AccountID: "acc-1", SessionID: "s-1", PoolID: "pool-1", URLs: []string{"http://p1:8080", "http://p2:8080"}}
	first, err := m.Select(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	if first != "http://p1:8080" {
		t.Fatalf("first egress = %q", first)
	}
	for i := 0; i < 3; i++ {
		again, err := m.Select(ctx, req)
		if err != nil || again != first {
			t.Fatalf("egress not sticky: got %q err=%v", again, err)
		}
	}
	other, err := m.Select(ctx, SelectRequest{AccountID: "acc-2", SessionID: "s-1", PoolID: "pool-1", URLs: req.URLs})
	if err != nil || other == "" {
		t.Fatalf("other account failed: %q %v", other, err)
	}
	m.Report(ctx, "acc-1", "s-1", "pool-1", first, "test", 429, time.Minute, 10*time.Millisecond, time.Now())
	fallback, err := m.Select(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	if fallback == first {
		t.Fatalf("cooldown egress was reused")
	}
	if fallback != "http://p2:8080" {
		t.Fatalf("fallback egress = %q", fallback)
	}
}

func TestExcludedEgressFallsBack(t *testing.T) {
	m := NewManager(nil)
	ctx := context.Background()
	req := SelectRequest{AccountID: "acc-1", SessionID: "s-1", URLs: []string{"http://p1:8080", "http://p2:8080"}}
	if _, err := m.Select(ctx, req); err != nil {
		t.Fatal(err)
	}
	req.Exclude = map[string]bool{"http://p1:8080": true}
	got, err := m.Select(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	if got != "http://p2:8080" {
		t.Fatalf("excluded egress not skipped: %q", got)
	}
}
