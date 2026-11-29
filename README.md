# YggMumble — Private Encrypted Voice Client & Server

**YggMumble** is a unified **Windows & Linux** launcher and host controller for **Mumble** with a **built-in userspace Yggdrasil node (`yggdrasil-go` + `gVisor` netstack)** and a **built-in zero-trust firewall**, styled in the **ObsidianCrimson** boxed theme (`#07070a` / `#ff002f`).

It lets you and your friends talk over private, end-to-end encrypted voice chat **with zero port forwarding, zero accounts, zero TUN devices, and zero OS firewall required**.

---

## Features

- **Built-In Userspace Yggdrasil + Zero-Trust Firewall**:
  - Runs `yggdrasil-go` and `gVisor` netstack **completely inside the app**—no `tun0`/Wintun driver, no root/Admin needed for networking, and no OS firewall (`nftables`/`netsh`) required.
  - **Client Mode**: Binds `127.0.0.1:<ephemeral>` (TCP+UDP) and forwards outbound-only to your friend's Yggdrasil IPv6. 100% of inbound `200::/7` traffic is dropped.
  - **Host Mode**: Binds `mumble-server` / `murmurd` strictly to `127.0.0.1` and exposes *only* your Mumble port (TCP+UDP) through the built-in Yggdrasil forwarder, with an optional **Allowed Friends IPv6 Allowlist** and live **Allowed / Blocked** counters.
- **Unified Client & Server**: Join a friend's server or host your own Mumble server from the same app on both Windows and Linux.
- **Direct Download (No Package Manager)**:
  - **Windows**: Unpacks official Mumble Client & Server MSIs portably into `%APPDATA%\YggMumble\portable\` without `winget` or Admin rights.
  - **Linux**: Installs Mumble Client via user Flatpak (`--user`) without `emerge`/`apt`/`pacman` or root.
- **Secure Random Password Generator**:
  - **Linux**: Uses `openssl rand -base64 32` (with `crypto/rand` fallback).
  - **Windows**: Uses Go `crypto/rand` backed by Windows `BCryptGenRandom` CSPRNG.
- **8-Tile Live Status Grid**: Real-time visibility for Privileges, Yggdrasil Built-in status, Mesh Peers, Built-In Firewall, Mumble Client, Mumble Process, and Voice Server Ping.
- **Disconnect All & Clean Shutdown**: Gracefully closes Mumble, stops any hosted server, stops the embedded Yggdrasil node, saves your config, and exits cleanly.

---

## How to Use on Windows

1. **Download**: Grab `YggMumble.exe` from the [GitHub Releases](https://github.com/dathveda2-dev/ygg-mumble/releases) page.
2. **Joining a Friend's Server**:
   - On the **Simple** tab, click **One-Click Install & Setup** (uses `winget` / MSI) or **Direct Download (No Package Manager)** (portable unpack, no Admin needed).
   - Enter your **Nickname**, your friend's **Server Address (Yggdrasil IPv6)**, and **Server Password** (if any).
   - Click **Connect & Join Voice**.
3. **Hosting a Server on Windows**:
   - Switch to the **Host Server** tab and click **Install Mumble Server** (or **Direct Download (No Package Manager)**).
   - Set your **Server Name**, **Host Port** (`64738`), and **Max Users**, or click **Generate** for random **Server** and **SuperUser** passwords.
   - Click **Start Server**, then **Copy Invite Details** to share your Yggdrasil IPv6, port, and password.

---

## How to Use on Linux (Gentoo & Other Distros)

No `yggdrasil-go` system package or OS firewall is required—Yggdrasil and the firewall are built into `ygg-mumble-linux`.

1. **Download** `ygg-mumble-linux` from [Releases](https://github.com/dathveda2-dev/ygg-mumble/releases) (or build from source):
   ```bash
   chmod +x ygg-mumble-linux
   ./ygg-mumble-linux
   ```
2. Open `http://127.0.0.1:8765/` in your browser.
3. Click **One-Click Install & Setup** (prompts via Polkit `pkexec` for `emerge`/`apt-get`/`pacman`/`dnf`) or **Direct Download (No Package Manager)** (uses user Flatpak).
   - *Note for Linux Server Hosting*: Upstream Mumble discontinued prebuilt static Linux server binaries after 1.3.x, so hosting on Linux uses your distro's `murmurd` / `mumble-server` package (e.g. `net-voip/murmur` on Gentoo).

---

## How It Works (Architecture & Security)

```mermaid
flowchart LR
    UI["ObsidianCrimson UI<br/>(WebView2 on Windows / HTTP on Linux)"] --> CTRL["Go Controller<br/>(internal/app)"]
    CTRL --> NODE["Embedded Yggdrasil Core<br/>(yggdrasil-go v0.5.15)"]
    NODE <-->|ipv6rwc| NET["gVisor Userspace Netstack<br/>(Zero TUN / Zero OS Firewall)"]
    NET -->|Client Outbound Tunnel| MUM["Mumble Client<br/>(127.0.0.1:ephemeral)"]
    NET -->|Host Allowlist Forwarder| SRV["Mumble Server<br/>(127.0.0.1:64738)"]
```

- **Auto-Peer Selection**: Fetches `https://publicpeers.neilalexander.dev/publicnodes.json` (with a built-in curated fallback list), concurrently probes latency, and connects to the fastest `quic://` and `tls://` peers.
- **Persistent Identity**: Your Ed25519 private key is stored in `ygg-key.json` inside your config directory (`%APPDATA%\YggMumble\` on Windows, `~/.config/ygg-mumble/` on Linux) so your `200::/7` IPv6 address stays permanent.

---

## Building From Source

```bash
git clone https://github.com/dathveda2-dev/ygg-mumble.git
cd ygg-mumble
./build.sh
```
This runs `go test -v ./...`, builds `dist/ygg-mumble-linux`, and cross-compiles `dist/YggMumble.exe` (`CGO_ENABLED=0 GOOS=windows GOARCH=amd64`).

---

## Credits & Acknowledgments

- **[Mumble](https://www.mumble.info/)** — Open-source, low-latency VoIP client and server (`murmur`).
- **[Yggdrasil Network](https://yggdrasil-network.github.io/)** (`yggdrasil-go`) & **Neil Alexander** — End-to-end encrypted IPv6 mesh network.
- **[gVisor](https://gvisor.dev/)** (`gvisor.dev/gvisor/pkg/tcpip`) — Userspace TCP/IP network stack enabling zero-TUN isolation.
- **[Yggdrasil Public Peers](https://publicpeers.neilalexander.dev/)** — Community node operators providing public QUIC/TLS relays.
- **[go-webview2](https://github.com/jchv/go-webview2)** by `jchv` — Pure-Go WebView2 bindings for Windows.
- **[Go](https://go.dev/)** & **[OpenSSL](https://www.openssl.org/)** — Core toolchain and cryptographic primitives.

---

## License

[MIT](LICENSE)
