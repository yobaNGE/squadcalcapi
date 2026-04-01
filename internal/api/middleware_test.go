package api

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"squadcalcapi/internal/config"
)

func TestCORSMiddlewareAllowsConfiguredOrigin(t *testing.T) {
	cfg := config.HTTPConfig{
		CORSAllowedOrigins:   []string{"https://app.example.com"},
		CORSAllowedMethods:   []string{http.MethodGet, http.MethodPost, http.MethodOptions},
		CORSAllowedHeaders:   []string{"Content-Type", "X-App-Version"},
		CORSExposedHeaders:   []string{"X-Request-ID"},
		CORSAllowCredentials: true,
		CORSMaxAge:           time.Hour,
	}

	handler := CORSMiddleware(cfg, slog.New(slog.NewTextHandler(io.Discard, nil)))(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	request := httptest.NewRequest(http.MethodOptions, "/api/v2/get/layer?name=Test", nil)
	request.Header.Set("Origin", "https://app.example.com")
	request.Header.Set("Access-Control-Request-Method", http.MethodGet)
	request.Header.Set("Access-Control-Request-Headers", "Content-Type, X-App-Version")

	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusNoContent {
		t.Fatalf("got %d, want %d", recorder.Code, http.StatusNoContent)
	}
	if recorder.Header().Get("Access-Control-Allow-Origin") != "https://app.example.com" {
		t.Fatalf("unexpected allow-origin header %q", recorder.Header().Get("Access-Control-Allow-Origin"))
	}
	if recorder.Header().Get("Access-Control-Allow-Credentials") != "true" {
		t.Fatalf("expected credentials header")
	}
}

func TestCORSMiddlewareRejectsUnknownOriginPreflight(t *testing.T) {
	cfg := config.HTTPConfig{
		CORSAllowedOrigins: []string{"https://app.example.com"},
		CORSAllowedMethods: []string{http.MethodGet, http.MethodPost, http.MethodOptions},
		CORSAllowedHeaders: []string{"Content-Type"},
	}

	handler := CORSMiddleware(cfg, slog.New(slog.NewTextHandler(io.Discard, nil)))(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	request := httptest.NewRequest(http.MethodOptions, "/api/v2/get/layer?name=Test", nil)
	request.Header.Set("Origin", "https://evil.example.com")
	request.Header.Set("Access-Control-Request-Method", http.MethodGet)

	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusForbidden {
		t.Fatalf("got %d, want %d", recorder.Code, http.StatusForbidden)
	}
}

func TestOriginAllowedWildcard(t *testing.T) {
	if !originAllowed("https://api.example.com", []string{"https://*.example.com"}) {
		t.Fatalf("expected wildcard origin to match")
	}
	if originAllowed("https://example.com", []string{"https://*.example.com"}) {
		t.Fatalf("did not expect apex origin to match wildcard subdomain pattern")
	}
}

func TestStatusClass(t *testing.T) {
	testCases := map[int]string{
		101: "1xx",
		204: "2xx",
		302: "3xx",
		404: "4xx",
		503: "5xx",
		0:   "unknown",
	}

	for input, expected := range testCases {
		if got := statusClass(input); got != expected {
			t.Fatalf("statusClass(%d) = %q, want %q", input, got, expected)
		}
	}
}
