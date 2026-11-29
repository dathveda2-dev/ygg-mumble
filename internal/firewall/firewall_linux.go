//go:build linux

package firewall

import (
	"fmt"
	"os/exec"
	"strings"
)

const nftTable = "yggmumble_shield"

func IsShieldEnabled() bool {
	return exec.Command("nft", "list", "table", "inet", nftTable).Run() == nil
}

func EnableShield(allowPort int) error {
	_ = DisableShield()
	if _, err := exec.LookPath("nft"); err != nil {
		return fmt.Errorf("nftables (nft) not found")
	}

	var b strings.Builder
	b.WriteString(fmt.Sprintf("table inet %s {\n", nftTable))
	b.WriteString("  chain input {\n")
	b.WriteString("    type filter hook input priority 0; policy accept;\n")
	b.WriteString("    ip6 saddr 200::/7 ct state established,related accept\n")
	if allowPort > 0 && allowPort <= 65535 {
		b.WriteString(fmt.Sprintf("    ip6 saddr 200::/7 tcp dport %d accept\n", allowPort))
		b.WriteString(fmt.Sprintf("    ip6 saddr 200::/7 udp dport %d accept\n", allowPort))
	}
	b.WriteString("    ip6 saddr 200::/7 drop\n")
	b.WriteString("  }\n")
	b.WriteString("}\n")

	cmd := exec.Command("nft", "-f", "-")
	cmd.Stdin = strings.NewReader(b.String())
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("nft apply shield: %v (%s)", err, strings.TrimSpace(string(out)))
	}
	return nil
}

func DisableShield() error {
	if !IsShieldEnabled() {
		return nil
	}
	out, err := exec.Command("nft", "delete", "table", "inet", nftTable).CombinedOutput()
	if err != nil {
		return fmt.Errorf("nft delete table: %v (%s)", err, strings.TrimSpace(string(out)))
	}
	return nil
}
