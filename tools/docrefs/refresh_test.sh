#!/bin/sh
# refresh_test.sh — offline functional tests for tools/docrefs/refresh.sh.
#
# Three file:// fixture probes (no network, no new dependency):
#   1. cache hit   -> exit 0, NO artifact dir created
#   2. changed     -> exit 1, artifact written for the changed ref only,
#                     lock file byte-identical before/after (never updated)
#   3. fetch fail  -> exit 2, NO artifact dir created
#
# All scratch lives in a fresh system temp dir (mktemp -d), removed by the
# trap. The FAUST_DOCREFS_REFS / FAUST_DOCREFS_LOCK / FAUST_DOCREFS_ARTIFACT_DIR
# env overrides keep refresh.sh from reading the tracked files or writing the
# worktree's docs/ai/doc-refs/ during the test.
#
# Exit: 0 when every assertion passes, 1 otherwise.

set -u

SCRIPT_DIR=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd) || exit 2
REFRESH="$SCRIPT_DIR/refresh.sh"
[ -f "$REFRESH" ] || { echo "refresh_test.sh: refresh.sh not found next to this test" >&2; exit 2; }

# sha256 helper matching refresh.sh's tool detection.
if command -v sha256sum >/dev/null 2>&1; then
  sha256_of() { sha256sum "$1" | awk '{print $1}'; }
elif command -v shasum >/dev/null 2>&1; then
  sha256_of() { shasum -a 256 "$1" | awk '{print $1}'; }
else
  echo "refresh_test.sh: sha256sum or shasum is required" >&2
  exit 2
fi

SCRATCH=$(mktemp -d) || exit 2
trap 'rm -rf "$SCRATCH"' EXIT HUP INT TERM

failures=0
pass() { echo "PASS: $1"; }
fail() { echo "FAIL: $1" >&2; failures=$((failures + 1)); }
expect_exit() {
  # expect_exit <label> <expected> <actual>
  if [ "$2" = "$3" ]; then
    pass "$1 (exit $3)"
  else
    fail "$1: expected exit $2, got $3"
  fi
}

# --- fixtures: two bodies + generated refs/lock pair -------------------------
printf 'body A line one\nbody A line two\n' > "$SCRATCH/body-a"
printf 'body B line one\nbody B line two\n' > "$SCRATCH/body-b"
printf 'tampered content\n' > "$SCRATCH/tampered"
SHA_A=$(sha256_of "$SCRATCH/body-a")
SHA_B=$(sha256_of "$SCRATCH/body-b")
SHA_T=$(sha256_of "$SCRATCH/tampered")

# Generated in the exact format refresh.sh's POSIX-sh parser expects:
# one key/value pair per line, 2-space indent, no double quotes in values.
cat > "$SCRATCH/refs.json" <<EOF
{
  "\$comment": "test fixture refs",
  "refs": [
    {
      "id": "ref-a",
      "url": "file://$SCRATCH/body-a",
      "claim": "fixture claim A"
    },
    {
      "id": "ref-b",
      "url": "file://$SCRATCH/body-b",
      "claim": "fixture claim B"
    }
  ]
}
EOF

cat > "$SCRATCH/lock.json" <<EOF
{
  "\$comment": "test fixture lock",
  "algorithm": "sha256",
  "entries": {
    "ref-a": {
      "url": "file://$SCRATCH/body-a",
      "sha256": "$SHA_A",
      "fetched_at": "2026-01-01T00:00:00Z",
      "status": "ok"
    },
    "ref-b": {
      "url": "file://$SCRATCH/body-b",
      "sha256": "$SHA_B",
      "fetched_at": "2026-01-01T00:00:00Z",
      "status": "ok"
    }
  }
}
EOF

# --- probe 1: cache hit -> exit 0, no artifact dir ---------------------------
echo "== probe 1: cache hit =="
out1="$SCRATCH/probe1.log"
FAUST_DOCREFS_REFS="$SCRATCH/refs.json" \
FAUST_DOCREFS_LOCK="$SCRATCH/lock.json" \
FAUST_DOCREFS_ARTIFACT_DIR="$SCRATCH/artifacts-hit" \
  sh "$REFRESH" > "$out1" 2>&1
rc=$?
expect_exit "probe 1 cache hit" 0 "$rc"
if [ -e "$SCRATCH/artifacts-hit" ]; then
  fail "probe 1: artifact dir must NOT exist on cache hit"
else
  pass "probe 1: no artifact dir created"
fi
if grep -q "CACHE-HIT ref-a" "$out1" && grep -q "CACHE-HIT ref-b" "$out1"; then
  pass "probe 1: both refs reported as cache hits"
else
  fail "probe 1: expected CACHE-HIT for ref-a and ref-b"
fi

# --- probe 2: changed -> exit 1, artifact for changed ref, lock untouched ----
echo "== probe 2: changed =="
sed "s/$SHA_A/$SHA_T/" "$SCRATCH/lock.json" > "$SCRATCH/lock-tampered.json"
out2="$SCRATCH/probe2.log"
LOCK_BEFORE=$(sha256_of "$SCRATCH/lock-tampered.json")
FAUST_DOCREFS_REFS="$SCRATCH/refs.json" \
FAUST_DOCREFS_LOCK="$SCRATCH/lock-tampered.json" \
FAUST_DOCREFS_ARTIFACT_DIR="$SCRATCH/artifacts-changed" \
  sh "$REFRESH" > "$out2" 2>&1
rc=$?
expect_exit "probe 2 changed" 1 "$rc"
LOCK_AFTER=$(sha256_of "$SCRATCH/lock-tampered.json")
if [ "$LOCK_BEFORE" = "$LOCK_AFTER" ]; then
  pass "probe 2: lock file byte-identical before/after (never updated)"
else
  fail "probe 2: lock file was modified by refresh.sh"
fi
if [ -f "$SCRATCH/artifacts-changed/ref-a.md" ]; then
  pass "probe 2: artifact written for the changed ref (ref-a.md)"
else
  fail "probe 2: expected artifact ref-a.md for the changed ref"
fi
if [ ! -e "$SCRATCH/artifacts-changed/ref-b.md" ]; then
  pass "probe 2: no artifact for the unchanged ref (ref-b.md)"
else
  fail "probe 2: unexpected artifact ref-b.md for the unchanged ref"
fi

# --- probe 3: fetch failure -> exit 2, no artifact dir -----------------------
echo "== probe 3: fetch failure =="
sed "s|file://$SCRATCH/body-b|file://$SCRATCH/does-not-exist-b|" \
  "$SCRATCH/refs.json" > "$SCRATCH/refs-bad.json"
out3="$SCRATCH/probe3.log"
FAUST_DOCREFS_REFS="$SCRATCH/refs-bad.json" \
FAUST_DOCREFS_LOCK="$SCRATCH/lock.json" \
FAUST_DOCREFS_ARTIFACT_DIR="$SCRATCH/artifacts-fail" \
  sh "$REFRESH" > "$out3" 2>&1
rc=$?
expect_exit "probe 3 fetch failure" 2 "$rc"
if [ -e "$SCRATCH/artifacts-fail" ]; then
  fail "probe 3: artifact dir must NOT exist on fetch failure"
else
  pass "probe 3: no artifact dir created"
fi
if grep -q "FETCH-FAIL ref-b" "$out3"; then
  pass "probe 3: failed ref reported as FETCH-FAIL"
else
  fail "probe 3: expected FETCH-FAIL for ref-b"
fi

# --- summary ------------------------------------------------------------------
echo
if [ "$failures" -eq 0 ]; then
  echo "refresh_test.sh: all probes passed"
  exit 0
fi
echo "refresh_test.sh: $failures assertion(s) failed" >&2
exit 1