package clientprofile_test

import (
	"net/http"
	"net/url"
	"testing"
	"time"

	"dbusvn/router/internal/clientprofile"
	"dbusvn/router/internal/proxy"
)

func TestProfileWrapperPreservesProxyAndStrictMarker(t *testing.T) {
	proxyURL, _ := url.Parse("http://127.0.0.1:8888")
	base := &http.Client{Transport: &http.Transport{Proxy: http.ProxyURL(proxyURL)}}
	base = proxy.ForbidDirectReplay(base)
	m := clientprofile.NewManagerDB(nil)
	p := clientprofile.Build("acc-proxy", time.Now())
	wrapped := m.WrapClient(base, "acc-proxy", p)
	target, _ := url.Parse("https://api.example.com/v1/chat")
	if got := proxy.ProxyURLForTarget(wrapped, target); got != proxyURL.String() {
		t.Fatalf("ProxyURLForTarget = %q, want %q", got, proxyURL.String())
	}
	if !proxy.ForbidsDirectReplay(wrapped) {
		t.Fatal("strict-proxy marker lost under profile wrapper")
	}
}
