# YggMumble — Private Encrypted Voice Client & Server

**YggMumble** is a unified **Windows & Linux** launcher and host controller for **Mumble** over the **Yggdrasil** encrypted IPv6 mesh network, styled in the **ObsidianCrimson** boxed theme (`#07070a` / `#ff002f`).

It lets you and your friends talk over private, end-to-end encrypted voice chat **with zero port forwarding, zero accounts, and zero third-party VPN dashboards**.

---

## Features

- **Unified Client & Server**: Join a friend's server or host your own Mumble server directly from the same app on both Windows and Linux.
- **No Port Forwarding**: Uses Yggdrasil's global encrypted IPv6 mesh (`200::/7`) over outbound connections to public peers.
- **One-Click Windows Setup**: Automatically downloads and silently installs `yggdrasil-go`, selects the fastest nearby `quic://` / `tls://` peers, enables the Windows Firewall Shield, and installs the Mumble client.
- **Host-Aware Firewall Shield**:
  - **Client mode**: Blocks all unsolicited inbound `200::/7` traffic so your PC is invisible on the public Yggdrasil mesh.
  - **Host mode**: Automatically opens *only* your Mumble Server port (`64738` TCP+UDP by default) while keeping every other port blocked.
- **Secure Random Password Generator**:
  - **Linux**: Uses `openssl rand -base64 32` (with `crypto/rand` fallback).
  - **Windows**: Uses Go `crypto/rand` backed by Windows `BCryptGenRandom` CSPRNG.
- **8-Tile Live Status Grid**: Real-time visibility for Privileges, Yggdrasil Install & Version, Yggdrasil Service, Mesh Peers, Firewall Shield, Mumble Client, Mumble Process, and Voice Server Ping.
- **Disconnect All & Clean Shutdown**: Gracefully closes Mumble, stops the local server (if running), stops Yggdrasil, saves your config, and exits cleanly.

---

## How to Use on Windows

1. **Download**: Grab `YggMumble.exe` from the [GitHub Releases](https://github.com/dathveda2-dev/ygg-mumble/releases) page (single portable executable, no installer needed).
2. **Run as Administrator**: Double-click `YggMumble.exe`. If you see the **Administrator rights recommended** banner, click **Restart as Admin** (required to install Yggdrasil/Mumble and configure Windows Defender Firewall).

### Joining a Friend's Server
1. On the **Simple** tab, click **One-Click Install & Setup** (first time only).
2. Enter your **Nickname**, your friend's **Server Address (Yggdrasil IPv6)**, and **Server Password** (if any).
3. Click **Connect & Join Voice** — YggMumble starts Yggdrasil, ensures the Firewall Shield is active, and launches Mumble straight into the server.

### Hosting a Server on Windows
1. Switch to the **Host Server** tab.
2. Click **Install Mumble Server** (first time only).
3. Set your **Server Name**, **Host Port** (`64738`), and **Max Users**, or click **Generate** to create random **Server** and **SuperUser** passwords.
4. Click **Start Server** — YggMumble writes `mumble-server.ini`, opens only that port in Windows Firewall, and starts `mumble-server.exe`.
5. Click **Copy Invite Details** and send your Yggdrasil IPv6, port, and password to your friends.
6. Click **Join My Own Server** to connect locally.

### Stopping & Exiting
- **Disconnect All**: Gracefully closes Mumble, stops any hosted server, and stops Yggdrasil while keeping the launcher open and Firewall Shield active.
- **Shutdown Cleanly** (top-right): Saves config, closes Mumble, stops the server & Yggdrasil, and exits.

---

## How to Use on Linux (Gentoo & Other Distros)

### 1. Install Dependencies
- **Gentoo**:
  ```bash
  sudo emerge --ask net-vpn/yggdrasil-go net-voip/mumble net-voip/murmur
  ```
- **Debian / Ubuntu**:
  ```bash
  sudo apt install yggdrasil mumble mumble-server
  ```
- **Arch Linux**:
  ```bash
  sudo pacman -S yggdrasil mumble mumble-server
  ```

### 2. Run YggMumble
Download `ygg-mumble-linux` from [Releases](https://github.com/dathveda2-dev/ygg-mumble/releases) (or build from source):
```bash
chmod +x ygg-mumble-linux
./ygg-mumble-linux
```
Open `http://127.0.0.1:8765/` in your browser.
- Supports **OpenRC** (`rc-service` / `rc-update`) and **systemd** (`systemctl`).
- Supports native `mumble` and Flatpak `info.mumble.Mumble`.
- Run with `sudo` / `doas` if you want YggMumble to manage the `yggdrasil` system service and the `nftables` (`inet yggmumble_shield`) firewall table directly.

---

## How It Works (Architecture & Security)

```mermaid
flowchart LR
    UI["ObsidianCrimson UI<br/>(WebView2 on Windows / HTTP on Linux)"] --> CTRL["Go Controller<br/>(internal/app)"]
    CTRL --> YGG["Yggdrasil Node<br/>(200::/7 E2E Encrypted Mesh)"]
    CTRL --> FW["Host-Aware Firewall Shield<br/>(Windows netsh / Linux nftables)"]
    CTRL --> MUM["Mumble Client<br/>(mumble:// URI)"]
    CTRL --> SRV["Mumble Server<br/>(mumble-server / murmurd)"]
    YGG <-->|TCP/UDP 64738| SRV
    YGG <-->|Admin JSON-RPC 127.0.0.1:9001| CTRL
```

- **Host-Aware Firewall Shield**:
  - On Windows, `netsh advfirewall` block rules take precedence over allow rules. When hosting on port `P`, YggMumble blocks TCP & UDP `1-(P-1)` and `(P+1)-65535` on `200::/7` and explicitly allows `P`, ensuring *only* Mumble is reachable.
  - On Linux, YggMumble manages an isolated `nftables` table (`inet yggmumble_shield`) that drops unsolicited `200::/7` packets while allowing `ct state established,related` and (when hosting) `dport P`.
- **Auto-Peer Selection**: Fetches `https://publicpeers.neilalexander.dev/publicnodes.json` (with a built-in curated fallback list), concurrently probes latency, and selects the fastest `quic://` and `tls://` peers.
- **Secure Password Generation**: Uses `openssl rand -base64 32` on Linux and `crypto/rand` (`BCryptGenRandom`) on Windows.

---

## How It's Made & Tech Stack

- **Language**: Pure Go (`CGO_ENABLED=0`) — cross-compiles from Gentoo Linux to Windows `x86_64` with zero C/MinGW dependencies.
- **Windows GUI**: [`github.com/jchv/go-webview2`](https://github.com/jchv/go-webview2) (native Edge WebView2 COM bindings) + `golang.org/x/sys/windows`.
- **Frontend**: Embedded HTML/CSS/JS via Go `embed.FS` (`internal/web/`).

### Building From Source
```bash
git clone https://github.com/dathveda2-dev/ygg-mumble.git
cd ygg-mumble
./build.sh
```
This runs `go test -v ./...`, builds `dist/ygg-mumble-linux`, and cross-compiles `dist/YggMumble.exe`.

---

## Credits & Acknowledgments

- **[Mumble](https://www.mumble.info/)** — Open-source, low-latency VoIP client and server (`murmur`).
- **[Yggdrasil Network](https://yggdrasil-network.github.io/)** (`yggdrasil-go`) & **Neil Alexander** — End-to-end encrypted IPv6 mesh network.
- **[Yggdrasil Public Peers](https://publicpeers.neilalexander.dev/)** — Community node operators providing public QUIC/TLS relays.
- **[go-webview2](https://github.com/jchv/go-webview2)** by `jchv` — Pure-Go WebView2 bindings for Windows.
- **[Go](https://go.dev/)** & **[OpenSSL](https://www.openssl.org/)** — Core toolchain and cryptographic primitives.

---

## License

[MIT](LICENSE)
