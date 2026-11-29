//go:build linux

package server

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"sync"
	"syscall"
	"time"

	"ygg-mumble-win/internal/linuxpriv"
)

var (
	procMu  sync.Mutex
	procCmd *exec.Cmd
)

// FindExecutable locates murmurd or mumble-server on Linux.
func FindExecutable() string {
	for _, name := range []string{"murmurd", "mumble-server"} {
		if p, err := exec.LookPath(name); err == nil {
			return p
		}
	}
	for _, p := range []string{"/usr/bin/murmurd", "/usr/sbin/murmurd", "/usr/bin/mumble-server"} {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return ""
}

func IsInstalled() bool {
	return FindExecutable() != ""
}

func IsRunning() bool {
	procMu.Lock()
	running := procCmd != nil && procCmd.Process != nil
	procMu.Unlock()
	if running {
		return true
	}
	return exec.Command("pgrep", "-x", "murmurd").Run() == nil ||
		exec.Command("pgrep", "-x", "mumble-server").Run() == nil
}

func Start(iniPath, superUserPass string) error {
	if IsRunning() {
		return nil
	}
	exe := FindExecutable()
	if exe == "" {
		return fmt.Errorf("murmurd not found; on Gentoo run: sudo emerge --ask net-voip/murmur")
	}
	if superUserPass != "" {
		_ = exec.Command(exe, "-ini", iniPath, "-supw", superUserPass).Run()
	}
	cmd := exec.Command(exe, "-ini", iniPath, "-fg")
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("start murmurd: %w", err)
	}
	procMu.Lock()
	procCmd = cmd
	procMu.Unlock()

	go func() {
		_ = cmd.Wait()
		procMu.Lock()
		if procCmd == cmd {
			procCmd = nil
		}
		procMu.Unlock()
	}()
	time.Sleep(400 * time.Millisecond)
	return nil
}

func Stop() error {
	procMu.Lock()
	cmd := procCmd
	procCmd = nil
	procMu.Unlock()

	if cmd != nil && cmd.Process != nil {
		_ = cmd.Process.Signal(syscall.SIGTERM)
		time.Sleep(300 * time.Millisecond)
	}
	_ = exec.Command("pkill", "-TERM", "-x", "murmurd").Run()
	return nil
}

func Install(ctx context.Context, logFn func(string)) error {
	if IsInstalled() {
		logFn("Mumble Server (murmurd) is already installed.")
		return nil
	}
	return linuxpriv.InstallPackage(ctx, logFn, "net-voip/murmur", "mumble-server", "mumble-server", "mumble-server")
}

func InstallDirect(ctx context.Context, logFn func(string)) error {
	if IsInstalled() {
		logFn("Mumble Server (murmurd) is already installed.")
		return nil
	}
	return fmt.Errorf("upstream Mumble discontinued prebuilt static Linux server binaries; install `net-voip/murmur` via package manager")
}
