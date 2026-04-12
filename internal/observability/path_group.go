package observability

import (
	"net/http"
	"strings"
)

func PathGroup(method string, requestPath string, apiPrefix string) string {
	path := cleanPath(requestPath)
	apiPrefix = cleanPath(strings.TrimRight(apiPrefix, "/"))

	switch path {
	case "/healthz", "/livez", "/readyz", "/metrics":
		return "internal"
	}

	if !strings.HasPrefix(path, apiPrefix+"/") && path != apiPrefix {
		return "unsupported"
	}

	path = strings.TrimPrefix(path, apiPrefix)
	if path == "" {
		path = "/"
	}

	if strings.EqualFold(method, http.MethodGet) && path == "/" {
		return "session_ws"
	}

	if strings.HasPrefix(path, "/img/maps/") {
		switch {
		case strings.HasSuffix(path, "/heightmap.json"):
			return "asset_heightmap"
		case strings.Contains(path, "_hq/"):
			return "asset_hd_tile"
		default:
			return "asset_static"
		}
	}

	switch path {
	case "/health":
		return "health"
	case "/get/servers":
		return "servers"
	case "/get/weapons":
		return "weapons"
	case "/get/layers":
		return "layers"
	case "/get/layer":
		return "layer"
	}

	if strings.HasPrefix(path, "/post/") {
		switch strings.TrimPrefix(path, "/post/") {
		case "targets":
			return "post_targets"
		case "weapons":
			return "post_weapons"
		case "fobs":
			return "post_fobs"
		default:
			return "post_other"
		}
	}

	if strings.EqualFold(method, http.MethodOptions) {
		return "preflight"
	}

	return "unsupported"
}

func cleanPath(value string) string {
	if value == "" {
		return "/"
	}
	if !strings.HasPrefix(value, "/") {
		return "/" + value
	}
	return value
}
