// Package clientprofile gives every upstream account a persistent, coherent
// browser-like HTTP client identity. The profile is generated once and reused;
// 4xx/429 responses lower health but never regenerate the profile or its jar.
package clientprofile

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"hash/fnv"
	"net/http"
	"net/http/cookiejar"
	"strings"
	"sync"
	"time"
)

// Profile is the fixed per-account wire identity. All fields are derived from
// one browser template so UA, client hints, locale, header order, TLS
// ClientHello and HTTP/2 settings cannot drift apart.
type Profile struct {
	AccountID         string            `json:"accountId"`
	ProfileID         string            `json:"profileId"`
	Browser           string            `json:"browser"`
	Platform          string            `json:"platform"`
	Locale            string            `json:"locale"`
	UserAgent         string            `json:"userAgent"`
	Accept            string            `json:"accept"`
	AcceptLanguage    string            `json:"acceptLanguage"`
	AcceptEncoding    string            `json:"acceptEncoding"`
	SecCHUA           string            `json:"secChUa,omitempty"`
	SecCHUAMobile     string            `json:"secChUaMobile,omitempty"`
	SecCHUAPlatform   string            `json:"secChUaPlatform,omitempty"`
	SecFetchSite      string            `json:"secFetchSite"`
	SecFetchMode      string            `json:"secFetchMode"`
	SecFetchDest      string            `json:"secFetchDest"`
	Priority          string            `json:"priority"`
	HeaderOrder       []string          `json:"headerOrder"`
	Headers           map[string]string `json:"headers"`
	TLSClientHello    string            `json:"tlsClientHello"`
	JA3               string            `json:"ja3"`
	JA4               string            `json:"ja4"`
	H2SettingsOrder   []uint16          `json:"h2SettingsOrder"`
	H2WindowUpdate    uint32            `json:"h2WindowUpdate"`
	PseudoHeaderOrder []string          `json:"pseudoHeaderOrder"`
	CreatedAt         time.Time         `json:"createdAt"`
}

type browserTemplate struct {
	browser         string
	platform        string
	locale          string
	userAgent       string
	secCHUA         string
	secCHUAMobile   string
	secCHUAPlatform string
	acceptLanguage  string
	acceptEncoding  string
	tlsClientHello  string
	ja3             string
	ja4             string
	h2SettingsOrder []uint16
	h2WindowUpdate  uint32
}

var templates = []browserTemplate{
	{
		browser: "chrome", platform: "Windows", locale: "en-US",
		userAgent:       "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36",
		secCHUA:         `"Google Chrome";v="131", "Chromium";v="131", "Not_A Brand";v="24"`,
		secCHUAMobile:   "?0",
		secCHUAPlatform: `"Windows"`,
		acceptLanguage:  "en-US,en;q=0.9",
		acceptEncoding:  "gzip, deflate, br, zstd",
		tlsClientHello:  "chrome_131_windows",
		ja3:             "771,4865-4866-4867-49195-49199-49196-49200-52393-52392-49171-49172-156-157-47-53,0-23-65281-10-11-35-16-5-13-18-51-45-43-27-17513-21,29-23-24,0",
		ja4:             "t13d1516h2_8daaf6152771_b186095e22b6",
		h2SettingsOrder: []uint16{1, 2, 3, 4, 5, 6},
		h2WindowUpdate:  6291456,
	},
	{
		browser: "chrome", platform: "macOS", locale: "en-US",
		userAgent:       "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36",
		secCHUA:         `"Google Chrome";v="131", "Chromium";v="131", "Not_A Brand";v="24"`,
		secCHUAMobile:   "?0",
		secCHUAPlatform: `"macOS"`,
		acceptLanguage:  "en-US,en;q=0.9",
		acceptEncoding:  "gzip, deflate, br, zstd",
		tlsClientHello:  "chrome_131_macos",
		ja3:             "771,4865-4866-4867-49195-49199-49196-49200-52393-52392-49171-49172-156-157-47-53,0-23-65281-10-11-35-16-5-13-18-51-45-43-27-17513-21,29-23-24,0",
		ja4:             "t13d1516h2_8daaf6152771_b186095e22b6",
		h2SettingsOrder: []uint16{1, 2, 3, 4, 5, 6},
		h2WindowUpdate:  6291456,
	},
	{
		browser: "firefox", platform: "Windows", locale: "en-US",
		userAgent:       "Mozilla/5.0 (Windows NT 10.0; Win64; x64; rv:133.0) Gecko/20100101 Firefox/133.0",
		acceptLanguage:  "en-US,en;q=0.5",
		acceptEncoding:  "gzip, deflate, br, zstd",
		tlsClientHello:  "firefox_133_windows",
		ja3:             "771,4865-4867-4866-49195-49199-52393-52392-49196-49200-49171-49172-156-157-47-53,0-23-65281-10-11-35-16-5-34-51-43-13-28-27-17513,29-23-24,0",
		ja4:             "t13d1516h2_8daaf6152771_b186095e22b6",
		h2SettingsOrder: []uint16{1, 2, 4, 3, 5, 6},
		h2WindowUpdate:  12517376,
	},
}

var headerOrder = []string{
	"User-Agent", "sec-ch-ua", "sec-ch-ua-mobile", "sec-ch-ua-platform",
	"Accept", "Accept-Language", "Accept-Encoding",
	"sec-fetch-site", "sec-fetch-mode", "sec-fetch-dest", "sec-fetch-user",
	"Priority",
}

// Build deterministically picks one coherent template for accountID.
func Build(accountID string, now time.Time) Profile {
	h := fnv.New64a()
	_, _ = h.Write([]byte(accountID))
	tpl := templates[int(h.Sum64()%uint64(len(templates)))]
	if now.IsZero() {
		now = time.Now().UTC()
	}
	sum := sha256.Sum256([]byte(accountID + "\x00" + tpl.userAgent))
	p := Profile{
		AccountID:         accountID,
		ProfileID:         "cp_" + hex.EncodeToString(sum[:8]),
		Browser:           tpl.browser,
		Platform:          tpl.platform,
		Locale:            tpl.locale,
		UserAgent:         tpl.userAgent,
		Accept:            "application/json, text/plain, */*",
		AcceptLanguage:    tpl.acceptLanguage,
		AcceptEncoding:    tpl.acceptEncoding,
		SecCHUA:           tpl.secCHUA,
		SecCHUAMobile:     tpl.secCHUAMobile,
		SecCHUAPlatform:   tpl.secCHUAPlatform,
		SecFetchSite:      "same-origin",
		SecFetchMode:      "cors",
		SecFetchDest:      "empty",
		Priority:          "u=1, i",
		HeaderOrder:       append([]string(nil), headerOrder...),
		TLSClientHello:    tpl.tlsClientHello,
		JA3:               tpl.ja3,
		JA4:               tpl.ja4,
		H2SettingsOrder:   append([]uint16(nil), tpl.h2SettingsOrder...),
		H2WindowUpdate:    tpl.h2WindowUpdate,
		PseudoHeaderOrder: []string{":method", ":authority", ":scheme", ":path"},
		CreatedAt:         now,
	}
	headers := map[string]string{
		"User-Agent":      p.UserAgent,
		"Accept":          p.Accept,
		"Accept-Language": p.AcceptLanguage,
		"Accept-Encoding": p.AcceptEncoding,
		"sec-fetch-site":  p.SecFetchSite,
		"sec-fetch-mode":  p.SecFetchMode,
		"sec-fetch-dest":  p.SecFetchDest,
		"Priority":        p.Priority,
	}
	if p.SecCHUA != "" {
		headers["sec-ch-ua"] = p.SecCHUA
		headers["sec-ch-ua-mobile"] = p.SecCHUAMobile
		headers["sec-ch-ua-platform"] = p.SecCHUAPlatform
	}
	p.Headers = headers
	return p
}

// ValidateCoherence catches a stored profile whose fields were produced by
// different browser templates. The profile is meant to be built once, so any
// drift is a bug/data-corruption signal rather than something to send.
func (p Profile) ValidateCoherence() error {
	found := false
	for _, t := range templates {
		if t.browser != p.Browser || t.platform != p.Platform || t.userAgent != p.UserAgent {
			continue
		}
		found = true
		if t.secCHUA != p.SecCHUA || t.secCHUAPlatform != p.SecCHUAPlatform || t.acceptLanguage != p.AcceptLanguage || t.tlsClientHello != p.TLSClientHello {
			return fmt.Errorf("client profile %s mixes browser template fields", p.ProfileID)
		}
		if len(t.h2SettingsOrder) != len(p.H2SettingsOrder) {
			return fmt.Errorf("client profile %s has mismatched HTTP/2 settings", p.ProfileID)
		}
		for i := range t.h2SettingsOrder {
			if t.h2SettingsOrder[i] != p.H2SettingsOrder[i] {
				return fmt.Errorf("client profile %s has mismatched HTTP/2 settings", p.ProfileID)
			}
		}
		break
	}
	if !found {
		return fmt.Errorf("client profile %s names an unknown browser template", p.ProfileID)
	}
	if strings.Contains(p.UserAgent, "Chrome/") && p.SecCHUA == "" {
		return fmt.Errorf("client profile %s has Chrome UA without sec-ch-ua", p.ProfileID)
	}
	return nil
}

// ApplyHeaders writes the fixed header set onto req. Request-specific streaming
// headers (Accept: text/event-stream, Accept-Encoding: identity) win so SSE is
// never buffered; custom provider headers survive for every other key.
func (p Profile) ApplyHeaders(req *http.Request) {
	if req == nil {
		return
	}
	if req.Header == nil {
		req.Header = make(http.Header)
	}
	curUA := req.Header.Get("User-Agent")
	usingProfileUA := curUA == "" || strings.EqualFold(curUA, "node") || strings.HasPrefix(curUA, "Go-http-client/") || strings.EqualFold(curUA, p.UserAgent)
	if usingProfileUA {
		req.Header.Set("User-Agent", p.UserAgent)
	}
	for k, v := range p.Headers {
		lk := strings.ToLower(k)
		switch lk {
		case "accept-encoding", "user-agent":
			// Accept-Encoding is left to Go's transport so gzip is decoded;
			// SSE lanes pin identity explicitly.
		case "accept":
			if cur := req.Header.Get("Accept"); cur == "" || cur == "*/*" {
				req.Header.Set(k, v)
			}
		case "sec-ch-ua", "sec-ch-ua-mobile", "sec-ch-ua-platform",
			"sec-fetch-site", "sec-fetch-mode", "sec-fetch-dest", "priority":
			// Browser client hints only make sense with the profile's own UA.
			if usingProfileUA {
				req.Header.Set(k, v)
			}
		default:
			if req.Header.Get(k) == "" {
				req.Header.Set(k, v)
			}
		}
	}
}

// Manager caches profiles and keeps one private cookie jar per account.
type Manager struct {
	db       *sqlDB
	mu       sync.RWMutex
	profiles map[string]Profile
	jars     sync.Map // accountID -> *cookiejar.Jar
}

// NewManager creates a profile manager; db may be nil for memory-only use.
func NewManager(db interface{}) *Manager {
	m := &Manager{profiles: make(map[string]Profile)}
	if d, ok := db.(sqlDB); ok {
		m.db = &d
	}
	if raw := asSQLDB(db); raw != nil {
		m.db = newSQLDB(raw)
	}
	return m
}

func (m *Manager) jar(accountID string) *cookiejar.Jar {
	if v, ok := m.jars.Load(accountID); ok {
		return v.(*cookiejar.Jar)
	}
	jar, _ := cookiejar.New(nil)
	actual, _ := m.jars.LoadOrStore(accountID, jar)
	return actual.(*cookiejar.Jar)
}

// Ensure returns the stored profile, creating it once when absent.
func (m *Manager) Ensure(ctx context.Context, accountID string) (Profile, error) {
	if accountID == "" {
		accountID = "default"
	}
	m.mu.RLock()
	p, ok := m.profiles[accountID]
	m.mu.RUnlock()
	if ok {
		return p, nil
	}
	if m.db != nil {
		if stored, found, err := m.db.getProfile(ctx, accountID); err == nil && found {
			m.mu.Lock()
			m.profiles[accountID] = stored
			m.mu.Unlock()
			return stored, nil
		}
	}
	p = Build(accountID, time.Now().UTC())
	if m.db != nil {
		if err := m.db.upsertProfile(ctx, p); err != nil {
			return p, err
		}
	}
	m.mu.Lock()
	if existing, exists := m.profiles[accountID]; exists {
		p = existing
	} else {
		m.profiles[accountID] = p
	}
	m.mu.Unlock()
	return p, nil
}

// WrapClient returns a shallow client clone that applies the profile headers
// and uses the account's private cookie jar. The underlying transport is shared
// so connection pools and proxy/relay settings stay untouched.
func (m *Manager) WrapClient(base *http.Client, accountID string, p Profile) *http.Client {
	if base == nil {
		base = http.DefaultClient
	}
	clone := *base
	clone.Jar = m.jar(accountID)
	clone.Transport = &profileTransport{base: base.Transport, profile: p}
	return &clone
}

type profileTransport struct {
	base    http.RoundTripper
	profile Profile
}

func (t *profileTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	base := t.base
	if base == nil {
		base = http.DefaultTransport
	}
	clone := req.Clone(req.Context())
	t.profile.ApplyHeaders(clone)
	return base.RoundTrip(clone)
}

// Unwrap exposes the wrapped transport so proxy detection and strict-proxy
// markers survive the profile wrapper.
func (t *profileTransport) Unwrap() http.RoundTripper { return t.base }

// CloseIdleConnections forwards to the wrapped transport when it supports it.
func (t *profileTransport) CloseIdleConnections() {
	if c, ok := t.base.(interface{ CloseIdleConnections() }); ok {
		c.CloseIdleConnections()
	}
}

// HeaderNames returns a copy of the profile's header order (useful for audit
// and tests; net/http writes headers in its own canonical order).
func (p Profile) HeaderNames() []string {
	return append([]string(nil), p.HeaderOrder...)
}
