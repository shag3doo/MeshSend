# Changelog

All notable changes to **MeshSend** are documented here.

## [0.1.15] - 2026-12-13
### Changed
- Fix persisted PIN display in Settings, add pre-send PIN field, and improve failed send/PIN error notifications

## [0.1.14] - 2026-12-13
### Changed
- Add pipelined Stripe-and-Swap mesh, 4-chunk concurrency, auto ModeDirect fallback, and Pause/Resume

## [0.1.13] - 2026-12-13
### Changed
- Replace app icon with original wireframe M mesh identity across all platforms

## [0.1.12] - 2026-12-13
### Changed
- Add custom MeshSend app icon across macOS, Windows, Linux, and docs

## [0.1.11] - 2026-12-13
### Added
- Built-in auto-updater checking GitHub Releases on startup and from Settings, with SHA-256 verification and one-click install (silent in-place upgrade on Windows, atomic self-replace on Linux AppImage, auto-mount `.dmg` on macOS).
- Per-platform `SHA256SUMS-*.txt` checksums and automated release notes from `CHANGELOG.md` in GitHub Releases.

## [0.1.10] - 2026-12-13
### Fixed
- Windows **Show in Folder** now passes `/select,` and the normalized file path as separate arguments to `explorer.exe`, opening the exact download folder and highlighting the file even when paths contain spaces.

## [0.1.9] - 2026-12-13
### Added
- Visible app version badge (`vX.Y.Z`) in the top bar.
### Fixed
- Moved Settings, PIN Prompt, and Send Text dialogs to stateful widgets to eliminate `_dependents.isEmpty` assertion errors on dialog close.

## [0.1.8] - 2026-12-13
### Security
- Stopped broadcasting `tailcat_addr` (`tc...`) over LAN mDNS/UDP beacons and `/v1/info`.
- Added LAN TLS certificate fingerprint pinning (`fp=`) and `PeerRegistry` anti-spoofing.
- Added per-session auth tokens (`X-MeshSend-Token`) and SSRF target validation for `SwapPeers` / `RelayTargets`.
- Added per-IP PIN brute-force rate limiting (5 failed attempts -> 60s lockout).
- Prevented silent file overwrites by auto-numbering duplicate filenames (`file (1).ext`).
- Capped per-chunk RAM buffer (16 MB; unlimited total file size), added idle staging cleanup, and bounded C-ABI event queues.
- Replaced Windows Explorer `cmd.exe /k` context menu with direct `meshsend.exe send-prompt "%1"`.

## [0.1.7] - 2026-12-13
### Added
- Universal Linux `AppImage` (`MeshSend-x.y.z-linux-x86_64.AppImage`) in GitHub Releases.

## [0.1.6] - 2026-12-13
### Added
- Receiver PIN configuration in Settings with `PIN On` badge and automatic PIN prompt when sending.
- Live file receiving progress bar and Received Files inbox with **Copy Path** and **Show in Folder**.

## [0.1.5] - 2026-12-13
### Fixed
- Hidden Windows console window when polling `tailscale.exe status --json` (`HideWindow: true`).
- Multi-route badges (`LAN`, `Tailnet`, `Tailcat P2P`) displayed together on deduplicated peers.

## [0.1.4] - 2026-12-13
### Fixed
- Changed default port from `53317` to `53417` (with automatic config migration) to avoid colliding with LocalSend.

## [0.1.3] - 2026-12-13
### Fixed
- Bound LAN mDNS across all active IPv4 multicast interfaces plus UDP `53417` subnet broadcast fallback.
- Increased Tailnet `/v1/info` probe timeout to 2s and added manual LAN/Tailnet IP entry in the QR pairing sheet.

## [0.1.2] - 2026-12-13
### Added
- `GET /v1/info` probing so only Tailnet machines running MeshSend appear (and deduplicate cleanly with LAN).
- Automatic stale-peer pruning (15s TTL) and GNU GPLv3 license.

## [0.1.1] - 2026-12-13
### Added
- Renamed app title to **MeshSend**, added Buy Me a Coffee link & QR code, configurable download folder, and copyable Received Text inbox.
- Fixed Windows Flutter CI setup via direct official archive download.

## [0.1.0] - 2026-12-13
### Added
- Initial MeshSend MVP: Go native core (`libmeshsend`), CLI (`serve`, `peers`, `send`, `genkey`, `config`), smart multi-send (`ModeDirect`, `ModeHubRelay`, `ModeStripeAndSwap`), Tailcat P2P/DERP, Flutter FFI client, and self-hosted `derper` Docker Compose.
