package embeddedygg

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/gologme/log"
	"github.com/yggdrasil-network/yggdrasil-go/src/config"
	"github.com/yggdrasil-network/yggdrasil-go/src/core"
	"github.com/yggdrasil-network/yggdrasil-go/src/ipv6rwc"
	"gvisor.dev/gvisor/pkg/buffer"
	"gvisor.dev/gvisor/pkg/tcpip"
	"gvisor.dev/gvisor/pkg/tcpip/adapters/gonet"
	"gvisor.dev/gvisor/pkg/tcpip/header"
	"gvisor.dev/gvisor/pkg/tcpip/link/channel"
	"gvisor.dev/gvisor/pkg/tcpip/network/ipv6"
	"gvisor.dev/gvisor/pkg/tcpip/stack"
	"gvisor.dev/gvisor/pkg/tcpip/transport/tcp"
	"gvisor.dev/gvisor/pkg/tcpip/transport/udp"
	"gvisor.dev/gvisor/pkg/waiter"

	appcfg "ygg-mumble-win/internal/config"
	"ygg-mumble-win/internal/yggdrasil"
)

const nicID = tcpip.NICID(1)

// Node runs an embedded userspace Yggdrasil core + gVisor netstack (zero TUN, zero OS firewall).
type Node struct {
	mu      sync.Mutex
	running bool
	core    *core.Core
	rwc     *ipv6rwc.ReadWriteCloser
	stack   *stack.Stack
	ep      *channel.Endpoint
	addr    tcpip.Address
	ipv6Str string
	pubHex  string
	cancel  context.CancelFunc
}

type keyFile struct {
	PrivateKeyHex string `json:"privateKeyHex"`
}

func loadOrCreateKey() (ed25519.PrivateKey, error) {
	dir, err := appcfg.ConfigDir()
	if err != nil {
		_, priv, gerr := ed25519.GenerateKey(rand.Reader)
		return priv, gerr
	}
	path := filepath.Join(dir, "ygg-key.json")
	if data, err := os.ReadFile(path); err == nil {
		var kf keyFile
		if json.Unmarshal(data, &kf) == nil && kf.PrivateKeyHex != "" {
			if raw, herr := hex.DecodeString(kf.PrivateKeyHex); herr == nil && len(raw) == ed25519.PrivateKeySize {
				return ed25519.PrivateKey(raw), nil
			}
		}
	}
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	_ = os.MkdirAll(dir, 0o755)
	if out, merr := json.MarshalIndent(keyFile{PrivateKeyHex: hex.EncodeToString(priv)}, "", "  "); merr == nil {
		_ = os.WriteFile(path, out, 0o600)
	}
	return priv, nil
}

// Start initializes the embedded Yggdrasil node and gVisor userspace TCP/IP stack.
func (n *Node) Start(peers []string) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.running {
		return nil
	}

	priv, err := loadOrCreateKey()
	if err != nil {
		return fmt.Errorf("load yggdrasil key: %w", err)
	}

	ycfg := config.GenerateConfig()
	ycfg.PrivateKey = config.KeyBytes(priv)
	if err := ycfg.GenerateSelfSignedCertificate(); err != nil {
		return fmt.Errorf("GenerateSelfSignedCertificate: %w", err)
	}
	ycfg.Peers = peers
	ycfg.AdminListen = "none"
	ycfg.IfName = "none"

	logger := log.New(io.Discard, "", 0)
	c, err := core.New(ycfg.Certificate, logger, core.NodeInfo(ycfg.NodeInfo), core.NodeInfoPrivacy(ycfg.NodeInfoPrivacy))
	if err != nil {
		return fmt.Errorf("core.New: %w", err)
	}
	for _, p := range peers {
		if u, uerr := url.Parse(p); uerr == nil {
			_ = c.AddPeer(u, "")
		}
	}

	rwc := ipv6rwc.NewReadWriteCloser(c)

	s := stack.New(stack.Options{
		NetworkProtocols:   []stack.NetworkProtocolFactory{ipv6.NewProtocol},
		TransportProtocols: []stack.TransportProtocolFactory{tcp.NewProtocol, udp.NewProtocol},
	})

	ep := channel.New(512, uint32(rwc.MaxMTU()), "")
	if tcpipErr := s.CreateNIC(nicID, ep); tcpipErr != nil {
		c.Stop()
		return fmt.Errorf("CreateNIC: %v", tcpipErr)
	}

	yggAddr := c.Address()
	ipBytes := yggAddr.To16()
	netIP := yggAddr
	tAddr := tcpip.AddrFrom16([16]byte(ipBytes))
	pub := c.PublicKey()

	protoAddr := tcpip.ProtocolAddress{
		Protocol:          ipv6.ProtocolNumber,
		AddressWithPrefix: tAddr.WithPrefix(),
	}
	if tcpipErr := s.AddProtocolAddress(nicID, protoAddr, stack.AddressProperties{}); tcpipErr != nil {
		c.Stop()
		return fmt.Errorf("AddProtocolAddress: %v", tcpipErr)
	}

	s.SetRouteTable([]tcpip.Route{
		{
			Destination: header.IPv6EmptySubnet,
			NIC:         nicID,
		},
	})

	ctx, cancel := context.WithCancel(context.Background())

	// Pump Yggdrasil -> gVisor
	go func() {
		buf := make([]byte, 65535)
		for {
			select {
			case <-ctx.Done():
				return
			default:
			}
			nr, err := rwc.Read(buf)
			if err != nil {
				return
			}
			pkt := stack.NewPacketBuffer(stack.PacketBufferOptions{
				Payload: buffer.MakeWithData(buf[:nr]),
			})
			ep.InjectInbound(header.IPv6ProtocolNumber, pkt)
			pkt.DecRef()
		}
	}()

	// Pump gVisor -> Yggdrasil
	go func() {
		for {
			pkt := ep.ReadContext(ctx)
			if pkt == nil {
				return
			}
			view := pkt.ToView()
			_, _ = rwc.Write(view.AsSlice())
			view.Release()
			pkt.DecRef()
		}
	}()

	n.core = c
	n.rwc = rwc
	n.stack = s
	n.ep = ep
	n.addr = tAddr
	n.ipv6Str = netIP.String()
	n.pubHex = hex.EncodeToString(pub)
	n.cancel = cancel
	n.running = true
	return nil
}

// Stop shuts down the embedded Yggdrasil node and gVisor stack.
func (n *Node) Stop() error {
	n.mu.Lock()
	defer n.mu.Unlock()
	if !n.running {
		return nil
	}
	if n.cancel != nil {
		n.cancel()
	}
	if n.rwc != nil {
		_ = n.rwc.Close()
	}
	if n.core != nil {
		n.core.Stop()
	}
	if n.stack != nil {
		n.stack.Close()
	}
	n.running = false
	return nil
}

// ResetIdentity removes the persisted Ed25519 key so a fresh Yggdrasil IPv6 is generated on next Start.
func (n *Node) ResetIdentity() error {
	_ = n.Stop()
	dir, err := appcfg.ConfigDir()
	if err != nil {
		return err
	}
	_ = os.Remove(filepath.Join(dir, "ygg-key.json"))
	return nil
}

func (n *Node) IsRunning() bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.running
}

func (n *Node) Self() yggdrasil.SelfInfo {
	n.mu.Lock()
	defer n.mu.Unlock()
	if !n.running {
		return yggdrasil.SelfInfo{BuildVersion: "Built-in (Userspace)"}
	}
	return yggdrasil.SelfInfo{
		Address:      n.ipv6Str,
		PublicKey:    n.pubHex,
		BuildName:    "ygg-mumble-embedded",
		BuildVersion: "Built-in (Userspace)",
	}
}

func (n *Node) Peers() []yggdrasil.PeerInfo {
	n.mu.Lock()
	c := n.core
	running := n.running
	n.mu.Unlock()
	if !running || c == nil {
		return nil
	}
	raw := c.GetPeers()
	out := make([]yggdrasil.PeerInfo, 0, len(raw))
	for _, p := range raw {
		out = append(out, yggdrasil.PeerInfo{
			URI:       p.URI,
			Up:        p.Up,
			Inbound:   p.Inbound,
			LatencyMs: p.Latency.Milliseconds(),
			RXBytes:   p.RXBytes,
			TXBytes:   p.TXBytes,
		})
	}
	return out
}

func (n *Node) AddPeer(uri string) error {
	n.mu.Lock()
	c := n.core
	running := n.running
	n.mu.Unlock()
	if !running || c == nil {
		return nil
	}
	u, err := url.Parse(uri)
	if err != nil {
		return err
	}
	return c.AddPeer(u, "")
}

func (n *Node) RemovePeer(uri string) error {
	n.mu.Lock()
	c := n.core
	running := n.running
	n.mu.Unlock()
	if !running || c == nil {
		return nil
	}
	u, err := url.Parse(uri)
	if err != nil {
		return err
	}
	return c.RemovePeer(u, "")
}

// DialTCP opens a TCP connection to a remote Yggdrasil IPv6 address and port.
func (n *Node) DialTCP(ctx context.Context, remoteIPv6 string, port uint16) (net.Conn, error) {
	n.mu.Lock()
	s := n.stack
	running := n.running
	n.mu.Unlock()
	if !running || s == nil {
		return nil, fmt.Errorf("embedded yggdrasil is not running")
	}
	ip := net.ParseIP(remoteIPv6)
	if ip == nil || ip.To16() == nil {
		return nil, fmt.Errorf("invalid IPv6 address: %s", remoteIPv6)
	}
	raddr := tcpip.FullAddress{
		NIC:  nicID,
		Addr: tcpip.AddrFrom16([16]byte(ip.To16())),
		Port: port,
	}
	return gonet.DialContextTCP(ctx, s, raddr, ipv6.ProtocolNumber)
}

// DialUDP opens a connected UDP socket to a remote Yggdrasil IPv6 address and port.
func (n *Node) DialUDP(remoteIPv6 string, port uint16) (*gonet.UDPConn, error) {
	n.mu.Lock()
	s := n.stack
	running := n.running
	n.mu.Unlock()
	if !running || s == nil {
		return nil, fmt.Errorf("embedded yggdrasil is not running")
	}
	ip := net.ParseIP(remoteIPv6)
	if ip == nil || ip.To16() == nil {
		return nil, fmt.Errorf("invalid IPv6 address: %s", remoteIPv6)
	}
	raddr := tcpip.FullAddress{
		NIC:  nicID,
		Addr: tcpip.AddrFrom16([16]byte(ip.To16())),
		Port: port,
	}
	return gonet.DialUDP(s, nil, &raddr, ipv6.ProtocolNumber)
}

// ListenTCP listens for inbound TCP connections on the embedded Yggdrasil IPv6 address.
func (n *Node) ListenTCP(port uint16) (*gonet.TCPListener, error) {
	n.mu.Lock()
	s := n.stack
	addr := n.addr
	running := n.running
	n.mu.Unlock()
	if !running || s == nil {
		return nil, fmt.Errorf("embedded yggdrasil is not running")
	}
	laddr := tcpip.FullAddress{
		NIC:  nicID,
		Addr: addr,
		Port: port,
	}
	return gonet.ListenTCP(s, laddr, ipv6.ProtocolNumber)
}

// ListenUDP listens for inbound UDP datagrams on the embedded Yggdrasil IPv6 address.
func (n *Node) ListenUDP(port uint16) (*gonet.UDPConn, error) {
	n.mu.Lock()
	s := n.stack
	addr := n.addr
	running := n.running
	n.mu.Unlock()
	if !running || s == nil {
		return nil, fmt.Errorf("embedded yggdrasil is not running")
	}
	laddr := tcpip.FullAddress{
		NIC:  nicID,
		Addr: addr,
		Port: port,
	}
	var wq waiter.Queue
	_ = wq
	_ = time.Second
	return gonet.DialUDP(s, &laddr, nil, ipv6.ProtocolNumber)
}
