package warmup

import (
	"context"
	"testing"
	"time"
)

func TestRecordWithoutAllowStartsNewAndIdlePromotedResets(t *testing.T) {
	tr := New(nil, Config{Stage1Requests: 2, Stage2Requests: 4, IdleReset: time.Hour, NewAccountAge: 24 * time.Hour})
	now := time.Now().UTC()
	stage, err := tr.Record(context.Background(), "acc-pinned", "chat", now, now)
	if err != nil {
		t.Fatal(err)
	}
	if stage != StageNew {
		t.Fatalf("first Record without Allow stage = %d, want StageNew", stage)
	}
	// Existing promoted account idle past reset re-enters warmup.
	tr2 := New(nil, Config{IdleReset: time.Hour})
	old := now.Add(-48 * time.Hour)
	ok, st, _ := tr2.Allow(context.Background(), "acc-idle", old, time.Time{}, "chat", now)
	if !ok || st != StagePromoted {
		t.Fatalf("setup old account ok=%v stage=%d", ok, st)
	}
	ok, st, _ = tr2.Allow(context.Background(), "acc-idle", old, now.Add(-2*time.Hour), "image", now)
	if ok || st != StageNew {
		t.Fatalf("idle promoted account should reset to StageNew: ok=%v stage=%d", ok, st)
	}
}
