package peers

import (
	"context"
	"net"
	"testing"
)

func TestParsePublicNodesJSON(t *testing.T) {
	raw := []byte(`{
		"germany.md": {
			"tcp://de1.example:1234": {"up": true},
			"quic://de1.example:1234": {"up": true},
			"tls://de2.example:443": {"up": false},
			"ws://ignored.example:80": {"up": true}
		}
	}`)

	uris, err := ParsePublicNodesJSON(raw)
	if err != nil {
		t.Fatalf("ParsePublicNodesJSON failed: %v", err)
	}
	if len(uris) != 2 {
		t.Fatalf("expected 2 uris, got %d: %v", len(uris), uris)
	}
	if uris[0] != "quic://de1.example:1234" {
		t.Fatalf("expected quic peer first, got %s", uris[0])
	}
}

func TestProbePeersLocalTCP(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen failed: %v", err)
	}
	defer ln.Close()

	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			c.Close()
		}
	}()

	addr := ln.Addr().String()
	res := ProbePeers(context.Background(), []string{
		"tcp://" + addr,
		"tcp://127.0.0.1:1",
	}, 2)

	if len(res) != 1 {
		t.Fatalf("expected 1 reachable peer, got %d", len(res))
	}
	if res[0].URI != "tcp://"+addr {
		t.Fatalf("unexpected peer URI: %s", res[0].URI)
	}
}
