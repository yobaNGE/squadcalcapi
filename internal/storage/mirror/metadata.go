package mirror

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

type Metadata struct {
	Path         string    `json:"path"`
	ContentType  string    `json:"content_type"`
	ETag         string    `json:"etag"`
	Size         int64     `json:"size"`
	LastModified time.Time `json:"last_modified"`
}

type metadataFile struct {
	ContentType      string `json:"content_type"`
	ETag             string `json:"etag"`
	Size             int64  `json:"size"`
	LastModifiedUnix int64  `json:"last_modified_unix"`
}

func BuildMetadata(resource Resource, path string, data []byte, modTime time.Time) Metadata {
	sum := sha256.Sum256(data)
	return Metadata{
		Path:         path,
		ContentType:  resource.ContentType,
		ETag:         `"` + hex.EncodeToString(sum[:]) + `"`,
		Size:         int64(len(data)),
		LastModified: modTime.UTC().Truncate(time.Second),
	}
}

func metadataPath(path string) string {
	return path + ".meta.json"
}

func writeMetadata(path string, metadata Metadata) error {
	payload := metadataFile{
		ContentType:      metadata.ContentType,
		ETag:             metadata.ETag,
		Size:             metadata.Size,
		LastModifiedUnix: metadata.LastModified.UTC().Unix(),
	}

	data, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("marshal metadata: %w", err)
	}

	if err := writeAtomically(metadataPath(path), data, 0o644); err != nil {
		return fmt.Errorf("write metadata: %w", err)
	}

	return nil
}

func readMetadata(path string, fallbackContentType string, stat os.FileInfo) (Metadata, error) {
	data, err := os.ReadFile(metadataPath(path))
	if err != nil {
		return Metadata{}, err
	}

	var payload metadataFile
	if err := json.Unmarshal(data, &payload); err != nil {
		return Metadata{}, fmt.Errorf("decode metadata: %w", err)
	}

	if payload.ETag == "" {
		return Metadata{}, fmt.Errorf("metadata etag is empty")
	}
	if payload.Size != stat.Size() {
		return Metadata{}, fmt.Errorf("metadata size mismatch")
	}

	lastModified := time.Unix(payload.LastModifiedUnix, 0).UTC().Truncate(time.Second)
	currentModTime := stat.ModTime().UTC().Truncate(time.Second)
	if !lastModified.Equal(currentModTime) {
		return Metadata{}, fmt.Errorf("metadata mtime mismatch")
	}

	contentType := payload.ContentType
	if contentType == "" {
		contentType = fallbackContentType
	}

	return Metadata{
		Path:         filepath.Clean(path),
		ContentType:  contentType,
		ETag:         payload.ETag,
		Size:         payload.Size,
		LastModified: lastModified,
	}, nil
}
