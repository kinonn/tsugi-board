package main

import (
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"tsugi-board/internal/config"
	"tsugi-board/internal/httpapi"
	"tsugi-board/internal/mcpserver"
	"tsugi-board/internal/service"
	"tsugi-board/internal/store"
)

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

func main() {
	if len(os.Args) > 1 && os.Args[1] != "serve" && !strings.HasPrefix(os.Args[1], "-") {
		// Client subcommands are not part of Task 4.
		fmt.Fprintf(os.Stderr, "usage: tsugi [serve] [--port N] [--listen ADDR] [--data-dir DIR]\n")
		os.Exit(2)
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
