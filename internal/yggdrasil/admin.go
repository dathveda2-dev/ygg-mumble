package yggdrasil

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/url"
	"strings"
	"time"
)

// AdminClient talks to Yggdrasil's AdminListen TCP JSON-RPC socket.
type AdminClient struct {
	Endpoint string
}

// SelfInfo holds the local node's identity and version from getSelf.
type SelfInfo struct {
	Address      string `json:"address"`
	Subnet       string `json:"subnet"`
	PublicKey    string `json:"key"`
	BuildName    string `json:"build_name"`
	BuildVersion string `json:"build_version"`
}

// PeerInfo holds status for a single Yggdrasil peer from getPeers.
type PeerInfo struct {
	URI       string `json:"uri"`
	Up        bool   `json:"up"`
	Inbound   bool   `json:"inbound"`
	LatencyMs int64  `json:"latencyMs"`
	RXBytes   uint64 `json:"bytes_recvd"`
	TXBytes   uint64 `json:"bytes_sent"`
	LastError string `json:"last_error,omitempty"`
}

type adminRequest struct {
	Request   string         `json:"request"`
	Arguments map[string]any `json:"arguments,omitempty"`
}

type adminResponse struct {
	Status   string          `json:"status"`
	Error    string          `json:"error,omitempty"`
	Response json.RawMessage `json:"response"`
}

func (c *AdminClient) address() string {
	ep := strings.TrimSpace(c.Endpoint)
	if ep == "" {
		return "127.0.0.1:9001"
	}
	if strings.Contains(ep, "://") {
		if u, err := url.Parse(ep); err == nil && u.Host != "" {
			return u.Host
		}
	}
	return ep
}

func (c *AdminClient) call(ctx context.Context, reqName string, args map[string]any, out any) error {
	dialer := net.Dialer{Timeout: 2 * time.Second}
	conn, err := dialer.DialContext(ctx, "tcp", c.address())
	if err != nil {
		return err
	}
	defer conn.Close()

	_ = conn.SetDeadline(time.Now().Add(3 * time.Second))

	payload, err := json.Marshal(adminRequest{
		Request:   reqName,
		Arguments: args,
	})
	if err != nil {
		return err
	}
	payload = append(payload, '\n')
	if _, err := conn.Write(payload); err != nil {
		return err
	}

	var resp adminResponse
	dec := json.NewDecoder(conn)
	if err := dec.Decode(&resp); err != nil {
		return err
	}
	if resp.Status != "success" {
		if resp.Error != "" {
			return fmt.Errorf("yggdrasil admin %s: %s", reqName, resp.Error)
		}
		return fmt.Errorf("yggdrasil admin %s failed (status=%s)", reqName, resp.Status)
	}
	if out != nil && len(resp.Response) > 0 {
		return json.Unmarshal(resp.Response, out)
	}
	return nil
}

// GetSelf returns the local Yggdrasil node's IPv6 address and public key.
func (c *AdminClient) GetSelf(ctx context.Context) (SelfInfo, error) {
	var info SelfInfo
	err := c.call(ctx, "getSelf", nil, &info)
	return info, err
}

// GetPeers returns the currently configured/connected peers.
func (c *AdminClient) GetPeers(ctx context.Context) ([]PeerInfo, error) {
	var raw struct {
		Peers []struct {
			URI       string `json:"uri"`
			Up        bool   `json:"up"`
			Inbound   bool   `json:"inbound"`
			Latency   int64  `json:"latency"`
			RXBytes   uint64 `json:"bytes_recvd"`
			TXBytes   uint64 `json:"bytes_sent"`
			LastError string `json:"last_error"`
		} `json:"peers"`
	}
	if err := c.call(ctx, "getPeers", nil, &raw); err != nil {
		return nil, err
	}

	peers := make([]PeerInfo, 0, len(raw.Peers))
	for _, p := range raw.Peers {
		// Yggdrasil reports latency in nanoseconds.
		latMs := p.Latency / int64(time.Millisecond)
		peers = append(peers, PeerInfo{
			URI:       p.URI,
			Up:        p.Up,
			Inbound:   p.Inbound,
			LatencyMs: latMs,
			RXBytes:   p.RXBytes,
			TXBytes:   p.TXBytes,
			LastError: p.LastError,
		})
	}
	return peers, nil
}

// AddPeer adds a peer URI to the running Yggdrasil node.
func (c *AdminClient) AddPeer(ctx context.Context, uri string) error {
	return c.call(ctx, "addPeer", map[string]any{"uri": uri}, nil)
}

// RemovePeer removes a peer URI from the running Yggdrasil node.
func (c *AdminClient) RemovePeer(ctx context.Context, uri string) error {
	return c.call(ctx, "removePeer", map[string]any{"uri": uri}, nil)
}
