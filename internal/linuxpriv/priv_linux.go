//go:build linux

package linuxpriv

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
)

// RunRoot executes a command as root, using pkexec if not already UID 0.
func RunRoot(ctx context.Context, name string, args ...string) ([]byte, error) {
	if os.Geteuid() == 0 {
		return exec.CommandContext(ctx, name, args...).CombinedOutput()
	}
	if _, err := exec.LookPath("pkexec"); err != nil {
		return nil, fmt.Errorf("root privileges required (pkexec not found)")
	}
	fullArgs := append([]string{name}, args...)
	return exec.CommandContext(ctx, "pkexec", fullArgs...).CombinedOutput()
}

// RunRootStdin executes a command as root with stdin, using pkexec if not already UID 0.
func RunRootStdin(ctx context.Context, stdin, name string, args ...string) ([]byte, error) {
	var cmd *exec.Cmd
	if os.Geteuid() == 0 {
		cmd = exec.CommandContext(ctx, name, args...)
	} else {
		if _, err := exec.LookPath("pkexec"); err != nil {
			return nil, fmt.Errorf("root privileges required (pkexec not found)")
		}
		fullArgs := append([]string{name}, args...)
		cmd = exec.CommandContext(ctx, "pkexec", fullArgs...)
	}
	cmd.Stdin = strings.NewReader(stdin)
	return cmd.CombinedOutput()
}

// InstallPackage automatically installs a package using the system's package manager via pkexec/root.
func InstallPackage(ctx context.Context, logFn func(string), gentooAtom, debianPkg, archPkg, fedoraPkg string) error {
	var cmdName string
	var args []string

	switch {
	case hasBin("emerge"):
		cmdName = "emerge"
		args = []string{"--noreplace", gentooAtom}
	case hasBin("apt-get"):
		cmdName = "apt-get"
		args = []string{"install", "-y", debianPkg}
	case hasBin("pacman"):
		cmdName = "pacman"
		args = []string{"-S", "--noconfirm", "--needed", archPkg}
	case hasBin("dnf"):
		cmdName = "dnf"
		args = []string{"install", "-y", fedoraPkg}
	default:
		return fmt.Errorf("no supported package manager found (emerge, apt-get, pacman, dnf)")
	}

	logFn(fmt.Sprintf("Installing %s via %s (Polkit auth may prompt)...", args[len(args)-1], cmdName))
	out, err := RunRoot(ctx, cmdName, args...)
	if err != nil {
		return fmt.Errorf("%s failed: %v (%s)", cmdName, err, strings.TrimSpace(string(out)))
	}
	logFn(fmt.Sprintf("Installed %s successfully.", args[len(args)-1]))
	return nil
}

func hasBin(name string) bool {
	_, err := exec.LookPath(name)
	return err == nil
}

// UninstallPackage removes a package using the system's package manager via pkexec/root.
func UninstallPackage(ctx context.Context, logFn func(string), gentooAtom, debianPkg, archPkg, fedoraPkg string) error {
	var cmdName string
	var args []string

	switch {
	case hasBin("emerge"):
		cmdName = "emerge"
		args = []string{"--unmerge", gentooAtom}
	case hasBin("apt-get"):
		cmdName = "apt-get"
		args = []string{"purge", "-y", debianPkg}
	case hasBin("pacman"):
		cmdName = "pacman"
		args = []string{"-Rns", "--noconfirm", archPkg}
	case hasBin("dnf"):
		cmdName = "dnf"
		args = []string{"remove", "-y", fedoraPkg}
	default:
		return fmt.Errorf("no supported package manager found")
	}

	logFn(fmt.Sprintf("Uninstalling %s via %s (Polkit auth may prompt)...", args[len(args)-1], cmdName))
	out, err := RunRoot(ctx, cmdName, args...)
	if err != nil {
		return fmt.Errorf("%s failed: %v (%s)", cmdName, err, strings.TrimSpace(string(out)))
	}
	logFn(fmt.Sprintf("Uninstalled %s.", args[len(args)-1]))
	return nil
}
