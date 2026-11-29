package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type fakeDB struct{ err error }

func (f fakeDB) Ping(context.Context) error { return f.err }

func newTestHandler(t *testing.T, db Pinger, webDir string) http.Handler {
	t.Helper()
	return New(Options{DB: db, WebDir: webDir, Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
}

func get(h http.Handler, path string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	return rec
}

func TestHealthz(t *testing.T) {
	rec := get(newTestHandler(t, fakeDB{}, ""), "/healthz")
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d", rec.Code)
	}
	var body map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || body["status"] != "ok" {
		t.Fatalf("body %s, err %v", rec.Body, err)
	}

	rec = get(newTestHandler(t, fakeDB{err: errors.New("down")}, ""), "/healthz")
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status %d with a failing database", rec.Code)
	}
}

func TestUnknownAPIUsesErrorEnvelope(t *testing.T) {
	rec := get(newTestHandler(t, fakeDB{}, ""), "/api/nope")
	if rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), `"code":"NOT_FOUND"`) {
		t.Fatalf("got %d %s", rec.Code, rec.Body)
	}
}

func TestSPAFallsBackToIndex(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "index.html"), []byte("<p>app</p>"), 0o644)
	os.MkdirAll(filepath.Join(dir, "assets"), 0o755)
	os.WriteFile(filepath.Join(dir, "assets", "a.js"), []byte("js"), 0o644)
	h := newTestHandler(t, fakeDB{}, dir)

	if rec := get(h, "/rooms/123"); !strings.Contains(rec.Body.String(), "app") {
		t.Fatalf("client route did not get index.html: %s", rec.Body)
	}
	rec := get(h, "/assets/a.js")
	if rec.Body.String() != "js" || !strings.Contains(rec.Header().Get("Cache-Control"), "immutable") {
		t.Fatalf("asset served wrong: %q %q", rec.Body, rec.Header().Get("Cache-Control"))
	}
	if rec := get(h, "/api/nope"); rec.Code != http.StatusNotFound {
		t.Fatalf("API path fell through to the SPA: %d", rec.Code)
	}
}
