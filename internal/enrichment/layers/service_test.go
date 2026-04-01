package layers

import (
	"os"
	"path/filepath"
	"testing"
)

func TestEnrich(t *testing.T) {
	tempDir := t.TempDir()
	overridePath := filepath.Join(tempDir, "AlBasrah.json")
	overrideData := []byte(`[{"rawName":"SD_AlBasrah_Invasion_v1","shortName":"SD Invasion v1"}]`)
	if err := os.WriteFile(overridePath, overrideData, 0o644); err != nil {
		t.Fatalf("write override file: %v", err)
	}

	service := New(tempDir)
	base := []byte(`[{"rawName":"AlBasrah_RAAS_v1","shortName":"RAAS v1"}]`)

	enriched, err := service.Enrich("AlBasrah", base)
	if err != nil {
		t.Fatalf("Enrich returned error: %v", err)
	}

	expected := `[{"rawName":"AlBasrah_RAAS_v1","shortName":"RAAS v1"},{"rawName":"SD_AlBasrah_Invasion_v1","shortName":"SD Invasion v1"}]`
	if string(enriched) != expected {
		t.Fatalf("got %s, want %s", string(enriched), expected)
	}
}
