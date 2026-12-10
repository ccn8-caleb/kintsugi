package demo

import "testing"

func TestKey(t *testing.T) {
	for in, want := range map[string]string{
		"/api/v1/me":  "/api/v1/me",
		"/api/v1/me?": "/api/v1/me",
		// Sorted, whatever order the page used; '+' in a query means a space.
		"/api/v1/pipelines/run?repository=example-shop%2Fapi&key=ci:github:42":      "/api/v1/pipelines/run?key=ci%3Agithub%3A42&repository=example-shop%2Fapi",
		"/api/v1/audit/log?limit=50&env=production&before=2026-12-01T10%3A00%3A00Z": "/api/v1/audit/log?before=2026-12-01T10%3A00%3A00Z&env=production&limit=50",
		"/x?b=2&a=1&a=0": "/x?a=0&a=1&b=2",
		"/x?q=a+b~*'()!": "/x?q=a%20b~*'()!",
		"/x?q=%C3%A9%2B": "/x?q=%C3%A9%2B",
	} {
		got, err := Key(in)
		if err != nil || got != want {
			t.Errorf("Key(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
}
