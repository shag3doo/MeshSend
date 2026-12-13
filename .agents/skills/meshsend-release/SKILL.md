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

## 2. Cutting a new public release (Windows `.exe` + macOS `.dmg` + Linux `.AppImage`)
Run when the user asks to publish/upload a new release (always include a short release summary for `CHANGELOG.md` and the annotated tag):

```bash
bash scripts/release.sh vX.Y.Z "Fix/feature summary"
```

This tests, updates `CHANGELOG.md` (if not already edited), bumps versions in `app/pubspec.yaml`, `app/lib/main.dart`, `deploy/windows/meshsend.iss`, and `README.md`, commits, creates an annotated tag `vX.Y.Z`, and pushes to GitHub, triggering `.github/workflows/release.yml` to build and attach:
- `MeshSend-Setup-X.Y.Z-x64.exe` + `SHA256SUMS-windows.txt`
- `MeshSend-X.Y.Z-macOS-arm64.dmg` + `SHA256SUMS-macos.txt`
- `MeshSend-X.Y.Z-linux-x86_64.AppImage` + `SHA256SUMS-linux.txt`
- Standalone CLIs for Windows, macOS, and Linux

## 3. Verifying CI release status
Check the latest GitHub Actions workflow run after pushing a tag:
```bash
curl -fsSL "https://api.github.com/repos/shag3doo/MeshSend/actions/runs?per_page=2"
```

## 4. Pre-Release Checklist (Learned Pitfalls)
- **Always run `make test-all`** (includes `go test -race`, `cabi-mac`, `flutter analyze --no-fatal-infos --no-fatal-warnings`, and `flutter test`) before tagging — unit tests alone do not type-check `app/lib/main.dart`.
- **Always label releases** with a summary (`bash scripts/release.sh vX.Y.Z "Summary"`) so `CHANGELOG.md`, annotated tags, and GitHub Release notes stay in sync.
- **macOS packaging**: `scripts/package.sh dmg` must strip extended attributes (`xattr -cr`) before `codesign --force --deep --sign -`.
- **CI Flutter setup**: Keep direct official Flutter archive downloads in `.github/workflows/release.yml` for Windows/Linux (`subosito/flutter-action@v2` is flaky on Windows runners).
- **Wiki sync**: When user-facing UX, downloads, or security guarantees change, update `docs/wiki/Home.md` and push it to `https://github.com/shag3doo/MeshSend.wiki.git`.
