//go:build linux

package yggdrasil

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"ygg-mumble-win/internal/linuxpriv"
)

const (
	ExePath    = "/usr/bin/yggdrasil"
	ConfigPath = "/etc/yggdrasil.conf"
)

func FindExecutable() string {
	if p, err := exec.LookPath("yggdrasil"); err == nil {
		return p
	}
	for _, p := range []string{"/usr/bin/yggdrasil", "/usr/sbin/yggdrasil", "/usr/local/bin/yggdrasil"} {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return ""
}

func IsInstalled() bool {
	return FindExecutable() != ""
}

func hasOpenRC() bool {
	_, err := exec.LookPath("rc-service")
	return err == nil
}

func hasSystemd() bool {
	_, err := exec.LookPath("systemctl")
	return err == nil
}

func ServiceStatus() string {
	if hasOpenRC() {
		out, err := exec.Command("rc-service", "yggdrasil", "status").CombinedOutput()
		if err == nil && strings.Contains(string(out), "started") {
			return "running"
		}
	}
	if hasSystemd() {
		out, err := exec.Command("systemctl", "is-active", "yggdrasil").Output()
		if err == nil && strings.TrimSpace(string(out)) == "active" {
			return "running"
		}
	}
	if exec.Command("pgrep", "-x", "yggdrasil").Run() == nil {
		return "running"
	}
	if !IsInstalled() {
		return "missing"
	}
	return "stopped"
}

func StartService() error {
	if ServiceStatus() == "running" {
		return nil
	}
	ctx := context.Background()
	if hasOpenRC() {
		if out, err := linuxpriv.RunRoot(ctx, "rc-service", "yggdrasil", "start"); err != nil {
			return fmt.Errorf("rc-service yggdrasil start: %v (%s)", err, strings.TrimSpace(string(out)))
		}
		return nil
	}
	if hasSystemd() {
		if out, err := linuxpriv.RunRoot(ctx, "systemctl", "start", "yggdrasil"); err != nil {
			return fmt.Errorf("systemctl start yggdrasil: %v (%s)", err, strings.TrimSpace(string(out)))
		}
		return nil
	}
	return fmt.Errorf("no supported init system (OpenRC/systemd) found")
}

func StopService() error {
	if ServiceStatus() != "running" {
		return nil
	}
	ctx := context.Background()
	if hasOpenRC() {
		if out, err := linuxpriv.RunRoot(ctx, "rc-service", "yggdrasil", "stop"); err != nil {
			return fmt.Errorf("rc-service yggdrasil stop: %v (%s)", err, strings.TrimSpace(string(out)))
		}
		return nil
	}
	if hasSystemd() {
		if out, err := linuxpriv.RunRoot(ctx, "systemctl", "stop", "yggdrasil"); err != nil {
			return fmt.Errorf("systemctl stop yggdrasil: %v (%s)", err, strings.TrimSpace(string(out)))
		}
		return nil
	}
	return nil
}

func RestartService() error {
	_ = StopService()
	return StartService()
}

func SetAutoStart(enabled bool) error {
	ctx := context.Background()
	if hasOpenRC() {
		if enabled {
			_, _ = linuxpriv.RunRoot(ctx, "rc-update", "add", "yggdrasil", "default")
		} else {
			_, _ = linuxpriv.RunRoot(ctx, "rc-update", "del", "yggdrasil", "default")
		}
		return nil
	}
	if hasSystemd() {
		if enabled {
			_, _ = linuxpriv.RunRoot(ctx, "systemctl", "enable", "yggdrasil")
		} else {
			_, _ = linuxpriv.RunRoot(ctx, "systemctl", "disable", "yggdrasil")
		}
	}
	return nil
}

func EnsureConfig(peers []string, adminListen string) error {
	exe := FindExecutable()
	if exe == "" {
		return fmt.Errorf("yggdrasil binary not found")
	}
	tmpPath := filepath.Join(os.TempDir(), "yggdrasil-tmp.conf")
	defer os.Remove(tmpPath)

	if existing, err := os.ReadFile(ConfigPath); err == nil {
		if err := os.WriteFile(tmpPath, existing, 0o600); err != nil {
			return err
		}
	} else {
		out, err := exec.Command(exe, "-genconf", "-json").Output()
		if err != nil {
			return fmt.Errorf("yggdrasil -genconf: %w", err)
		}
		if err := os.WriteFile(tmpPath, out, 0o600); err != nil {
			return err
		}
	}

	if err := UpdateConfigFile(tmpPath, peers, adminListen); err != nil {
		return err
	}
	updated, err := os.ReadFile(tmpPath)
	if err != nil {
		return err
	}
	if os.Geteuid() == 0 {
		return os.WriteFile(ConfigPath, updated, 0o600)
	}
	_, err = linuxpriv.RunRootStdin(context.Background(), string(updated), "tee", ConfigPath)
	return err
}

func ResetConfig(peers []string, adminListen string) error {
	if os.Geteuid() == 0 {
		_ = os.Remove(ConfigPath)
	} else {
		_, _ = linuxpriv.RunRoot(context.Background(), "rm", "-f", ConfigPath)
	}
	return EnsureConfig(peers, adminListen)
}

func InstallLatest(ctx context.Context, logFn func(string)) error {
	if IsInstalled() {
		logFn("Yggdrasil is already installed.")
		return nil
	}
	return linuxpriv.InstallPackage(ctx, logFn, "net-p2p/yggdrasil-go", "yggdrasil", "yggdrasil", "yggdrasil")
}
