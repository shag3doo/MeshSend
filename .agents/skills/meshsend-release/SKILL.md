---
name: meshsend-release
description: >-
  Rebuild, verify, and release all MeshSend binaries (Go CLI, libmeshsend C-ABI,
  cross-platform CLIs, macOS DMG, and GitHub Actions Windows EXE + macOS DMG
  releases). Activate whenever code changes in core/, cabi/, cmd/, or app/
  require updating binaries or cutting a new versioned release.
---

# MeshSend Binary Rebuild & Release Procedure

Use `scripts/release.sh` as the single source of truth so binaries never drift from source.

## 1. Local rebuild after code changes
Run when the user asks to rebuild or refresh local binaries:

```bash
bash scripts/release.sh local
```

This runs:
1. `make test-all` (Go `-race` tests + `bin/libmeshsend.dylib` + Flutter FFI & widget tests)
2. `make build` (`bin/meshsend`)
3. `make package-cli` (`dist/meshsend-{darwin,linux,windows}-*`) + `dist/meshsend-windows-amd64.zip`
4. `make package-dmg` (`dist/MeshSend-<version>-macOS-arm64.dmg`)

If `cabi/cabi.go` changed, also regenerate Dart bindings before rebuilding:
```bash
make ffigen
```

## 2. Cutting a new public release (Windows `.exe` + macOS `.dmg`)
Run when the user asks to publish/upload a new release (e.g. `v0.1.1`):

```bash
bash scripts/release.sh vX.Y.Z
```

This tests, bumps versions in `app/pubspec.yaml`, `deploy/windows/meshsend.iss`, and `README.md`, commits, tags `vX.Y.Z`, and pushes to GitHub, triggering `.github/workflows/release.yml` to build and attach:
- `MeshSend-Setup-X.Y.Z-x64.exe`
- `MeshSend-X.Y.Z-macOS-arm64.dmg`
- `meshsend-windows-amd64.exe` & `meshsend-darwin-arm64`

## 3. Verifying CI release status
Check the latest GitHub Actions workflow run after pushing a tag:
```bash
curl -fsSL "https://api.github.com/repos/shag3doo/MeshSend/actions/runs?per_page=2"
```
