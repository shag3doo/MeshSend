package core

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

const (
	DefaultPort      = 53417 // Dedicated MeshSend port (avoids LocalSend on 53317)
	DefaultChunkSize = 2 * 1024 * 1024 // 2 MB
)

// Config holds persistent MeshSend node and CLI settings.
type Config struct {
	DeviceID         string   `json:"device_id"`
	DisplayName      string   `json:"display_name"`
	ListenPort       int      `json:"listen_port"`
	OutputDir        string   `json:"output_dir"`
	ChunkSize        int64    `json:"chunk_size"`
	Wired            bool     `json:"wired"`
	PIN              string   `json:"pin,omitempty"`
	DERPMapURL        string   `json:"derpmap_url,omitempty"`
	TailcatAddr       string   `json:"tailcat_addr,omitempty"`
	TailcatPrivateKey string   `json:"tailcat_private_key,omitempty"`
	AllowList         []string `json:"allow_list,omitempty"`
	TailscaledSocket string   `json:"tailscaled_socket,omitempty"`
	AutoAccept       bool     `json:"auto_accept"`
	CertFP           string   `json:"-"` // Ephemeral runtime TLS cert SHA-256 fingerprint (not persisted)
}

// DefaultConfigPath resolves the platform-appropriate config file path.
func DefaultConfigPath() string {
	if p := os.Getenv("MESHSEND_CONFIG"); p != "" {
		return p
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		return "meshsend.json"
	}
	return filepath.Join(dir, "meshsend", "config.json")
}

// LoadConfig loads Config from path, creating and persisting defaults if absent.
func LoadConfig(path string) (*Config, error) {
	if path == "" {
		path = DefaultConfigPath()
	}
	cfg := defaultConfig()
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			_ = SaveConfig(path, cfg)
			return cfg, nil
		}
		return nil, fmt.Errorf("read config: %w", err)
	}
	if err := json.Unmarshal(data, cfg); err != nil {
		return nil, fmt.Errorf("parse config: %w", err)
	}
	changed := false
	if cfg.DeviceID == "" {
		cfg.DeviceID = NewUUIDv4()
		changed = true
	}
	if cfg.DisplayName == "" {
		cfg.DisplayName = defaultHostname()
		changed = true
	}
	if cfg.ListenPort <= 0 || cfg.ListenPort == 53317 {
		cfg.ListenPort = DefaultPort
		changed = true
	}
	if cfg.ChunkSize <= 0 {
		cfg.ChunkSize = DefaultChunkSize
		changed = true
	}
	if cfg.OutputDir == "" {
		cfg.OutputDir = "."
		changed = true
	}
	if changed {
		_ = SaveConfig(path, cfg)
	}
	return cfg, nil
}

// SaveConfig persists cfg to path with 0600 permissions.
func SaveConfig(path string, cfg *Config) error {
	if path == "" {
		path = DefaultConfigPath()
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("create config dir: %w", err)
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(data, '\n'), 0o600)
}

func defaultConfig() *Config {
	outDir := "."
	if home, err := os.UserHomeDir(); err == nil {
		dl := filepath.Join(home, "Downloads")
		if info, err := os.Stat(dl); err == nil && info.IsDir() {
			outDir = dl
		}
	}
	return &Config{
		DeviceID:    NewUUIDv4(),
		DisplayName: defaultHostname(),
		ListenPort:  DefaultPort,
		OutputDir:   outDir,
		ChunkSize:   DefaultChunkSize,
	}
}

func defaultHostname() string {
	if h, err := os.Hostname(); err == nil && h != "" {
		return h
	}
	return "meshsend-node"
}

// NewUUIDv4 generates a random RFC 4122 version 4 UUID string.
func NewUUIDv4() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(fmt.Sprintf("crypto/rand failed: %v", err))
	}
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x",
		b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}
