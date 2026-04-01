package mirror

import (
	"net/url"
	"path/filepath"
	"testing"
)

func TestFromURLPathJSON(t *testing.T) {
	resource, err := FromURLPath("/api/v2/get/layers", url.Values{"map": []string{"AlBasrah"}})
	if err != nil {
		t.Fatalf("FromURLPath returned error: %v", err)
	}

	expectedPath := filepath.Join("api", "v2", "get", "layers", "map=AlBasrah")
	if resource.RelativePath != expectedPath {
		t.Fatalf("got %q, want %q", resource.RelativePath, expectedPath)
	}
	if resource.FileName != "index.json" {
		t.Fatalf("got file %q, want index.json", resource.FileName)
	}
}

func TestFromURLPathAsset(t *testing.T) {
	resource, err := FromURLPath("/api/v2/img/maps/albasrah/basemap.webp", nil)
	if err != nil {
		t.Fatalf("FromURLPath returned error: %v", err)
	}

	expectedPath := filepath.Join("api", "v2", "img", "maps", "albasrah")
	if resource.RelativePath != expectedPath {
		t.Fatalf("got %q, want %q", resource.RelativePath, expectedPath)
	}
	if resource.FileName != "basemap.webp" {
		t.Fatalf("got file %q, want basemap.webp", resource.FileName)
	}
	if resource.ContentType != "image/webp" {
		t.Fatalf("got content-type %q", resource.ContentType)
	}
}

func TestFromURLPathAssetJSON(t *testing.T) {
	resource, err := FromURLPath("/api/v2/img/maps/albasrah/heightmap.json", nil)
	if err != nil {
		t.Fatalf("FromURLPath returned error: %v", err)
	}

	expectedPath := filepath.Join("api", "v2", "img", "maps", "albasrah")
	if resource.RelativePath != expectedPath {
		t.Fatalf("got %q, want %q", resource.RelativePath, expectedPath)
	}
	if resource.FileName != "heightmap.json" {
		t.Fatalf("got file %q, want heightmap.json", resource.FileName)
	}
	if resource.ContentType != "application/json; charset=utf-8" {
		t.Fatalf("got content-type %q", resource.ContentType)
	}
}

func TestFromURLPathHDTile(t *testing.T) {
	resource, err := FromURLPath("/api/v2/img/maps/albasrah/basemap_hq/5_31_31.webp", nil)
	if err != nil {
		t.Fatalf("FromURLPath returned error: %v", err)
	}

	expectedPath := filepath.Join("api", "v2", "img", "maps", "albasrah", "basemap_hq")
	if resource.RelativePath != expectedPath {
		t.Fatalf("got %q, want %q", resource.RelativePath, expectedPath)
	}
	if resource.FileName != "5_31_31.webp" {
		t.Fatalf("got file %q, want 5_31_31.webp", resource.FileName)
	}
	if resource.ContentType != "image/webp" {
		t.Fatalf("got content-type %q", resource.ContentType)
	}
}
