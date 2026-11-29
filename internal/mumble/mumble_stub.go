//go:build !windows && !linux

package mumble

import (
	"context"
	"fmt"
	"os/exec"
)

func FindExecutable() string {
	p, _ := exec.LookPath("mumble")
	return p
}

func IsInstalled() bool {
	return FindExecutable() != ""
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
	exe := FindExecutable()
	if exe == "" {
		return fmt.Errorf("mumble not found in PATH")
	}
	return exec.Command(exe, uri).Start()
}

func Install(ctx context.Context, logFn func(string)) error {
	return fmt.Errorf("Windows-only installer")
}

func InstallDirect(ctx context.Context, logFn func(string)) error {
	return fmt.Errorf("unsupported OS")
}

func RemoveUserData(logFn func(string)) {}
func Uninstall(ctx context.Context, removeUserData bool, logFn func(string)) error {
	return nil
}
