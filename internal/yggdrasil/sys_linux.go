//go:build linux

package yggdrasil

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

const (
	ExePath    = "/usr/bin/yggdrasil"
	ConfigPath = "/etc/yggdrasil.conf"
)

func IsInstalled() bool {
	_, err := exec.LookPath("yggdrasil")
	return err == nil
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
	if hasOpenRC() {
		if out, err := exec.Command("rc-service", "yggdrasil", "start").CombinedOutput(); err != nil {
			return fmt.Errorf("rc-service yggdrasil start: %v (%s)", err, strings.TrimSpace(string(out)))
		}
		return nil
	}
	if hasSystemd() {
		if out, err := exec.Command("systemctl", "start", "yggdrasil").CombinedOutput(); err != nil {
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
	if hasOpenRC() {
		if out, err := exec.Command("rc-service", "yggdrasil", "stop").CombinedOutput(); err != nil {
			return fmt.Errorf("rc-service yggdrasil stop: %v (%s)", err, strings.TrimSpace(string(out)))
		}
		return nil
	}
	if hasSystemd() {
		if out, err := exec.Command("systemctl", "stop", "yggdrasil").CombinedOutput(); err != nil {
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
	if hasOpenRC() {
		if enabled {
			_ = exec.Command("rc-update", "add", "yggdrasil", "default").Run()
		} else {
			_ = exec.Command("rc-update", "del", "yggdrasil", "default").Run()
		}
		return nil
	}
	if hasSystemd() {
		if enabled {
			_ = exec.Command("systemctl", "enable", "yggdrasil").Run()
		} else {
			_ = exec.Command("systemctl", "disable", "yggdrasil").Run()
		}
	}
	return nil
}

func EnsureConfig(peers []string, adminListen string) error {
	if _, err := os.Stat(ConfigPath); os.IsNotExist(err) {
		if err := os.MkdirAll(filepath.Dir(ConfigPath), 0o755); err != nil {
			return err
		}
		out, err := exec.Command("yggdrasil", "-genconf", "-json").Output()
		if err != nil {
			return fmt.Errorf("yggdrasil -genconf: %w", err)
		}
		if err := os.WriteFile(ConfigPath, out, 0o600); err != nil {
			return err
		}
	}
	return UpdateConfigFile(ConfigPath, peers, adminListen)
}

func ResetConfig(peers []string, adminListen string) error {
	_ = os.Remove(ConfigPath)
	return EnsureConfig(peers, adminListen)
}

func InstallLatest(ctx context.Context, logFn func(string)) error {
	if IsInstalled() {
		logFn("Yggdrasil is already installed.")
		return nil
	}
	return fmt.Errorf("install via Gentoo Portage: `sudo emerge --ask net-vpn/yggdrasil-go`")
}
