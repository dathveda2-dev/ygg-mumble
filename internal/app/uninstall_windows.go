//go:build windows

package app

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
)

func cleanupLegacyOSFirewall() {
	for _, name := range []string{
		"YggMumble-Block-Inbound-Yggdrasil",
		"YggMumble-Allow-Host-TCP",
		"YggMumble-Allow-Host-UDP",
		"YggMumble-Block-Inbound-TCP-Low",
		"YggMumble-Block-Inbound-TCP-High",
		"YggMumble-Block-Inbound-UDP-Low",
		"YggMumble-Block-Inbound-UDP-High",
	} {
		cmd := exec.Command("netsh", "advfirewall", "firewall", "delete", "rule", "name="+name)
		cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: 0x08000000}
		_ = cmd.Run()
	}
}

func scheduleSelfDelete(exePath string) {
	if localAppData := os.Getenv("LOCALAPPDATA"); localAppData != "" {
		_ = os.RemoveAll(filepath.Join(localAppData, "YggMumble"))
	}
	if exePath == "" {
		return
	}
	script := fmt.Sprintf(`ping 127.0.0.1 -n 3 > nul & del /f /q "%s" & rmdir /s /q "%s.WebView2"`, exePath, exePath)
	cmd := exec.Command("cmd.exe", "/C", script)
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: 0x08000000}
	_ = cmd.Start()
}
