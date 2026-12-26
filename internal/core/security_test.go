package core

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestLoopbackOnlyMiddleware(t *testing.T) {
	okHandler := LoopbackOnlyMiddleware(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	// 1. Valid loopback GET
	req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:19097/api/modules", nil)
	req.RemoteAddr = "127.0.0.1:54321"
	rec := httptest.NewRecorder()
	okHandler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for loopback GET, got %d", rec.Code)
	}
	if rec.Header().Get("X-Frame-Options") != "DENY" {
		t.Fatalf("expected X-Frame-Options: DENY")
	}

	// 2. Non-loopback RemoteAddr blocked
	req = httptest.NewRequest(http.MethodGet, "http://127.0.0.1:19097/api/modules", nil)
	req.RemoteAddr = "192.168.1.50:54321"
	rec = httptest.NewRecorder()
	okHandler.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for non-loopback peer, got %d", rec.Code)
	}

	// 3. DNS rebinding Host header blocked
	req = httptest.NewRequest(http.MethodGet, "http://evil.example.com:19097/api/modules", nil)
	req.RemoteAddr = "127.0.0.1:54321"
	rec = httptest.NewRecorder()
	okHandler.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for non-loopback Host, got %d", rec.Code)
	}

	// 4. Cross-origin POST blocked
	req = httptest.NewRequest(http.MethodPost, "http://127.0.0.1:19097/api/settings", nil)
	req.RemoteAddr = "127.0.0.1:54321"
	req.Header.Set("Origin", "https://evil.example.com")
	rec = httptest.NewRecorder()
	okHandler.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for cross-origin POST, got %d", rec.Code)
	}

	// 5. Same-origin loopback POST allowed
	req = httptest.NewRequest(http.MethodPost, "http://127.0.0.1:19097/api/settings", nil)
	req.RemoteAddr = "127.0.0.1:54321"
	req.Header.Set("Origin", "http://127.0.0.1:19097")
	req.Header.Set("Sec-Fetch-Site", "same-origin")
	rec = httptest.NewRecorder()
	okHandler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for same-origin POST, got %d", rec.Code)
	}
}

func TestIsLoopbackHost(t *testing.T) {
	for _, valid := range []string{"127.0.0.1", "localhost", "::1", "[::1]", "127.0.0.2"} {
		if !IsLoopbackHost(valid) {
			t.Errorf("expected %q to be loopback", valid)
		}
	}
	for _, bad := range []string{"", "0.0.0.0", "::", "192.168.1.1", "example.com"} {
		if IsLoopbackHost(bad) {
			t.Errorf("expected %q NOT to be loopback", bad)
		}
	}
}
