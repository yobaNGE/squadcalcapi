package mirror

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestStoreDescribeBuildsAndPersistsMetadata(t *testing.T) {
	root := t.TempDir()
	store := New(root)
	resource := Resource{
		RelativePath: filepath.Join("api", "v2", "img", "maps", "albasrah"),
		FileName:     "basemap.webp",
		ContentType:  "image/webp",
	}

	if _, err := store.Write(context.Background(), resource, []byte("webp-bytes")); err != nil {
		t.Fatalf("write resource: %v", err)
	}

	metadata, err := store.Describe(context.Background(), resource)
	if err != nil {
		t.Fatalf("describe resource: %v", err)
	}

	if metadata.ETag == "" {
		t.Fatalf("expected etag to be populated")
	}
	if metadata.ContentType != "image/webp" {
		t.Fatalf("got content-type %q", metadata.ContentType)
	}
	if metadata.Size != int64(len("webp-bytes")) {
		t.Fatalf("got size %d", metadata.Size)
	}

	sidecarPath := filepath.Join(root, resource.RelativePath, resource.FileName) + ".meta.json"
	if _, err := os.Stat(sidecarPath); err != nil {
		t.Fatalf("expected sidecar metadata to exist: %v", err)
	}
}

func TestStoreDescribeRebuildsMissingMetadata(t *testing.T) {
	root := t.TempDir()
	store := New(root)
	resource := Resource{
		RelativePath: filepath.Join("api", "v2", "img", "maps", "albasrah"),
		FileName:     "heightmap.json",
		ContentType:  "application/json; charset=utf-8",
	}

	if _, err := store.Write(context.Background(), resource, []byte(`{"heightmap":true}`)); err != nil {
		t.Fatalf("write resource: %v", err)
	}

	dataPath := filepath.Join(root, resource.RelativePath, resource.FileName)
	sidecarPath := dataPath + ".meta.json"
	if err := os.Remove(sidecarPath); err != nil {
		t.Fatalf("remove sidecar metadata: %v", err)
	}

	metadata, err := store.Describe(context.Background(), resource)
	if err != nil {
		t.Fatalf("describe resource: %v", err)
	}

	if metadata.ETag == "" {
		t.Fatalf("expected rebuilt etag")
	}
	if _, err := os.Stat(sidecarPath); err != nil {
		t.Fatalf("expected sidecar metadata to be recreated: %v", err)
	}
}
