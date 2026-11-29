package embeddedygg

import (
	"crypto/tls"
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"ygg-mumble-win/internal/server"
)

func writeMumblePacket(w io.Writer, msgType uint16, payload []byte) error {
	var hdr [6]byte
	binary.BigEndian.PutUint16(hdr[0:2], msgType)
	binary.BigEndian.PutUint32(hdr[2:6], uint32(len(payload)))
	if _, err := w.Write(hdr[:]); err != nil {
		return err
	}
	if len(payload) > 0 {
		_, err := w.Write(payload)
		return err
	}
	return nil
}

func readMumblePacket(r io.Reader) (uint16, []byte, error) {
	var hdr [6]byte
	if _, err := io.ReadFull(r, hdr[:]); err != nil {
		return 0, nil, err
	}
	msgType := binary.BigEndian.Uint16(hdr[0:2])
	length := binary.BigEndian.Uint32(hdr[2:6])
	if length > 1<<20 {
		return 0, nil, fmt.Errorf("packet too large: %d", length)
	}
	buf := make([]byte, length)
	if length > 0 {
		if _, err := io.ReadFull(r, buf); err != nil {
			return 0, nil, err
		}
	}
	return msgType, buf, nil
}

func pbVarint(v uint64) []byte {
	var b [10]byte
	n := binary.PutUvarint(b[:], v)
	return b[:n]
}

func pbString(fieldNum uint64, s string) []byte {
	tag := pbVarint((fieldNum << 3) | 2)
	ln := pbVarint(uint64(len(s)))
	out := make([]byte, 0, len(tag)+len(ln)+len(s))
	out = append(out, tag...)
	out = append(out, ln...)
	out = append(out, s...)
	return out
}

func pbUint(fieldNum uint64, v uint64) []byte {
	tag := pbVarint((fieldNum << 3) | 0)
	val := pbVarint(v)
	return append(tag, val...)
}

func TestMultiUserMumbleServer(t *testing.T) {
	if !server.IsInstalled() {
		t.Skip("mumble-server not installed")
	}

	tmpDir := t.TempDir()
	iniPath := filepath.Join(tmpDir, "mumble-server.ini")
	const testPort = "16478"
	const testPass = "faketestpw"

	if err := server.WriteServerINI(iniPath, tmpDir, server.ServerOptions{
		Port:       testPort,
		Password:   testPass,
		MaxUsers:   10,
		ServerName: "FakeUsersTest",
	}); err != nil {
		t.Fatal(err)
	}
	if err := server.Start(iniPath, "supw123"); err != nil {
		t.Fatal(err)
	}
	defer server.Stop()

	for i := 0; i < 60; i++ {
		if c, err := net.DialTimeout("tcp4", "127.0.0.1:"+testPort, 150*time.Millisecond); err == nil {
			c.Close()
			break
		}
		time.Sleep(150 * time.Millisecond)
	}

	var node Node
	if err := node.Start(nil); err != nil {
		t.Fatal(err)
	}
	defer node.Stop()

	policy := NewFirewallPolicy(nil)
	var fwd HostForwarder
	if err := fwd.Start(&node, 16478, policy); err != nil {
		t.Fatal(err)
	}
	defer fwd.Stop()

	users := []string{"alice", "bob", "charlie", "dave", "eve"}
	var wg sync.WaitGroup
	errs := make(chan error, len(users))

	// Keep all fake users connected simultaneously until all 5 have synced
	allSynced := make(chan struct{})
	var syncedCount int
	var syncMu sync.Mutex

	for _, name := range users {
		wg.Add(1)
		go func(username string) {
			defer wg.Done()

			var tun ClientTunnel
			lp, err := tun.Start(&node, node.Self().Address, 16478)
			if err != nil {
				errs <- fmt.Errorf("%s tunnel: %w", username, err)
				return
			}
			defer tun.Stop()

			conn, err := tls.Dial("tcp", fmt.Sprintf("127.0.0.1:%d", lp), &tls.Config{InsecureSkipVerify: true})
			if err != nil {
				errs <- fmt.Errorf("%s tls: %w", username, err)
				return
			}
			defer conn.Close()
			_ = conn.SetDeadline(time.Now().Add(10 * time.Second))

			// 1. Send Mumble Version (type 0)
			verPayload := append(pbUint(1, (1<<16)|(5<<8)|0), pbString(2, "FakeMumbleTest")...)
			if err := writeMumblePacket(conn, 0, verPayload); err != nil {
				errs <- fmt.Errorf("%s write version: %w", username, err)
				return
			}

			// 2. Send Mumble Authenticate (type 2)
			authPayload := append(pbString(1, username), pbString(2, testPass)...)
			if err := writeMumblePacket(conn, 2, authPayload); err != nil {
				errs <- fmt.Errorf("%s write auth: %w", username, err)
				return
			}

			// 3. Read until ServerSync (type 5)
			gotSync := false
			for i := 0; i < 40; i++ {
				mType, payload, err := readMumblePacket(conn)
				if err != nil {
					errs <- fmt.Errorf("%s read: %w", username, err)
					return
				}
				if mType == 6 { // Reject
					errs <- fmt.Errorf("%s rejected by server: %q", username, string(payload))
					return
				}
				if mType == 5 { // ServerSync
					gotSync = true
					break
				}
			}
			if !gotSync {
				errs <- fmt.Errorf("%s did not receive ServerSync", username)
				return
			}

			// 4. Send Ping (type 3) and expect Ping reply (type 3)
			if err := writeMumblePacket(conn, 3, pbUint(1, 4242)); err != nil {
				errs <- fmt.Errorf("%s write ping: %w", username, err)
				return
			}
			gotPing := false
			for i := 0; i < 20; i++ {
				mType, _, err := readMumblePacket(conn)
				if err != nil {
					errs <- fmt.Errorf("%s read ping: %w", username, err)
					return
				}
				if mType == 3 {
					gotPing = true
					break
				}
			}
			if !gotPing {
				errs <- fmt.Errorf("%s did not receive Ping reply", username)
				return
			}

			syncMu.Lock()
			syncedCount++
			if syncedCount == len(users) {
				close(allSynced)
			}
			syncMu.Unlock()

			select {
			case <-allSynced:
			case <-time.After(8 * time.Second):
			}
		}(name)
	}

	wg.Wait()
	close(errs)

	for err := range errs {
		t.Error(err)
	}
	if policy.AllowedConns.Load() < int64(len(users)) {
		t.Fatalf("expected >= %d allowed connections, got %d", len(users), policy.AllowedConns.Load())
	}
	t.Logf("All %d fake Mumble users joined simultaneously and exchanged Pings (AllowedConns=%d)", len(users), policy.AllowedConns.Load())
}
