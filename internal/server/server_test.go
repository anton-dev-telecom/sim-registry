package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

// testAssets returns an in-memory filesystem with minimal OpenAPI and UI files.
func testAssets() fstest.MapFS {
	return fstest.MapFS{
		"docs/openapi.yaml":  {Data: []byte("openapi: 3.0.0\n")},
		"ui/dist/index.html": {Data: []byte("<html>ok</html>")},
	}
}

// TestOpenAPI verifies /openapi.yaml status, content type, and body.
func TestOpenAPI(t *testing.T) {
	rec := httptest.NewRecorder()
	Handler(testAssets()).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/openapi.yaml", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/yaml" {
		t.Fatalf("Content-Type = %q", ct)
	}
	if !strings.Contains(rec.Body.String(), "openapi:") {
		t.Fatalf("body = %q", rec.Body.String())
	}
}

// TestStaticFilesAndHeaders checks index serving, security headers, and 404
// for non-root paths with a trailing slash.
func TestStaticFilesAndHeaders(t *testing.T) {
	rec := httptest.NewRecorder()
	Handler(testAssets()).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("index status = %d", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "html") {
		t.Fatalf("index body = %q", rec.Body.String())
	}
	for header, want := range map[string]string{
		"Cache-Control":          "no-store",
		"X-Frame-Options":        "DENY",
		"X-Content-Type-Options": "nosniff",
		"Referrer-Policy":        "same-origin",
	} {
		if got := rec.Header().Get(header); got != want {
			t.Errorf("%s = %q, want %q", header, got, want)
		}
	}
	if rec.Header().Get("Content-Security-Policy") == "" {
		t.Error("missing Content-Security-Policy")
	}

	rec = httptest.NewRecorder()
	Handler(testAssets()).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/missing/", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("trailing slash status = %d", rec.Code)
	}
}

// TestMutationRequiresRegistryHeaderAndOrigin checks 403 when X-Registry is
// missing or Origin does not match the request origin.
func TestMutationRequiresRegistryHeaderAndOrigin(t *testing.T) {
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/cards", nil)
	Handler(testAssets()).ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("missing X-Registry status = %d", rec.Code)
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/cards", nil)
	req.Host = "registry.example"
	req.Header.Set("X-Registry", "3")
	req.Header.Set("Origin", "https://evil.example")
	Handler(testAssets()).ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("wrong Origin status = %d", rec.Code)
	}
}

// TestMetricsForbidden checks /metrics bearer token enforcement.
func TestMetricsForbidden(t *testing.T) {
	t.Setenv("METRICS_TOKEN", "")
	rec := httptest.NewRecorder()
	Handler(testAssets()).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("metrics without token status = %d", rec.Code)
	}

	t.Setenv("METRICS_TOKEN", "secret")
	rec = httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/metrics", nil)
	req.Header.Set("Authorization", "Bearer wrong")
	Handler(testAssets()).ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("metrics with wrong token status = %d", rec.Code)
	}
}
