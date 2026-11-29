//go:build !windows && !linux

package firewall

const RuleName = "YggMumble-Block-Inbound-Yggdrasil"

func IsShieldEnabled() bool          { return false }
func EnableShield(allowPort int) error { return nil }
func DisableShield() error           { return nil }
