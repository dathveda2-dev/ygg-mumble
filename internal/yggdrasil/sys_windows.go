//go:build windows

package yggdrasil

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

const (
	ExePath    = `C:\Program Files\Yggdrasil\yggdrasil.exe`
	ConfigPath = `C:\ProgramData\Yggdrasil\yggdrasil.conf`
)

const createNoWindow = 0x08000000

func hiddenCmd(name string, args ...string) *exec.Cmd {
	cmd := exec.Command(name, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: createNoWindow}
	return cmd
}

// IsInstalled returns true if yggdrasil.exe exists in Program Files.
func IsInstalled() bool {
	_, err := os.Stat(ExePath)
	return err == nil
}

// ServiceStatus returns "running", "stopped", or "missing".
func ServiceStatus() string {
	out, err := hiddenCmd("sc.exe", "query", "Yggdrasil").CombinedOutput()
	if err != nil {
		return "missing"
	}
	s := string(out)
	if strings.Contains(s, "RUNNING") {
		return "running"
	}
	if strings.Contains(s, "STOPPED") {
		return "stopped"
	}
	return "stopped"
}

// StartService starts the Yggdrasil Windows service.
func StartService() error {
	if ServiceStatus() == "running" {
		return nil
	}
	out, err := hiddenCmd("sc.exe", "start", "Yggdrasil").CombinedOutput()
	if err != nil {
		return fmt.Errorf("sc start Yggdrasil: %v (%s)", err, strings.TrimSpace(string(out)))
	}
	for i := 0; i < 15; i++ {
		if ServiceStatus() == "running" {
			return nil
		}
		time.Sleep(400 * time.Millisecond)
	}
	return nil
}

// StopService stops the Yggdrasil Windows service.
func StopService() error {
	if ServiceStatus() != "running" {
		return nil
	}
	out, err := hiddenCmd("sc.exe", "stop", "Yggdrasil").CombinedOutput()
	if err != nil {
		return fmt.Errorf("sc stop Yggdrasil: %v (%s)", err, strings.TrimSpace(string(out)))
	}
	for i := 0; i < 15; i++ {
		if ServiceStatus() == "stopped" {
			return nil
		}
		time.Sleep(400 * time.Millisecond)
	}
	return nil
}

// RestartService stops then starts the Yggdrasil Windows service.
func RestartService() error {
	_ = StopService()
	time.Sleep(500 * time.Millisecond)
	return StartService()
}

// SetAutoStart configures the Yggdrasil service start mode (auto or demand).
func SetAutoStart(enabled bool) error {
	mode := "demand"
	if enabled {
		mode = "auto"
	}
	out, err := hiddenCmd("sc.exe", "config", "Yggdrasil", "start=", mode).CombinedOutput()
	if err != nil {
		return fmt.Errorf("sc config Yggdrasil: %v (%s)", err, strings.TrimSpace(string(out)))
	}
	return nil
}

// EnsureConfig generates yggdrasil.conf if missing, then updates Peers and AdminListen.
func EnsureConfig(peers []string, adminListen string) error {
	if _, err := os.Stat(ConfigPath); os.IsNotExist(err) {
		if err := os.MkdirAll(filepath.Dir(ConfigPath), 0o755); err != nil {
			return err
		}
		out, err := hiddenCmd(ExePath, "-genconf", "-json").Output()
		if err != nil {
			return fmt.Errorf("yggdrasil -genconf failed: %w", err)
		}
		if err := os.WriteFile(ConfigPath, out, 0o600); err != nil {
			return err
		}
	}
	return UpdateConfigFile(ConfigPath, peers, adminListen)
}

// ResetConfig regenerates a fresh yggdrasil.conf with new keys.
func ResetConfig(peers []string, adminListen string) error {
	_ = os.Remove(ConfigPath)
	return EnsureConfig(peers, adminListen)
}

// InstallLatest downloads and silently installs the latest yggdrasil-go x64 MSI from GitHub.
func InstallLatest(ctx context.Context, logFn func(string)) error {
	logFn("Querying GitHub for latest Yggdrasil release...")
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://api.github.com/repos/yggdrasil-network/yggdrasil-go/releases/latest", nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "YggMumble-Launcher")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return fmt.Errorf("fetch release info: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("github API returned HTTP %d", resp.StatusCode)
	}

	var release struct {
		TagName string `json:"tag_name"`
		Assets  []struct {
			Name               string `json:"name"`
			BrowserDownloadURL string `json:"browser_download_url"`
		} `json:"assets"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&release); err != nil {
		return err
	}

	var msiURL, msiName string
	for _, a := range release.Assets {
		lower := strings.ToLower(a.Name)
		if strings.HasSuffix(lower, ".msi") && (strings.Contains(lower, "x64") || strings.Contains(lower, "amd64")) {
			msiURL = a.BrowserDownloadURL
			msiName = a.Name
			break
		}
	}
	if msiURL == "" {
		return fmt.Errorf("no x64 .msi asset found in release %s", release.TagName)
	}

	tmpPath := filepath.Join(os.TempDir(), msiName)
	logFn(fmt.Sprintf("Downloading %s (%s)...", msiName, release.TagName))
	if err := downloadFile(ctx, msiURL, tmpPath); err != nil {
		return fmt.Errorf("download MSI: %w", err)
	}
	defer os.Remove(tmpPath)

	logFn("Installing Yggdrasil silently (msiexec)...")
	out, err := hiddenCmd("msiexec.exe", "/i", tmpPath, "/qn", "/norestart").CombinedOutput()
	if err != nil {
		return fmt.Errorf("msiexec failed: %v (%s)", err, strings.TrimSpace(string(out)))
	}
	logFn("Yggdrasil installed successfully.")
	return nil
}

func downloadFile(ctx context.Context, url, dest string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "YggMumble-Launcher")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	f, err := os.Create(dest)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = io.Copy(f, resp.Body)
	return err
}
