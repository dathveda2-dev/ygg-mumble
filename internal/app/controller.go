package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"ygg-mumble-win/internal/config"
	"ygg-mumble-win/internal/embeddedygg"
	"ygg-mumble-win/internal/mumble"
	"ygg-mumble-win/internal/peers"
	"ygg-mumble-win/internal/server"
	"ygg-mumble-win/internal/yggdrasil"
)

// PlatformHooks are injected by the platform entrypoint (Windows vs Linux).
type PlatformHooks struct {
	IsAdmin     func() bool
	ElevateSelf func() error
	Quit        func()
}

// Controller handles all UI RPC actions and maintains config + ring-buffer logs.
type Controller struct {
	mu            sync.Mutex
	logMu         sync.Mutex
	cfg           config.AppConfig
	logs          []string
	currentAction string
	hooks         PlatformHooks
	node          *embeddedygg.Node
	fwPolicy      *embeddedygg.FirewallPolicy
	hostFwd       *embeddedygg.HostForwarder
	clientTun     *embeddedygg.ClientTunnel
}

// StatusResponse is returned by getStatus.
type StatusResponse struct {
	IsAdmin         bool                 `json:"isAdmin"`
	OS              string               `json:"os"`
	YggInstalled    bool                 `json:"yggInstalled"`
	YggStatus       string               `json:"yggStatus"`
	YggVersion      string               `json:"yggVersion"`
	MumbleInstalled   bool                 `json:"mumbleInstalled"`
	MumbleRunning     bool                 `json:"mumbleRunning"`
	ServerInstalled   bool                 `json:"serverInstalled"`
	ServerRunning     bool                 `json:"serverRunning"`
	PasswordGenMethod string               `json:"passwordGenMethod"`
	FirewallShield    bool                 `json:"firewallShield"`
	FirewallAllowed   int64                `json:"firewallAllowed"`
	FirewallBlocked   int64                `json:"firewallBlocked"`
	CurrentAction   string               `json:"currentAction"`
	Self            yggdrasil.SelfInfo   `json:"self"`
	Peers           []yggdrasil.PeerInfo `json:"peers"`
	ConnectedPeers  int                  `json:"connectedPeers"`
	ServerPingMs    int64                `json:"serverPingMs"`
	Config          config.AppConfig     `json:"config"`
	Logs            []string             `json:"logs"`
}

func NewController(hooks PlatformHooks) *Controller {
	cfg, err := config.Load()
	c := &Controller{
		cfg:           cfg,
		currentAction: "Idle",
		hooks:         hooks,
		node:          &embeddedygg.Node{},
		fwPolicy:      embeddedygg.NewFirewallPolicy(cfg.AllowedFriendsIPv6),
		hostFwd:       &embeddedygg.HostForwarder{},
		clientTun:     &embeddedygg.ClientTunnel{},
	}
	if err != nil {
		c.Logf("Warning: failed to load config: %v", err)
	} else {
		c.Logf("YggMumble ready (Built-in Userspace Yggdrasil + Zero-Trust Firewall).")
	}
	return c
}

func (c *Controller) Logf(format string, args ...any) {
	c.logMu.Lock()
	defer c.logMu.Unlock()
	line := fmt.Sprintf("[%s] %s", time.Now().Format("15:04:05"), fmt.Sprintf(format, args...))
	c.logs = append(c.logs, line)
	if len(c.logs) > 200 {
		c.logs = c.logs[len(c.logs)-200:]
	}
}

func (c *Controller) getLogs() []string {
	c.logMu.Lock()
	defer c.logMu.Unlock()
	out := make([]string, len(c.logs))
	copy(out, c.logs)
	return out
}

func (c *Controller) setAction(action string) {
	c.mu.Lock()
	c.currentAction = action
	c.mu.Unlock()
}

func (c *Controller) getAction() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.currentAction == "" {
		return "Idle"
	}
	return c.currentAction
}

// Dispatch routes frontend RPC calls to the appropriate handler.
func (c *Controller) Dispatch(method string, rawPayload json.RawMessage) (any, error) {
	timeout := 3 * time.Minute
	switch method {
	case "installAll", "installDirect", "installServer", "installServerDirect", "reinstallMumble":
		timeout = 15 * time.Minute
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	switch method {
	case "getStatus":
		return c.getStatus(ctx), nil
	case "saveConfig":
		var cfg config.AppConfig
		if err := json.Unmarshal(rawPayload, &cfg); err != nil {
			return nil, err
		}
		return c.saveConfig(cfg)
	case "installAll":
		var req struct {
			DirectDownload bool `json:"directDownload"`
		}
		if len(rawPayload) > 0 && string(rawPayload) != "null" {
			_ = json.Unmarshal(rawPayload, &req)
		}
		return c.installAll(ctx, req.DirectDownload)
	case "installDirect":
		c.setAction("Downloading Mumble...")
		defer c.setAction("Idle")
		if err := mumble.InstallDirect(ctx, func(s string) { c.Logf("%s", s) }); err != nil {
			return nil, err
		}
		return c.getStatus(ctx), nil
	case "installServerDirect":
		c.setAction("Downloading Server...")
		defer c.setAction("Idle")
		if err := server.InstallDirect(ctx, func(s string) { c.Logf("%s", s) }); err != nil {
			return nil, err
		}
		return c.getStatus(ctx), nil
	case "connectAndJoin":
		var cfg config.AppConfig
		if len(rawPayload) > 0 && string(rawPayload) != "null" {
			if err := json.Unmarshal(rawPayload, &cfg); err == nil {
				_, _ = c.saveConfig(cfg)
			}
		}
		return c.connectAndJoin(ctx)
	case "toggleYggdrasil":
		return c.toggleYggdrasil()
	case "setFirewallShield":
		var req struct {
			Enabled bool `json:"enabled"`
		}
		if err := json.Unmarshal(rawPayload, &req); err != nil {
			return nil, err
		}
		return c.setFirewallShield(req.Enabled)
	case "autoSelectPeers":
		return c.autoSelectPeers(ctx)
	case "addPeer":
		var req struct {
			URI string `json:"uri"`
		}
		if err := json.Unmarshal(rawPayload, &req); err != nil {
			return nil, err
		}
		return c.addPeer(ctx, req.URI)
	case "removePeer":
		var req struct {
			URI string `json:"uri"`
		}
		if err := json.Unmarshal(rawPayload, &req); err != nil {
			return nil, err
		}
		return c.removePeer(ctx, req.URI)
	case "restartYggdrasil":
		c.mu.Lock()
		peersList := c.cfg.CustomPeers
		c.mu.Unlock()
		c.hostFwd.Stop()
		c.clientTun.Stop()
		_ = c.node.Stop()
		if err := c.node.Start(peersList); err != nil {
			return nil, err
		}
		c.Logf("Built-in Yggdrasil restarted.")
		return c.getStatus(ctx), nil
	case "reinstallMumble":
		if err := mumble.Install(ctx, func(s string) { c.Logf("%s", s) }); err != nil {
			return nil, err
		}
		return c.getStatus(ctx), nil
	case "resetYggConfig":
		c.mu.Lock()
		peersList := c.cfg.CustomPeers
		c.mu.Unlock()
		c.hostFwd.Stop()
		c.clientTun.Stop()
		if err := c.node.ResetIdentity(); err != nil {
			return nil, err
		}
		if err := c.node.Start(peersList); err != nil {
			return nil, err
		}
		c.Logf("Yggdrasil identity reset -> new IPv6: %s", c.node.Self().Address)
		return c.getStatus(ctx), nil
	case "openConfigFolder":
		dir, err := config.ConfigDir()
		if err != nil {
			return nil, err
		}
		if runtime.GOOS == "windows" {
			_ = exec.Command("explorer.exe", dir).Start()
		} else {
			_ = exec.Command("xdg-open", dir).Start()
		}
		return map[string]string{"path": dir}, nil
	case "requestElevation":
		if c.hooks.ElevateSelf == nil {
			return nil, fmt.Errorf("elevation not supported")
		}
		return map[string]bool{"elevating": true}, c.hooks.ElevateSelf()
	case "disconnectAll":
		return c.disconnectAll(ctx)
	case "cleanShutdown":
		return c.cleanShutdown(ctx)
	case "generatePassword":
		pw, err := server.GeneratePassword(16)
		if err != nil {
			return nil, err
		}
		return map[string]string{
			"password": pw,
			"method":   server.PasswordGenMethod(),
		}, nil
	case "installServer":
		c.setAction("Installing Server...")
		defer c.setAction("Idle")
		if err := server.Install(ctx, func(s string) { c.Logf("%s", s) }); err != nil {
			return nil, err
		}
		return c.getStatus(ctx), nil
	case "startServer":
		var cfg config.AppConfig
		if len(rawPayload) > 0 && string(rawPayload) != "null" {
			if err := json.Unmarshal(rawPayload, &cfg); err == nil {
				_, _ = c.saveConfig(cfg)
			}
		}
		return c.startServer(ctx)
	case "stopServer":
		return c.stopServer(ctx)
	case "joinLocalServer":
		return c.joinLocalServer(ctx)
	case "uninstallAll":
		var req UninstallRequest
		if len(rawPayload) > 0 && string(rawPayload) != "null" {
			_ = json.Unmarshal(rawPayload, &req)
		}
		return c.uninstallAll(ctx, req)
	default:
		return nil, fmt.Errorf("unknown method: %s", method)
	}
}

func (c *Controller) getStatus(ctx context.Context) StatusResponse {
	c.mu.Lock()
	cfg := c.cfg
	c.mu.Unlock()

	isAdmin := false
	if c.hooks.IsAdmin != nil {
		isAdmin = c.hooks.IsAdmin()
	}

	yggInst := true
	yggStat := "stopped"
	if c.node.IsRunning() {
		yggStat = "running"
	}
	mumbleInst := mumble.IsInstalled()
	mumbleRun := mumble.IsRunning()
	shield := true

	self := c.node.Self()
	peerList := c.node.Peers()
	connected := 0
	for _, item := range peerList {
		if item.Up {
			connected++
		}
	}

	var serverPing int64 = -1
	if yggStat == "running" && strings.TrimSpace(cfg.ServerHost) != "" {
		host := strings.Trim(strings.TrimSpace(cfg.ServerHost), "[]")
		p, err := strconv.Atoi(strings.TrimSpace(cfg.ServerPort))
		if err != nil || p <= 0 {
			p = 64738
		}
		start := time.Now()
		pctx, pcancel := context.WithTimeout(ctx, 1500*time.Millisecond)
		if conn, err := c.node.DialTCP(pctx, host, uint16(p)); err == nil {
			conn.Close()
			serverPing = time.Since(start).Milliseconds()
			if serverPing < 1 {
				serverPing = 1
			}
		}
		pcancel()
	}

	return StatusResponse{
		IsAdmin:         isAdmin,
		OS:              runtime.GOOS,
		YggInstalled:    yggInst,
		YggStatus:       yggStat,
		YggVersion:      self.BuildVersion,
		MumbleInstalled:   mumbleInst,
		MumbleRunning:     mumbleRun,
		ServerInstalled:   server.IsInstalled(),
		ServerRunning:     server.IsRunning(),
		PasswordGenMethod: server.PasswordGenMethod(),
		FirewallShield:    shield,
		FirewallAllowed:   c.fwPolicy.AllowedConns.Load(),
		FirewallBlocked:   c.fwPolicy.BlockedConns.Load(),
		CurrentAction:   c.getAction(),
		Self:            self,
		Peers:           peerList,
		ConnectedPeers:  connected,
		ServerPingMs:    serverPing,
		Config:          cfg,
		Logs:            c.getLogs(),
	}
}

func (c *Controller) saveConfig(cfg config.AppConfig) (StatusResponse, error) {
	if cfg.ServerPort == "" {
		cfg.ServerPort = "64738"
	}
	if cfg.AdminListen == "" {
		cfg.AdminListen = "tcp://127.0.0.1:9001"
	}
	if cfg.CustomPeers == nil {
		cfg.CustomPeers = []string{}
	}
	if err := config.Save(cfg); err != nil {
		return StatusResponse{}, err
	}
	c.mu.Lock()
	c.cfg = cfg
	c.mu.Unlock()
	c.fwPolicy.SetAllowed(cfg.AllowedFriendsIPv6)
	c.Logf("Settings saved.")
	return c.getStatus(context.Background()), nil
}

func (c *Controller) installAll(ctx context.Context, directDownload bool) (StatusResponse, error) {
	c.setAction("Installing...")
	defer c.setAction("Idle")
	c.Logf("Starting one-click setup (Built-in Yggdrasil + Zero-Trust Firewall)...")

	c.mu.Lock()
	cfg := c.cfg
	c.mu.Unlock()

	selectedPeers := cfg.CustomPeers
	if cfg.AutoSelectPeers || len(selectedPeers) == 0 {
		c.Logf("Finding fastest public Yggdrasil peers...")
		candidates := peers.FetchPublicPeers(ctx)
		best := peers.ProbePeers(ctx, candidates, 3)
		selectedPeers = nil
		for _, b := range best {
			selectedPeers = append(selectedPeers, b.URI)
			c.Logf("Selected peer %s (%dms)", b.URI, b.LatencyMs)
		}
		cfg.CustomPeers = selectedPeers
		_ = config.Save(cfg)
		c.mu.Lock()
		c.cfg = cfg
		c.mu.Unlock()
	}

	if err := c.node.Start(selectedPeers); err != nil {
		c.Logf("Warning: Start embedded Yggdrasil: %v", err)
	} else {
		c.Logf("Built-in Yggdrasil running (%s).", c.node.Self().Address)
	}

	if !mumble.IsInstalled() {
		var err error
		if directDownload {
			err = mumble.InstallDirect(ctx, func(s string) { c.Logf("%s", s) })
		} else {
			err = mumble.Install(ctx, func(s string) { c.Logf("%s", s) })
		}
		if err != nil {
			return StatusResponse{}, err
		}
	} else {
		c.Logf("Mumble is already installed.")
	}

	c.Logf("One-click setup complete!")
	return c.getStatus(ctx), nil
}

func (c *Controller) connectAndJoin(ctx context.Context) (StatusResponse, error) {
	c.mu.Lock()
	cfg := c.cfg
	c.mu.Unlock()

	if !c.node.IsRunning() {
		c.Logf("Starting built-in Yggdrasil...")
		if err := c.node.Start(cfg.CustomPeers); err != nil {
			return StatusResponse{}, err
		}
	}

	remoteHost := strings.Trim(strings.TrimSpace(cfg.ServerHost), "[]")
	if remoteHost == "" {
		return StatusResponse{}, fmt.Errorf("server host is empty")
	}
	rport, err := strconv.Atoi(strings.TrimSpace(cfg.ServerPort))
	if err != nil || rport <= 0 {
		rport = 64738
	}

	if server.IsRunning() && remoteHost == c.node.Self().Address {
		return c.joinLocalServer(ctx)
	}

	localPort, err := c.clientTun.Start(c.node, remoteHost, uint16(rport))
	if err != nil {
		return StatusResponse{}, fmt.Errorf("start client tunnel: %w", err)
	}

	localCfg := cfg
	localCfg.ServerHost = "127.0.0.1"
	localCfg.ServerPort = strconv.Itoa(localPort)
	uri, err := localCfg.BuildMumbleURI()
	if err != nil {
		return StatusResponse{}, err
	}

	c.Logf("Launching Mumble via zero-trust tunnel 127.0.0.1:%d -> [%s]:%d", localPort, remoteHost, rport)
	if err := mumble.Launch(uri); err != nil {
		return StatusResponse{}, err
	}
	return c.getStatus(ctx), nil
}

func (c *Controller) toggleYggdrasil() (StatusResponse, error) {
	if c.node.IsRunning() {
		c.Logf("Stopping built-in Yggdrasil...")
		c.clientTun.Stop()
		c.hostFwd.Stop()
		_ = c.node.Stop()
	} else {
		c.mu.Lock()
		cfg := c.cfg
		c.mu.Unlock()
		c.Logf("Starting built-in Yggdrasil...")
		if err := c.node.Start(cfg.CustomPeers); err != nil {
			return StatusResponse{}, err
		}
	}
	return c.getStatus(context.Background()), nil
}

func (c *Controller) setFirewallShield(enabled bool) (StatusResponse, error) {
	c.Logf("Built-in Zero-Trust Firewall is always active (no TUN device, 0 OS ports exposed).")
	return c.getStatus(context.Background()), nil
}

func (c *Controller) autoSelectPeers(ctx context.Context) (StatusResponse, error) {
	c.Logf("Probing public Yggdrasil peers...")
	candidates := peers.FetchPublicPeers(ctx)
	best := peers.ProbePeers(ctx, candidates, 3)
	if len(best) == 0 {
		return StatusResponse{}, fmt.Errorf("no reachable public peers found")
	}

	uris := make([]string, 0, len(best))
	for _, b := range best {
		uris = append(uris, b.URI)
		c.Logf("Fastest peer: %s (%dms)", b.URI, b.LatencyMs)
	}

	c.mu.Lock()
	c.cfg.CustomPeers = uris
	_ = config.Save(c.cfg)
	c.mu.Unlock()

	if c.node.IsRunning() {
		_ = c.node.Stop()
		_ = c.node.Start(uris)
	}
	return c.getStatus(ctx), nil
}

func (c *Controller) addPeer(ctx context.Context, uri string) (StatusResponse, error) {
	uri = strings.TrimSpace(uri)
	if uri == "" {
		return StatusResponse{}, fmt.Errorf("peer URI cannot be empty")
	}
	c.mu.Lock()
	c.cfg.CustomPeers = append(c.cfg.CustomPeers, uri)
	_ = config.Save(c.cfg)
	c.mu.Unlock()

	if c.node.IsRunning() {
		if err := c.node.AddPeer(uri); err != nil {
			c.Logf("AddPeer failed: %v", err)
		}
	}
	c.Logf("Added peer: %s", uri)
	return c.getStatus(ctx), nil
}

func (c *Controller) removePeer(ctx context.Context, uri string) (StatusResponse, error) {
	c.mu.Lock()
	filtered := make([]string, 0, len(c.cfg.CustomPeers))
	for _, p := range c.cfg.CustomPeers {
		if p != uri {
			filtered = append(filtered, p)
		}
	}
	c.cfg.CustomPeers = filtered
	_ = config.Save(c.cfg)
	c.mu.Unlock()

	if c.node.IsRunning() {
		_ = c.node.RemovePeer(uri)
	}
	c.Logf("Removed peer: %s", uri)
	return c.getStatus(ctx), nil
}

func (c *Controller) disconnectAll(ctx context.Context) (StatusResponse, error) {
	c.setAction("Disconnecting...")
	defer c.setAction("Idle")

	if mumble.IsRunning() {
		c.Logf("Closing Mumble gracefully...")
		if err := mumble.CloseGracefully(); err != nil {
			c.Logf("Warning: close Mumble: %v", err)
		}
	}
	c.clientTun.Stop()
	c.hostFwd.Stop()
	if server.IsRunning() {
		c.Logf("Stopping local Mumble Server...")
		_ = server.Stop()
	}
	if c.node.IsRunning() {
		c.Logf("Stopping built-in Yggdrasil...")
		_ = c.node.Stop()
	}
	c.Logf("Disconnected cleanly.")
	return c.getStatus(ctx), nil
}

func (c *Controller) cleanShutdown(ctx context.Context) (StatusResponse, error) {
	c.setAction("Shutting down cleanly...")
	c.mu.Lock()
	cfg := c.cfg
	c.mu.Unlock()
	_ = config.Save(cfg)

	if mumble.IsRunning() {
		c.Logf("Closing Mumble gracefully...")
		if err := mumble.CloseGracefully(); err != nil {
			c.Logf("Warning: close Mumble: %v", err)
		}
	}
	c.clientTun.Stop()
	c.hostFwd.Stop()
	if server.IsRunning() {
		c.Logf("Stopping local Mumble Server...")
		_ = server.Stop()
	}
	if c.node.IsRunning() {
		c.Logf("Stopping built-in Yggdrasil...")
		_ = c.node.Stop()
	}
	c.Logf("Clean shutdown complete.")
	st := c.getStatus(ctx)

	if c.hooks.Quit != nil {
		go func() {
			time.Sleep(350 * time.Millisecond)
			c.hooks.Quit()
		}()
	}
	return st, nil
}

func (c *Controller) activeHostPort(cfg config.AppConfig) int {
	if !server.IsRunning() {
		return 0
	}
	p, err := strconv.Atoi(strings.TrimSpace(cfg.HostPort))
	if err != nil || p <= 0 || p > 65535 {
		return 64738
	}
	return p
}

func (c *Controller) startServer(ctx context.Context) (StatusResponse, error) {
	c.setAction("Starting Server...")
	defer c.setAction("Idle")

	if !server.IsInstalled() {
		return StatusResponse{}, fmt.Errorf("Mumble Server is not installed yet")
	}

	if !c.node.IsRunning() {
		c.Logf("Starting built-in Yggdrasil for hosted server...")
		c.mu.Lock()
		peersList := c.cfg.CustomPeers
		c.mu.Unlock()
		if err := c.node.Start(peersList); err != nil {
			return StatusResponse{}, err
		}
	}

	c.mu.Lock()
	cfg := c.cfg
	changed := false
	if strings.TrimSpace(cfg.HostPassword) == "" {
		if pw, err := server.GeneratePassword(16); err == nil {
			cfg.HostPassword = pw
			changed = true
			c.Logf("Generated random server password via %s.", server.PasswordGenMethod())
		}
	}
	if strings.TrimSpace(cfg.HostSuperUserPass) == "" {
		if pw, err := server.GeneratePassword(16); err == nil {
			cfg.HostSuperUserPass = pw
			changed = true
			c.Logf("Generated random SuperUser password via %s.", server.PasswordGenMethod())
		}
	}
	if changed {
		c.cfg = cfg
		_ = config.Save(cfg)
	}
	c.mu.Unlock()

	dir, err := config.ConfigDir()
	if err != nil {
		return StatusResponse{}, err
	}
	iniPath := filepath.Join(dir, "mumble-server.ini")
	dataDir := filepath.Join(dir, "server-data")

	if err := server.WriteServerINI(iniPath, dataDir, server.ServerOptions{
		Port:        cfg.HostPort,
		Password:    cfg.HostPassword,
		MaxUsers:    cfg.HostMaxUsers,
		ServerName:  cfg.HostServerName,
		WelcomeText: cfg.HostWelcomeText,
	}); err != nil {
		return StatusResponse{}, err
	}

	if err := server.Start(iniPath, cfg.HostSuperUserPass); err != nil {
		return StatusResponse{}, err
	}

	p, _ := strconv.Atoi(strings.TrimSpace(cfg.HostPort))
	if p <= 0 {
		p = 64738
	}
	ready := false
	localAddr := fmt.Sprintf("127.0.0.1:%d", p)
	for i := 0; i < 60; i++ {
		if conn, derr := net.DialTimeout("tcp4", localAddr, 150*time.Millisecond); derr == nil {
			_ = conn.Close()
			ready = true
			break
		}
		time.Sleep(150 * time.Millisecond)
	}
	if !ready {
		_ = server.Stop()
		return StatusResponse{}, fmt.Errorf("mumble-server did not start listening on %s", localAddr)
	}

	c.fwPolicy.SetAllowed(cfg.AllowedFriendsIPv6)
	if err := c.hostFwd.Start(c.node, uint16(p), c.fwPolicy); err != nil {
		_ = server.Stop()
		return StatusResponse{}, err
	}
	c.Logf("Mumble Server bound to 127.0.0.1:%d and exposed ONLY via built-in Yggdrasil firewall.", p)
	return c.getStatus(ctx), nil
}

func (c *Controller) stopServer(ctx context.Context) (StatusResponse, error) {
	c.setAction("Stopping Server...")
	defer c.setAction("Idle")

	c.hostFwd.Stop()
	if err := server.Stop(); err != nil {
		return StatusResponse{}, err
	}
	c.Logf("Mumble Server stopped.")
	return c.getStatus(ctx), nil
}

func (c *Controller) joinLocalServer(ctx context.Context) (StatusResponse, error) {
	c.mu.Lock()
	cfg := c.cfg
	c.mu.Unlock()

	localCfg := cfg
	localCfg.ServerHost = "127.0.0.1"
	localCfg.ServerPort = cfg.HostPort
	localCfg.ServerPassword = cfg.HostPassword

	uri, err := localCfg.BuildMumbleURI()
	if err != nil {
		return StatusResponse{}, err
	}
	c.Logf("Joining local hosted server -> %s", uri)
	if err := mumble.Launch(uri); err != nil {
		return StatusResponse{}, err
	}
	return c.getStatus(ctx), nil
}

// UninstallRequest controls what gets removed during Uninstall Everything & Leave No Trace.
type UninstallRequest struct {
	RemovePackages   bool `json:"removePackages"`
	RemoveMumbleData bool `json:"removeMumbleData"`
	RemoveAppData    bool `json:"removeAppData"`
	SelfDelete       bool `json:"selfDelete"`
}

func (c *Controller) uninstallAll(ctx context.Context, req UninstallRequest) (StatusResponse, error) {
	c.setAction("Uninstalling...")
	defer c.setAction("Idle")

	if mumble.IsRunning() {
		c.Logf("Closing Mumble gracefully...")
		_ = mumble.CloseGracefully()
	}
	c.clientTun.Stop()
	c.hostFwd.Stop()
	if server.IsRunning() {
		c.Logf("Stopping Mumble Server...")
		_ = server.Stop()
	}
	if c.node.IsRunning() {
		c.Logf("Stopping built-in Yggdrasil...")
		_ = c.node.Stop()
	}

	cleanupLegacyOSFirewall()

	if req.RemovePackages {
		if err := server.Uninstall(ctx, func(s string) { c.Logf("%s", s) }); err != nil {
			c.Logf("Server uninstall note: %v", err)
		}
		if err := mumble.Uninstall(ctx, req.RemoveMumbleData, func(s string) { c.Logf("%s", s) }); err != nil {
			c.Logf("Mumble uninstall note: %v", err)
		}
	} else if req.RemoveMumbleData {
		mumble.RemoveUserData(func(s string) { c.Logf("%s", s) })
	}

	if req.RemoveAppData {
		if dir, err := config.ConfigDir(); err == nil {
			_ = os.RemoveAll(dir)
			c.Logf("Removed YggMumble data folder: %s", dir)
		}
	}

	st := c.getStatus(ctx)

	if req.SelfDelete {
		c.Logf("Scheduling self-delete and exiting...")
		if exe, err := os.Executable(); err == nil {
			scheduleSelfDelete(exe)
		}
		if c.hooks.Quit != nil {
			go func() {
				time.Sleep(400 * time.Millisecond)
				c.hooks.Quit()
			}()
		}
	}
	return st, nil
}
