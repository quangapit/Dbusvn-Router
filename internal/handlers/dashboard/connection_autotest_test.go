package dashboard

import (
	"context"
	"database/sql"
	"encoding/json"
	"testing"
	"time"

	"dbusvn/router/internal/db"
	"dbusvn/router/internal/dbtest"
	"dbusvn/router/internal/models"

	_ "modernc.org/sqlite"
)

func TestConnectionErrorStateDetection(t *testing.T) {
	now := time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)
	future := now.Add(5 * time.Minute).Format(time.RFC3339)
	past := now.Add(-5 * time.Minute).Format(time.RFC3339)
	old := now.Add(-10 * time.Second).Format(time.RFC3339)

	tests := []struct {
		name  string
		raw   map[string]any
		error bool
	}{
		{name: "clean", raw: map[string]any{"testStatus": "active", "status": "active"}},
		{name: "lastError string", raw: map[string]any{"lastError": "Too many requests"}, error: true},
		{name: "lastError object", raw: map[string]any{"lastError": map[string]any{"status": float64(429), "message": "Too many requests", "timestamp": old}}, error: true},
		{name: "lastError nil", raw: map[string]any{"lastError": nil}, error: false},
		{name: "testStatus error", raw: map[string]any{"testStatus": "error"}, error: true},
		{name: "testStatus failed", raw: map[string]any{"testStatus": "failed"}, error: true},
		{name: "status error", raw: map[string]any{"status": "error"}, error: true},
		{name: "rateLimitedUntil future", raw: map[string]any{"rateLimitedUntil": future}, error: true},
		{name: "rateLimitedUntil expired", raw: map[string]any{"rateLimitedUntil": past}, error: false},
		{name: "model lock future", raw: map[string]any{"modelLock_m": future}, error: true},
		{name: "model lock expired", raw: map[string]any{"modelLock_m": past}, error: false},
		{name: "backoffLevel positive", raw: map[string]any{"backoffLevel": float64(2)}, error: true},
		{name: "backoffLevel zero", raw: map[string]any{"backoffLevel": float64(0)}, error: false},
		{name: "errorCode", raw: map[string]any{"errorCode": "invalid_api_key"}, error: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := connectionErrorStateFromData(tt.raw, now, now)
			if got.HasError != tt.error {
				t.Fatalf("HasError=%v want %v (state=%+v)", got.HasError, tt.error, got)
			}
			if got.HasError && got.Fingerprint == "" {
				t.Fatal("error state has empty fingerprint")
			}
		})
	}
}

func TestConnectionAutoTestDueAndBackoff(t *testing.T) {
	now := time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)
	// Recent error: 45s after the error itself.
	at := now.Add(-10 * time.Second)
	if got, want := connectionAutoTestDueAt(at, now), at.Add(45*time.Second); !got.Equal(want) {
		t.Fatalf("recent dueAt=%v want %v", got, want)
	}
	// Old error (startup / pre-existing): 45s from now.
	if got, want := connectionAutoTestDueAt(now.Add(-time.Hour), now), now.Add(45*time.Second); !got.Equal(want) {
		t.Fatalf("old dueAt=%v want %v", got, want)
	}
	if got := connectionAutoTestRetryDelay(1); got != 2*time.Minute {
		t.Fatalf("retry 1=%v want 2m", got)
	}
	if got := connectionAutoTestRetryDelay(2); got != 5*time.Minute {
		t.Fatalf("retry 2=%v want 5m", got)
	}
	if got := connectionAutoTestRetryDelay(3); got != 15*time.Minute {
		t.Fatalf("retry 3=%v want 15m", got)
	}
	if got := connectionAutoTestRetryDelay(10); got != 15*time.Minute {
		t.Fatalf("retry 10=%v want 15m", got)
	}
}

func newAutoTestFixture(t *testing.T) (*sql.DB, *db.Repo) {
	t.Helper()
	sqlDB, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	sqlDB.SetMaxOpenConns(1)
	if err := dbtest.CreateTables(sqlDB); err != nil {
		t.Fatalf("create tables: %v", err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	return sqlDB, db.NewRepo(sqlDB)
}

func insertAutoTestConn(t *testing.T, sqlDB *sql.DB, id string, active int, data map[string]any, updatedAt string) {
	t.Helper()
	encoded, err := json.Marshal(data)
	if err != nil {
		t.Fatalf("marshal data: %v", err)
	}
	_, err = sqlDB.Exec(
		`INSERT INTO providerConnections (id, provider, authType, name, isActive, data, createdAt, updatedAt) VALUES (?,?,?,?,?,?,?,?)`,
		id, "tokenrouter", "apikey", id, active, string(encoded), updatedAt, updatedAt,
	)
	if err != nil {
		t.Fatalf("insert connection: %v", err)
	}
}

func readAutoTestConnData(t *testing.T, repo *db.Repo, id string) map[string]any {
	t.Helper()
	conn, err := repo.GetProviderConnectionByID(id)
	if err != nil || conn == nil {
		t.Fatalf("read connection %s: conn=%v err=%v", id, conn, err)
	}
	var raw map[string]any
	if err := json.Unmarshal([]byte(conn.Data), &raw); err != nil {
		t.Fatalf("decode data: %v", err)
	}
	return raw
}

func TestConnectionAutoTestPassClearsErrorsAndDoesNotTouchCleanConnections(t *testing.T) {
	sqlDB, repo := newAutoTestFixture(t)
	now := time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)
	errorAt := now.Add(-10 * time.Second).Format(time.RFC3339)
	insertAutoTestConn(t, sqlDB, "bad", 1, map[string]any{
		"apiKey":           "sk-test",
		"status":           "error",
		"testStatus":       "error",
		"backoffLevel":     float64(2),
		"rateLimitedUntil": now.Add(5 * time.Minute).Format(time.RFC3339),
		"modelLock_m":      now.Add(5 * time.Minute).Format(time.RFC3339),
		"lastError":        map[string]any{"status": float64(429), "message": "Too many requests", "timestamp": errorAt},
	}, errorAt)
	insertAutoTestConn(t, sqlDB, "clean", 1, map[string]any{"apiKey": "sk-clean", "testStatus": "active", "status": "active"}, errorAt)
	insertAutoTestConn(t, sqlDB, "off", 0, map[string]any{"apiKey": "sk-off", "lastError": "Too many requests"}, errorAt)

	h := NewDashboardHandler(repo)
	tester := newConnectionAutoTester(h)
	tester.now = func() time.Time { return now }
	probed := 0
	tester.probe = func(_ context.Context, conn *models.ProviderConnection, _ connectionProbeData, _ map[string]any) probeOutcome {
		probed++
		if conn.ID != "bad" {
			t.Fatalf("probed unexpected connection %s", conn.ID)
		}
		return probeOutcome{valid: true}
	}

	tester.scanOnce(context.Background(), now)
	if len(tester.entries) != 1 {
		t.Fatalf("entries=%d want 1 (only erroring active connection)", len(tester.entries))
	}
	entry := tester.entries["bad"]
	if entry == nil {
		t.Fatal("missing entry for bad connection")
	}
	if want := now.Add(35 * time.Second); !entry.dueAt.Equal(want) {
		t.Fatalf("dueAt=%v want %v", entry.dueAt, want)
	}
	if ids := tester.dueIDs(now); len(ids) != 0 {
		t.Fatalf("due before 45s: %v", ids)
	}

	due := entry.dueAt.Add(time.Second)
	ids := tester.dueIDs(due)
	if len(ids) != 1 || ids[0] != "bad" {
		t.Fatalf("due ids=%v want [bad]", ids)
	}
	tester.runEntry(context.Background(), ids[0])
	if probed != 1 {
		t.Fatalf("probed=%d want 1", probed)
	}
	raw := readAutoTestConnData(t, repo, "bad")
	if raw["lastError"] != nil || raw["status"] != "active" || raw["testStatus"] != "active" {
		t.Fatalf("errors not cleared: %v", raw)
	}
	if raw["rateLimitedUntil"] != nil || raw["backoffLevel"].(float64) != 0 {
		t.Fatalf("cooldown not cleared: %v", raw)
	}
	if _, ok := raw["modelLock_m"]; ok {
		t.Fatalf("model lock not cleared: %v", raw)
	}
	if len(tester.entries) != 0 {
		t.Fatalf("entry not removed after pass: %v", tester.entries)
	}
}

func TestConnectionAutoTestFailureBacksOff(t *testing.T) {
	sqlDB, repo := newAutoTestFixture(t)
	now := time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)
	errorAt := now.Add(-10 * time.Second).Format(time.RFC3339)
	insertAutoTestConn(t, sqlDB, "bad", 1, map[string]any{
		"apiKey":    "sk-test",
		"lastError": map[string]any{"status": float64(429), "message": "Too many requests", "timestamp": errorAt},
	}, errorAt)

	h := NewDashboardHandler(repo)
	tester := newConnectionAutoTester(h)
	clock := now
	tester.now = func() time.Time { return clock }
	probed := 0
	tester.probe = func(context.Context, *models.ProviderConnection, connectionProbeData, map[string]any) probeOutcome {
		probed++
		return probeOutcome{valid: false, message: "Too many requests. Please try again later. bad_response_status_code"}
	}

	tester.scanOnce(context.Background(), clock)
	clock = now.Add(46 * time.Second)
	ids := tester.dueIDs(clock)
	if len(ids) != 1 {
		t.Fatalf("due ids=%v want 1", ids)
	}
	tester.runEntry(context.Background(), ids[0])
	entry := tester.entries["bad"]
	if entry == nil || entry.attempts != 1 {
		t.Fatalf("attempts=%+v want 1", entry)
	}
	if want := clock.Add(2 * time.Minute); !entry.dueAt.Equal(want) {
		t.Fatalf("dueAt after 1st failure=%v want %v", entry.dueAt, want)
	}
	// Re-scan must keep attempts: same persisted fingerprint.
	tester.scanOnce(context.Background(), clock)
	entry = tester.entries["bad"]
	if entry == nil || entry.attempts != 1 {
		t.Fatalf("scan reset attempts: %+v", entry)
	}
	clock = entry.dueAt.Add(time.Second)
	ids = tester.dueIDs(clock)
	if len(ids) != 1 {
		t.Fatalf("second due ids=%v want 1", ids)
	}
	tester.runEntry(context.Background(), ids[0])
	entry = tester.entries["bad"]
	if entry == nil || entry.attempts != 2 {
		t.Fatalf("attempts after 2nd failure=%+v want 2", entry)
	}
	if want := clock.Add(5 * time.Minute); !entry.dueAt.Equal(want) {
		t.Fatalf("dueAt after 2nd failure=%v want %v", entry.dueAt, want)
	}
	if probed != 2 {
		t.Fatalf("probed=%d want 2", probed)
	}
}

func TestConnectionAutoTestUnsupportedNotRetried(t *testing.T) {
	sqlDB, repo := newAutoTestFixture(t)
	now := time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)
	errorAt := now.Add(-10 * time.Second).Format(time.RFC3339)
	insertAutoTestConn(t, sqlDB, "bad", 1, map[string]any{
		"apiKey":    "sk-test",
		"lastError": map[string]any{"status": float64(400), "message": "some error", "timestamp": errorAt},
	}, errorAt)

	h := NewDashboardHandler(repo)
	tester := newConnectionAutoTester(h)
	tester.now = func() time.Time { return now }
	tester.probe = func(context.Context, *models.ProviderConnection, connectionProbeData, map[string]any) probeOutcome {
		return probeOutcome{valid: false, message: "Provider test not supported"}
	}
	tester.scanOnce(context.Background(), now)
	due := now.Add(46 * time.Second)
	ids := tester.dueIDs(due)
	if len(ids) != 1 {
		t.Fatalf("due ids=%v want 1", ids)
	}
	tester.runEntry(context.Background(), ids[0])
	if e := tester.entries["bad"]; e == nil || !e.suppressed {
		t.Fatalf("unsupported entry not suppressed: %+v", e)
	}
	if ids := tester.dueIDs(due.Add(time.Hour)); len(ids) != 0 {
		t.Fatalf("unsupported was rescheduled: %v", ids)
	}
}

func TestConnectionAutoTestNewErrorResetsDelay(t *testing.T) {
	sqlDB, repo := newAutoTestFixture(t)
	now := time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)
	errorAt := now.Add(-10 * time.Second).Format(time.RFC3339)
	insertAutoTestConn(t, sqlDB, "bad", 1, map[string]any{
		"apiKey":    "sk-test",
		"lastError": map[string]any{"status": float64(429), "message": "Too many requests", "timestamp": errorAt},
	}, errorAt)
	h := NewDashboardHandler(repo)
	tester := newConnectionAutoTester(h)
	tester.now = func() time.Time { return now }
	tester.scanOnce(context.Background(), now)
	if e := tester.entries["bad"]; e == nil || !e.dueAt.Equal(now.Add(35*time.Second)) {
		t.Fatalf("initial due=%+v", e)
	}
	// A newer error 30s later moves the due time to 45s after that error.
	newErrAt := now.Add(30 * time.Second)
	raw := readAutoTestConnData(t, repo, "bad")
	raw["lastError"] = map[string]any{"status": float64(429), "message": "Too many requests", "timestamp": newErrAt.Format(time.RFC3339)}
	encoded, _ := json.Marshal(raw)
	if err := repo.UpdateConnectionData(context.Background(), "bad", string(encoded)); err != nil {
		t.Fatalf("update: %v", err)
	}
	tester.scanOnce(context.Background(), newErrAt)
	if e := tester.entries["bad"]; e == nil || !e.dueAt.Equal(newErrAt.Add(45*time.Second)) {
		t.Fatalf("new error due=%+v want %v", e, newErrAt.Add(45*time.Second))
	}
}
