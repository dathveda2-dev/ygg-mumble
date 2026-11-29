package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"ygg-mumble-win/internal/config"
	"ygg-mumble-win/internal/firewall"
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
	}
	if err != nil {
		c.Logf("Warning: failed to load config: %v", err)
	} else {
		c.Logf("YggMumble ready.")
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
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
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
		return c.installAll(ctx)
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
	case "reinstallYggdrasil":
		if err := yggdrasil.InstallLatest(ctx, func(s string) { c.Logf("%s", s) }); err != nil {
			return nil, err
		}
		return c.getStatus(ctx), nil
	case "reinstallMumble":
		if err := mumble.Install(ctx, func(s string) { c.Logf("%s", s) }); err != nil {
			return nil, err
		}
		return c.getStatus(ctx), nil
	case "resetYggConfig":
		c.mu.Lock()
		cfg := c.cfg
		c.mu.Unlock()
		if err := yggdrasil.ResetConfig(cfg.CustomPeers, cfg.AdminListen); err != nil {
			return nil, err
		}
		_ = yggdrasil.RestartService()
		c.Logf("Yggdrasil config reset and service restarted.")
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

	yggInst := yggdrasil.IsInstalled()
	yggStat := yggdrasil.ServiceStatus()
	mumbleInst := mumble.IsInstalled()
	mumbleRun := mumble.IsRunning()
	shield := firewall.IsShieldEnabled()

	var self yggdrasil.SelfInfo
	var peerList []yggdrasil.PeerInfo
	connected := 0

	if yggStat == "running" {
		admin := &yggdrasil.AdminClient{Endpoint: cfg.AdminListen}
		if s, err := admin.GetSelf(ctx); err == nil {
			self = s
		}
		if p, err := admin.GetPeers(ctx); err == nil {
			peerList = p
			for _, item := range p {
				if item.Up {
					connected++
				}
			}
		}
	}

	var serverPing int64 = -1
	if yggStat == "running" && strings.TrimSpace(cfg.ServerHost) != "" {
		host := strings.Trim(strings.TrimSpace(cfg.ServerHost), "[]")
		port := cfg.ServerPort
		if port == "" {
			port = "64738"
		}
		start := time.Now()
		d := net.Dialer{Timeout: 1500 * time.Millisecond}
		if conn, err := d.DialContext(ctx, "tcp", net.JoinHostPort(host, port)); err == nil {
			conn.Close()
			serverPing = time.Since(start).Milliseconds()
			if serverPing < 1 {
				serverPing = 1
			}
		}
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
	_ = yggdrasil.SetAutoStart(cfg.AutoStartYggdrasil)
	c.Logf("Settings saved.")
	return c.getStatus(context.Background()), nil
}

func (c *Controller) installAll(ctx context.Context) (StatusResponse, error) {
	c.Logf("Starting one-click setup...")

	if !yggdrasil.IsInstalled() {
		if err := yggdrasil.InstallLatest(ctx, func(s string) { c.Logf("%s", s) }); err != nil {
			return StatusResponse{}, err
		}
	} else {
		c.Logf("Yggdrasil is already installed.")
	}

	c.mu.Lock()
	cfg := c.cfg
	c.mu.Unlock()

	selectedPeers := cfg.CustomPeers
	if cfg.AutoSelectPeers || len(selectedPeers) == 0 {
		c.Logf("Finding fastest public Yggdrasil peers...")
		candidates := peers.FetchPublicPeers(ctx)
		best := peers.ProbePeers(ctx, candidates, 3)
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

	if err := yggdrasil.EnsureConfig(selectedPeers, cfg.AdminListen); err != nil {
		c.Logf("Warning: EnsureConfig: %v", err)
	}

	if cfg.FirewallShield {
		if err := firewall.EnableShield(c.activeHostPort(cfg)); err != nil {
			c.Logf("Warning: Firewall shield: %v", err)
		} else {
			c.Logf("Windows Firewall Shield enabled (inbound 200::/7 blocked).")
		}
	}

	_ = yggdrasil.SetAutoStart(cfg.AutoStartYggdrasil)
	if err := yggdrasil.RestartService(); err != nil {
		c.Logf("Warning: Start Yggdrasil: %v", err)
	} else {
		c.Logf("Yggdrasil service is running.")
	}

	if !mumble.IsInstalled() {
		if err := mumble.Install(ctx, func(s string) { c.Logf("%s", s) }); err != nil {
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

	if cfg.FirewallShield && !firewall.IsShieldEnabled() {
		if err := firewall.EnableShield(c.activeHostPort(cfg)); err != nil {
			c.Logf("Warning: Firewall shield: %v", err)
		} else {
			c.Logf("Windows Firewall Shield enabled.")
		}
	}

	if yggdrasil.IsInstalled() && yggdrasil.ServiceStatus() != "running" {
		c.Logf("Starting Yggdrasil service...")
		if err := yggdrasil.StartService(); err != nil {
			return StatusResponse{}, err
		}
	}

	uri, err := cfg.BuildMumbleURI()
	if err != nil {
		return StatusResponse{}, err
	}

	c.Logf("Launching Mumble -> %s", uri)
	if err := mumble.Launch(uri); err != nil {
		return StatusResponse{}, err
	}
	return c.getStatus(ctx), nil
}

func (c *Controller) toggleYggdrasil() (StatusResponse, error) {
	if yggdrasil.ServiceStatus() == "running" {
		c.Logf("Stopping Yggdrasil service...")
		if err := yggdrasil.StopService(); err != nil {
			return StatusResponse{}, err
		}
	} else {
		c.Logf("Starting Yggdrasil service...")
		if err := yggdrasil.StartService(); err != nil {
			return StatusResponse{}, err
		}
	}
	return c.getStatus(context.Background()), nil
}

func (c *Controller) setFirewallShield(enabled bool) (StatusResponse, error) {
	c.mu.Lock()
	cfg := c.cfg
	c.mu.Unlock()
	if enabled {
		if err := firewall.EnableShield(c.activeHostPort(cfg)); err != nil {
			return StatusResponse{}, err
		}
		c.Logf("Windows Firewall Shield enabled.")
	} else {
		if err := firewall.DisableShield(); err != nil {
			return StatusResponse{}, err
		}
		c.Logf("Windows Firewall Shield disabled.")
	}
	c.mu.Lock()
	c.cfg.FirewallShield = enabled
	_ = config.Save(c.cfg)
	c.mu.Unlock()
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
	cfg := c.cfg
	_ = config.Save(cfg)
	c.mu.Unlock()

	if err := yggdrasil.EnsureConfig(uris, cfg.AdminListen); err != nil {
		c.Logf("Warning: updating yggdrasil.conf: %v", err)
	}
	if yggdrasil.ServiceStatus() == "running" {
		_ = yggdrasil.RestartService()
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
	cfg := c.cfg
	_ = config.Save(cfg)
	c.mu.Unlock()

	if yggdrasil.ServiceStatus() == "running" {
		admin := &yggdrasil.AdminClient{Endpoint: cfg.AdminListen}
		if err := admin.AddPeer(ctx, uri); err != nil {
			c.Logf("Admin addPeer failed: %v", err)
		}
	}
	_ = yggdrasil.EnsureConfig(cfg.CustomPeers, cfg.AdminListen)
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
	cfg := c.cfg
	_ = config.Save(cfg)
	c.mu.Unlock()

	if yggdrasil.ServiceStatus() == "running" {
		admin := &yggdrasil.AdminClient{Endpoint: cfg.AdminListen}
		_ = admin.RemovePeer(ctx, uri)
	}
	_ = yggdrasil.EnsureConfig(cfg.CustomPeers, cfg.AdminListen)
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
	if server.IsRunning() {
		c.Logf("Stopping local Mumble Server...")
		_ = server.Stop()
	}
	if yggdrasil.ServiceStatus() == "running" {
		c.Logf("Stopping Yggdrasil service...")
		if err := yggdrasil.StopService(); err != nil {
			c.Logf("Warning: stop Yggdrasil: %v", err)
		}
	}
	c.Logf("Disconnected cleanly (Firewall Shield remains active).")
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
	if server.IsRunning() {
		c.Logf("Stopping local Mumble Server...")
		_ = server.Stop()
	}
	if yggdrasil.ServiceStatus() == "running" {
		c.Logf("Stopping Yggdrasil service...")
		if err := yggdrasil.StopService(); err != nil {
			c.Logf("Warning: stop Yggdrasil: %v", err)
		}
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

	if yggdrasil.IsInstalled() && yggdrasil.ServiceStatus() != "running" {
		c.Logf("Starting Yggdrasil service for hosted server...")
		if err := yggdrasil.StartService(); err != nil {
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

	if cfg.FirewallShield {
		p, _ := strconv.Atoi(strings.TrimSpace(cfg.HostPort))
		if p <= 0 {
			p = 64738
		}
		if err := firewall.EnableShield(p); err != nil {
			c.Logf("Warning: Firewall shield: %v", err)
		} else {
			c.Logf("Firewall Shield updated: allowing Mumble Server port %d (TCP/UDP).", p)
		}
	}

	if err := server.Start(iniPath, cfg.HostSuperUserPass); err != nil {
		return StatusResponse{}, err
	}
	c.Logf("Mumble Server started on port %s.", cfg.HostPort)
	return c.getStatus(ctx), nil
}

func (c *Controller) stopServer(ctx context.Context) (StatusResponse, error) {
	c.setAction("Stopping Server...")
	defer c.setAction("Idle")

	if err := server.Stop(); err != nil {
		return StatusResponse{}, err
	}
	c.Logf("Mumble Server stopped.")

	c.mu.Lock()
	cfg := c.cfg
	c.mu.Unlock()
	if cfg.FirewallShield {
		_ = firewall.EnableShield(0)
	}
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
