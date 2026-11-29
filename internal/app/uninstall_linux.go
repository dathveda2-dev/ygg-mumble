//go:build linux

package app

import (
	"context"
	"os"
	"os/exec"

	"ygg-mumble-win/internal/linuxpriv"
)

func cleanupLegacyOSFirewall() {
	if exec.Command("nft", "list", "table", "inet", "yggmumble_shield").Run() == nil {
		_, _ = linuxpriv.RunRoot(context.Background(), "nft", "delete", "table", "inet", "yggmumble_shield")
	}
}

func scheduleSelfDelete(exePath string) {
	if exePath != "" {
		_ = os.Remove(exePath)
	}
}
