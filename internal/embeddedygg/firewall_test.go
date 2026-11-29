package embeddedygg

import "testing"

func TestFirewallPolicy(t *testing.T) {
	// Empty allowlist permits all
	pOpen := NewFirewallPolicy(nil)
	if !pOpen.AllowSource("200:1234::1") {
		t.Fatalf("expected empty allowlist to permit")
	}
	if pOpen.AllowedConns.Load() != 1 || pOpen.BlockedConns.Load() != 0 {
		t.Fatalf("unexpected counters: allowed=%d blocked=%d", pOpen.AllowedConns.Load(), pOpen.BlockedConns.Load())
	}

	// Non-empty allowlist blocks unknown IPv6
	pStrict := NewFirewallPolicy([]string{"[200:abcd::1]"})
	if !pStrict.AllowSource("200:abcd::1") {
		t.Fatalf("expected allowlisted IPv6 to pass")
	}
	if pStrict.AllowSource("200:dead::99") {
		t.Fatalf("expected non-allowlisted IPv6 to be blocked")
	}
	if pStrict.AllowedConns.Load() != 1 || pStrict.BlockedConns.Load() != 1 {
		t.Fatalf("unexpected strict counters: allowed=%d blocked=%d", pStrict.AllowedConns.Load(), pStrict.BlockedConns.Load())
	}
}
