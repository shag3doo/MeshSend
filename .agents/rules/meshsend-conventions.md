---
trigger: always_on
---

# MeshSend Engineering & Security Guardrails

## Network, Port & Discovery
- **Default port is `53417`** — never revert to `53317` (collides with LocalSend).
- **LAN discovery**: Bind mDNS (`224.0.0.251:5353`) per active IPv4 multicast interface AND broadcast on UDP `53417` subnet broadcast (never `ifi = nil`).
- **Tailnet discovery**: Probe `/v1/info` concurrently so only active MeshSend nodes appear and deduplicate with LAN by real `device_id`; skip probing when `BackendState != "Running"`.
- **No total file-size cap**: Cap per-chunk RAM buffering (`MaxChunkSize`), never impose a total transfer size limit.

## Security Invariants
- **Never broadcast `tailcat_addr` (`tc...`)** in LAN mDNS/UDP beacons or unauthenticated `GET /v1/info` (out-of-band QR/copy only).
- **Never overwrite existing downloads**: Always route final assembly through `uniqueFilePath` (`file (1).ext`).
- **Maintain transport & session hardening**: Pin LAN TLS cert fingerprints (`fp=`), require `X-MeshSend-Token` on chunk/swap/relay endpoints, validate SSRF targets, and keep per-IP PIN brute-force rate limiting.

## Cross-Platform & Flutter FFI Pitfalls
- **Windows child processes**: Always apply `HideWindow: true` (`core/exec_windows.go`) when spawning background CLIs like `tailscale.exe` from GUI apps.
- **Windows Explorer reveal**: Pass `explorer.exe` arguments separately (`['/select,', winPath]` with backslashes), never as one `'/select,$path'` string.
- **Windows shell menus**: Never interpolate filenames through `cmd.exe /k`; invoke `meshsend.exe send-prompt "%1"` directly.
- **Dart `Isolate.run` + FFI**: Keep `Isolate.run` bodies inside top-level functions so closures never capture `this` / `DynamicLibrary`.
- **Flutter dialog controllers**: Own and dispose `TextEditingController` inside a dedicated `StatefulWidget` (`State.dispose`), never right after `await showDialog(...)` (prevents `_dependents.isEmpty` assertions during exit animation).
