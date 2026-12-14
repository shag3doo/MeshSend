<p align="center">
  <img src="docs/social-preview.png" alt="MeshSend Banner" width="760" />
</p>

# <img src="docs/meshsend-icon.png" width="32" align="absmiddle" alt="MeshSend Icon" /> MeshSend

**Cross-platform, account-optional file and text sharing** that unifies **LAN mDNS speed**, **Tailscale tailnet convenience**, and **Tailcat's zero-account P2P NAT traversal** — with automatic smart multi-send routing (`Direct`, `LAN Hub Relay`, and `Stripe-and-Swap`).

- **Repository**: https://github.com/shag3doo/MeshSend
- **Downloads (Windows Installer & Binaries)**: https://github.com/shag3doo/MeshSend/releases
- **License**: [GNU General Public License v3.0](LICENSE)

## Install

### Windows (Zero Dependencies)
1. Download **`MeshSend-Setup-0.1.15-x64.exe`** from [GitHub Releases](https://github.com/shag3doo/MeshSend/releases).
2. Double-click to install the native Flutter GUI (`meshsend_app.exe`), `libmeshsend.dll`, and CLI (`meshsend.exe`), with optional Explorer right-click **"Send with MeshSend"** and `PATH` integration.

### macOS (Zero Dependencies)
1. Download **`MeshSend-0.1.15-macOS-arm64.dmg`** from [GitHub Releases](https://github.com/shag3doo/MeshSend/releases).
2. Open the `.dmg` and drag **MeshSend.app** into **Applications**.
*(Or build from source: `make build` for CLI / `make run-macos` for GUI.)*

### Linux (Universal AppImage)
1. Download **`MeshSend-0.1.15-linux-x86_64.AppImage`** from [GitHub Releases](https://github.com/shag3doo/MeshSend/releases).
2. Make it executable and run:
   ```bash
   chmod +x MeshSend-*.AppImage
   ./MeshSend-*.AppImage
   ```
*(Works on Ubuntu, Fedora, Arch, Mint, SteamOS, etc. — or build CLI from source with `make build`.)*

---

## Architecture

```
┌────────────────────────────────────────────────────────────────────┐
│  Clients                                                           │
│  • CLI (cmd/meshsend) — macOS, Linux, Windows                      │
│  • Flutter UI (app/)  — Dart FFI (ffigen + NativeCallable.listener)│
└───────────────────────────────┬────────────────────────────────────┘
                                │ Direct Go call / C-ABI (cabi/cabi.go)
┌───────────────────────────────▼────────────────────────────────────┐
│  Go Core Library (core/)                                           │
│  • Discovery: mDNS (_meshsend._tcp.local) + Tailnet LocalAPI       │
│               + Tailcat (tc... / meshsend://tc...)                 │
│  • Router:    Route Priority (LAN > Tailnet > Tailcat > DERP)      │
│               Smart Multi-Send (Direct / HubRelay / StripeAndSwap) │
│  • Transfer:  Chunked HTTP/1.1 (/v1/offer, /v1/chunk, /v1/swap,    │
│               /v1/relay) + Ephemeral TLS 1.3 + SHA-256 + Resume    │
└────────────────────────────────────────────────────────────────────┘
```

### Repository Layout

| Path | Purpose |
|---|---|
| `SPEC.md` | Consolidated product & technical specification |
| `core/` | Unified Go core: config, ephemeral TLS 1.3, mDNS + Tailnet discovery, Tailcat transport, smart multi-send router, chunked HTTP/1.1 transfer engine, and `-race` tests |
| `cabi/` | `cgo` C-ABI (`libmeshsend`) exporting `meshsend_start`, `meshsend_stop`, `meshsend_list_peers`, `meshsend_send`, `meshsend_send_text`, `meshsend_free_string` |
| `cmd/meshsend/` | Configurable cross-platform CLI (`serve`, `peers`, `send`, `genkey`, `config`) |
| `app/` | Flutter FFI client (`ffigen` bindings, isolate-safe `NativeCallable.listener` progress streams, unified peer picker, QR generator/scanner, FFI & widget tests) |
| `deploy/derper/` | Self-hosted Tailscale `derper` Dockerfile, Docker Compose, and `derpmap.example.json` |
| `scripts/package.sh` | Cross-platform packaging for CLI binaries, `.xcframework`, Android `.so`, Linux `.so`, and Windows `.dll` |

---

## Prerequisites & Dependencies

| Component | Required For | Install |
|---|---|---|
| **Go 1.25+** | Core library, CLI, C-ABI builds | https://go.dev/dl/ |
| **Flutter 3.19+ (Dart 3.3+)** | Flutter app, `ffigen`, Flutter tests | https://docs.flutter.dev/get-started/install |
| **Xcode + CocoaPods** *(macOS)* | Running/packaging macOS & iOS apps / `.xcframework` | Mac App Store + `gem install cocoapods` |
| **Android Studio / NDK** | Building Android app & `.so` ABIs | https://developer.android.com/studio |
| **MinGW-w64** *(optional)* | Cross-compiling `libmeshsend.dll` from macOS/Linux | `brew install mingw-w64` |
| **Docker** *(optional)* | Running a self-hosted `derper` relay | https://docs.docker.com/get-docker/ |

---

## Quickstart (CLI)

Build the CLI:

```bash
make build
```

### 1. Start a Receiver

```bash
# LAN + Tailnet receiver (ephemeral TLS 1.3)
./bin/meshsend serve --yes

# With optional PIN and Tailcat zero-account P2P/DERP address (meshsend://tc...)
./bin/meshsend serve --yes --pin 4242 --tailcat

# With a self-hosted DERP relay and persistent allowlist
./bin/meshsend genkey
./bin/meshsend serve --tailcat --derpmap-url https://derp.example.com/derpmap.json --allow nodekey:...
```

### 2. Discover Peers

```bash
./bin/meshsend peers
./bin/meshsend peers --json
```

Discovered devices are deduplicated by persistent `device_id` (UUID) and ranked by route priority:
`LAN` → `Tailnet` → `Tailcat P2P` → `DERP`.

### 3. Send Files, Text, or Stdin

```bash
# Send to a LAN peer by display name (auto-resolved via mDNS) or IP[:port]
./bin/meshsend send --to "MacBook-Air" ./photo.jpg ./notes.txt
./bin/meshsend send --to 192.168.1.42 --pin 4242 ./archive.zip

# Send text or piped stdin
./bin/meshsend send --to "MacBook-Air" --text "hello from MeshSend"
echo "piped snippet" | ./bin/meshsend send --to 127.0.0.1:53417 --stdin

# Send over Tailcat (zero Tailscale account required)
./bin/meshsend send --to "meshsend://tc..." ./SPEC.md

# Smart Multi-Send to 2+ peers (auto-selects direct, hub-relay, or stripe-and-swap)
./bin/meshsend send --to 192.168.1.42 --to 100.64.0.12 --to 100.64.0.15 ./large-video.mp4

# Resume an interrupted transfer using the same session ID
./bin/meshsend send --session my-session-1 --to 192.168.1.42 ./large-video.mp4
```

### 4. Persistent Configuration

Config is stored at `~/.config/meshsend/config.json` (or `$MESHSEND_CONFIG` / `--config <path>`):

```bash
./bin/meshsend config show
./bin/meshsend config set display_name "Studio-Mac"
./bin/meshsend config set output_dir "$HOME/Downloads"
./bin/meshsend config set wired true
./bin/meshsend config set derpmap_url "https://derp.example.com/derpmap.json"
```

---

## Smart Multi-Send Routing

For transfers **>= 25 MB** to **>= 2 peers**, `core.SelectTransferMode` automatically chooses:

| Mode | Condition | Behavior |
|---|---|---|
| `ModeDirect` | 1-to-1, `< 25 MB`, or all peers on LAN | Direct parallel fan-out (avoids Wi-Fi airtime contention on LAN) |
| `ModeHubRelay` | Mixed LAN + remote peers | Uploads **1x** to the fastest/wired LAN peer, which relays to remote peers via `POST /v1/relay/{session}` |
| `ModeStripeAndSwap` | All recipients remote | Sender uploads **1x total** by striping 2 MB chunks round-robin; peers swap missing chunks directly via `POST /v1/swap/{session}` + `GET /v1/chunk/{session}/{index}` |

---

## Flutter FFI Client (`app/`)

Build the native library, fetch Flutter dependencies, and run tests:

```bash
make cabi-mac
cd app
flutter pub get
flutter test
```

Regenerate Dart FFI bindings after editing `cabi/cabi.go`:

```bash
make ffigen
```

To generate platform runner directories (`macos/`, `ios/`, `android/`, `linux/`, `windows/`) and launch the desktop/mobile app once Xcode / Android Studio are installed:

```bash
cd app
flutter create . --platforms=macos,ios,android,linux,windows
flutter run -d macos
```

---

## Self-Hosted DERP Relay (`deploy/derper/`)

To keep high-throughput Tailcat relay traffic and metadata on your own infrastructure:

1. Point a DNS A/AAAA record (e.g., `derp.example.com`) to your server with TCP `80`, `443` and UDP `3478` open.
2. Start `derper`:
   ```bash
   cd deploy/derper
   DERP_HOSTNAME=derp.example.com docker compose up -d
   ```
3. Host a `derpmap.json` based on `deploy/derper/derpmap.example.json` (e.g., at `https://derp.example.com/derpmap.json`).
4. Pass `--derpmap-url https://derp.example.com/derpmap.json` to `meshsend serve` and `meshsend send` (or persist it via `meshsend config set derpmap_url ...`).

---

## Cross-Platform Packaging

```bash
# Pure-Go cross-compiled CLI binaries (macOS arm64/amd64, Linux amd64/arm64, Windows amd64)
make package-cli

# Native shared libraries for Flutter FFI
make cabi-mac             # bin/libmeshsend.dylib + bin/libmeshsend.h
make package-xcframework  # dist/libmeshsend.xcframework (requires Xcode)
make package-android      # dist/android/<abi>/libmeshsend.so (requires ANDROID_NDK_HOME)
make package-win          # dist/windows/libmeshsend.dll (requires mingw-w64)
```

---

## Testing

Run the complete Go (`-race`) + Flutter (FFI bridge + widget) test suite:

```bash
make test-all
```

---

## Support

If MeshSend saves you time, consider supporting development:

- **[Buy Me a Coffee](https://buymeacoffee.com/karlbasaong)** (`buymeacoffee.com/karlbasaong`)

<a href="https://buymeacoffee.com/karlbasaong">
  <img src="docs/buymeacoffee-qr.png" width="180" alt="Buy Me a Coffee QR Code" />
</a>

---

## License

MeshSend is free software licensed under the **GNU General Public License v3.0 (GPLv3)** — see [LICENSE](LICENSE) for details.

---

## Code Signing Policy

Free code signing is provided by [SignPath.io](https://signpath.io/), with a certificate by [SignPath Foundation](https://signpath.org/) (pending onboarding approval).

- **Committers & Reviewers**: [@shag3doo](https://github.com/shag3doo)
- **Approvers**: [@shag3doo](https://github.com/shag3doo)
- **Privacy**: MeshSend does not collect telemetry, analytics, or transfer files through any central MeshSend server. All builds are produced transparently from this public repository via GitHub Actions.
