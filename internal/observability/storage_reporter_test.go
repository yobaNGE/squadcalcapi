package observability

import (
	"context"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"

	"squadcalcapi/internal/storage/manifest"
)

func TestStorageReporterScanOnce(t *testing.T) {
	root := t.TempDir()
	manifestPath := filepath.Join(root, ".manifest.json")

	payloadDir := filepath.Join(root, "api", "v2", "img", "maps", "albasrah")
	if err := os.MkdirAll(payloadDir, 0o755); err != nil {
		t.Fatalf("mkdir payload dir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(payloadDir, "basemap.webp"), []byte("asset"), 0o644); err != nil {
		t.Fatalf("write payload file: %v", err)
	}
	if err := os.WriteFile(filepath.Join(payloadDir, "basemap.webp.meta.json"), []byte(`{"etag":"x","size":5,"last_modified_unix":1}`), 0o644); err != nil {
		t.Fatalf("write metadata file: %v", err)
	}

	store := manifest.New(manifestPath)
	if err := store.Upsert(context.Background(), manifest.Entry{
		ResourceKey:   "/api/v2/get/layers?map=AlBasrah",
		ResourceType:  "layers",
		LastAttemptAt: time.Now().UTC(),
		LastSuccessAt: time.Now().UTC(),
		LastStatus:    "ok",
		Size:          42,
	}); err != nil {
		t.Fatalf("upsert manifest: %v", err)
	}

	metrics := NewMetrics()
	reporter := NewStorageReporter(root, manifestPath, store, time.Minute, slog.New(slog.NewTextHandler(io.Discard, nil)), metrics)
	reporter.scanOnce(context.Background())

	if got := readGaugeValue(t, metrics.PVCRootAccessible); got != 1 {
		t.Fatalf("expected pvc root accessible gauge to be 1, got %v", got)
	}
	if got := readGaugeValue(t, metrics.PVCRootFilesTotal); got != 1 {
		t.Fatalf("expected payload files total to be 1, got %v", got)
	}
	if got := readGaugeValue(t, metrics.PVCRootMetadataFiles); got < 1 {
		t.Fatalf("expected metadata files total to be >= 1, got %v", got)
	}
	if got := readGaugeValue(t, metrics.ManifestEntriesTotal); got != 1 {
		t.Fatalf("expected manifest entries total to be 1, got %v", got)
	}
}
