package api

import (
	"net/http"
	"net/url"
	"testing"
)

func TestClassifyRequest(t *testing.T) {
	testCases := []struct {
		name     string
		method   string
		target   string
		expected RouteClass
	}{
		{name: "healthz", method: http.MethodGet, target: "/healthz", expected: RouteClassInternalHealth},
		{name: "session websocket root", method: http.MethodGet, target: "/api/v2/", expected: RouteClassProxyWebSocket},
		{name: "proxy health", method: http.MethodGet, target: "/api/v2/health", expected: RouteClassProxyGet},
		{name: "proxy servers", method: http.MethodGet, target: "/api/v2/get/servers", expected: RouteClassProxyGet},
		{name: "proxy weapons", method: http.MethodGet, target: "/api/v2/get/weapons?map=AlBasrah&weapon=M109", expected: RouteClassProxyGet},
		{name: "proxy post", method: http.MethodPost, target: "/api/v2/post/targets", expected: RouteClassProxyPost},
		{name: "layers", method: http.MethodGet, target: "/api/v2/get/layers?map=AlBasrah", expected: RouteClassLayersGet},
		{name: "mirror layer", method: http.MethodGet, target: "/api/v2/get/layer?name=AlBasrah_RAAS_v1", expected: RouteClassMirrorGet},
		{name: "static map", method: http.MethodGet, target: "/api/v2/img/maps/albasrah/basemap.webp", expected: RouteClassMirrorGet},
		{name: "unsupported get", method: http.MethodGet, target: "/api/v2/get/unknown", expected: RouteClassUnsupported},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			requestURL, err := url.Parse(tc.target)
			if err != nil {
				t.Fatalf("parse target: %v", err)
			}
			request := &http.Request{Method: tc.method, URL: requestURL}
			got := ClassifyRequest(request)
			if got != tc.expected {
				t.Fatalf("got %q, want %q", got, tc.expected)
			}
		})
	}
}
