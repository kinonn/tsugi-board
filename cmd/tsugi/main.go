package main

import (
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"tsugi-board/internal/cli"
	"tsugi-board/internal/config"
	"tsugi-board/internal/httpapi"
	"tsugi-board/internal/mcpserver"
	"tsugi-board/internal/service"
	"tsugi-board/internal/store"
)

// version is set at build time via -ldflags "-X main.version=<semver>".
var version = "dev"

func newHandler(cfg config.Config, st *store.Store) http.Handler {
	svc := service.New(st)
	apiCfg := httpapi.Config{
		DataDir:       cfg.DataDir,
		ImageMaxBytes: cfg.ImageMaxBytes,
		MCPHTTP:       cfg.MCPHTTP,
	}
	if cfg.MCPHTTP {
		apiCfg.MCPHandler = mcpserver.New(svc)
	}
	return httpapi.New(st, svc, apiCfg)
}

func isServerInvocation(args []string) bool {
	if len(args) == 0 {
		return true
	}
	if args[0] == "serve" {
		return true
	}
	if args[0] == "--version" || args[0] == "--server" || strings.HasPrefix(args[0], "--server=") {
		return false
	}
	// Remaining leading flags belong to the server config (Task 1 flags).
	return strings.HasPrefix(args[0], "-")
}

func main() {
	args := os.Args[1:]
	// Hidden subcommand used by the container HEALTHCHECK (the distroless
	// runtime has no shell/curl/wget). It is not part of the user CLI surface.
	if len(args) > 0 && args[0] == "healthcheck" {
		os.Exit(runHealthcheck(args[1:], osGetenv, os.Stderr))
	}
	if !isServerInvocation(args) {
		os.Exit(cli.Main(args, os.Stdout, os.Stderr, os.Getenv, version))
	}
	cfg, err := config.Load()
	if err != nil {
		log.Fatalf("config: %v", err)
	}
	dbPath := filepath.Join(cfg.DataDir, "tsugi.db")
	st, err := store.Open(dbPath)
	if err != nil {
		log.Fatalf("store: %v", err)
	}
	defer st.Close()

	addr := net.JoinHostPort(cfg.Listen, strconv.Itoa(cfg.Port))
	log.Printf("TsugiBoard listening on http://%s (data: %s)", addr, cfg.DataDir)
	if err := http.ListenAndServe(addr, newHandler(cfg, st)); err != nil {
		log.Fatalf("server: %v", err)
	}
}
