package main

import (
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"
)

// runHealthcheck probes the local /healthz endpoint and returns a process exit
// code. The runtime image is distroless (no shell, curl, or wget), so the
// container HEALTHCHECK executes this hidden subcommand instead.
//
// Port resolution: --port flag > TSUGI_PORT env > default 4242.
func runHealthcheck(args []string, getenv func(string) string, stderr io.Writer) int {
	fs := flag.NewFlagSet("healthcheck", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	port := 0
	fs.IntVar(&port, "port", 0, "server port (default TSUGI_PORT or 4242)")
	if err := fs.Parse(args); err != nil {
		fmt.Fprintf(stderr, "tsugi healthcheck: %v\n", err)
		return 1
	}
	if fs.NArg() != 0 {
		fmt.Fprintln(stderr, "tsugi healthcheck: unexpected arguments")
		return 1
	}
	if port == 0 && getenv != nil {
		if raw := strings.TrimSpace(getenv("TSUGI_PORT")); raw != "" {
			n, err := strconv.Atoi(raw)
			if err != nil {
				fmt.Fprintf(stderr, "tsugi healthcheck: invalid TSUGI_PORT %q\n", raw)
				return 1
			}
			port = n
		}
	}
	if port == 0 {
		port = 4242
	}
	if port < 1 || port > 65535 {
		fmt.Fprintf(stderr, "tsugi healthcheck: port %d out of range\n", port)
		return 1
	}

	client := &http.Client{Timeout: 3 * time.Second}
	url := fmt.Sprintf("http://127.0.0.1:%d/healthz", port)
	resp, err := client.Get(url)
	if err != nil {
		fmt.Fprintf(stderr, "tsugi healthcheck: %v\n", err)
		return 1
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	if resp.StatusCode != http.StatusOK {
		fmt.Fprintf(stderr, "tsugi healthcheck: %s returned HTTP %d\n", url, resp.StatusCode)
		return 1
	}
	return 0
}

// osGetenv is the production environment lookup for runHealthcheck.
func osGetenv(key string) string { return os.Getenv(key) }
