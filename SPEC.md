# MeshSend — Consolidated Requirements Specification

## 1. Product Overview

MeshSend is a cross-platform, account-optional file and text sharing app that unifies local-network speed, Tailscale tailnet convenience, and Tailcat's zero-account P2P NAT traversal into a single interface—with automatic one-shot multi-send routing.

- **Target Platforms**: macOS, Windows, Linux, iOS, and Android (plus optional WASM web receiver via Tailcat).
- **Architecture**: Single Flutter UI communicating over Dart FFI (`ffigen`) with a unified Go native core (`libmeshsend`) that bundles Tailcat, Tailscale `tsnet`/LocalAPI, and mDNS.

## 2. Discovery & Pairing Requirements

- **Unified Peer List**: Deduplicate discovered devices by a persistent `device_id` (UUID) and display one entry per device with a live route badge (`LAN`, `Tailnet`, `Tailcat P2P`, `DERP`).
- **Tier 1 — LAN Discovery**: Advertise and browse via mDNS (`_meshsend._tcp.local`) on the local subnet, carrying `device_id`, display name, port, wired/wireless hint, and optional `tc...` address.
- **Tier 2 — Tailnet Discovery**:
  - **Desktop (macOS/Linux/Windows)**: Query the local `tailscaled` Unix socket / `localhost:41642` (`GET /localapi/v0/status`) to list online tailnet peers with zero API keys.
  - **Mobile (iOS/Android)**: Support optional embedded `tsnet` (userspace Tailscale node) or manual `100.x.y.z` / MagicDNS targets when OS sandboxing blocks access to the system Tailscale socket.
- **Tier 3 — Ad-Hoc Remote (Tailcat)**: Generate ephemeral `tc...` addresses and QR codes (`meshsend://tc...`) for external recipients without a Tailscale account, plus persistent `genkey` + `--allow` allowlists for saved contacts.

## 3. Transfer Engine & Smart Multi-Send

- **Route Priority**: Dial peers in order:
  1. LAN Direct TCP
  2. Tailnet IP (`100.x.y.z`)
  3. Tailcat P2P UDP
  4. Self-Hosted DERP Relay
- **Automatic Transfer Mode Selection** (for transfers >= 25 MB to >= 2 peers):
  - **Direct Fan-Out (`ModeDirect`)**: Used for 1-to-1 sends, files < 25 MB, or when all selected peers are on the same LAN/Wi-Fi (avoids Wi-Fi airtime contention).
  - **LAN Hub Relay (`ModeHubRelay`)**: Used in mixed topologies (at least one peer on LAN, others remote). Sender uploads 1x over LAN to the fastest/wired local peer, which fans out to remote peers.
  - **Stripe-and-Swap (`ModeStripeAndSwap`)**: Used when all recipients are remote (Tailnet/Tailcat). Sender uploads 1x total by striping fixed-size chunks (e.g., 2 MB) round-robin across peers, and peers swap missing chunks directly over their fastest mutual link.
- **Transfer Protocol**: Chunked streaming HTTP/1.1 over the selected socket with `POST /v1/offer` (manifest: file list, sizes, chunk size, BLAKE3/SHA-256 hashes), receiver accept/decline, `PUT /v1/chunk/{session}/{index}`, and byte-range resume on reconnect.

## 4. Security, Privacy & Infrastructure

- **End-to-End Encryption**: Tailnet and Tailcat connections are WireGuard-encrypted at the transport layer; LAN Direct connections use ephemeral TLS (with optional receiver PIN/confirmation).
- **Self-Hosted Relay Option**: Support a custom `--derpmap-url` pointing to a self-hosted `derper` instance so high-throughput transfers and relay metadata never touch Tailscale's public Tailcat relays.
- **Zero Persistent Telemetry**: No central coordination server or cloud storage required for core transfers.

## 5. Platform & Smart-Home Integrations

- **OS Share Targets**: Android Share Intent, iOS Share Extension, macOS/Windows/Linux system tray and file-context send.

## 6. MVP Milestones

1. **Core Go Library (`libmeshsend`)**: Implement mDNS + LocalAPI discovery, Tailcat pipe, C-ABI (`cgo`), and `ModeDirect` / `ModeStripeAndSwap` chunk server.
2. **Flutter FFI Client**: Wire `ffigen` bindings, isolate-safe `NativePort` progress streams, unified peer picker, and QR scanner/generator.
3. **Self-Hosted DERP & Packaging**: Deploy custom `derper` Docker Compose config and bundle `.xcframework` (macOS/iOS), `.so` (Android/Linux), and `.dll` (Windows).

## 7. Configurable CLI

- Configurable command-line client for Windows, macOS, and Linux.
