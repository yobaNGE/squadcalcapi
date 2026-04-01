package api

import (
	"bytes"
	"compress/gzip"
	"net/http"
	"testing"

	"squadcalcapi/internal/storage/mirror"
)

func TestNormalizeUpstreamPayloadDecompressesGzipJSON(t *testing.T) {
	var compressed bytes.Buffer
	writer := gzip.NewWriter(&compressed)
	if _, err := writer.Write([]byte(`{"status":"ok"}`)); err != nil {
		t.Fatalf("write gzip payload: %v", err)
	}
	if err := writer.Close(); err != nil {
		t.Fatalf("close gzip payload: %v", err)
	}

	resource := mirror.Resource{
		FileName:    "index.json",
		ContentType: "application/json; charset=utf-8",
	}

	headers := make(http.Header)
	headers.Set("Content-Encoding", "gzip")

	data, err := normalizeUpstreamPayload(resource, headers, compressed.Bytes())
	if err != nil {
		t.Fatalf("normalize payload: %v", err)
	}

	if got := string(data); got != `{"status":"ok"}` {
		t.Fatalf("got %q", got)
	}
}

func TestIsLikelyCompressedJSON(t *testing.T) {
	resource := mirror.Resource{FileName: "heightmap.json"}
	data := []byte{0x1f, 0x8b, 0x08, 0x00}

	if !isLikelyCompressedJSON(resource, data) {
		t.Fatalf("expected gzip-like json payload to be detected")
	}
}
