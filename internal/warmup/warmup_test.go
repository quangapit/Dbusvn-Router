package warmup

import (
	"context"
	"testing"
	"time"
)

func TestNewAccountGraduatesStagesAndRestrictsKinds(t *testing.T) {
	tr := New(nil, Config{Stage1Requests: 2, Stage2Requests: 4, NewAccountAge: 24 * time.Hour})
	ctx := context.Background()
	now := time.Now().UTC()
	created := now.Add(-time.Hour)
	ok, stage, err := tr.Allow(ctx, "acc-new", created, time.Time{}, "chat", now)
	if err != nil || !ok || stage != StageNew {
		t.Fatalf("new chat: ok=%v stage=%d err=%v", ok, stage, err)
	}
	ok, _, _ = tr.Allow(ctx, "acc-new", created, time.Time{}, "image", now)
	if ok {
		t.Fatal("image allowed in stage 0")
	}
	tr.Record(ctx, "acc-new", "chat", created, now)
	tr.Record(ctx, "acc-new", "chat", created, now)
	ok, stage, _ = tr.Allow(ctx, "acc-new", created, time.Time{}, "embedding", now)
	if !ok || stage != StageRamping {
		t.Fatalf("expected ramping+embedding allowed, ok=%v stage=%d", ok, stage)
	}
	ok, _, _ = tr.Allow(ctx, "acc-new", created, time.Time{}, "image", now)
	if ok {
		t.Fatal("image allowed before promotion")
	}
	tr.Record(ctx, "acc-new", "chat", created, now)
	tr.Record(ctx, "acc-new", "chat", created, now)
	ok, stage, _ = tr.Allow(ctx, "acc-new", created, time.Time{}, "image", now)
	if !ok || stage != StagePromoted {
		t.Fatalf("expected promoted+image allowed, ok=%v stage=%d", ok, stage)
	}
}

func TestExistingAccountStartsPromoted(t *testing.T) {
	tr := New(nil, Config{NewAccountAge: 24 * time.Hour})
	now := time.Now().UTC()
	ok, stage, err := tr.Allow(context.Background(), "acc-old", now.Add(-72*time.Hour), time.Time{}, "video", now)
	if err != nil || !ok || stage != StagePromoted {
		t.Fatalf("old account should be promoted: ok=%v stage=%d err=%v", ok, stage, err)
	}
}
