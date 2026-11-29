//go:build windows

package firewall

import (
	"fmt"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
)

const RuleName = "YggMumble-Block-Inbound-Yggdrasil"
const createNoWindow = 0x08000000

var allRuleNames = []string{
	RuleName,
	"YggMumble-Allow-Host-TCP",
	"YggMumble-Allow-Host-UDP",
	"YggMumble-Block-Inbound-TCP-Low",
	"YggMumble-Block-Inbound-TCP-High",
	"YggMumble-Block-Inbound-UDP-Low",
	"YggMumble-Block-Inbound-UDP-High",
}

func hiddenCmd(name string, args ...string) *exec.Cmd {
	cmd := exec.Command(name, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: createNoWindow}
	return cmd
}

// IsShieldEnabled checks whether any YggMumble inbound 200::/7 block rule is active.
func IsShieldEnabled() bool {
	if hiddenCmd("netsh", "advfirewall", "firewall", "show", "rule", "name="+RuleName).Run() == nil {
		return true
	}
	return hiddenCmd("netsh", "advfirewall", "firewall", "show", "rule", "name=YggMumble-Block-Inbound-TCP-Low").Run() == nil
}

// EnableShield blocks unsolicited inbound 200::/7 traffic, optionally leaving allowPort (TCP+UDP) open for hosting.
func EnableShield(allowPort int) error {
	_ = DisableShield()

	if allowPort <= 0 || allowPort > 65535 {
		out, err := hiddenCmd(
			"netsh", "advfirewall", "firewall", "add", "rule",
			"name="+RuleName,
			"dir=in",
			"action=block",
			"remoteip=200::/7",
			"enable=yes",
			"profile=any",
		).CombinedOutput()
		if err != nil {
			return fmt.Errorf("netsh add rule: %v (%s)", err, strings.TrimSpace(string(out)))
		}
		return nil
	}

	portStr := strconv.Itoa(allowPort)
	rules := [][]string{
		{"add", "rule", "name=YggMumble-Allow-Host-TCP", "dir=in", "action=allow", "protocol=TCP", "localport=" + portStr, "remoteip=200::/7", "enable=yes", "profile=any"},
		{"add", "rule", "name=YggMumble-Allow-Host-UDP", "dir=in", "action=allow", "protocol=UDP", "localport=" + portStr, "remoteip=200::/7", "enable=yes", "profile=any"},
	}
	if allowPort > 1 {
		lowRange := "1-" + strconv.Itoa(allowPort-1)
		rules = append(rules,
			[]string{"add", "rule", "name=YggMumble-Block-Inbound-TCP-Low", "dir=in", "action=block", "protocol=TCP", "localport=" + lowRange, "remoteip=200::/7", "enable=yes", "profile=any"},
			[]string{"add", "rule", "name=YggMumble-Block-Inbound-UDP-Low", "dir=in", "action=block", "protocol=UDP", "localport=" + lowRange, "remoteip=200::/7", "enable=yes", "profile=any"},
		)
	}
	if allowPort < 65535 {
		highRange := strconv.Itoa(allowPort+1) + "-65535"
		rules = append(rules,
			[]string{"add", "rule", "name=YggMumble-Block-Inbound-TCP-High", "dir=in", "action=block", "protocol=TCP", "localport=" + highRange, "remoteip=200::/7", "enable=yes", "profile=any"},
			[]string{"add", "rule", "name=YggMumble-Block-Inbound-UDP-High", "dir=in", "action=block", "protocol=UDP", "localport=" + highRange, "remoteip=200::/7", "enable=yes", "profile=any"},
		)
	}

	for _, args := range rules {
		full := append([]string{"advfirewall", "firewall"}, args...)
		if out, err := hiddenCmd("netsh", full...).CombinedOutput(); err != nil {
			return fmt.Errorf("netsh %v: %v (%s)", args[2], err, strings.TrimSpace(string(out)))
		}
	}
	return nil
}

// DisableShield removes all YggMumble inbound Yggdrasil rules.
func DisableShield() error {
	for _, name := range allRuleNames {
		_ = hiddenCmd("netsh", "advfirewall", "firewall", "delete", "rule", "name="+name).Run()
	}
	return nil
}
