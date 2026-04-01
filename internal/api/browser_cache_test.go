package api

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"squadcalcapi/internal/config"
	"squadcalcapi/internal/storage/mirror"
)

func TestApplyBrowserCacheHeaders(t *testing.T) {
	headers := make(http.Header)
	cfg := config.HTTPConfig{
		AssetCacheMaxAge:               24 * time.Hour,
		AssetCacheStaleWhileRevalidate: 7 * 24 * time.Hour,
	}
	metadata := mirror.Metadata{
		ETag:         `"abc123"`,
		LastModified: time.Date(2026, time.April, 1, 0, 0, 0, 0, time.UTC),
	}

	applyBrowserCacheHeaders(headers, cfg, metadata)

	if got := headers.Get("Cache-Control"); got != "public, max-age=86400, stale-while-revalidate=604800" {
		t.Fatalf("unexpected cache-control %q", got)
	}
	if got := headers.Get("ETag"); got != `"abc123"` {
		t.Fatalf("unexpected etag %q", got)
	}
	if got := headers.Get("Last-Modified"); got == "" {
		t.Fatalf("expected last-modified header")
	}
	if got := headers.Get("Vary"); got == "" {
		t.Fatalf("expected vary header")
	}
}

func TestWriteNotModifiedIfPossible(t *testing.T) {
	root := t.TempDir()
	store := mirror.New(root)
	resource := mirror.Resource{
		RelativePath: filepath.Join("api", "v2", "img", "maps", "albasrah"),
		FileName:     "basemap.webp",
		ContentType:  "image/webp",
	}

	if _, err := store.Write(context.Background(), resource, []byte("asset-payload")); err != nil {
		t.Fatalf("write resource: %v", err)
	}

	metadata, err := store.Describe(context.Background(), resource)
	if err != nil {
		t.Fatalf("describe resource: %v", err)
	}

	server := &Server{
		cfg: config.HTTPConfig{
			AssetCacheMaxAge:               24 * time.Hour,
			AssetCacheStaleWhileRevalidate: 7 * 24 * time.Hour,
		},
		logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
		mirror: store,
	}

	request := httptest.NewRequest(http.MethodGet, "/api/v2/img/maps/albasrah/basemap.webp", nil)
	request.Header.Set("If-None-Match", metadata.ETag)
	recorder := httptest.NewRecorder()

	if !server.writeNotModifiedIfPossible(recorder, request, resource, "asset_static") {
		t.Fatalf("expected conditional response to be served")
	}
	if recorder.Code != http.StatusNotModified {
		t.Fatalf("got status %d", recorder.Code)
	}
	if got := recorder.Header().Get("ETag"); got != metadata.ETag {
		t.Fatalf("unexpected etag %q", got)
	}
}

func TestRequestNotModifiedWithWeakETag(t *testing.T) {
	request := httptest.NewRequest(http.MethodGet, "/api/v2/img/maps/albasrah/basemap.webp", nil)
	request.Header.Set("If-None-Match", `W/"etag-1", "etag-2"`)

	if !requestNotModified(request, mirror.Metadata{ETag: `"etag-1"`}) {
		t.Fatalf("expected weak etag match")
	}
}

func TestIsBrowserCacheableResource(t *testing.T) {
	if !isBrowserCacheableResource(mirror.Resource{RelativePath: filepath.Join("api", "v2", "img", "maps", "albasrah")}) {
		t.Fatalf("expected image path to be browser-cacheable")
	}
	if isBrowserCacheableResource(mirror.Resource{RelativePath: filepath.Join("api", "v2", "get", "layers", "map=AlBasrah")}) {
		t.Fatalf("did not expect JSON endpoint path to be browser-cacheable")
	}
}
