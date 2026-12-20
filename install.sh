#!/bin/sh
# install.sh — install a jai_faust release binary without building from source.
#
# POSIX sh, no sudo by default. Usage:
#
#   sh install.sh
#
# Options, both via environment:
#
#   JAI_FAUST_VERSION      release tag to install ("v1.2.3" or "1.2.3").
#                          When unset, the latest release tag is resolved
#                          from the GitHub API.
#   JAI_FAUST_INSTALL_DIR  install directory (default: $HOME/.local/bin).
#
# The script detects OS (Darwin/Linux) and arch (amd64/arm64), downloads the
# matching release asset and SHA256SUMS, verifies the sha256 before installing,
# and writes exactly one file: <install dir>/jai_faust. No telemetry.

set -eu

REPO="Javi3Code/jai_faust"
LATEST_API="https://api.github.com/repos/${REPO}/releases/latest"

die() {
  printf 'install.sh: %s\n' "$*" >&2
  exit 1
}

# fetch URL DEST — curl with a wget fallback. Bounded retry: up to 3 attempts
# with a small backoff (2s, then 4s) so a transient network failure does not
# kill the install; the final failure is loud.
fetch() {
  _url="$1"
  _dest="$2"
  _attempt=1
  while :; do
    if command -v curl >/dev/null 2>&1; then
      curl -fsSL -o "$_dest" "$_url" && return 0
    elif command -v wget >/dev/null 2>&1; then
      wget -q -O "$_dest" "$_url" && return 0
    else
      die "neither curl nor wget is available"
    fi
    if [ "$_attempt" -ge 3 ]; then
      die "download failed after 3 attempts: $_url"
    fi
    sleep $(( _attempt * 2 ))
    _attempt=$((_attempt + 1))
  done
}

# detect_platform — sets OS and ARCH from uname; fails loudly otherwise.
detect_platform() {
  case "$(uname -s)" in
    Darwin) OS=darwin ;;
    Linux)  OS=linux ;;
    *) die "unsupported OS: $(uname -s) (expected Darwin or Linux)" ;;
  esac
  case "$(uname -m)" in
    x86_64|amd64)  ARCH=amd64 ;;
    arm64|aarch64) ARCH=arm64 ;;
    *) die "unsupported architecture: $(uname -m) (expected x86_64/amd64 or arm64/aarch64)" ;;
  esac
}

# resolve_tag — sets TAG to a v-prefixed release tag, from JAI_FAUST_VERSION
# when set, otherwise from the latest release via the GitHub API (no jq:
# tag_name is extracted with sed).
resolve_tag() {
  if [ -n "${JAI_FAUST_VERSION:-}" ]; then
    TAG="${JAI_FAUST_VERSION#v}"
  else
    _body="$WORK_DIR/latest.json"
    fetch "$LATEST_API" "$_body"
    TAG=$(sed -n 's/.*"tag_name": *"\([^"]*\)".*/\1/p' "$_body" | head -n 1)
    [ -n "$TAG" ] || die "could not resolve a latest release tag from $LATEST_API"
    TAG="${TAG#v}"
  fi
  # The tag is interpolated into a URL and a filename: reject anything but
  # [0-9A-Za-z._-] (no `/`, no shell metacharacters).
  case "$TAG" in
    "") die "empty version" ;;
    *[!0-9A-Za-z._-]*) die "invalid version '$TAG': expected v1.2.3 or 1.2.3" ;;
  esac
  TAG="v${TAG}"
}

# verify_checksum ASSET — compares the asset's sha256 against the matching
# line in $WORK_DIR/SHA256SUMS. Fails loudly on a missing entry or mismatch;
# nothing is installed when this fails.
verify_checksum() {
  _asset="$1"
  _expected=$(awk -v f="$_asset" '$2 == f { print $1; exit }' "$WORK_DIR/SHA256SUMS")
  [ -n "$_expected" ] || die "no checksum entry for $_asset in SHA256SUMS"
  if command -v sha256sum >/dev/null 2>&1; then
    _actual=$(sha256sum "$WORK_DIR/$_asset" | awk '{print $1}')
  elif command -v shasum >/dev/null 2>&1; then
    _actual=$(shasum -a 256 "$WORK_DIR/$_asset" | awk '{print $1}')
  else
    die "neither sha256sum nor shasum is available"
  fi
  [ "$_expected" = "$_actual" ] || die "checksum mismatch for $_asset: expected $_expected, got $_actual"
}

main() {
  detect_platform
  WORK_DIR=$(mktemp -d)
  trap 'rm -rf "$WORK_DIR" "${_tmp:-}"' EXIT INT TERM
  resolve_tag
  ASSET="jai_faust_${TAG}_${OS}_${ARCH}"
  BASE="https://github.com/${REPO}/releases/download/${TAG}"
  fetch "${BASE}/${ASSET}" "$WORK_DIR/$ASSET"
  fetch "${BASE}/SHA256SUMS" "$WORK_DIR/SHA256SUMS"
  verify_checksum "$ASSET"
  INSTALL_DIR="${JAI_FAUST_INSTALL_DIR:-$HOME/.local/bin}"
  mkdir -p "$INSTALL_DIR"
  DEST="$INSTALL_DIR/jai_faust"
  # Overwriting an existing install is intended: this is the upgrade path.
  # The write is atomic — a temp file in the destination directory is filled
  # first and moved over the destination — so a failed or interrupted copy
  # never leaves a truncated binary or destroys a working install.
  _tmp=$(mktemp "$INSTALL_DIR/.jai_faust.XXXXXX")
  cp "$WORK_DIR/$ASSET" "$_tmp"
  chmod 0755 "$_tmp"
  mv "$_tmp" "$DEST"
  printf 'installed %s (%s)\n' "$DEST" "$TAG"
}

# Test hook: source this file with JAI_FAUST_LIB_ONLY=1 to exercise the
# functions above (platform mapping, tag resolution, checksum verification)
# without running the install.
if [ "${JAI_FAUST_LIB_ONLY:-0}" != "1" ]; then
  main "$@"
fi
