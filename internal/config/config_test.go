package config

import (
	"path/filepath"
	"testing"
)

func TestSaveAndLoadRoundTrip(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")

	orig := DefaultConfig()
	orig.ServerHost = "200:1234::1"
	orig.ServerPort = "64739"
	orig.Username = "Alice"
	orig.ServerPassword = "secret"
	orig.CustomPeers = []string{"quic://peer1.example:1234"}

	if err := SaveTo(path, orig); err != nil {
		t.Fatalf("SaveTo failed: %v", err)
	}

	loaded, err := LoadFrom(path)
	if err != nil {
		t.Fatalf("LoadFrom failed: %v", err)
	}

	if loaded.ServerHost != orig.ServerHost ||
		loaded.ServerPort != orig.ServerPort ||
		loaded.Username != orig.Username ||
		loaded.ServerPassword != orig.ServerPassword ||
		len(loaded.CustomPeers) != 1 ||
		loaded.CustomPeers[0] != orig.CustomPeers[0] {
		t.Fatalf("loaded config mismatch: got %+v, want %+v", loaded, orig)
	}
}

func TestBuildMumbleURI(t *testing.T) {
	tests := []struct {
		name    string
		cfg     AppConfig
		want    string
		wantErr bool
	}{
		{
			name: "ipv6 with user pass and channel",
			cfg: AppConfig{
				ServerHost:     "200:abcd::1",
				ServerPort:     "64738",
				Username:       "Bob",
				ServerPassword: "p@ss",
				Channel:        "Lobby/Gaming",
			},
			want: "mumble://Bob:p%40ss@[200:abcd::1]:64738/Lobby/Gaming?version=1.2.0",
		},
		{
			name: "ipv6 already bracketed",
			cfg: AppConfig{
				ServerHost: "[200:abcd::1]",
				ServerPort: "64738",
				Username:   "Alice",
			},
			want: "mumble://Alice@[200:abcd::1]:64738?version=1.2.0",
		},
		{
			name: "ipv4 minimal",
			cfg: AppConfig{
				ServerHost: "192.168.1.50",
			},
			want: "mumble://192.168.1.50:64738?version=1.2.0",
		},
		{
			name:    "empty host",
			cfg:     AppConfig{},
			wantErr: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := tc.cfg.BuildMumbleURI()
			if (err != nil) != tc.wantErr {
				t.Fatalf("err = %v, wantErr = %v", err, tc.wantErr)
			}
			if got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}
