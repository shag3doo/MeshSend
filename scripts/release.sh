#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "$0")/.." && pwd)"
export PATH="$HOME/.local/flutter/bin:$HOME/.local/go/bin:$HOME/go/bin:$PATH"

mode="${1:-local}"

run_tests() {
  echo "==> Running full Go + Flutter test suite..."
  (cd "${ROOT_DIR}" && make test-all)
}

rebuild_local() {
  run_tests
  echo "==> Rebuilding local CLI, C-ABI, cross-platform CLIs, Windows zip, and macOS DMG..."
  (cd "${ROOT_DIR}" && make build && make cabi-mac && make package-cli && make package-dmg)

  # Refresh Windows CLI zip bundle
  local out="${ROOT_DIR}/dist/meshsend-windows-amd64.zip"
  local stage
  stage="$(mktemp -d)"
  cp "${ROOT_DIR}/dist/meshsend-windows-amd64.exe" "${stage}/meshsend.exe"
  cp "${ROOT_DIR}/deploy/windows/install.ps1" "${stage}/install.ps1"
  rm -f "${out}"
  (cd "${stage}" && zip -q -r "${out}" .)
  rm -rf "${stage}"

  echo "==> All local binaries updated:"
  ls -lh "${ROOT_DIR}/bin" "${ROOT_DIR}/dist"
}

cut_release() {
  local tag="$1"
  local summary="${2:-}"
  if [[ ! "${tag}" =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ ]]; then
    echo "error: release tag must match vX.Y.Z (got: ${tag})" >&2
    exit 1
  fi
  local ver="${tag#v}"

  run_tests

  echo "==> Bumping version to ${ver}..."
  python3 - "${ROOT_DIR}" "${ver}" "${summary}" <<'PY'
import datetime, pathlib, re, sys
root, ver, summary = pathlib.Path(sys.argv[1]), sys.argv[2], sys.argv[3].strip()

def sub_file(rel, pattern, repl):
    p = root / rel
    text = p.read_text()
    new = re.sub(pattern, repl, text)
    if new != text:
        p.write_text(new)

sub_file("app/pubspec.yaml", r"(?m)^version:\s*[0-9]+\.[0-9]+\.[0-9]+\+[0-9]+", f"version: {ver}+1")
sub_file("app/lib/main.dart", r"const _appVersion = '[0-9]+\.[0-9]+\.[0-9]+';", f"const _appVersion = '{ver}';")
sub_file("deploy/windows/meshsend.iss", r'#define MyAppVersion "[0-9]+\.[0-9]+\.[0-9]+"', f'#define MyAppVersion "{ver}"')
sub_file("README.md", r"MeshSend-Setup-[0-9]+\.[0-9]+\.[0-9]+-x64\.exe", f"MeshSend-Setup-{ver}-x64.exe")
sub_file("README.md", r"MeshSend-[0-9]+\.[0-9]+\.[0-9]+-macOS-arm64\.dmg", f"MeshSend-{ver}-macOS-arm64.dmg")
sub_file("README.md", r"MeshSend-[0-9]+\.[0-9]+\.[0-9]+-linux-x86_64\.AppImage", f"MeshSend-{ver}-linux-x86_64.AppImage")

cl = root / "CHANGELOG.md"
if cl.exists():
    txt = cl.read_text()
    if f"## [{ver}]" not in txt:
        today = datetime.date.today().isoformat()
        note = summary if summary else "Maintenance release."
        entry = f"## [{ver}] - {today}\n### Changed\n- {note}\n\n"
        txt = re.sub(r"(?m)(^## \[)", entry + r"\1", txt, count=1)
        cl.write_text(txt)
PY

  local tag_msg="Release ${tag}"
  if [[ -n "${summary}" ]]; then
    tag_msg="Release ${tag}: ${summary}"
  fi

  echo "==> Committing, creating annotated tag ${tag}, and pushing to trigger GitHub Actions release..."
  (
    cd "${ROOT_DIR}"
    git add -A
    git diff --cached --quiet || git commit -m "${tag_msg}"
    git push origin main
    git tag -af "${tag}" -m "${tag_msg}"
    git push -f origin "${tag}"
  )
  echo "==> Triggered GitHub Release ${tag} (Windows EXE + macOS DMG + Linux AppImage + CLIs)."
}

case "${mode}" in
  local) rebuild_local ;;
  v*)    cut_release "${mode}" "${2:-}" ;;
  *)
    echo "Usage:" >&2
    echo "  $0 local                     # Test & rebuild all local binaries" >&2
    echo "  $0 vX.Y.Z [\"Release note\"]   # Test, bump version, update CHANGELOG, tag & push" >&2
    exit 1
    ;;
esac
