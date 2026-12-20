#!/bin/sh
# refresh_test.sh — offline functional tests for tools/docrefs/refresh.sh.
#
# Probes (all file:// fixtures, no network, no new dependency):
#   1. cache hit        -> exit 0, NO artifact dir created
#   2. changed          -> exit 1, artifact written for the changed ref only,
#                         lock file byte-identical before/after (never updated)
#   2b. bounded excerpt -> the artifact keeps id/claim/old+new hash and at
#                         most the first 512 bytes of the body; the tail of a
#                         >512-byte body must NOT be persisted verbatim
#   3. fetch fail       -> exit 2, NO artifact dir created
#   4. lock status typo ("OK")            -> exit 2, loud validation error
#   5. fetch-failed WITH a sha256         -> exit 2 (presence rule)
#   6. ok WITH sha256 null                 -> exit 2 (presence rule)
#   7. refs entry with an unexpected key   -> exit 2
#   8. lock entry missing the status field -> exit 2
#   9. ref id absent from the lock         -> exit 2
#  10. fetch-failed with sha256 null       -> exit 1 (changed vs "no known
#                                             content"), artifact written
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

# Shared helpers (SHA-256 tool detection) — the same lib.sh refresh.sh sources,
# so test-computed hashes are produced by the same tool as recorded hashes.
LIB="$SCRIPT_DIR/lib.sh"
[ -f "$LIB" ] || { echo "refresh_test.sh: lib.sh not found next to this test" >&2; exit 2; }
. "$LIB"
[ -n "$DOCREFS_SHA_TOOL" ] || { echo "refresh_test.sh: sha256sum or shasum is required" >&2; exit 2; }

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
expect_loud() {
  # expect_loud <label> <logfile> <stderr-substring>
  if grep -q "$3" "$2"; then
    pass "$1"
  else
    fail "$1: expected output to mention '$3'"
  fi
}

# --- fixtures: two bodies + generated refs/lock pair -------------------------
# body-a is deliberately larger than the 512-byte artifact excerpt bound so
# probe 2b can prove the tail of the body is NOT persisted verbatim.
: > "$SCRATCH/body-a"
i=1
while [ "$i" -le 100 ]; do
  printf 'body A line %03d\n' "$i" >> "$SCRATCH/body-a"
  i=$((i + 1))
done
printf 'TAIL-MARKER-DO-NOT-PERSIST\n' >> "$SCRATCH/body-a"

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

# --- probe 2b: bounded excerpt — the full remote body is never persisted -----
echo "== probe 2b: bounded excerpt =="
ART="$SCRATCH/artifacts-changed/ref-a.md"
if [ -f "$ART" ]; then
  if grep -q "body A line 001" "$ART"; then
    pass "probe 2b: artifact contains the bounded excerpt head"
  else
    fail "probe 2b: artifact is missing the excerpt head"
  fi
  if grep -q "TAIL-MARKER-DO-NOT-PERSIST" "$ART"; then
    fail "probe 2b: artifact contains the body tail — full body must NOT be persisted"
  else
    pass "probe 2b: artifact does NOT contain the body tail (bounded excerpt)"
  fi
  ART_SIZE=$(wc -c < "$ART" | tr -d ' ')
  if [ "$ART_SIZE" -lt 2048 ]; then
    pass "probe 2b: artifact size is bounded ($ART_SIZE bytes < 2048)"
  else
    fail "probe 2b: artifact size $ART_SIZE bytes is not bounded"
  fi
  if grep -q "fixture claim A" "$ART" && grep -q "$SHA_T" "$ART" && grep -q "$SHA_A" "$ART"; then
    pass "probe 2b: artifact keeps id/claim and old+new hashes"
  else
    fail "probe 2b: artifact is missing claim or old/new hashes"
  fi
else
  fail "probe 2b: artifact ref-a.md missing (cannot check excerpt bound)"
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

# --- probe 4: lock status typo -> exit 2, loud -------------------------------
echo "== probe 4: lock status typo =="
sed 's/"status": "ok"/"status": "OK"/' "$SCRATCH/lock.json" > "$SCRATCH/lock-badstatus.json"
out4="$SCRATCH/probe4.log"
FAUST_DOCREFS_REFS="$SCRATCH/refs.json" \
FAUST_DOCREFS_LOCK="$SCRATCH/lock-badstatus.json" \
FAUST_DOCREFS_ARTIFACT_DIR="$SCRATCH/artifacts-4" \
  sh "$REFRESH" > "$out4" 2>&1
rc=$?
expect_exit "probe 4 status typo rejected" 2 "$rc"
expect_loud "probe 4: error names the invalid status" "$out4" "status"

# --- probe 5: fetch-failed WITH a sha256 -> exit 2 (presence rule) -----------
echo "== probe 5: fetch-failed with sha256 present =="
sed 's/"status": "ok"/"status": "fetch-failed"/' "$SCRATCH/lock.json" > "$SCRATCH/lock-ff-sha.json"
out5="$SCRATCH/probe5.log"
FAUST_DOCREFS_REFS="$SCRATCH/refs.json" \
FAUST_DOCREFS_LOCK="$SCRATCH/lock-ff-sha.json" \
FAUST_DOCREFS_ARTIFACT_DIR="$SCRATCH/artifacts-5" \
  sh "$REFRESH" > "$out5" 2>&1
rc=$?
expect_exit "probe 5 fetch-failed+sha rejected" 2 "$rc"
expect_loud "probe 5: error explains the sha256 presence rule" "$out5" "sha256"

# --- probe 6: ok WITH sha256 null -> exit 2 (presence rule) ------------------
echo "== probe 6: ok with sha256 null =="
sed "s/\"sha256\": \"$SHA_A\"/\"sha256\": null/" "$SCRATCH/lock.json" > "$SCRATCH/lock-ok-null.json"
out6="$SCRATCH/probe6.log"
FAUST_DOCREFS_REFS="$SCRATCH/refs.json" \
FAUST_DOCREFS_LOCK="$SCRATCH/lock-ok-null.json" \
FAUST_DOCREFS_ARTIFACT_DIR="$SCRATCH/artifacts-6" \
  sh "$REFRESH" > "$out6" 2>&1
rc=$?
expect_exit "probe 6 ok+null-sha rejected" 2 "$rc"
expect_loud "probe 6: error explains the sha256 presence rule" "$out6" "sha256"

# --- probe 7: refs entry with an unexpected key -> exit 2 --------------------
echo "== probe 7: unexpected refs key =="
awk '{
  print
  if ($0 == "      \"claim\": \"fixture claim A\"")
    print "      \"extra\": \"not-allowed\","
}' "$SCRATCH/refs.json" > "$SCRATCH/refs-extra.json"
out7="$SCRATCH/probe7.log"
FAUST_DOCREFS_REFS="$SCRATCH/refs-extra.json" \
FAUST_DOCREFS_LOCK="$SCRATCH/lock.json" \
FAUST_DOCREFS_ARTIFACT_DIR="$SCRATCH/artifacts-7" \
  sh "$REFRESH" > "$out7" 2>&1
rc=$?
expect_exit "probe 7 unexpected key rejected" 2 "$rc"
expect_loud "probe 7: error names the unexpected key" "$out7" "extra"

# --- probe 8: lock entry missing the status field -> exit 2 ------------------
echo "== probe 8: lock entry missing status =="
awk '
  !seen_status && $0 ~ /^      "status": / { seen_status = 1; next }
  { print }
' "$SCRATCH/lock.json" > "$SCRATCH/lock-nostatus.json"
out8="$SCRATCH/probe8.log"
FAUST_DOCREFS_REFS="$SCRATCH/refs.json" \
FAUST_DOCREFS_LOCK="$SCRATCH/lock-nostatus.json" \
FAUST_DOCREFS_ARTIFACT_DIR="$SCRATCH/artifacts-8" \
  sh "$REFRESH" > "$out8" 2>&1
rc=$?
expect_exit "probe 8 missing status rejected" 2 "$rc"
expect_loud "probe 8: error names the missing field" "$out8" "status"

# --- probe 9: ref id absent from the lock -> exit 2 --------------------------
echo "== probe 9: ref id absent from lock =="
# A VALID lock that simply lacks the ref-b entry (ref-a only, no trailing
# comma on its last entry).
cat > "$SCRATCH/lock-missing.json" <<EOF
{
  "\$comment": "test fixture lock",
  "algorithm": "sha256",
  "entries": {
    "ref-a": {
      "url": "file://$SCRATCH/body-a",
      "sha256": "$SHA_A",
      "fetched_at": "2026-01-01T00:00:00Z",
      "status": "ok"
    }
  }
}
EOF
out9="$SCRATCH/probe9.log"
FAUST_DOCREFS_REFS="$SCRATCH/refs.json" \
FAUST_DOCREFS_LOCK="$SCRATCH/lock-missing.json" \
FAUST_DOCREFS_ARTIFACT_DIR="$SCRATCH/artifacts-9" \
  sh "$REFRESH" > "$out9" 2>&1
rc=$?
expect_exit "probe 9 missing lock entry rejected" 2 "$rc"
expect_loud "probe 9: error names the ref id" "$out9" "ref-b"

# --- probe 10: fetch-failed with sha256 null -> exit 1, artifact written -----
echo "== probe 10: fetch-failed baseline =="
# Only ref-a becomes fetch-failed (sha256 null); ref-b stays a valid ok entry.
awk '
  /^    "ref-a": \{$/ { inb = 1 }
  inb && $0 ~ /^      "sha256": / { print "      \"sha256\": null,"; next }
  inb && $0 ~ /^      "status": / { print "      \"status\": \"fetch-failed\""; next }
  /^    \},?$/ { inb = 0 }
  { print }
' "$SCRATCH/lock.json" > "$SCRATCH/lock-ff.json"
out10="$SCRATCH/probe10.log"
FAUST_DOCREFS_REFS="$SCRATCH/refs.json" \
FAUST_DOCREFS_LOCK="$SCRATCH/lock-ff.json" \
FAUST_DOCREFS_ARTIFACT_DIR="$SCRATCH/artifacts-10" \
  sh "$REFRESH" > "$out10" 2>&1
rc=$?
expect_exit "probe 10 fetch-failed treated as changed" 1 "$rc"
if [ -f "$SCRATCH/artifacts-10/ref-a.md" ]; then
  pass "probe 10: artifact written for the fetch-failed ref"
else
  fail "probe 10: expected artifact for ref-a"
fi
if grep -q "<none>" "$SCRATCH/artifacts-10/ref-a.md"; then
  pass "probe 10: artifact records no previous baseline"
else
  fail "probe 10: artifact should record <none> as previous baseline"
fi

# --- summary ------------------------------------------------------------------
echo
if [ "$failures" -eq 0 ]; then
  echo "refresh_test.sh: all probes passed"
  exit 0
fi
echo "refresh_test.sh: $failures assertion(s) failed" >&2
exit 1