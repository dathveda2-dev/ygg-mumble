package yggdrasil

import (
	"context"
	"encoding/json"
	"net"
	"testing"
)

func TestAdminClientGetSelfAndPeers(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen failed: %v", err)
	}
	defer ln.Close()

	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				var req adminRequest
				if err := json.NewDecoder(c).Decode(&req); err != nil {
					return
				}
				switch req.Request {
				case "getSelf":
					_, _ = c.Write([]byte(`{"status":"success","response":{"address":"200:1234::1","subnet":"300:1234::/64","key":"abcd"}}` + "\n"))
				case "getPeers":
					_, _ = c.Write([]byte(`{"status":"success","response":{"peers":[{"uri":"quic://peer:443","up":true,"inbound":false,"latency":25000000,"bytes_recvd":100,"bytes_sent":200}]}}` + "\n"))
				default:
					_, _ = c.Write([]byte(`{"status":"success","response":{}}` + "\n"))
				}
			}(conn)
		}
	}()

	client := &AdminClient{Endpoint: "tcp://" + ln.Addr().String()}
	ctx := context.Background()

	self, err := client.GetSelf(ctx)
	if err != nil {
		t.Fatalf("GetSelf failed: %v", err)
	}
	if self.Address != "200:1234::1" {
		t.Fatalf("unexpected address: %s", self.Address)
	}

	peers, err := client.GetPeers(ctx)
	if err != nil {
		t.Fatalf("GetPeers failed: %v", err)
	}
	if len(peers) != 1 || peers[0].LatencyMs != 25 || !peers[0].Up {
		t.Fatalf("unexpected peers: %+v", peers)
	}
}
