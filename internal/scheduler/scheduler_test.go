package scheduler

import (
	"errors"
	"testing"
	"time"
)

func TestSelectsHealthyLeastBusyAndExcludesRestricted(t *testing.T) {
	s := New(Config{})
	now := time.Now()
	cands := []Account{
		{ID: "a", Provider: "p", Health: 0.9, InFlight: 1, LastUsed: now.Add(-time.Hour)},
		{ID: "b", Provider: "p", Health: 0.9, InFlight: 0, LastUsed: now.Add(-time.Minute)},
		{ID: "c", Provider: "p", Health: 1, Restricted: true},
		{ID: "d", Provider: "p", Health: 0.5},
	}
	got, err := s.Select("p", "", cands)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 || got[0].ID != "b" {
		t.Fatalf("order = %+v, want b first and only 3 eligible", got)
	}
	for _, a := range got {
		if a.ID == "c" {
			t.Fatal("restricted account was selected")
		}
	}
}

func TestSessionStickyNeverLeaksWhenUnavailable(t *testing.T) {
	s := New(Config{SessionIdleTTL: time.Hour})
	cands := []Account{
		{ID: "a", Provider: "p", Health: 1},
		{ID: "b", Provider: "p", Health: 1},
	}
	got, err := s.Select("p", "sess-1", cands)
	if err != nil {
		t.Fatal(err)
	}
	bound := got[0].ID
	s.BindSession("p", "sess-1", bound)
	if b := s.BoundAccount("p", "sess-1"); b != bound {
		t.Fatalf("session bound to %q, want %q", b, bound)
	}
	// Make the bound account busy; the session must not leak to the sibling.
	for i := range cands {
		if cands[i].ID == bound {
			cands[i].Busy = true
		}
	}
	if _, err := s.Select("p", "sess-1", cands); !errors.Is(err, ErrSessionUnavailable) {
		t.Fatalf("err = %v, want ErrSessionUnavailable", err)
	}
	// A different session can still use the healthy sibling.
	got, err = s.Select("p", "sess-2", cands)
	if err != nil || got[0].ID == bound {
		t.Fatalf("new session select = %+v err=%v", got, err)
	}
}
