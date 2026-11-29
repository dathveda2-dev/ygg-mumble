package yggdrasil

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestUpdateConfigFilePreservesKeys(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "yggdrasil.conf")

	initial := `{
  // Private key must be preserved
  "PrivateKey": "deadbeef1234",
  "Peers": [
    # old peer
    "tcp://old.example:1234"
  ],
  "AdminListen": "none"
}`
	if err := os.WriteFile(path, []byte(initial), 0o600); err != nil {
		t.Fatalf("write initial failed: %v", err)
	}

	newPeers := []string{"quic://fast1.example:443", "tls://fast2.example:443"}
	if err := UpdateConfigFile(path, newPeers, "tcp://127.0.0.1:9001"); err != nil {
		t.Fatalf("UpdateConfigFile failed: %v", err)
	}

	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read updated failed: %v", err)
	}

	var parsed map[string]any
	if err := json.Unmarshal(raw, &parsed); err != nil {
		t.Fatalf("unmarshal updated failed: %v", err)
	}

	if parsed["PrivateKey"] != "deadbeef1234" {
		t.Fatalf("PrivateKey was not preserved: %v", parsed["PrivateKey"])
	}
	if parsed["AdminListen"] != "tcp://127.0.0.1:9001" {
		t.Fatalf("AdminListen not updated: %v", parsed["AdminListen"])
	}
	peersSlice, ok := parsed["Peers"].([]any)
	if !ok || len(peersSlice) != 2 || peersSlice[0] != "quic://fast1.example:443" {
		t.Fatalf("Peers not updated properly: %v", parsed["Peers"])
	}
}
