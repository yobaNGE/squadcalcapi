package api

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"squadcalcapi/internal/config"
	"squadcalcapi/internal/storage/mirror"
)

func isBrowserCacheableResource(resource mirror.Resource) bool {
	normalized := strings.ToLower(strings.ReplaceAll(resource.RelativePath, "\\", "/"))
	return strings.Contains(normalized, "/img/") || strings.HasPrefix(normalized, "img/")
}

func applyBrowserCacheHeaders(header http.Header, cfg config.HTTPConfig, metadata mirror.Metadata) {
	header.Set("Cache-Control", browserCacheControl(cfg))
	header.Set("ETag", metadata.ETag)
	header.Set("Last-Modified", metadata.LastModified.UTC().Format(http.TimeFormat))
	addVaryHeader(header, "Origin")
}

func browserCacheControl(cfg config.HTTPConfig) string {
	directives := []string{
		"public",
		"max-age=" + strconv.FormatInt(int64(cfg.AssetCacheMaxAge/time.Second), 10),
	}
	if cfg.AssetCacheStaleWhileRevalidate > 0 {
		directives = append(directives, "stale-while-revalidate="+strconv.FormatInt(int64(cfg.AssetCacheStaleWhileRevalidate/time.Second), 10))
	}
	return strings.Join(directives, ", ")
}

func requestNotModified(r *http.Request, metadata mirror.Metadata) bool {
	if match := strings.TrimSpace(r.Header.Get("If-None-Match")); match != "" {
		return etagMatches(match, metadata.ETag)
	}

	if modifiedSince := strings.TrimSpace(r.Header.Get("If-Modified-Since")); modifiedSince != "" {
		parsed, err := http.ParseTime(modifiedSince)
		if err == nil {
			return !metadata.LastModified.After(parsed.UTC())
		}
	}

	return false
}

func etagMatches(raw string, etag string) bool {
	if raw == "*" {
		return true
	}

	for _, candidate := range strings.Split(raw, ",") {
		candidate = strings.TrimSpace(candidate)
		if candidate == "" {
			continue
		}
		candidate = strings.TrimPrefix(candidate, "W/")
		if candidate == etag {
			return true
		}
	}

	return false
}
