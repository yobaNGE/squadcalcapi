package api

import (
	"net/http"
	"testing"
)

func TestCopyResponseHeadersSkipsUpstreamCORSHeaders(t *testing.T) {
	dst := make(http.Header)
	src := make(http.Header)
	src.Add("Access-Control-Allow-Origin", "https://upstream.example.com")
	src.Add("Access-Control-Expose-Headers", "X-Upstream")
	src.Add("Content-Type", "application/json")
	src.Add("Cache-Control", "public, max-age=60")

	copyResponseHeaders(dst, src)

	if got := dst.Get("Access-Control-Allow-Origin"); got != "" {
		t.Fatalf("expected Access-Control-Allow-Origin to be skipped, got %q", got)
	}
	if got := dst.Get("Access-Control-Expose-Headers"); got != "" {
		t.Fatalf("expected Access-Control-Expose-Headers to be skipped, got %q", got)
	}
	if got := dst.Get("Content-Type"); got != "application/json" {
		t.Fatalf("expected Content-Type to be copied, got %q", got)
	}
	if got := dst.Get("Cache-Control"); got != "public, max-age=60" {
		t.Fatalf("expected Cache-Control to be copied, got %q", got)
	}
}
