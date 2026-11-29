//go:build !windows && !linux

package yggdrasil

import (
	"context"
	"fmt"
)

const (
	ExePath    = "/usr/bin/yggdrasil"
	ConfigPath = "/etc/yggdrasil.conf"
)

func IsInstalled() bool                                     { return false }
func ServiceStatus() string                                 { return "stopped" }
func StartService() error                                   { return fmt.Errorf("not supported on this OS") }
func StopService() error                                    { return fmt.Errorf("not supported on this OS") }
func RestartService() error                                 { return fmt.Errorf("not supported on this OS") }
func SetAutoStart(enabled bool) error                       { return nil }
func EnsureConfig(peers []string, adminListen string) error { return nil }
func ResetConfig(peers []string, adminListen string) error  { return nil }
func InstallLatest(ctx context.Context, logFn func(string)) error {
	return fmt.Errorf("Windows-only installer")
}
