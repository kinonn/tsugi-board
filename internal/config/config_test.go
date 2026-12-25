package config_test

import (
	"os"
	"path/filepath"
	"testing"

	"tsugi-board/internal/config"
)

func withArgs(t *testing.T, args ...string) {
	t.Helper()
	old := os.Args
	os.Args = append([]string{"tsugi"}, args...)
	t.Cleanup(func() { os.Args = old })
}

func clearConfigEnv(t *testing.T) {
	t.Helper()
	keys := []string{
		"TSUGI_PORT",
		"TSUGI_LISTEN",
		"TSUGI_DATA_DIR",
		"TSUGI_MCP_HTTP",
		"TSUGI_EVENTS_RETENTION",
		"TSUGI_HOSTS",
		"TSUGI_CONFIG",
	}
	for _, k := range keys {
		k := k
		old, ok := os.LookupEnv(k)
		if err := os.Unsetenv(k); err != nil {
			t.Fatalf("unset %s: %v", k, err)
		}
		t.Cleanup(func() {
			if ok {
				_ = os.Setenv(k, old)
			} else {
				_ = os.Unsetenv(k)
			}
		})
	}
}

func TestConfigEnvWins(t *testing.T) {
	t.Run("defaults", func(t *testing.T) {
		clearConfigEnv(t)
		withArgs(t)
		cfg, err := config.Load()
		if err != nil {
			t.Fatalf("Load: %v", err)
		}
		if cfg.Port != 4242 {
			t.Errorf("Port = %d, want 4242", cfg.Port)
		}
		if cfg.Listen != "0.0.0.0" {
			t.Errorf("Listen = %q, want 0.0.0.0", cfg.Listen)
		}
		if cfg.DataDir != "./data" {
			t.Errorf("DataDir = %q, want ./data", cfg.DataDir)
		}
		if !cfg.MCPHTTP {
			t.Errorf("MCPHTTP = false, want true")
		}
		if cfg.EventsRetention != 1000 {
			t.Errorf("EventsRetention = %d, want 1000", cfg.EventsRetention)
		}
		if len(cfg.Hosts) != 0 {
			t.Errorf("Hosts = %v, want empty", cfg.Hosts)
		}
	})

	t.Run("environment", func(t *testing.T) {
		clearConfigEnv(t)
		t.Setenv("TSUGI_PORT", "5555")
		t.Setenv("TSUGI_LISTEN", "127.0.0.1")
		t.Setenv("TSUGI_DATA_DIR", "/var/lib/tsugi")
		t.Setenv("TSUGI_MCP_HTTP", "false")
		t.Setenv("TSUGI_EVENTS_RETENTION", "250")
		t.Setenv("TSUGI_HOSTS", "board.lan, tsugi.example")
		withArgs(t)
		cfg, err := config.Load()
		if err != nil {
			t.Fatalf("Load: %v", err)
		}
		if cfg.Port != 5555 {
			t.Errorf("Port = %d, want 5555", cfg.Port)
		}
		if cfg.Listen != "127.0.0.1" {
			t.Errorf("Listen = %q, want 127.0.0.1", cfg.Listen)
		}
		if cfg.DataDir != "/var/lib/tsugi" {
			t.Errorf("DataDir = %q, want /var/lib/tsugi", cfg.DataDir)
		}
		if cfg.MCPHTTP {
			t.Errorf("MCPHTTP = true, want false")
		}
		if cfg.EventsRetention != 250 {
			t.Errorf("EventsRetention = %d, want 250", cfg.EventsRetention)
		}
		if len(cfg.Hosts) != 2 || cfg.Hosts[0] != "board.lan" || cfg.Hosts[1] != "tsugi.example" {
			t.Errorf("Hosts = %v, want [board.lan tsugi.example]", cfg.Hosts)
		}
	})

	t.Run("flags override environment", func(t *testing.T) {
		clearConfigEnv(t)
		t.Setenv("TSUGI_PORT", "5555")
		t.Setenv("TSUGI_LISTEN", "127.0.0.1")
		t.Setenv("TSUGI_DATA_DIR", "/var/lib/tsugi")
		t.Setenv("TSUGI_MCP_HTTP", "false")
		t.Setenv("TSUGI_EVENTS_RETENTION", "250")
		withArgs(t, "--port", "6000", "--listen", "127.0.0.2", "--data-dir", "/srv/tsugi")
		cfg, err := config.Load()
		if err != nil {
			t.Fatalf("Load: %v", err)
		}
		if cfg.Port != 6000 {
			t.Errorf("Port = %d, want 6000", cfg.Port)
		}
		if cfg.Listen != "127.0.0.2" {
			t.Errorf("Listen = %q, want 127.0.0.2", cfg.Listen)
		}
		if cfg.DataDir != "/srv/tsugi" {
			t.Errorf("DataDir = %q, want /srv/tsugi", cfg.DataDir)
		}
		if cfg.MCPHTTP {
			t.Errorf("MCPHTTP = true, want false from env")
		}
		if cfg.EventsRetention != 250 {
			t.Errorf("EventsRetention = %d, want 250 from env", cfg.EventsRetention)
		}
	})

	t.Run("file loses to env and flags", func(t *testing.T) {
		clearConfigEnv(t)
		path := filepath.Join(t.TempDir(), "config.json")
		content := `{"port":4444,"listen":"10.0.0.1","data_dir":"/file/data","mcp_http":false,"events_retention":300}`
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		t.Setenv("TSUGI_PORT", "5555")
		withArgs(t, "--config", path, "--listen", "127.0.0.9")
		cfg, err := config.Load()
		if err != nil {
			t.Fatalf("Load: %v", err)
		}
		if cfg.Port != 5555 {
			t.Errorf("Port = %d, want env 5555", cfg.Port)
		}
		if cfg.Listen != "127.0.0.9" {
			t.Errorf("Listen = %q, want flag 127.0.0.9", cfg.Listen)
		}
		if cfg.DataDir != "/file/data" {
			t.Errorf("DataDir = %q, want /file/data", cfg.DataDir)
		}
		if cfg.MCPHTTP {
			t.Errorf("MCPHTTP = true, want false from file")
		}
		if cfg.EventsRetention != 300 {
			t.Errorf("EventsRetention = %d, want 300", cfg.EventsRetention)
		}
	})
}
