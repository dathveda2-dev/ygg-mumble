//go:build windows

package mumble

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

const createNoWindow = 0x08000000

func hiddenCmd(name string, args ...string) *exec.Cmd {
	cmd := exec.Command(name, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: createNoWindow}
	return cmd
}

// FindExecutable locates mumble.exe in portable or standard Windows installation directories.
func FindExecutable() string {
	var candidates []string
	if appData := os.Getenv("APPDATA"); appData != "" {
		candidates = append(candidates,
			filepath.Join(appData, "YggMumble", "portable", "mumble", "Mumble", "client", "mumble.exe"),
			filepath.Join(appData, "YggMumble", "portable", "mumble", "Mumble", "mumble.exe"),
			filepath.Join(appData, "YggMumble", "portable", "mumble", "mumble.exe"),
		)
	}
	candidates = append(candidates,
		`C:\Program Files\Mumble\client\mumble.exe`,
		`C:\Program Files\Mumble\mumble.exe`,
		`C:\Program Files (x86)\Mumble\client\mumble.exe`,
		`C:\Program Files (x86)\Mumble\mumble.exe`,
	)
	for _, p := range candidates {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	if p, err := exec.LookPath("mumble.exe"); err == nil {
		return p
	}
	return ""
}

// IsInstalled returns true if mumble.exe can be found.
func IsInstalled() bool {
	return FindExecutable() != ""
}

// IsRunning returns true if mumble.exe is currently running.
func IsRunning() bool {
	out, err := hiddenCmd("tasklist.exe", "/FI", "IMAGENAME eq mumble.exe", "/NH").Output()
	if err != nil {
		return false
	}
	return strings.Contains(strings.ToLower(string(out)), "mumble.exe")
}

// CloseGracefully sends a polite close signal to mumble.exe and waits up to 2s.
func CloseGracefully() error {
	if !IsRunning() {
		return nil
	}
	_ = hiddenCmd("taskkill.exe", "/IM", "mumble.exe").Run()
	for i := 0; i < 10; i++ {
		if !IsRunning() {
			return nil
		}
		time.Sleep(200 * time.Millisecond)
	}
	return nil
}

// Launch starts Mumble and connects to the given mumble:// URI.
func Launch(uri string) error {
	exe := FindExecutable()
	if exe != "" {
		cmd := exec.Command(exe, uri)
		return cmd.Start()
	}
	cmd := exec.Command("rundll32.exe", "url.dll,FileProtocolHandler", uri)
	return cmd.Start()
}

// InstallDirect downloads Mumble directly from GitHub Releases without winget and unpacks it portably (no Admin needed).
func InstallDirect(ctx context.Context, logFn func(string)) error {
	logFn("Downloading Mumble directly from GitHub (no package manager)...")
	return installFromGitHubMSI(ctx, logFn, true)
}

// Install installs Mumble silently via winget, falling back to the official GitHub MSI/EXE.
func Install(ctx context.Context, logFn func(string)) error {
	if _, err := exec.LookPath("winget.exe"); err == nil {
		logFn("Checking winget for Mumble (20s timeout)...")
		wctx, wcancel := context.WithTimeout(ctx, 20*time.Second)
		cmd := exec.CommandContext(
			wctx,
			"winget.exe", "install",
			"--id", "Mumble.Mumble",
			"--source", "winget",
			"--silent",
			"--disable-interactivity",
			"--accept-package-agreements",
			"--accept-source-agreements",
		)
		cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: createNoWindow}
		out, err := cmd.CombinedOutput()
		wcancel()
		if err == nil && IsInstalled() {
			logFn("Mumble installed via winget.")
			return nil
		}
		logFn(fmt.Sprintf("winget did not complete (%s), falling back to direct GitHub download...", strings.TrimSpace(string(out))))
	}
	return installFromGitHubMSI(ctx, logFn, false)
}

func installFromGitHubMSI(ctx context.Context, logFn func(string), portable bool) error {

	logFn("Querying GitHub for latest Mumble release...")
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
		if (strings.HasSuffix(lower, ".msi") || strings.HasSuffix(lower, ".exe")) && strings.Contains(lower, "client") && strings.Contains(lower, "x64") {
			assetURL = a.BrowserDownloadURL
			assetName = a.Name
			break
		}
	}
	if assetURL == "" {
		return fmt.Errorf("no x64 client installer (.msi or .exe) found in Mumble release %s", release.TagName)
	}

	tmpPath := filepath.Join(os.TempDir(), assetName)
	logFn(fmt.Sprintf("Downloading %s (%s)...", assetName, release.TagName))
	if err := downloadFileWithProgress(ctx, assetURL, tmpPath, logFn); err != nil {
		return fmt.Errorf("download Mumble installer: %w", err)
	}
	defer os.Remove(tmpPath)

	if strings.HasSuffix(strings.ToLower(assetName), ".exe") {
		logFn("Installing Mumble silently (.exe)...")
		out, err := hiddenCmd(tmpPath, "/install", "/quiet", "/norestart").CombinedOutput()
		if err != nil || !IsInstalled() {
			out2, err2 := hiddenCmd(tmpPath, "/S").CombinedOutput()
			if err2 != nil && !IsInstalled() {
				return fmt.Errorf("installer failed: %v (%s / %s)", err, strings.TrimSpace(string(out)), strings.TrimSpace(string(out2)))
			}
		}
		logFn("Mumble installed successfully.")
		return nil
	}

	if portable {
		if appData := os.Getenv("APPDATA"); appData != "" {
			targetDir := filepath.Join(appData, "YggMumble", "portable", "mumble")
			_ = os.MkdirAll(targetDir, 0o755)
			logFn("Unpacking Mumble portably (no Admin required)...")
			if out, err := hiddenCmd("msiexec.exe", "/a", tmpPath, "TARGETDIR="+targetDir, "/qn").CombinedOutput(); err == nil && IsInstalled() {
				logFn("Mumble unpacked portably.")
				return nil
			} else {
				logFn(fmt.Sprintf("Portable unpack note (%s), trying standard install...", strings.TrimSpace(string(out))))
			}
		}
	}

	logFn("Installing Mumble silently (msiexec)...")
	out, err := hiddenCmd("msiexec.exe", "/i", tmpPath, "/qn", "/norestart").CombinedOutput()
	if err != nil {
		return fmt.Errorf("msiexec failed: %v (%s)", err, strings.TrimSpace(string(out)))
	}
	logFn("Mumble installed successfully.")
	return nil
}

func downloadFileWithProgress(ctx context.Context, url, dest string, logFn func(string)) error {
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

	total := resp.ContentLength
	var downloaded int64
	buf := make([]byte, 32*1024)
	lastLog := time.Now()

	for {
		n, rerr := resp.Body.Read(buf)
		if n > 0 {
			if _, werr := f.Write(buf[:n]); werr != nil {
				return werr
			}
			downloaded += int64(n)
			if time.Since(lastLog) >= 5*time.Second {
				if total > 0 {
					pct := float64(downloaded) * 100 / float64(total)
					logFn(fmt.Sprintf("Downloading... %.1f MB / %.1f MB (%.0f%%)", float64(downloaded)/(1024*1024), float64(total)/(1024*1024), pct))
				} else {
					logFn(fmt.Sprintf("Downloading... %.1f MB", float64(downloaded)/(1024*1024)))
				}
				lastLog = time.Now()
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			return rerr
		}
	}
	return nil
}

// RemoveUserData deletes Mumble's user config/certificates from %APPDATA% and %LOCALAPPDATA%.
func RemoveUserData(logFn func(string)) {
	for _, env := range []string{"APPDATA", "LOCALAPPDATA"} {
		if base := os.Getenv(env); base != "" {
			p := filepath.Join(base, "Mumble")
			if _, err := os.Stat(p); err == nil {
				_ = os.RemoveAll(p)
				logFn("Removed " + p)
			}
		}
	}
}

// Uninstall removes Mumble (winget, MSI, and portable) and optionally its user data.
func Uninstall(ctx context.Context, removeUserData bool, logFn func(string)) error {
	_ = CloseGracefully()

	if _, err := exec.LookPath("winget.exe"); err == nil {
		logFn("Checking winget for Mumble...")
		_ = hiddenCmd("winget.exe", "uninstall", "--id", "Mumble.Mumble", "--silent", "--accept-source-agreements").Run()
	}

	// Uninstall any MSI matching DisplayName 'Mumble*' (excluding Mumble Server)
	ps := `Get-ItemProperty 'HKLM:\SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall\*','HKLM:\SOFTWARE\WOW6432Node\Microsoft\Windows\CurrentVersion\Uninstall\*' -ErrorAction SilentlyContinue | Where-Object { $_.DisplayName -like 'Mumble*' -and $_.DisplayName -notlike '*Server*' } | ForEach-Object { if ($_.PSChildName -match '^\{.*\}$') { Start-Process msiexec.exe -ArgumentList "/x $($_.PSChildName) /qn /norestart" -Wait -WindowStyle Hidden } }`
	_ = hiddenCmd("powershell.exe", "-NoProfile", "-NonInteractive", "-Command", ps).Run()

	if appData := os.Getenv("APPDATA"); appData != "" {
		p := filepath.Join(appData, "YggMumble", "portable", "mumble")
		_ = os.RemoveAll(p)
	}
	if removeUserData {
		RemoveUserData(logFn)
	}
	logFn("Mumble client uninstalled.")
	return nil
}
