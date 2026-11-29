//go:build linux

package server

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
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

func detectServerFlags(exe string) (iniFlag, fgFlag, supwFlag string) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	out, _ := exec.CommandContext(ctx, exe, "--help").CombinedOutput()
	if strings.Contains(string(out), "--set-su-pw") {
		return "--ini", "--foreground", "--set-su-pw"
	}
	return "-ini", "-fg", "-supw"
}

func Start(iniPath, superUserPass string) error {
	procMu.Lock()
	alreadyOurs := procCmd != nil && procCmd.Process != nil
	procMu.Unlock()
	if alreadyOurs {
		return nil
	}
	exe := FindExecutable()
	if exe == "" {
		return fmt.Errorf("murmurd / mumble-server not found; on Gentoo run: sudo emerge --ask net-voip/murmur")
	}
	iniFlag, fgFlag, supwFlag := detectServerFlags(exe)

	if superUserPass != "" {
		sctx, scancel := context.WithTimeout(context.Background(), 10*time.Second)
		_ = exec.CommandContext(sctx, exe, iniFlag, iniPath, supwFlag, superUserPass).Run()
		scancel()
	}

	var stderrBuf bytes.Buffer
	cmd := exec.Command(exe, iniFlag, iniPath, fgFlag)
	cmd.Stderr = &stderrBuf
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("start mumble-server: %w", err)
	}
	procMu.Lock()
	procCmd = cmd
	procMu.Unlock()

	exited := make(chan error, 1)
	go func() {
		err := cmd.Wait()
		procMu.Lock()
		if procCmd == cmd {
			procCmd = nil
		}
		procMu.Unlock()
		exited <- err
	}()

	select {
	case err := <-exited:
		msg := strings.TrimSpace(stderrBuf.String())
		if msg != "" {
			return fmt.Errorf("mumble-server exited immediately: %s", msg)
		}
		return fmt.Errorf("mumble-server exited immediately: %v", err)
	case <-time.After(600 * time.Millisecond):
		return nil
	}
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
	_ = exec.Command("pkill", "-TERM", "-x", "mumble-server").Run()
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

func Uninstall(ctx context.Context, logFn func(string)) error {
	_ = Stop()
	if !IsInstalled() {
		return nil
	}
	return linuxpriv.UninstallPackage(ctx, logFn, "net-voip/murmur", "mumble-server", "mumble-server", "mumble-server")
}
