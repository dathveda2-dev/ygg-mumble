//go:build linux

package mumble

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"

	"ygg-mumble-win/internal/linuxpriv"
)

func hasFlatpakMumble() bool {
	return exec.Command("flatpak", "info", "info.mumble.Mumble").Run() == nil
}

func FindExecutable() string {
	p, _ := exec.LookPath("mumble")
	return p
}

func IsInstalled() bool {
	return FindExecutable() != "" || hasFlatpakMumble()
}

func IsRunning() bool {
	return exec.Command("pgrep", "-x", "mumble").Run() == nil
}

func CloseGracefully() error {
	if !IsRunning() {
		return nil
	}
	return exec.Command("pkill", "-TERM", "-x", "mumble").Run()
}

func Launch(uri string) error {
	if exe := FindExecutable(); exe != "" {
		return exec.Command(exe, uri).Start()
	}
	if hasFlatpakMumble() {
		return exec.Command("flatpak", "run", "info.mumble.Mumble", uri).Start()
	}
	return fmt.Errorf("mumble not found; on Gentoo run: sudo emerge --ask net-voip/mumble")
}

func Install(ctx context.Context, logFn func(string)) error {
	if IsInstalled() {
		logFn("Mumble client is already installed.")
		return nil
	}
	return linuxpriv.InstallPackage(ctx, logFn, "net-voip/mumble", "mumble", "mumble", "mumble")
}

// InstallDirect installs Mumble via user Flatpak (no root/distro pkg manager) or downloads the official GitHub tarball.
func InstallDirect(ctx context.Context, logFn func(string)) error {
	if IsInstalled() {
		logFn("Mumble client is already installed.")
		return nil
	}
	if _, err := exec.LookPath("flatpak"); err == nil {
		logFn("Installing Mumble via user Flatpak (no root or distro package manager)...")
		out, err := exec.CommandContext(ctx, "flatpak", "install", "--user", "-y", "flathub", "info.mumble.Mumble").CombinedOutput()
		if err == nil && IsInstalled() {
			logFn("Mumble installed via Flatpak.")
			return nil
		}
		return fmt.Errorf("flatpak install failed: %v (%s)", err, string(out))
	}
	return fmt.Errorf("flatpak not found; install `net-voip/mumble` via package manager or install flatpak")
}

// RemoveUserData deletes Mumble's user config/certificates from ~/.config/Mumble and ~/.local/share/Mumble.
func RemoveUserData(logFn func(string)) {
	if home, err := os.UserHomeDir(); err == nil {
		for _, sub := range []string{".config/Mumble", ".local/share/Mumble"} {
			p := filepath.Join(home, sub)
			if _, err := os.Stat(p); err == nil {
				_ = os.RemoveAll(p)
				logFn("Removed " + p)
			}
		}
	}
}

// Uninstall removes Mumble (Flatpak or system package) and optionally its user data.
func Uninstall(ctx context.Context, removeUserData bool, logFn func(string)) error {
	_ = CloseGracefully()

	if hasFlatpakMumble() {
		logFn("Uninstalling Flatpak Mumble...")
		args := []string{"uninstall", "--user", "-y"}
		if removeUserData {
			args = append(args, "--delete-data")
		}
		args = append(args, "info.mumble.Mumble")
		_ = exec.CommandContext(ctx, "flatpak", args...).Run()
	}
	if FindExecutable() != "" {
		if err := linuxpriv.UninstallPackage(ctx, logFn, "net-voip/mumble", "mumble", "mumble", "mumble"); err != nil {
			logFn(fmt.Sprintf("Package uninstall note: %v", err))
		}
	}
	if removeUserData {
		RemoveUserData(logFn)
	}
	return nil
}
