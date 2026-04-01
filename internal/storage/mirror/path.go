package mirror

import (
	"fmt"
	"net/http"
	"net/url"
	"path/filepath"
	"sort"
	"strings"
)

type Resource struct {
	RelativePath string
	FileName     string
	ContentType  string
}

func FromRequest(r *http.Request) (Resource, error) {
	if r == nil || r.URL == nil {
		return Resource{}, fmt.Errorf("request url is nil")
	}
	return FromURLPath(r.URL.Path, r.URL.Query())
}

func FromURLPath(path string, query url.Values) (Resource, error) {
	cleanPath := strings.Trim(path, "/")
	if cleanPath == "" {
		return Resource{}, fmt.Errorf("path must not be empty")
	}

	segments := strings.Split(cleanPath, "/")
	fileName := "index.json"
	isAssetPath := hasAssetSegment(segments)

	if isAssetPath {
		fileName = filepath.Base(cleanPath)
		segments = segments[:len(segments)-1]
	} else if len(query) > 0 {
		keys := make([]string, 0, len(query))
		for key := range query {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			values := query[key]
			if len(values) == 0 {
				continue
			}
			segments = append(segments, sanitizeSegment(key+"="+values[0]))
		}
	}

	for idx := range segments {
		segments[idx] = sanitizeSegment(segments[idx])
	}

	resource := Resource{
		RelativePath: filepath.Join(segments...),
		FileName:     fileName,
	}

	if isAssetPath {
		resource.ContentType = detectContentType(fileName)
	} else {
		resource.ContentType = "application/json; charset=utf-8"
	}

	return resource, nil
}

func hasAssetSegment(segments []string) bool {
	for idx := 0; idx < len(segments)-1; idx++ {
		if segments[idx] == "img" {
			return true
		}
	}
	return false
}

func sanitizeSegment(value string) string {
	replacer := strings.NewReplacer(
		"..", "__",
		"/", "_",
		"\\", "_",
		":", "_",
		"*", "_",
		"?", "_",
		"\"", "_",
		"<", "_",
		">", "_",
		"|", "_",
	)
	return replacer.Replace(strings.TrimSpace(value))
}

func detectContentType(name string) string {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".json":
		return "application/json; charset=utf-8"
	case ".webp":
		return "image/webp"
	case ".png":
		return "image/png"
	case ".jpg", ".jpeg":
		return "image/jpeg"
	default:
		return "application/octet-stream"
	}
}
