package config

import (
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// Build-time injectable defaults via -ldflags "-X ygg-mumble-win/internal/config.BuildDefaultHost=..."
var (
	BuildDefaultHost       = ""
	BuildDefaultPort       = "64738"
	BuildDefaultServerName = "Friends Mumble"
)

// AppConfig holds user-configurable settings persisted to disk.
type AppConfig struct {
	ServerHost         string   `json:"serverHost"`
	ServerPort         string   `json:"serverPort"`
	ServerPassword     string   `json:"serverPassword"`
	Channel            string   `json:"channel"`
	Username           string   `json:"username"`
	AutoSelectPeers    bool     `json:"autoSelectPeers"`
	CustomPeers        []string `json:"customPeers"`
	FirewallShield     bool     `json:"firewallShield"`
	AutoStartYggdrasil bool     `json:"autoStartYggdrasil"`
	AdminListen        string   `json:"adminListen"`
	HostServerName     string   `json:"hostServerName"`
	HostPort           string   `json:"hostPort"`
	HostPassword       string   `json:"hostPassword"`
	HostSuperUserPass  string   `json:"hostSuperUserPass"`
	HostMaxUsers       int      `json:"hostMaxUsers"`
	HostWelcomeText    string   `json:"hostWelcomeText"`
	AllowedFriendsIPv6 []string `json:"allowedFriendsIPv6"`
}

// DefaultConfig returns a sensible default configuration, honoring build-time overrides.
func DefaultConfig() AppConfig {
	port := BuildDefaultPort
	if port == "" {
		port = "64738"
	}
	return AppConfig{
		ServerHost:         BuildDefaultHost,
		ServerPort:         port,
		ServerPassword:     "",
		Channel:            "",
		Username:           "",
		AutoSelectPeers:    true,
		CustomPeers:        []string{},
		FirewallShield:     true,
		AutoStartYggdrasil: true,
		AdminListen:        "tcp://127.0.0.1:9001",
		HostServerName:     "Obsidian Voice",
		HostPort:           "64738",
		HostMaxUsers:       20,
		HostWelcomeText:    "Welcome to YggMumble!",
		AllowedFriendsIPv6: []string{},
	}
}

// ConfigDir returns the directory where YggMumble stores its configuration.
func ConfigDir() (string, error) {
	if runtime.GOOS == "windows" {
		appData := os.Getenv("APPDATA")
		if appData == "" {
			home, err := os.UserHomeDir()
			if err != nil {
				return "", err
			}
			appData = filepath.Join(home, "AppData", "Roaming")
		}
		return filepath.Join(appData, "YggMumble"), nil
	}
	cfgHome := os.Getenv("XDG_CONFIG_HOME")
	if cfgHome == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		cfgHome = filepath.Join(home, ".config")
	}
	return filepath.Join(cfgHome, "ygg-mumble"), nil
}

// ConfigPath returns the full path to config.json.
func ConfigPath() (string, error) {
	dir, err := ConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "config.json"), nil
}

// Load reads config.json from disk, returning DefaultConfig() if it does not exist.
func Load() (AppConfig, error) {
	path, err := ConfigPath()
	if err != nil {
		return DefaultConfig(), err
	}
	return LoadFrom(path)
}

// LoadFrom reads an AppConfig from a specific file path.
func LoadFrom(path string) (AppConfig, error) {
	cfg := DefaultConfig()
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return cfg, nil
		}
		return cfg, err
	}
	if err := json.Unmarshal(data, &cfg); err != nil {
		return cfg, err
	}
	if cfg.ServerPort == "" {
		cfg.ServerPort = "64738"
	}
	if cfg.AdminListen == "" {
		cfg.AdminListen = "tcp://127.0.0.1:9001"
	}
	if cfg.CustomPeers == nil {
		cfg.CustomPeers = []string{}
	}
	if cfg.HostServerName == "" {
		cfg.HostServerName = "Obsidian Voice"
	}
	if cfg.HostPort == "" {
		cfg.HostPort = "64738"
	}
	if cfg.HostMaxUsers <= 0 {
		cfg.HostMaxUsers = 20
	}
	if cfg.HostWelcomeText == "" {
		cfg.HostWelcomeText = "Welcome to YggMumble!"
	}
	if cfg.AllowedFriendsIPv6 == nil {
		cfg.AllowedFriendsIPv6 = []string{}
	}
	return cfg, nil
}

// Save writes the configuration to the default config.json path.
func Save(cfg AppConfig) error {
	path, err := ConfigPath()
	if err != nil {
		return err
	}
	return SaveTo(path, cfg)
}

// SaveTo writes the configuration to a specific file path.
func SaveTo(path string, cfg AppConfig) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o600)
}

// BuildMumbleURI constructs a mumble:// URI, bracketing IPv6 hosts and escaping user/password/channel.
func (c AppConfig) BuildMumbleURI() (string, error) {
	host := strings.TrimSpace(c.ServerHost)
	if host == "" {
		return "", fmt.Errorf("server host is empty")
	}
	host = strings.TrimPrefix(host, "[")
	host = strings.TrimSuffix(host, "]")

	if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}

	port := strings.TrimSpace(c.ServerPort)
	if port == "" {
		port = "64738"
	}

	var auth string
	user := strings.TrimSpace(c.Username)
	if user != "" {
		auth = url.QueryEscape(user)
		if c.ServerPassword != "" {
			auth += ":" + url.QueryEscape(c.ServerPassword)
		}
		auth += "@"
	}

	channel := strings.TrimSpace(c.Channel)
	channel = strings.TrimPrefix(channel, "/")
	pathPart := ""
	if channel != "" {
		segments := strings.Split(channel, "/")
		for i, s := range segments {
			segments[i] = url.PathEscape(s)
		}
		pathPart = "/" + strings.Join(segments, "/")
	}

	return fmt.Sprintf("mumble://%s%s:%s%s?version=1.2.0", auth, host, port, pathPart), nil
}
