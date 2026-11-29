package server

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWriteServerINI(t *testing.T) {
	dir := t.TempDir()
	iniPath := filepath.Join(dir, "mumble-server.ini")

	err := WriteServerINI(iniPath, dir, ServerOptions{
		Port:        "64738",
		Password:    "secret123",
		MaxUsers:    15,
		ServerName:  "Test Server",
		WelcomeText: "Hello!",
	})
	if err != nil {
		t.Fatalf("WriteServerINI failed: %v", err)
	}

	data, err := os.ReadFile(iniPath)
	if err != nil {
		t.Fatalf("read ini failed: %v", err)
	}
	s := string(data)
	for _, want := range []string{"port=64738", "serverpassword=secret123", "users=15", "registerName=Test Server"} {
		if !strings.Contains(s, want) {
			t.Fatalf("missing %q in INI:\n%s", want, s)
		}
	}
}
