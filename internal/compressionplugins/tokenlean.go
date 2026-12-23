package compressionplugins

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// TokenLeanStatus is the result of a health probe against an external TokenLean
// proxy. TokenLean runs its own Docker Compose stack (Redis/Postgres/Qdrant/
// LLMLingua), so the router integrates it as an operator-run sidecar rather
// than embedding its Python dependency tree.
type TokenLeanStatus struct {
	URL       string `json:"url"`
	Reachable bool   `json:"reachable"`
	Status    int    `json:"status,omitempty"`
	Error     string `json:"error,omitempty"`
}

// CheckTokenLean probes GET <url>/health with a short timeout. Only http/https
// URLs are accepted; every failure is reported in the struct, never as a panic.
func CheckTokenLean(ctx context.Context, rawURL string) TokenLeanStatus {
	base := strings.TrimRight(strings.TrimSpace(rawURL), "/")
	res := TokenLeanStatus{URL: base}
	if base == "" {
		res.Error = "TokenLean URL is empty"
		return res
	}
	parsed, err := url.Parse(base)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		res.Error = "TokenLean URL must be http(s) with a host"
		return res
	}
	client := &http.Client{Timeout: 3 * time.Second}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/health", nil)
	if err != nil {
		res.Error = err.Error()
		return res
	}
	resp, err := client.Do(req)
	if err != nil {
		res.Error = err.Error()
		return res
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 8<<10))
	res.Status = resp.StatusCode
	res.Reachable = resp.StatusCode >= 200 && resp.StatusCode < 300
	if !res.Reachable {
		res.Error = fmt.Sprintf("HTTP %d", resp.StatusCode)
	}
	return res
}
