#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "$0")/.." && pwd)"
DIST_DIR="${ROOT_DIR}/dist"
mkdir -p "${DIST_DIR}"

cmd="${1:-cli}"

build_cli() {
  echo "==> Building cross-platform CLI binaries..."
  local targets=(
    "darwin arm64 meshsend-darwin-arm64"
    "darwin amd64 meshsend-darwin-amd64"
    "linux amd64 meshsend-linux-amd64"
    "linux arm64 meshsend-linux-arm64"
    "windows amd64 meshsend-windows-amd64.exe"
  )
  for entry in "${targets[@]}"; do
    read -r goos goarch out <<<"${entry}"
    echo "    ${goos}/${goarch} -> dist/${out}"
    (cd "${ROOT_DIR}" && CGO_ENABLED=0 GOOS="${goos}" GOARCH="${goarch}" \
      go build -trimpath -ldflags="-s -w" -o "${DIST_DIR}/${out}" ./cmd/meshsend)
  done
}

build_xcframework() {
  if ! command -v xcodebuild >/dev/null 2>&1; then
    echo "error: xcodebuild not found (install full Xcode from the App Store)" >&2
    exit 1
  fi
  echo "==> Building macOS + iOS libmeshsend.xcframework..."
  local work="${DIST_DIR}/xcbuild"
  rm -rf "${work}" "${DIST_DIR}/libmeshsend.xcframework"
  mkdir -p "${work}/macos" "${work}/ios-arm64" "${work}/ios-sim"

  # macOS (arm64)
  (cd "${ROOT_DIR}" && CGO_ENABLED=1 GOOS=darwin GOARCH=arm64 \
    go build -buildmode=c-archive -o "${work}/macos/libmeshsend.a" ./cabi)

  # iOS device (arm64)
  local ios_sdk ios_cc
  ios_sdk="$(xcrun --sdk iphoneos --show-sdk-path)"
  ios_cc="$(xcrun --sdk iphoneos --find clang)"
  (cd "${ROOT_DIR}" && CGO_ENABLED=1 GOOS=ios GOARCH=arm64 \
    CC="${ios_cc}" CGO_CFLAGS="-isysroot ${ios_sdk} -arch arm64" \
    CGO_LDFLAGS="-isysroot ${ios_sdk} -arch arm64" \
    go build -buildmode=c-archive -o "${work}/ios-arm64/libmeshsend.a" ./cabi)

  # iOS simulator (arm64)
  local sim_sdk sim_cc
  sim_sdk="$(xcrun --sdk iphonesimulator --show-sdk-path)"
  sim_cc="$(xcrun --sdk iphonesimulator --find clang)"
  (cd "${ROOT_DIR}" && CGO_ENABLED=1 GOOS=ios GOARCH=arm64 \
    CC="${sim_cc}" CGO_CFLAGS="-isysroot ${sim_sdk} -arch arm64 -mios-simulator-version-min=14.0" \
    CGO_LDFLAGS="-isysroot ${sim_sdk} -arch arm64 -mios-simulator-version-min=14.0" \
    go build -buildmode=c-archive -o "${work}/ios-sim/libmeshsend.a" ./cabi)

  xcodebuild -create-xcframework \
    -library "${work}/macos/libmeshsend.a" -headers "${work}/macos" \
    -library "${work}/ios-arm64/libmeshsend.a" -headers "${work}/ios-arm64" \
    -library "${work}/ios-sim/libmeshsend.a" -headers "${work}/ios-sim" \
    -output "${DIST_DIR}/libmeshsend.xcframework"
  echo "    created dist/libmeshsend.xcframework"
}

build_android() {
  if [[ -z "${ANDROID_NDK_HOME:-}" ]]; then
    echo "error: set ANDROID_NDK_HOME to your Android NDK path" >&2
    exit 1
  fi
  local host_tag
  host_tag="$(uname -s | tr '[:upper:]' '[:lower:]')-x86_64"
  local bin="${ANDROID_NDK_HOME}/toolchains/llvm/prebuilt/${host_tag}/bin"
  echo "==> Building Android .so libraries..."
  local abis=(
    "arm64 arm64-v8a aarch64-linux-android24-clang"
    "arm armeabi-v7a armv7a-linux-androideabi24-clang"
    "amd64 x86_64 x86_64-linux-android24-clang"
  )
  for entry in "${abis[@]}"; do
    read -r goarch abi cc <<<"${entry}"
    mkdir -p "${DIST_DIR}/android/${abi}"
    echo "    ${abi} -> dist/android/${abi}/libmeshsend.so"
    (cd "${ROOT_DIR}" && CGO_ENABLED=1 GOOS=android GOARCH="${goarch}" CC="${bin}/${cc}" \
      go build -buildmode=c-shared -o "${DIST_DIR}/android/${abi}/libmeshsend.so" ./cabi)
  done
}

build_linux_so() {
  echo "==> Building Linux libmeshsend.so..."
  mkdir -p "${DIST_DIR}/linux"
  (cd "${ROOT_DIR}" && CGO_ENABLED=1 GOOS=linux GOARCH="${GOARCH:-amd64}" \
    go build -buildmode=c-shared -o "${DIST_DIR}/linux/libmeshsend.so" ./cabi)
}

build_win_dll() {
  local cc="${MINGW_CC:-x86_64-w64-mingw32-gcc}"
  if ! command -v "${cc}" >/dev/null 2>&1; then
    echo "error: ${cc} not found (install mingw-w64 to cross-compile Windows DLL)" >&2
    exit 1
  fi
  echo "==> Building Windows libmeshsend.dll..."
  mkdir -p "${DIST_DIR}/windows"
  (cd "${ROOT_DIR}" && CGO_ENABLED=1 GOOS=windows GOARCH=amd64 CC="${cc}" \
    go build -buildmode=c-shared -o "${DIST_DIR}/windows/libmeshsend.dll" ./cabi)
}

build_dmg() {
  echo "==> Building macOS release .app + .dmg..."
  local version="${MESHSEND_VERSION:-0.1.0}"
  local dmg_out="${DIST_DIR}/MeshSend-${version}-macOS-arm64.dmg"
  local stage="${DIST_DIR}/dmg-stage"

  (cd "${ROOT_DIR}" && CGO_ENABLED=1 go build -buildmode=c-shared -o bin/libmeshsend.dylib ./cabi)
  (cd "${ROOT_DIR}/app" && flutter pub get && flutter build macos --release)

  local app_src="${ROOT_DIR}/app/build/macos/Build/Products/Release/meshsend_app.app"
  rm -rf "${stage}" "${dmg_out}"
  mkdir -p "${stage}"
  cp -R "${app_src}" "${stage}/MeshSend.app"
  cp "${ROOT_DIR}/bin/libmeshsend.dylib" "${stage}/MeshSend.app/Contents/Frameworks/"
  xattr -cr "${stage}/MeshSend.app"
  codesign --force --deep --sign - "${stage}/MeshSend.app"
  ln -s /Applications "${stage}/Applications"

  hdiutil create -volname "MeshSend" -srcfolder "${stage}" -ov -format UDZO "${dmg_out}"
  rm -rf "${stage}"
  echo "    created ${dmg_out}"
}

case "${cmd}" in
  cli)         build_cli ;;
  dmg)         build_dmg ;;
  xcframework) build_xcframework ;;
  android)     build_android ;;
  linux-so)    build_linux_so ;;
  win-dll)     build_win_dll ;;
  *)
    echo "Usage: $0 [cli|dmg|xcframework|android|linux-so|win-dll]" >&2
    exit 1
    ;;
esac
