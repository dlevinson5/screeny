#!/usr/bin/env sh
# screeny.sh — Download and install screeny on Linux (including Raspberry Pi) and macOS.
#
# Quick install:
#   curl -fsSL https://raw.githubusercontent.com/dlevinson5/screeny/main/screeny.sh | sh
#
# Options (pass via `sh -s -- <args>`):
#   --prefix DIR      Install directory (default: /usr/local/bin or ~/.local/bin)
#   --version TAG     Release tag to install (default: latest)
#   --repo OWNER/REPO GitHub repository (default: dlevinson5/screeny)
#   --source          Build from GitHub source tarball using Go instead of downloading binary
#   -h, --help        Show this help message

set -eu

REPO="${SCREENY_REPO:-dlevinson5/screeny}"
VERSION="${SCREENY_VERSION:-latest}"
INSTALL_DIR="${SCREENY_INSTALL_DIR:-}"
FORCE_SOURCE=0

usage() {
  cat <<'USAGE'
screeny installer

Usage:
  curl -fsSL https://raw.githubusercontent.com/dlevinson5/screeny/main/screeny.sh | sh
  curl -fsSL https://raw.githubusercontent.com/dlevinson5/screeny/main/screeny.sh | sh -s -- [options]

Options:
  --prefix DIR       Install binary into DIR (default: /usr/local/bin if writable/sudo, else ~/.local/bin)
  --version TAG      Install a specific release tag (e.g. v1.0.0) or "latest" (default: latest)
  --repo OWNER/REPO  GitHub repository slug (default: dlevinson5/screeny)
  --source           Download source tarball and build locally with Go
  -h, --help         Show this help
USAGE
}

log() {
  printf '%s\n' "$*"
}

err() {
  printf 'screeny.sh: %s\n' "$*" >&2
  exit 1
}

need_cmd() {
  command -v "$1" >/dev/null 2>&1 || err "required command not found: $1"
}

while [ $# -gt 0 ]; do
  case "$1" in
    --prefix)
      [ $# -ge 2 ] || err "--prefix requires a directory argument"
      INSTALL_DIR="$2"
      shift 2
      ;;
    --version)
      [ $# -ge 2 ] || err "--version requires a tag argument"
      VERSION="$2"
      shift 2
      ;;
    --repo)
      [ $# -ge 2 ] || err "--repo requires OWNER/REPO"
      REPO="$2"
      shift 2
      ;;
    --source)
      FORCE_SOURCE=1
      shift
      ;;
    -h|--help)
      usage
      exit 0
      ;;
    *)
      err "unknown option: $1 (try --help)"
      ;;
  esac
done

need_cmd curl
need_cmd tar
need_cmd uname

detect_os() {
  os="$(uname -s | tr '[:upper:]' '[:lower:]')"
  case "$os" in
    linux) printf 'linux' ;;
    darwin) printf 'darwin' ;;
    *) err "unsupported operating system: $os (supported: linux, darwin)" ;;
  esac
}

detect_arch() {
  arch="$(uname -m)"
  case "$arch" in
    x86_64|amd64) printf 'amd64' ;;
    aarch64|arm64) printf 'arm64' ;;
    armv7l|armv7*) printf 'armv7' ;;
    armv6l|armv6*) printf 'armv6' ;;
    *) err "unsupported CPU architecture: $arch (supported: amd64, arm64, armv7l, armv6l)" ;;
  esac
}

verify_sha256() {
  archive_path="$1"
  archive_name="$2"
  checksum_file="$3"

  expected="$(awk -v f="$archive_name" '$2 == f || $2 == ("./" f) { print $1; exit }' "$checksum_file")"
  [ -n "$expected" ] || return 0

  if command -v sha256sum >/dev/null 2>&1; then
    actual="$(sha256sum "$archive_path" | awk '{print $1}')"
  elif command -v shasum >/dev/null 2>&1; then
    actual="$(shasum -a 256 "$archive_path" | awk '{print $1}')"
  else
    log "Warning: neither sha256sum nor shasum found; skipping checksum verification."
    return 0
  fi

  if [ "$actual" != "$expected" ]; then
    err "checksum mismatch for $archive_name (expected $expected, got $actual)"
  fi
  log "Verified SHA-256 checksum."
}

choose_install_dir() {
  if [ -n "$INSTALL_DIR" ]; then
    printf '%s' "$INSTALL_DIR"
    return
  fi
  if [ -d "/usr/local/bin" ] && [ -w "/usr/local/bin" ]; then
    printf '/usr/local/bin'
  elif [ "$(id -u)" -eq 0 ]; then
    printf '/usr/local/bin'
  elif command -v sudo >/dev/null 2>&1 && [ -t 0 ]; then
    printf '/usr/local/bin'
  else
    printf '%s/.local/bin' "$HOME"
  fi
}

install_binary() {
  bin_src="$1"
  dest_dir="$2"
  dest_bin="${dest_dir}/screeny"

  if [ -d "$dest_dir" ] && [ -w "$dest_dir" ]; then
    cp "$bin_src" "$dest_bin"
    chmod 0755 "$dest_bin"
  elif mkdir -p "$dest_dir" 2>/dev/null && [ -w "$dest_dir" ]; then
    cp "$bin_src" "$dest_bin"
    chmod 0755 "$dest_bin"
  elif command -v sudo >/dev/null 2>&1; then
    log "Installing to ${dest_dir} (requires sudo)..."
    sudo mkdir -p "$dest_dir"
    sudo cp "$bin_src" "$dest_bin"
    sudo chmod 0755 "$dest_bin"
  else
    err "cannot write to ${dest_dir}; re-run with --prefix ~/.local/bin or sudo"
  fi
}

build_from_source() {
  tmp_dir="$1"
  out_bin="$2"
  need_cmd go

  if [ "$VERSION" = "latest" ]; then
    src_url="https://github.com/${REPO}/archive/refs/heads/main.tar.gz"
  else
    src_url="https://github.com/${REPO}/archive/refs/tags/${VERSION}.tar.gz"
  fi

  log "Downloading source archive from ${src_url}..."
  src_tgz="${tmp_dir}/source.tar.gz"
  curl -fsSL "$src_url" -o "$src_tgz" || err "failed to download source archive from ${src_url}"

  src_extract="${tmp_dir}/src"
  mkdir -p "$src_extract"
  tar -xzf "$src_tgz" -C "$src_extract"

  # Locate extracted repo directory containing go.mod
  repo_dir="$(find "$src_extract" -maxdepth 2 -name go.mod -print | head -n 1)"
  [ -n "$repo_dir" ] || err "go.mod not found in downloaded source archive"
  repo_dir="$(dirname "$repo_dir")"

  log "Building screeny in pure Go (CGO_ENABLED=0)..."
  (cd "$repo_dir" && CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o "$out_bin" ./src)
}

OS="$(detect_os)"
ARCH="$(detect_arch)"
DEST_DIR="$(choose_install_dir)"

TMP_DIR="$(mktemp -d 2>/dev/null || mktemp -d -t screeny)"
trap 'rm -rf "$TMP_DIR"' EXIT INT TERM

BIN_PATH="${TMP_DIR}/screeny"

if [ "$FORCE_SOURCE" -eq 0 ]; then
  ARCHIVE_NAME="screeny_${OS}_${ARCH}.tar.gz"
  if [ "$VERSION" = "latest" ]; then
    BASE_URL="https://github.com/${REPO}/releases/latest/download"
  else
    BASE_URL="https://github.com/${REPO}/releases/download/${VERSION}"
  fi
  ARCHIVE_URL="${BASE_URL}/${ARCHIVE_NAME}"
  CHECKSUM_URL="${BASE_URL}/checksums.txt"

  log "Downloading ${ARCHIVE_NAME} (${VERSION})..."
  if curl -fsSL "$ARCHIVE_URL" -o "${TMP_DIR}/${ARCHIVE_NAME}" 2>/dev/null; then
    if curl -fsSL "$CHECKSUM_URL" -o "${TMP_DIR}/checksums.txt" 2>/dev/null; then
      verify_sha256 "${TMP_DIR}/${ARCHIVE_NAME}" "$ARCHIVE_NAME" "${TMP_DIR}/checksums.txt"
    fi
    tar -xzf "${TMP_DIR}/${ARCHIVE_NAME}" -C "$TMP_DIR"
    [ -f "$BIN_PATH" ] || err "archive did not contain expected 'screeny' binary"
  else
    log "No prebuilt release found at ${ARCHIVE_URL}."
    if command -v go >/dev/null 2>&1; then
      log "Falling back to building from source with Go..."
      build_from_source "$TMP_DIR" "$BIN_PATH"
    else
      err "no prebuilt release binary available and 'go' is not installed; install Go 1.21+ or publish a release for ${OS}_${ARCH}"
    fi
  fi
else
  build_from_source "$TMP_DIR" "$BIN_PATH"
fi

install_binary "$BIN_PATH" "$DEST_DIR"
log "Installed $("${DEST_DIR}/screeny" -v) to ${DEST_DIR}/screeny"

case ":${PATH}:" in
  *":${DEST_DIR}:"*) ;;
  *)
    log ""
    log "Note: ${DEST_DIR} is not in your PATH. Add it with:"
    log "  export PATH=\"${DEST_DIR}:\$PATH\""
    ;;
esac
