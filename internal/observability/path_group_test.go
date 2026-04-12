package observability

import "testing"

func TestPathGroup(t *testing.T) {
	testCases := []struct {
		name     string
		method   string
		path     string
		expected string
	}{
		{name: "internal metrics", method: "GET", path: "/metrics", expected: "internal"},
		{name: "session websocket", method: "GET", path: "/api/v2/", expected: "session_ws"},
		{name: "health", method: "GET", path: "/api/v2/health", expected: "health"},
		{name: "servers", method: "GET", path: "/api/v2/get/servers", expected: "servers"},
		{name: "weapons", method: "GET", path: "/api/v2/get/weapons", expected: "weapons"},
		{name: "layers", method: "GET", path: "/api/v2/get/layers", expected: "layers"},
		{name: "layer", method: "GET", path: "/api/v2/get/layer", expected: "layer"},
		{name: "static asset", method: "GET", path: "/api/v2/img/maps/albasrah/basemap.webp", expected: "asset_static"},
		{name: "hd tile", method: "GET", path: "/api/v2/img/maps/albasrah/basemap_hq/1_2_3.webp", expected: "asset_hd_tile"},
		{name: "heightmap", method: "GET", path: "/api/v2/img/maps/albasrah/heightmap.json", expected: "asset_heightmap"},
		{name: "post targets", method: "POST", path: "/api/v2/post/targets", expected: "post_targets"},
		{name: "post weapons", method: "POST", path: "/api/v2/post/weapons", expected: "post_weapons"},
		{name: "unsupported", method: "GET", path: "/api/v2/get/unknown", expected: "unsupported"},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			if got := PathGroup(tc.method, tc.path, "/api/v2"); got != tc.expected {
				t.Fatalf("got %q, want %q", got, tc.expected)
			}
		})
	}
}
