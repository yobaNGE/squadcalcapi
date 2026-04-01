package api

import (
	"net/http"
	"testing"
)

func TestIsWebSocketUpgrade(t *testing.T) {
	t.Run("upgrade request", func(t *testing.T) {
		req, err := http.NewRequest(http.MethodGet, "/api/v2/", nil)
		if err != nil {
			t.Fatalf("new request: %v", err)
		}
		req.Header.Set("Connection", "keep-alive, Upgrade")
		req.Header.Set("Upgrade", "websocket")

		if !isWebSocketUpgrade(req) {
			t.Fatal("expected websocket upgrade request to be detected")
		}
	})

	t.Run("plain request", func(t *testing.T) {
		req, err := http.NewRequest(http.MethodGet, "/api/v2/", nil)
		if err != nil {
			t.Fatalf("new request: %v", err)
		}

		if isWebSocketUpgrade(req) {
			t.Fatal("expected plain request to not be detected as websocket upgrade")
		}
	})
}
