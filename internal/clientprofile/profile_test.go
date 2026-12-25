package clientprofile

import (
	"context"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	_ "modernc.org/sqlite"
)

func TestBuildIsCoherentAndDeterministic(t *testing.T) {
	now := time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)
	p1 := Build("account-a", now)
	p2 := Build("account-a", now)
	if p1.ProfileID != p2.ProfileID || p1.UserAgent != p2.UserAgent || p1.TLSClientHello != p2.TLSClientHello {
		t.Fatalf("profile for same account must be stable: %+v vs %+v", p1, p2)
	}
	if err := p1.ValidateCoherence(); err != nil {
		t.Fatalf("coherent profile rejected: %v", err)
	}
	if p1.TLSClientHello == "" || len(p1.H2SettingsOrder) == 0 || len(p1.HeaderOrder) == 0 {
		t.Fatalf("profile missing TLS/H2/header metadata: %+v", p1)
	}
	if p1.Browser == "chrome" && (p1.SecCHUA == "" || p1.SecCHUAPlatform == "") {
		t.Fatalf("chrome profile missing client hints")
	}
}

func TestApplyHeadersPreservesStreamingHeaders(t *testing.T) {
	p := Build("account-b", time.Now())
	req, _ := http.NewRequest(http.MethodPost, "https://example.com/v1/chat/completions", nil)
	req.Header.Set("Accept", "text/event-stream")
	req.Header.Set("Accept-Encoding", "identity")
	req.Header.Set("X-Custom", "keep")
	p.ApplyHeaders(req)
	if req.Header.Get("Accept") != "text/event-stream" {
		t.Fatalf("stream Accept overwritten: %q", req.Header.Get("Accept"))
	}
	if req.Header.Get("Accept-Encoding") != "identity" {
		t.Fatalf("stream Accept-Encoding overwritten: %q", req.Header.Get("Accept-Encoding"))
	}
	if req.Header.Get("X-Custom") != "keep" {
		t.Fatalf("custom header lost")
	}
	if req.Header.Get("User-Agent") != p.UserAgent {
		t.Fatalf("profile User-Agent not applied: %q", req.Header.Get("User-Agent"))
	}
}

func TestCookieJarIsolationPerAccount(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/set" {
			http.SetCookie(w, &http.Cookie{Name: "sid", Value: "account-a", Path: "/"})
			w.WriteHeader(http.StatusOK)
			return
		}
		if c, err := r.Cookie("sid"); err == nil {
			w.Header().Set("X-Seen-Cookie", c.Value)
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()
	m := NewManagerDB(nil)
	a := Build("account-a", time.Now())
	b := Build("account-b", time.Now())
	ca := m.WrapClient(srv.Client(), "account-a", a)
	cb := m.WrapClient(srv.Client(), "account-b", b)
	if resp, err := ca.Get(srv.URL + "/set"); err != nil {
		t.Fatal(err)
	} else {
		resp.Body.Close()
	}
	resp, err := ca.Get(srv.URL + "/check")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if got := resp.Header.Get("X-Seen-Cookie"); got != "account-a" {
		t.Fatalf("account A cookie = %q, want account-a", got)
	}
	resp, err = cb.Get(srv.URL + "/check")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if got := resp.Header.Get("X-Seen-Cookie"); got != "" {
		t.Fatalf("account B received account A cookie: %q", got)
	}
}

func TestSessionTouchAndStatusDoNotResetProfile(t *testing.T) {
	raw, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	raw.SetMaxOpenConns(1)
	for _, stmt := range []string{
		`CREATE TABLE account_client_profiles (account_id TEXT PRIMARY KEY, profile_id TEXT NOT NULL, profile_json TEXT NOT NULL, created_at TEXT NOT NULL, updated_at TEXT NOT NULL)`,
		`CREATE TABLE account_client_sessions (account_id TEXT NOT NULL, session_id TEXT NOT NULL, profile_id TEXT NOT NULL DEFAULT '', created_at TEXT NOT NULL, last_used_at TEXT NOT NULL, request_count INTEGER NOT NULL DEFAULT 0, idle_ttl_seconds INTEGER NOT NULL DEFAULT 1800, health_score REAL NOT NULL DEFAULT 1, warmup_stage INTEGER NOT NULL DEFAULT 0, updated_at TEXT NOT NULL, PRIMARY KEY (account_id, session_id))`,
		`CREATE TABLE account_health (account_id TEXT PRIMARY KEY, health_score REAL NOT NULL DEFAULT 1, last_status INTEGER NOT NULL DEFAULT 0, updated_at TEXT NOT NULL)`,
	} {
		if _, err := raw.Exec(stmt); err != nil {
			t.Fatal(err)
		}
	}
	ctx := context.Background()
	pm := NewManagerDB(raw)
	p, err := pm.Ensure(ctx, "acc-1")
	if err != nil {
		t.Fatal(err)
	}
	ss := NewSessions(raw)
	sess, err := ss.Touch(ctx, "acc-1", "sess-1", p.ProfileID, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if sess.RequestCount != 1 {
		t.Fatalf("request count = %d, want 1", sess.RequestCount)
	}
	ss.RecordStatus(ctx, "acc-1", 429)
	if got := ss.Health(ctx, "acc-1"); got >= 1 {
		t.Fatalf("429 did not lower health: %v", got)
	}
	sess2, err := ss.Touch(ctx, "acc-1", "sess-1", p.ProfileID, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if sess2.RequestCount != 2 || sess2.ProfileID != p.ProfileID {
		t.Fatalf("session after 429 = %+v; profile should stay fixed", sess2)
	}
	p2, err := pm.Ensure(ctx, "acc-1")
	if err != nil {
		t.Fatal(err)
	}
	if p2.ProfileID != p.ProfileID || p2.UserAgent != p.UserAgent {
		t.Fatalf("profile changed after 429")
	}
}

func TestCustomUserAgentDoesNotGetChromeClientHints(t *testing.T) {
	p := Build("account-ua", time.Now())
	// Pick a Chrome template explicitly by trying accounts until one matches.
	for i := 0; i < 20 && p.Browser != "chrome"; i++ {
		p = Build("account-ua-"+string(rune('a'+i)), time.Now())
	}
	req, _ := http.NewRequest(http.MethodPost, "https://example.com", nil)
	req.Header.Set("User-Agent", "qodercli/1.0.0")
	p.ApplyHeaders(req)
	if req.Header.Get("User-Agent") != "qodercli/1.0.0" {
		t.Fatalf("custom UA overwritten: %q", req.Header.Get("User-Agent"))
	}
	if req.Header.Get("sec-ch-ua") != "" || req.Header.Get("sec-ch-ua-platform") != "" || req.Header.Get("sec-fetch-site") != "" || req.Header.Get("Priority") != "" {
		t.Fatalf("browser profile headers injected under custom UA: %q %q %q %q", req.Header.Get("sec-ch-ua"), req.Header.Get("sec-ch-ua-platform"), req.Header.Get("sec-fetch-site"), req.Header.Get("Priority"))
	}
	if p.Browser != "chrome" || p.SecCHUA == "" {
		t.Fatalf("test did not select a Chrome profile: browser=%q", p.Browser)
	}
}
