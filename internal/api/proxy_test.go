package api

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"squadcalcapi/internal/config"
	"squadcalcapi/internal/upstream"
)

func TestDispatchProxiesWeaponsGetWithQuery(t *testing.T) {
	type upstreamObservation struct {
		method   string
		path     string
		rawQuery string
		apiKey   string
	}

	observed := make(chan upstreamObservation, 1)
	upstreamServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		observed <- upstreamObservation{
			method:   r.Method,
			path:     r.URL.Path,
			rawQuery: r.URL.RawQuery,
			apiKey:   r.Header.Get("X-API-Key"),
		}

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusAccepted)
		_, _ = w.Write([]byte(`{"proxied":true}`))
	}))
	defer upstreamServer.Close()

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	upstreamClient, err := upstream.NewClient(config.UpstreamConfig{
		BaseURL:   upstreamServer.URL,
		APIPrefix: "/api/v2",
		APIKey:    "secret",
		Timeout:   time.Second,
	}, logger, nil)
	if err != nil {
		t.Fatalf("new upstream client: %v", err)
	}

	server := &Server{
		cfg: config.HTTPConfig{
			APIPrefix: "/api/v2",
		},
		logger:   logger,
		upstream: upstreamClient,
	}

	request := httptest.NewRequest(http.MethodGet, "/api/v2/get/weapons?map=AlBasrah&weapon=M109", nil)
	recorder := httptest.NewRecorder()

	server.dispatch(recorder, request)

	var upstreamRequest upstreamObservation
	select {
	case upstreamRequest = <-observed:
	default:
		t.Fatal("expected upstream request")
	}
	if upstreamRequest.method != http.MethodGet {
		t.Fatalf("upstream method = %q, want %q", upstreamRequest.method, http.MethodGet)
	}
	if upstreamRequest.path != "/api/v2/get/weapons" {
		t.Fatalf("upstream path = %q, want %q", upstreamRequest.path, "/api/v2/get/weapons")
	}
	if upstreamRequest.rawQuery != "map=AlBasrah&weapon=M109" {
		t.Fatalf("upstream raw query = %q, want %q", upstreamRequest.rawQuery, "map=AlBasrah&weapon=M109")
	}
	if upstreamRequest.apiKey != "secret" {
		t.Fatalf("upstream X-API-Key = %q, want %q", upstreamRequest.apiKey, "secret")
	}
	if recorder.Code != http.StatusAccepted {
		t.Fatalf("response status = %d, want %d", recorder.Code, http.StatusAccepted)
	}
	if recorder.Header().Get("Content-Type") != "application/json" {
		t.Fatalf("response content-type = %q, want %q", recorder.Header().Get("Content-Type"), "application/json")
	}
	if recorder.Body.String() != `{"proxied":true}` {
		t.Fatalf("response body = %q", recorder.Body.String())
	}
}
