package main

import (
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
)

func noEnv(string) string { return "" }

func envWithPort(port string) func(string) string {
	return func(k string) string {
		if k == "TSUGI_PORT" {
			return port
		}
		return ""
	}
}

func portFromServer(t *testing.T, ts *httptest.Server) string {
	t.Helper()
	u, err := url.Parse(ts.URL)
	if err != nil {
		t.Fatalf("parse test server URL: %v", err)
	}
	return u.Port()
}

func TestHealthcheckExitZeroOn200(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/healthz" {
			http.NotFound(w, r)
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, "ok")
	}))
	defer ts.Close()

	port := portFromServer(t, ts)
	if code := runHealthcheck([]string{"--port", port}, noEnv, io.Discard); code != 0 {
		t.Fatalf("runHealthcheck --port = %d, want 0", code)
	}
	if code := runHealthcheck(nil, envWithPort(port), io.Discard); code != 0 {
		t.Fatalf("runHealthcheck TSUGI_PORT = %d, want 0", code)
	}
}

func TestHealthcheckFlagBeatsEnv(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, "ok")
	}))
	defer ts.Close()

	// Env points at a guaranteed-closed port; the flag must win.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	closedPort := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()

	if code := runHealthcheck([]string{"--port", portFromServer(t, ts)}, envWithPort(itoa(closedPort)), io.Discard); code != 0 {
		t.Fatalf("runHealthcheck with flag override = %d, want 0", code)
	}
}

func TestHealthcheckExitOneOnNon200(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer ts.Close()

	if code := runHealthcheck([]string{"--port", portFromServer(t, ts)}, noEnv, io.Discard); code != 1 {
		t.Fatalf("runHealthcheck non-200 = %d, want 1", code)
	}
}

func TestHealthcheckExitOneOnConnectionRefused(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()

	if code := runHealthcheck([]string{"--port", itoa(port)}, noEnv, io.Discard); code != 1 {
		t.Fatalf("runHealthcheck refused = %d, want 1", code)
	}
}

func TestHealthcheckRejectsBadInput(t *testing.T) {
	if code := runHealthcheck([]string{"--bogus"}, noEnv, io.Discard); code != 1 {
		t.Fatalf("runHealthcheck bogus flag = %d, want 1", code)
	}
	if code := runHealthcheck([]string{"extra"}, noEnv, io.Discard); code != 1 {
		t.Fatalf("runHealthcheck positional = %d, want 1", code)
	}
	if code := runHealthcheck(nil, envWithPort("not-a-port"), io.Discard); code != 1 {
		t.Fatalf("runHealthcheck invalid env = %d, want 1", code)
	}
}

func itoa(n int) string {
	// Small local helper keeps the test independent of strconv imports.
	if n == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}
