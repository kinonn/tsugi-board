package web_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"tsugi-board/internal/httpapi"
)

// TestWebAssetsServed verifies that the embedded web shell and its static
// assets are served through the real HTTP handler, and that the shell exposes
// the mount points the vanilla-JS app hydrates.
func TestWebAssetsServed(t *testing.T) {
	api := httpapi.New(nil, nil, httpapi.Config{DataDir: t.TempDir()})
	srv := httptest.NewServer(api)
	defer srv.Close()

	get := func(path string) (int, string, string) {
		t.Helper()
		res, err := http.Get(srv.URL + path)
		if err != nil {
			t.Fatalf("GET %s: %v", path, err)
		}
		defer res.Body.Close()
		body, err := io.ReadAll(res.Body)
		if err != nil {
			t.Fatalf("read %s: %v", path, err)
		}
		return res.StatusCode, res.Header.Get("Content-Type"), string(body)
	}

	status, ct, html := get("/")
	if status != http.StatusOK {
		t.Fatalf("GET / = %d, want 200", status)
	}
	if !strings.Contains(strings.ToLower(ct), "text/html") {
		t.Errorf("GET / content-type = %q, want text/html", ct)
	}

	markers := []string{
		`id="sidebar"`,
		`id="sidebar-toggle"`,
		`id="sidebar-backdrop"`,
		`id="topbar"`,
		`id="board"`,
		`id="list-view"`,
		`id="overview-view"`,
		`id="view-overview-btn"`,
		`id="home-view"`,
		`id="sidebar-home"`,
		`id="archived-only-toggle"`,
		`id="settings-view"`,
		`id="task-panel"`,
		`id="filter-input"`,
		`id="search-overlay"`,
	}
	for _, marker := range markers {
		if !strings.Contains(html, marker) {
			t.Errorf("GET / body missing mount marker %s", marker)
		}
	}
	if !strings.Contains(html, "/app.js") {
		t.Error("GET / body does not reference /app.js")
	}
	if !strings.Contains(html, "/style.css") {
		t.Error("GET / body does not reference /style.css")
	}
	if !strings.Contains(strings.ToLower(html), "anyone who can reach this port can read and write the board") {
		t.Error("GET / body missing the trust-model footer notice")
	}

	status, ct, js := get("/app.js")
	if status != http.StatusOK {
		t.Fatalf("GET /app.js = %d, want 200", status)
	}
	if strings.TrimSpace(js) == "" {
		t.Error("GET /app.js returned an empty body")
	}
	if !strings.Contains(strings.ToLower(ct), "javascript") {
		t.Errorf("GET /app.js content-type = %q, want javascript", ct)
	}

	status, ct, css := get("/style.css")
	if status != http.StatusOK {
		t.Fatalf("GET /style.css = %d, want 200", status)
	}
	if strings.TrimSpace(css) == "" {
		t.Error("GET /style.css returned an empty body")
	}
	if !strings.Contains(strings.ToLower(ct), "text/css") {
		t.Errorf("GET /style.css content-type = %q, want text/css", ct)
	}
}
