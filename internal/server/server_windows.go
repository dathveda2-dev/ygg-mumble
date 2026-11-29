//go:build windows

package server

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
)

const createNoWindow = 0x08000000

var (
	procMu  sync.Mutex
	procCmd *exec.Cmd
)

func hiddenCmd(name string, args ...string) *exec.Cmd {
	cmd := exec.Command(name, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: createNoWindow}
	return cmd
}

// FindExecutable locates mumble-server.exe / murmur.exe on Windows.
func FindExecutable() string {
	var candidates []string
	if appData := os.Getenv("APPDATA"); appData != "" {
		candidates = append(candidates,
			filepath.Join(appData, "YggMumble", "portable", "server", "Mumble", "server", "mumble-server.exe"),
			filepath.Join(appData, "YggMumble", "portable", "server", "Mumble", "mumble-server.exe"),
			filepath.Join(appData, "YggMumble", "portable", "server", "mumble-server.exe"),
		)
	}
	candidates = append(candidates,
		`C:\Program Files\Mumble\server\mumble-server.exe`,
		`C:\Program Files\Mumble\mumble-server.exe`,
		`C:\Program Files\Mumble\murmur.exe`,
		`C:\Program Files (x86)\Mumble\server\mumble-server.exe`,
		`C:\Program Files (x86)\Mumble\mumble-server.exe`,
	)
	for _, p := range candidates {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	for _, name := range []string{"mumble-server.exe", "murmur.exe"} {
		if p, err := exec.LookPath(name); err == nil {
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
	out, err := hiddenCmd("tasklist.exe", "/FI", "IMAGENAME eq mumble-server.exe", "/NH").Output()
	if err == nil && strings.Contains(strings.ToLower(string(out)), "mumble-server.exe") {
		return true
	}
	return false
}

func detectServerFlags(exe string) (iniFlag, fgFlag, supwFlag string) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, exe, "--help")
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: createNoWindow}
	out, _ := cmd.CombinedOutput()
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
		return fmt.Errorf("mumble-server.exe not found; install Mumble Server first")
	}
	iniFlag, fgFlag, supwFlag := detectServerFlags(exe)

	if superUserPass != "" {
		sctx, scancel := context.WithTimeout(context.Background(), 10*time.Second)
		scmd := exec.CommandContext(sctx, exe, iniFlag, iniPath, supwFlag, superUserPass)
		scmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: createNoWindow}
		_ = scmd.Run()
		scancel()
	}

	var stderrBuf bytes.Buffer
	cmd := hiddenCmd(exe, iniFlag, iniPath, fgFlag)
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
		_ = cmd.Process.Kill()
	}
	_ = hiddenCmd("taskkill.exe", "/IM", "mumble-server.exe", "/F").Run()
	return nil
}

func InstallDirect(ctx context.Context, logFn func(string)) error {
	return installServerMSI(ctx, logFn, true)
}

func Install(ctx context.Context, logFn func(string)) error {
	return installServerMSI(ctx, logFn, false)
}

func installServerMSI(ctx context.Context, logFn func(string), portable bool) error {
	logFn("Querying GitHub for latest Mumble Server release...")
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://api.github.com/repos/mumble-voip/mumble/releases/latest", nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "YggMumble-Launcher")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return fmt.Errorf("fetch Mumble release: %w", err)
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

	var assetURL, assetName string
	for _, a := range release.Assets {
		lower := strings.ToLower(a.Name)
		if (strings.HasSuffix(lower, ".msi") || strings.HasSuffix(lower, ".exe")) && strings.Contains(lower, "server") && strings.Contains(lower, "x64") {
			assetURL = a.BrowserDownloadURL
			assetName = a.Name
			break
		}
	}
	if assetURL == "" {
		return fmt.Errorf("no x64 server installer (.msi or .exe) found in Mumble release %s", release.TagName)
	}

	tmpPath := filepath.Join(os.TempDir(), assetName)
	logFn(fmt.Sprintf("Downloading %s (%s)...", assetName, release.TagName))
	if err := downloadFile(ctx, assetURL, tmpPath); err != nil {
		return fmt.Errorf("download server installer: %w", err)
	}
	defer os.Remove(tmpPath)

	if strings.HasSuffix(strings.ToLower(assetName), ".exe") {
		logFn("Installing Mumble Server silently (.exe)...")
		out, err := hiddenCmd(tmpPath, "/install", "/quiet", "/norestart").CombinedOutput()
		if err != nil || !IsInstalled() {
			out2, err2 := hiddenCmd(tmpPath, "/S").CombinedOutput()
			if err2 != nil && !IsInstalled() {
				return fmt.Errorf("installer failed: %v (%s / %s)", err, strings.TrimSpace(string(out)), strings.TrimSpace(string(out2)))
			}
		}
		logFn("Mumble Server installed successfully.")
		return nil
	}

	if portable {
		if appData := os.Getenv("APPDATA"); appData != "" {
			targetDir := filepath.Join(appData, "YggMumble", "portable", "server")
			_ = os.MkdirAll(targetDir, 0o755)
			logFn("Unpacking Mumble Server portably (no Admin required)...")
			if out, err := hiddenCmd("msiexec.exe", "/a", tmpPath, "TARGETDIR="+targetDir, "/qn").CombinedOutput(); err == nil && IsInstalled() {
				logFn("Mumble Server unpacked portably.")
				return nil
			} else {
				logFn(fmt.Sprintf("Portable unpack note (%s), trying standard install...", strings.TrimSpace(string(out))))
			}
		}
	}

	logFn("Installing Mumble Server silently (msiexec)...")
	out, err := hiddenCmd("msiexec.exe", "/i", tmpPath, "/qn", "/norestart").CombinedOutput()
	if err != nil {
		return fmt.Errorf("msiexec failed: %v (%s)", err, strings.TrimSpace(string(out)))
	}
	logFn("Mumble Server installed successfully.")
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

func Uninstall(ctx context.Context, logFn func(string)) error {
	_ = Stop()
	ps := `Get-ItemProperty 'HKLM:\SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall\*','HKLM:\SOFTWARE\WOW6432Node\Microsoft\Windows\CurrentVersion\Uninstall\*' -ErrorAction SilentlyContinue | Where-Object { $_.DisplayName -like 'Mumble Server*' } | ForEach-Object { if ($_.PSChildName -match '^\{.*\}$') { Start-Process msiexec.exe -ArgumentList "/x $($_.PSChildName) /qn /norestart" -Wait -WindowStyle Hidden } }`
	_ = hiddenCmd("powershell.exe", "-NoProfile", "-NonInteractive", "-Command", ps).Run()

	if appData := os.Getenv("APPDATA"); appData != "" {
		_ = os.RemoveAll(filepath.Join(appData, "YggMumble", "portable", "server"))
	}
	logFn("Mumble Server uninstalled.")
	return nil
}
