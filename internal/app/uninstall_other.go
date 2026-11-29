//go:build !windows && !linux

package app

import "os"

func cleanupLegacyOSFirewall() {}

func scheduleSelfDelete(exePath string) {
	if exePath != "" {
		_ = os.Remove(exePath)
	}
}
