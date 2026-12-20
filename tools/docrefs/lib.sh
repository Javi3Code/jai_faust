#!/bin/sh
# lib.sh — shared helpers for tools/docrefs/refresh.sh and refresh_test.sh.
# Sourced, never executed. Single source of truth for:
#   - the SHA-256 tool detection (sha256sum, else shasum -a 256), so the
#     hashes the test computes are produced by the same tool refresh.sh
#     records in the lock;
#   - the outer per-fetch timeout command (advisory: bound total latency).
#     curl's own flags and user agent are NOT changed here, so the fetched
#     bodies — and therefore the recorded hashes — stay reproducible.
#
# Exposed:
#   DOCREFS_SHA_TOOL    sha256sum | shasum | "" (neither found)
#   DOCREFS_TIMEOUT     timeout  | gtimeout | "" (neither found)
#   sha256_of <file>    prints the lowercase hex SHA-256 of <file>;
#                       returns 2 when no SHA-256 tool is available.

if command -v sha256sum >/dev/null 2>&1; then
  DOCREFS_SHA_TOOL=sha256sum
elif command -v shasum >/dev/null 2>&1; then
  DOCREFS_SHA_TOOL=shasum
else
  DOCREFS_SHA_TOOL=
fi

sha256_of() {
  case "$DOCREFS_SHA_TOOL" in
    sha256sum) sha256sum "$1" | awk '{print $1}' ;;
    shasum)    shasum -a 256 "$1" | awk '{print $1}' ;;
    *)         echo "lib.sh: sha256sum or shasum is required" >&2; return 2 ;;
  esac
}

# GNU coreutils ships `timeout`; Homebrew coreutils on macOS ships
# `gtimeout`. An empty value means neither was found; callers must fail
# loudly rather than fetch unbounded.
if command -v timeout >/dev/null 2>&1; then
  DOCREFS_TIMEOUT=timeout
elif command -v gtimeout >/dev/null 2>&1; then
  DOCREFS_TIMEOUT=gtimeout
else
  DOCREFS_TIMEOUT=
fi