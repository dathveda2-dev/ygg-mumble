package yggdrasil

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
)

// StripComments removes // and # line comments from HJSON/JSONC while respecting quoted strings.
func StripComments(input string) string {
	var out strings.Builder
	lines := strings.Split(input, "\n")
	for i, line := range lines {
		inQuote := false
		escaped := false
		cut := len(line)
		for idx := 0; idx < len(line); idx++ {
			ch := line[idx]
			if escaped {
				escaped = false
				continue
			}
			if ch == '\\' && inQuote {
				escaped = true
				continue
			}
			if ch == '"' {
				inQuote = !inQuote
				continue
			}
			if !inQuote {
				if ch == '#' {
					cut = idx
					break
				}
				if ch == '/' && idx+1 < len(line) && line[idx+1] == '/' {
					cut = idx
					break
				}
			}
		}
		out.WriteString(line[:cut])
		if i < len(lines)-1 {
			out.WriteByte('\n')
		}
	}
	return out.String()
}

// UpdateConfigFile reads an existing yggdrasil.conf (preserving PrivateKey and other fields),
// updates Peers and AdminListen, and writes valid JSON back.
func UpdateConfigFile(path string, peers []string, adminListen string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}

	cleaned := StripComments(string(data))
	cfg := make(map[string]any)
	if err := json.Unmarshal([]byte(cleaned), &cfg); err != nil {
		return err
	}

	if peers != nil {
		cfg["Peers"] = peers
	}
	if adminListen != "" {
		cfg["AdminListen"] = adminListen
	}

	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	out, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, out, 0o600)
}
