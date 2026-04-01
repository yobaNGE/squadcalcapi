package api

import (
	"net/http"
	"strings"
)

type RouteClass string

const (
	RouteClassInternalHealth RouteClass = "internal_health"
	RouteClassProxyPost      RouteClass = "proxy_post"
	RouteClassProxyGet       RouteClass = "proxy_get"
	RouteClassProxyWebSocket RouteClass = "proxy_websocket"
	RouteClassMirrorGet      RouteClass = "mirror_get"
	RouteClassLayersGet      RouteClass = "layers_get"
	RouteClassUnsupported    RouteClass = "unsupported"
)

func ClassifyRequest(r *http.Request) RouteClass {
	return ClassifyPath(r.Method, r.URL.Path, "/api/v2")
}

func ClassifyPath(method string, requestPath string, apiPrefix string) RouteClass {
	method = strings.ToUpper(method)
	path := cleanPath(requestPath)
	apiPrefix = cleanPath(apiPrefix)

	switch path {
	case "/healthz", "/livez", "/readyz", "/metrics":
		return RouteClassInternalHealth
	}

	if !strings.HasPrefix(path, apiPrefix+"/") && path != apiPrefix {
		return RouteClassUnsupported
	}

	path = strings.TrimPrefix(path, apiPrefix)
	if path == "" {
		path = "/"
	}

	if method == http.MethodPost && strings.HasPrefix(path, "/post/") {
		return RouteClassProxyPost
	}

	if method != http.MethodGet {
		return RouteClassUnsupported
	}

	switch {
	case path == "/":
		return RouteClassProxyWebSocket
	case path == "/health":
		return RouteClassProxyGet
	case path == "/get/servers":
		return RouteClassProxyGet
	case path == "/get/layers":
		return RouteClassLayersGet
	case path == "/get/layer":
		return RouteClassMirrorGet
	case path == "/get/weapons":
		return RouteClassUnsupported
	case strings.HasPrefix(path, "/img/maps/"):
		return RouteClassMirrorGet
	default:
		return RouteClassUnsupported
	}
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
