package embeddedygg

import (
	"context"
	"fmt"
	"io"
	"net"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"gvisor.dev/gvisor/pkg/tcpip/adapters/gonet"
)

// FirewallPolicy enforces source-IPv6 allowlisting inside the embedded userspace stack.
type FirewallPolicy struct {
	mu           sync.RWMutex
	allowed      map[string]struct{}
	AllowedConns atomic.Int64
	BlockedConns atomic.Int64
}

func NewFirewallPolicy(allowedIPv6s []string) *FirewallPolicy {
	p := &FirewallPolicy{}
	p.SetAllowed(allowedIPv6s)
	return p
}

func (p *FirewallPolicy) SetAllowed(ips []string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	m := make(map[string]struct{})
	for _, raw := range ips {
		clean := strings.TrimSpace(strings.Trim(raw, "[]"))
		if ip := net.ParseIP(clean); ip != nil {
			m[ip.String()] = struct{}{}
		}
	}
	p.allowed = m
}

// AllowSource checks if remoteIP is permitted (empty allowlist = allow all) and updates counters.
func (p *FirewallPolicy) AllowSource(remoteIP string) bool {
	p.mu.RLock()
	hasList := len(p.allowed) > 0
	var ok bool
	if !hasList {
		ok = true
	} else {
		clean := strings.TrimSpace(strings.Trim(remoteIP, "[]"))
		if ip := net.ParseIP(clean); ip != nil {
			_, ok = p.allowed[ip.String()]
		}
	}
	p.mu.RUnlock()

	if ok {
		p.AllowedConns.Add(1)
	} else {
		p.BlockedConns.Add(1)
	}
	return ok
}

// HostForwarder exposes ONLY a single TCP+UDP port on Yggdrasil and forwards approved traffic to 127.0.0.1:<port>.
type HostForwarder struct {
	mu      sync.Mutex
	cancel  context.CancelFunc
	tcpLn   *gonet.TCPListener
	udpConn *gonet.UDPConn
}

func (h *HostForwarder) Start(node *Node, port uint16, policy *FirewallPolicy) error {
	h.Stop()

	tcpLn, err := node.ListenTCP(port)
	if err != nil {
		return fmt.Errorf("listen Yggdrasil TCP %d: %w", port, err)
	}
	udpConn, err := node.ListenUDP(port)
	if err != nil {
		_ = tcpLn.Close()
		return fmt.Errorf("listen Yggdrasil UDP %d: %w", port, err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	h.mu.Lock()
	h.cancel = cancel
	h.tcpLn = tcpLn
	h.udpConn = udpConn
	h.mu.Unlock()

	localTarget := fmt.Sprintf("127.0.0.1:%d", port)

	// TCP accept loop
	go func() {
		<-ctx.Done()
		_ = tcpLn.Close()
		_ = udpConn.Close()
	}()

	go func() {
		for {
			rc, err := tcpLn.Accept()
			if err != nil {
				return
			}
			host, _, _ := net.SplitHostPort(rc.RemoteAddr().String())
			if !policy.AllowSource(host) {
				_ = rc.Close()
				continue
			}
			go proxyTCP(rc, localTarget)
		}
	}()

	// UDP NAT forwarder loop
	go func() {
		type udpSession struct {
			localConn *net.UDPConn
			lastSeen  time.Time
		}
		var sessMu sync.Mutex
		sessions := make(map[string]*udpSession)

		go func() {
			ticker := time.NewTicker(30 * time.Second)
			defer ticker.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-ticker.C:
					now := time.Now()
					sessMu.Lock()
					for k, s := range sessions {
						if now.Sub(s.lastSeen) > 60*time.Second {
							_ = s.localConn.Close()
							delete(sessions, k)
						}
					}
					sessMu.Unlock()
				}
			}
		}()

		buf := make([]byte, 4096)
		for {
			n, raddr, err := udpConn.ReadFrom(buf)
			if err != nil {
				return
			}
			host, _, _ := net.SplitHostPort(raddr.String())
			if !policy.AllowSource(host) {
				continue
			}

			key := raddr.String()
			sessMu.Lock()
			sess, ok := sessions[key]
			if !ok {
				rTarget, err := net.ResolveUDPAddr("udp4", localTarget)
				if err != nil {
					sessMu.Unlock()
					continue
				}
				lc, err := net.DialUDP("udp4", nil, rTarget)
				if err != nil {
					sessMu.Unlock()
					continue
				}
				sess = &udpSession{localConn: lc, lastSeen: time.Now()}
				sessions[key] = sess

				go func(c *net.UDPConn, dest net.Addr, k string) {
					rbuf := make([]byte, 4096)
					for {
						rn, err := c.Read(rbuf)
						if err != nil {
							return
						}
						_, _ = udpConn.WriteTo(rbuf[:rn], dest)
					}
				}(lc, raddr, key)
			}
			sess.lastSeen = time.Now()
			lc := sess.localConn
			sessMu.Unlock()

			_, _ = lc.Write(buf[:n])
		}
	}()

	return nil
}

func (h *HostForwarder) Stop() {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.cancel != nil {
		h.cancel()
		h.cancel = nil
	}
	if h.tcpLn != nil {
		_ = h.tcpLn.Close()
		h.tcpLn = nil
	}
	if h.udpConn != nil {
		_ = h.udpConn.Close()
		h.udpConn = nil
	}
}

// ClientTunnel binds 127.0.0.1:<localPort> (TCP+UDP) and forwards outbound-only to [remoteIPv6]:remotePort.
type ClientTunnel struct {
	mu        sync.Mutex
	cancel    context.CancelFunc
	tcpLn     net.Listener
	udpLn     *net.UDPConn
	localPort int
}

func (ct *ClientTunnel) Start(node *Node, remoteIPv6 string, remotePort uint16) (int, error) {
	ct.Stop()

	tcpLn, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	port := tcpLn.Addr().(*net.TCPAddr).Port

	udpAddr := &net.UDPAddr{IP: net.ParseIP("127.0.0.1"), Port: port}
	udpLn, err := net.ListenUDP("udp4", udpAddr)
	if err != nil {
		// Fallback to any ephemeral UDP port if same port is busy
		_ = tcpLn.Close()
		return 0, fmt.Errorf("bind local UDP %d: %w", port, err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	ct.mu.Lock()
	ct.cancel = cancel
	ct.tcpLn = tcpLn
	ct.udpLn = udpLn
	ct.localPort = port
	ct.mu.Unlock()

	go func() {
		<-ctx.Done()
		_ = tcpLn.Close()
		_ = udpLn.Close()
	}()

	// TCP proxy loop
	go func() {
		for {
			lc, err := tcpLn.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				dctx, dcancel := context.WithTimeout(ctx, 5*time.Second)
				rc, err := node.DialTCP(dctx, remoteIPv6, remotePort)
				dcancel()
				if err != nil {
					_ = c.Close()
					return
				}
				pipeBidirectional(c, rc)
			}(lc)
		}
	}()

	// UDP proxy loop
	go func() {
		var (
			yggUDP   net.Conn
			lastClient *net.UDPAddr
			udpMu    sync.Mutex
		)
		buf := make([]byte, 4096)
		for {
			n, caddr, err := udpLn.ReadFromUDP(buf)
			if err != nil {
				return
			}
			udpMu.Lock()
			lastClient = caddr
			if yggUDP == nil {
				yc, err := node.DialUDP(remoteIPv6, remotePort)
				if err != nil {
					udpMu.Unlock()
					continue
				}
				yggUDP = yc
				go func() {
					rbuf := make([]byte, 4096)
					for {
						rn, err := yc.Read(rbuf)
						if err != nil {
							return
						}
						udpMu.Lock()
						dest := lastClient
						udpMu.Unlock()
						if dest != nil {
							_, _ = udpLn.WriteToUDP(rbuf[:rn], dest)
						}
					}
				}()
			}
			yc := yggUDP
			udpMu.Unlock()

			_, _ = yc.Write(buf[:n])
		}
	}()

	return port, nil
}

func (ct *ClientTunnel) Stop() {
	ct.mu.Lock()
	defer ct.mu.Unlock()
	if ct.cancel != nil {
		ct.cancel()
		ct.cancel = nil
	}
	if ct.tcpLn != nil {
		_ = ct.tcpLn.Close()
		ct.tcpLn = nil
	}
	if ct.udpLn != nil {
		_ = ct.udpLn.Close()
		ct.udpLn = nil
	}
	ct.localPort = 0
}

func proxyTCP(src net.Conn, target string) {
	dst, err := net.DialTimeout("tcp4", target, 3*time.Second)
	if err != nil {
		_ = src.Close()
		return
	}
	pipeBidirectional(src, dst)
}

func pipeBidirectional(a, b net.Conn) {
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		_, _ = io.Copy(a, b)
		_ = a.Close()
	}()
	go func() {
		defer wg.Done()
		_, _ = io.Copy(b, a)
		_ = b.Close()
	}()
	wg.Wait()
}
