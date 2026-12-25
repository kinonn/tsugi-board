package config

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
)

// Config is the server configuration. TSUGI_* environment variables win over
// the optional JSON config file; explicit command-line flags override both.
type Config struct {
	Port            int
	Listen          string
	DataDir         string
	MCPHTTP         bool
	EventsRetention int
	ImageMaxBytes   int64
	Hosts           []string // inert parity setting (§12.9)
}

// Default returns the built-in server configuration.
func Default() Config {
	return Config{
		Port:            4242,
		Listen:          "0.0.0.0",
		DataDir:         "./data",
		MCPHTTP:         true,
		EventsRetention: 1000,
		ImageMaxBytes:   10 << 20,
		Hosts:           []string{},
	}
}

type fileConfig struct {
	Port            *int      `json:"port"`
	Listen          *string   `json:"listen"`
	DataDir         *string   `json:"data_dir"`
	MCPHTTP         *bool     `json:"mcp_http"`
	EventsRetention *int      `json:"events_retention"`
	ImageMaxBytes   *int64    `json:"image_max_bytes"`
	Hosts           *[]string `json:"hosts"`
}

// Load resolves configuration from defaults, an optional config file
// (--config or TSUGI_CONFIG), TSUGI_* environment variables, and flags.
func Load() (Config, error) {
	return loadArgs(os.Args[1:], os.LookupEnv)
}

func loadArgs(args []string, lookupEnv func(string) (string, bool)) (Config, error) {
	if len(args) > 0 && args[0] == "serve" {
		args = args[1:]
	}

	fs := flag.NewFlagSet("tsugi", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	var (
		flagConfig        string
		flagPort          int
		flagListen        string
		flagDataDir       string
		flagMCPHTTP       bool
		flagRetention     int
		flagImageMaxBytes int64
	)
	fs.StringVar(&flagConfig, "config", "", "path to JSON config file")
	fs.IntVar(&flagPort, "port", 0, "listen port")
	fs.StringVar(&flagListen, "listen", "", "listen address")
	fs.StringVar(&flagDataDir, "data-dir", "", "data directory")
	fs.BoolVar(&flagMCPHTTP, "mcp-http", true, "enable MCP HTTP endpoint")
	fs.IntVar(&flagRetention, "events-retention", 0, "events retention count")
	fs.Int64Var(&flagImageMaxBytes, "image-max-bytes", 0, "maximum image upload size in bytes")
	if err := fs.Parse(args); err != nil {
		return Config{}, err
	}
	if fs.NArg() > 0 {
		return Config{}, fmt.Errorf("config: unexpected arguments: %s", strings.Join(fs.Args(), " "))
	}
	visited := map[string]bool{}
	fs.Visit(func(f *flag.Flag) { visited[f.Name] = true })

	cfg := Default()

	configPath := ""
	if visited["config"] {
		configPath = flagConfig
	} else if v, ok := lookupEnv("TSUGI_CONFIG"); ok && v != "" {
		configPath = v
	}
	if configPath != "" {
		body, err := os.ReadFile(configPath)
		if err != nil {
			return Config{}, fmt.Errorf("config: read file: %w", err)
		}
		var fc fileConfig
		if err := json.Unmarshal(body, &fc); err != nil {
			return Config{}, fmt.Errorf("config: parse file: %w", err)
		}
		if fc.Port != nil {
			cfg.Port = *fc.Port
		}
		if fc.Listen != nil {
			cfg.Listen = *fc.Listen
		}
		if fc.DataDir != nil {
			cfg.DataDir = *fc.DataDir
		}
		if fc.MCPHTTP != nil {
			cfg.MCPHTTP = *fc.MCPHTTP
		}
		if fc.EventsRetention != nil {
			cfg.EventsRetention = *fc.EventsRetention
		}
		if fc.ImageMaxBytes != nil {
			cfg.ImageMaxBytes = *fc.ImageMaxBytes
		}
		if fc.Hosts != nil {
			cfg.Hosts = append([]string{}, (*fc.Hosts)...)
		}
	}

	if v, ok := lookupEnv("TSUGI_PORT"); ok && v != "" {
		n, err := strconv.Atoi(v)
		if err != nil {
			return Config{}, fmt.Errorf("config: TSUGI_PORT: %w", err)
		}
		cfg.Port = n
	}
	if v, ok := lookupEnv("TSUGI_LISTEN"); ok && v != "" {
		cfg.Listen = v
	}
	if v, ok := lookupEnv("TSUGI_DATA_DIR"); ok && v != "" {
		cfg.DataDir = v
	}
	if v, ok := lookupEnv("TSUGI_MCP_HTTP"); ok && v != "" {
		b, err := strconv.ParseBool(v)
		if err != nil {
			return Config{}, fmt.Errorf("config: TSUGI_MCP_HTTP: %w", err)
		}
		cfg.MCPHTTP = b
	}
	if v, ok := lookupEnv("TSUGI_EVENTS_RETENTION"); ok && v != "" {
		n, err := strconv.Atoi(v)
		if err != nil {
			return Config{}, fmt.Errorf("config: TSUGI_EVENTS_RETENTION: %w", err)
		}
		cfg.EventsRetention = n
	}
	if v, ok := lookupEnv("TSUGI_IMAGE_MAX_BYTES"); ok && v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil {
			return Config{}, fmt.Errorf("config: TSUGI_IMAGE_MAX_BYTES: %w", err)
		}
		cfg.ImageMaxBytes = n
	}
	if v, ok := lookupEnv("TSUGI_HOSTS"); ok && v != "" {
		hosts := []string{}
		for _, part := range strings.Split(v, ",") {
			if part = strings.TrimSpace(part); part != "" {
				hosts = append(hosts, part)
			}
		}
		cfg.Hosts = hosts
	}

	if visited["port"] {
		cfg.Port = flagPort
	}
	if visited["listen"] {
		cfg.Listen = flagListen
	}
	if visited["data-dir"] {
		cfg.DataDir = flagDataDir
	}
	if visited["mcp-http"] {
		cfg.MCPHTTP = flagMCPHTTP
	}
	if visited["events-retention"] {
		cfg.EventsRetention = flagRetention
	}
	if visited["image-max-bytes"] {
		cfg.ImageMaxBytes = flagImageMaxBytes
	}

	if cfg.Port < 1 || cfg.Port > 65535 {
		return Config{}, fmt.Errorf("config: port %d out of range", cfg.Port)
	}
	if cfg.EventsRetention < 1 {
		return Config{}, fmt.Errorf("config: events_retention must be >= 1")
	}
	if cfg.ImageMaxBytes < 1 {
		return Config{}, fmt.Errorf("config: image_max_bytes must be >= 1")
	}
	if cfg.DataDir == "" {
		return Config{}, fmt.Errorf("config: data_dir must not be empty")
	}
	return cfg, nil
}
