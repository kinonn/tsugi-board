package main

import (
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"tsugi-board/internal/config"
	"tsugi-board/internal/store"
	"tsugi-board/web"
)

func newMux() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, "ok")
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		body, err := web.FS.ReadFile("index.html")
		if err != nil {
			http.Error(w, "web assets unavailable", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write(body)
	})
	return mux
}

func main() {
	if len(os.Args) > 1 && os.Args[1] != "serve" && !strings.HasPrefix(os.Args[1], "-") {
		// Client subcommands are not part of Task 1.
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
	if err := http.ListenAndServe(addr, newMux()); err != nil {
		log.Fatalf("server: %v", err)
	}
}
