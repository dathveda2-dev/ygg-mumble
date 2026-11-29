package embeddedygg

import (
	"bytes"
	"io"
	"net"
	"testing"
	"time"
)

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

func TestLoopbackTunnelAndForwarder(t *testing.T) {
	// Local echo server on 127.0.0.1:0
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer ln.Close()
	port := uint16(ln.Addr().(*net.TCPAddr).Port)

	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func(conn net.Conn) {
				defer conn.Close()
				_, _ = io.Copy(conn, conn)
			}(c)
		}
	}()

	var node Node
	if err := node.Start(nil); err != nil {
		t.Fatalf("node.Start: %v", err)
	}
	defer node.Stop()

	selfIP := node.Self().Address
	if selfIP == "" {
		t.Fatalf("empty self IP")
	}

	var fwd HostForwarder
	policy := NewFirewallPolicy(nil)
	if err := fwd.Start(&node, port, policy); err != nil {
		t.Fatalf("fwd.Start: %v", err)
	}
	defer fwd.Stop()

	var tun ClientTunnel
	localPort, err := tun.Start(&node, selfIP, port)
	if err != nil {
		t.Fatalf("tun.Start: %v", err)
	}
	defer tun.Stop()

	conn, err := net.DialTimeout("tcp4", net.JoinHostPort("127.0.0.1", itoa(localPort)), 3*time.Second)
	if err != nil {
		t.Fatalf("dial local tunnel: %v", err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(3 * time.Second))

	msg := bytes.Repeat([]byte("MUMBLE-TLS-HANDSHAKE-TEST-"), 100)
	if _, err := conn.Write(msg); err != nil {
		t.Fatalf("write: %v", err)
	}
	got := make([]byte, len(msg))
	if _, err := io.ReadFull(conn, got); err != nil {
		t.Fatalf("readfull: %v", err)
	}
	if !bytes.Equal(got, msg) {
		t.Fatalf("echo mismatch")
	}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}
