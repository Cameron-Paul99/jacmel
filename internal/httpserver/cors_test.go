package httpserver

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestProvidersAllowsFlutterWebOrigin(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/auth/providers", nil)
	req.Header.Set("Origin", "http://localhost:54321")
	req.Header.Set("Accept", "application/json")
	rec := httptest.NewRecorder()

	New(nil, nil, nil, nil, nil, nil, nil).ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "http://localhost:54321" {
		t.Fatalf("Access-Control-Allow-Origin = %q", got)
	}
}

func TestProvidersAllowsLoopbackOrigin(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/auth/providers", nil)
	req.Header.Set("Origin", "http://127.0.0.1:7357")
	rec := httptest.NewRecorder()

	New(nil, nil, nil, nil, nil, nil, nil).ServeHTTP(rec, req)

	if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "http://127.0.0.1:7357" {
		t.Fatalf("Access-Control-Allow-Origin = %q", got)
	}
}

func TestProvidersPreflight(t *testing.T) {
	req := httptest.NewRequest(http.MethodOptions, "/auth/providers", nil)
	req.Header.Set("Origin", "http://localhost:54321")
	req.Header.Set("Access-Control-Request-Method", "GET")
	req.Header.Set("Access-Control-Request-Headers", "accept")
	rec := httptest.NewRecorder()

	New(nil, nil, nil, nil, nil, nil, nil).ServeHTTP(rec, req)

	if rec.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusNoContent)
	}
	if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "http://localhost:54321" {
		t.Fatalf("Access-Control-Allow-Origin = %q", got)
	}
	if got := rec.Header().Get("Access-Control-Allow-Methods"); got != "GET, POST, PUT, DELETE, OPTIONS" {
		t.Fatalf("Access-Control-Allow-Methods = %q", got)
	}
	if got := rec.Header().Get("Access-Control-Allow-Headers"); got == "" {
		t.Fatal("missing Access-Control-Allow-Headers")
	}
}

func TestLoginPreflight(t *testing.T) {
	req := httptest.NewRequest(http.MethodOptions, "/auth/google/login", nil)
	req.Header.Set("Origin", "http://localhost:54321")
	req.Header.Set("Access-Control-Request-Method", "GET")
	rec := httptest.NewRecorder()

	New(nil, nil, nil, nil, nil, nil, nil).ServeHTTP(rec, req)

	if rec.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusNoContent)
	}
}

func TestDisallowedOriginOmitsCORSHeader(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/auth/providers", nil)
	req.Header.Set("Origin", "https://evil.example")
	rec := httptest.NewRecorder()

	New(nil, nil, nil, nil, nil, nil, nil).ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "" {
		t.Fatalf("Access-Control-Allow-Origin = %q, want empty", got)
	}
}

func TestConfiguredOriginIsAllowed(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/auth/providers", nil)
	req.Header.Set("Origin", "https://app.example.com")
	rec := httptest.NewRecorder()

	New(nil, nil, []string{"https://app.example.com"}, nil, nil, nil, nil).ServeHTTP(rec, req)

	if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "https://app.example.com" {
		t.Fatalf("Access-Control-Allow-Origin = %q", got)
	}
}

func TestDisallowedPreflightIsRejected(t *testing.T) {
	req := httptest.NewRequest(http.MethodOptions, "/auth/providers", nil)
	req.Header.Set("Origin", "https://evil.example")
	req.Header.Set("Access-Control-Request-Method", "GET")
	rec := httptest.NewRecorder()

	New(nil, nil, nil, nil, nil, nil, nil).ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusForbidden)
	}
	if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "" {
		t.Fatalf("Access-Control-Allow-Origin = %q, want empty", got)
	}
}
