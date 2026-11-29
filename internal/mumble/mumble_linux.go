//go:build linux

package mumble

import (
	"context"
	"fmt"
	"os/exec"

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
