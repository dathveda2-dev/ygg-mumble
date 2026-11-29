//go:build !windows && !linux

package server

import (
	"context"
	"fmt"
)

func FindExecutable() string                      { return "" }
func IsInstalled() bool                           { return false }
func IsRunning() bool                             { return false }
func Start(iniPath, superUserPass string) error   { return fmt.Errorf("unsupported OS") }
func Stop() error                                 { return nil }
func Install(ctx context.Context, logFn func(string)) error {
	return fmt.Errorf("unsupported OS")
}

func InstallDirect(ctx context.Context, logFn func(string)) error {
	return fmt.Errorf("unsupported OS")
}

func Uninstall(ctx context.Context, logFn func(string)) error { return nil }
