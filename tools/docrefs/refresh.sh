#!/bin/sh
# refresh.sh — official-doc refresh with a hash-based knowledge cache.
#
# For every ref in .github/doc-refs.json:
#   1. fetch the URL body with curl (fixed user agent, redirects followed),
#      bounded by an outer timeout command (lib.sh) so total latency stays
#      bounded even when a server stalls; curl's own flags are unchanged so
#      the fetched bodies — and therefore the recorded hashes — stay
#      reproducible;
#   2. compute its SHA-256 (shared tool detection in lib.sh);
#   3. compare with .github/doc-refs.lock.json.
#
#   - unchanged     -> cache hit; the derived knowledge file is NOT rewritten;
#   - changed       -> write the derived knowledge file (claim + old/new hash
#                      + a bounded excerpt of the fetched body, first 512
#                      bytes; the full remote body is NEVER persisted) to the
#                      local artifact directory, and fail loudly so a human
#                      re-reviews the claim;
#   - fetch failure -> fail; a hash is never invented for a failed fetch.
#     A fetch failure is a curl error OR an HTTP 4xx/5xx status (curl -f):
#     a moved or deleted doc page is a failure, not content to cache.
#
# The lock file is NEVER updated here: a human re-reviews the changed claim
# and commits the new lock by hand. The workflow that runs this script has
# contents: read only.
#
# Exit codes:
#   0  every ref is a cache hit
#   1  at least one ref changed (derived knowledge written; review required)
#   2  at least one fetch failed, or the script could not run (bad input,
#      missing tool). Takes precedence over 1 when both occur.
#
# Environment overrides (used by tests; defaults are the tracked paths):
#   FAUST_DOCREFS_REFS          refs JSON     (default <repo>/.github/doc-refs.json)
#   FAUST_DOCREFS_LOCK          lock JSON     (default <repo>/.github/doc-refs.lock.json)
#   FAUST_DOCREFS_ARTIFACT_DIR  artifact dir  (default <repo>/docs/ai/doc-refs, gitignored)
#
# JSON parsing assumes the exact formatting the two tracked files use
# (one key/value pair per line, 2-space indent, no double quotes inside
# values); the format is load-bearing. A structural validator rejects
# malformed input loudly with exit 2: unexpected keys, missing fields,
# unknown status values, a sha256 that is not a 64-char hex digest (or is
# misplaced against the status), and ref ids absent from the lock.
# Reformatting that keeps the line shape is NOT guaranteed to be caught —
# do not reformat these files.

set -u

SCRIPT_DIR=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd) || exit 2
REPO_ROOT=$(CDPATH= cd -- "$SCRIPT_DIR/../.." && pwd) || exit 2

REFS_FILE_IN=${FAUST_DOCREFS_REFS:-$REPO_ROOT/.github/doc-refs.json}
LOCK_FILE_IN=${FAUST_DOCREFS_LOCK:-$REPO_ROOT/.github/doc-refs.lock.json}
ARTIFACT_DIR=${FAUST_DOCREFS_ARTIFACT_DIR:-$REPO_ROOT/docs/ai/doc-refs}

# Must match the user agent recorded in the lock file's $comment, so the
# fetched bodies (and therefore the hashes) are reproducible.
USER_AGENT='jai_faust-docrefs/1.0'
CURL_MAX_TIME=60
# Outer per-fetch latency bound. curl's --max-time 60 with --retry 2 can
# spend ~180s+ per ref; the outer timeout kills a stalled fetch outright.
# Worst case: 7 refs x FETCH_TIMEOUT = 28 min (the workflow job caps at 30).
FETCH_TIMEOUT=240
# Bound on how much of a fetched body is persisted in a changed-ref artifact.
# Remote-controlled bytes are never stored verbatim beyond this excerpt.
EXCERPT_BYTES=512

# Shared helpers: SHA-256 tool detection and the outer timeout command.
LIB="$SCRIPT_DIR/lib.sh"
[ -f "$LIB" ] || { echo "refresh.sh: lib.sh not found next to this script" >&2; exit 2; }
. "$LIB"
[ -n "$DOCREFS_SHA_TOOL" ] || { echo 'refresh.sh: sha256sum or shasum is required' >&2; exit 2; }
[ -n "$DOCREFS_TIMEOUT" ] || { echo 'refresh.sh: timeout (coreutils) or gtimeout is required to bound fetch latency' >&2; exit 2; }

command -v curl >/dev/null 2>&1 || { echo 'refresh.sh: curl is required' >&2; exit 2; }

[ -f "$REFS_FILE_IN" ] || { echo "refresh.sh: refs file not found: $REFS_FILE_IN" >&2; exit 2; }
[ -f "$LOCK_FILE_IN" ] || { echo "refresh.sh: lock file not found: $LOCK_FILE_IN" >&2; exit 2; }

TMP=$(mktemp -d) || exit 2
trap 'rm -rf "$TMP"' EXIT HUP INT TERM

# --- structural validation ---------------------------------------------------
# Both parsers below are format-sensitive; these validators reject malformed
# input loudly (exit 1 here -> exit 2 from the script) instead of letting a
# reformat or a hand-edit slip through as a silent mis-read.

# refs grammar: top level holds only $comment and refs; every refs entry has
# exactly the keys id, url, claim (in that order, all non-empty, no embedded
# double quotes); the array is non-empty.
awk '
  BEGIN { ctx = "top"; nrefs = 0 }
  function die(msg) {
    printf "refresh.sh: refs validation failed (%s:%d): %s\n", FILENAME, NR, msg > "/dev/stderr"
    exit 1
  }
  NR == 1 { if ($0 != "{") die("first line must be '\''{'\''"); next }
  ctx == "top" {
    if ($0 ~ /^  "\$comment": "[^"]*",$/) next
    if ($0 == "  \"refs\": [") { ctx = "refs"; next }
    die("unexpected top-level line (only $comment and refs are allowed)")
  }
  ctx == "refs" {
    if ($0 == "    {") { have_id = 0; have_url = 0; have_claim = 0; next }
    if ($0 ~ /^      "(id|url|claim)": "/) {
      n = split($0, a, "\"")
      # a[5] is the text after the closing quote of the value: "," when the
      # key is followed by more keys, "" when the line ends there. Anything
      # else means an embedded double quote or a malformed line. (awk split
      # yields a trailing empty field for a line ending in the delimiter.)
      if (n < 5 || (a[5] != "" && a[5] != ",")) die("value contains a double quote or the line is malformed")
      key = a[2]; val = a[4]
      if (key == "id" && !have_id)        { have_id = 1 }
      else if (key == "url" && have_id && !have_url)  { have_url = 1 }
      else if (key == "claim" && have_url && !have_claim) { have_claim = 1 }
      else die("refs entry keys must appear in order id, url, claim (offending key: " key ")")
      if (val == "") die("empty value for \"" key "\"")
      if (key == "claim") {
        if (a[5] != "") die("\"claim\" must be the last key of a refs entry (no trailing comma)")
      } else if (a[5] != ",") {
        die("\"" key "\" must be followed by more keys in a refs entry")
      }
      next
    }
    if ($0 ~ /^      "/) {
      n = split($0, a, "\"")
      die("unexpected key \"" a[2] "\" in refs entry (allowed: id, url, claim)")
    }
    if ($0 == "    }" || $0 == "    },") {
      if (!have_id || !have_url || !have_claim) die("refs entry is missing required keys (id, url, claim)")
      nrefs++
      if ($0 == "    }") { ctx = "refs_close"; next }
      # "    },": a middle entry — stay in the refs context. A trailing
      # comma on the LAST entry is rejected below: refs_close expects "  ]"
      # and would die on any other line.
      next
    }
    die("unexpected line inside the \"refs\" array")
  }
  ctx == "refs_close" {
    if ($0 == "  ]") { ctx = "top2"; next }
    die("expected \"  ]\" to close the \"refs\" array")
  }
  ctx == "top2" {
    if ($0 == "}") {
      if (nrefs < 1) die("the \"refs\" array is empty")
      next
    }
    die("unexpected trailing line after the \"refs\" array")
  }
  END { if (ctx != "top2") die("file ends before the \"refs\" array is closed") }
' "$REFS_FILE_IN" >/dev/null || exit 2

# lock grammar: top level holds only $comment, algorithm (exactly "sha256")
# and entries; every entry has exactly the keys url, sha256, fetched_at,
# status; status is exactly "ok" or "fetch-failed"; sha256 presence rule:
# "ok" requires a 64-char lowercase hex digest, "fetch-failed" requires null.
awk '
  BEGIN { ctx = "top"; nent = 0 }
  function die(msg) {
    printf "refresh.sh: lock validation failed (%s:%d): %s\n", FILENAME, NR, msg > "/dev/stderr"
    exit 1
  }
  NR == 1 { if ($0 != "{") die("first line must be '\''{'\''"); next }
  ctx == "top" {
    if ($0 ~ /^  "\$comment": "[^"]*",$/) next
    if ($0 == "  \"algorithm\": \"sha256\",") next
    if ($0 == "  \"entries\": {") { ctx = "entries"; next }
    die("unexpected top-level line (only $comment, algorithm and entries are allowed)")
  }
  ctx == "entries" {
    if ($0 ~ /^    "[^"]+": \{$/) {
      n = split($0, a, "\"")
      if (n != 3) die("malformed lock entry-id line")
      eid = a[2]
      if (eid == "") die("empty lock entry id")
      if (eid in seen) die("duplicate lock entry id \"" eid "\"")
      seen[eid] = 1
      have_url = 0; have_sha = 0; have_at = 0; have_st = 0
      sha_ok = 0; st = ""
      ctx = "entry"
      next
    }
    die("unexpected line inside \"entries\" (expected an entry-id line)")
  }
  ctx == "entry" {
    if ($0 ~ /^      "(url|sha256|fetched_at|status)": /) {
      n = split($0, a, "\"")
      key = a[2]
      if (key == "sha256") {
        if ($0 == "      \"sha256\": null,") { have_sha = 1; next }
        if (n < 5 || (a[5] != "" && a[5] != ",")) die("\"sha256\" value contains a double quote or the line is malformed")
        if (a[4] !~ /^[0-9a-f]{64}$/) die("\"sha256\" is not a 64-char lowercase hex digest")
        sha_ok = 1; have_sha = 1
        next
      }
      if (key == "status") {
        # a[5] == "" when the line ends there (status is the last key), ","
        # when more keys follow; anything else is an embedded quote.
        if (n < 5 || (a[5] != "" && a[5] != ",")) die("\"status\" value contains a double quote or the line is malformed")
        if (a[5] != "") die("\"status\" must be the last key of a lock entry (no trailing comma)")
        if (have_st) die("duplicate \"status\" in lock entry")
        have_st = 1
        if (a[4] != "ok" && a[4] != "fetch-failed")
          die("invalid status \"" a[4] "\" (must be exactly \"ok\" or \"fetch-failed\")")
        st = a[4]
        next
      }
      if (n < 5 || (a[5] != "" && a[5] != ",")) die("value contains a double quote or the line is malformed")
      if (a[5] != ",") die("\"" key "\" must be followed by more keys in a lock entry")
      if (key == "url") {
        if (have_url) die("duplicate \"url\" in lock entry")
        have_url = 1
        if (a[4] == "") die("empty url in lock entry")
      } else if (key == "fetched_at") {
        if (have_at) die("duplicate \"fetched_at\" in lock entry")
        have_at = 1
        if (a[4] == "") die("empty fetched_at in lock entry")
      } else {
        die("unexpected key \"" key "\" in lock entry (allowed: url, sha256, fetched_at, status)")
      }
      next
    }
    if ($0 ~ /^      "/) {
      n = split($0, a, "\"")
      die("unexpected key \"" a[2] "\" in lock entry (allowed: url, sha256, fetched_at, status)")
    }
    if ($0 == "    }" || $0 == "    },") {
      if (!have_url || !have_sha || !have_at || !have_st)
        die("lock entry \"" eid "\" is missing required keys (url, sha256, fetched_at, status)")
      if (st == "ok" && !sha_ok)
        die("lock entry \"" eid "\" has status \"ok\" but sha256 is null — \"ok\" requires a 64-char hex sha256")
      if (st == "fetch-failed" && sha_ok)
        die("lock entry \"" eid "\" has status \"fetch-failed\" but carries a sha256 — \"fetch-failed\" requires sha256 null")
      nent++
      if ($0 == "    }") { ctx = "entries_close"; next }
      # "    },": a middle entry — back to the entries context. A trailing
      # comma on the LAST entry is rejected below: entries_close expects
      # "  }" and would die on any other line.
      ctx = "entries"; next
    }
    die("unexpected line inside lock entry \"" eid "\"")
  }
  ctx == "entries_close" {
    if ($0 == "  }") { ctx = "top2"; next }
    die("expected \"  }\" to close \"entries\"")
  }
  ctx == "top2" {
    if ($0 == "}") {
      if (nent < 1) die("the \"entries\" object is empty")
      next
    }
    die("unexpected trailing line after \"entries\"")
  }
  END { if (ctx != "top2") die("file ends before \"entries\" is closed") }
' "$LOCK_FILE_IN" >/dev/null || exit 2

# --- parse refs JSON -> TSV: id, url, claim --------------------------------
# split($0, a, "\"") field layout for a key/value line such as:
#         "id": "ref-a",
#   a[1] = "      "   text before the first quote (the indent)
#   a[2] = "id"       the key, between quotes 1 and 2
#   a[3] = ": "       between the key's closing quote and the value's opening quote
#   a[4] = "ref-a"    the value, between quotes 3 and 4
#   a[5] = ","        after the value's closing quote — or "" when the line
#                     ends at the closing quote (last key, no trailing comma;
#                     awk's split yields a trailing empty field there)
# So a[2] is the key and a[4] is the value. The same layout is used by the
# lock parser below and by both validators above.
awk '
  /"refs": \[/            { inrefs = 1; next }
  inrefs && /^  \]/       { inrefs = 0; next }
  inrefs && /"id": "/     { n = split($0, a, "\""); id    = a[4] }
  inrefs && /"url": "/    { n = split($0, a, "\""); url   = a[4] }
  inrefs && /"claim": "/  { n = split($0, a, "\""); claim = a[4]; printf "%s\t%s\t%s\n", id, url, claim; id = ""; url = "" }
' "$REFS_FILE_IN" > "$TMP/refs.tsv"

# --- parse lock JSON -> TSV: id, sha256, status ------------------------------
# Same split($0, a, "\"") field layout as the refs parser above; for a lock
# entry-id line (    "go-security-policy": {) the line ends in "{", so a[2]
# is the entry id and a[3] = ": {". A fetch-failed entry carries "sha256":
# null, which does not match the quoted-value pattern, so sha stays empty.
awk '
  /"entries": \{/                 { inent = 1; next }
  inent && /^  \}/                { inent = 0; next }
  inent && /^    "[^"]+": \{$/    { n = split($0, a, "\""); id = a[2] }
  inent && /"sha256": "/          { n = split($0, a, "\""); sha = a[4] }
  inent && /"status": "/          { n = split($0, a, "\""); st = a[4]; printf "%s\t%s\t%s\n", id, sha, st; id = ""; sha = "" }
' "$LOCK_FILE_IN" > "$TMP/lock.tsv"

[ -s "$TMP/refs.tsv" ] || { echo "refresh.sh: parsed zero refs from $REFS_FILE_IN (format unexpected?)" >&2; exit 2; }

# Every ref must have a lock entry: a ref without a baseline is a mismatch to
# fix by hand, not something to silently treat as "changed".
TAB=$(printf '\t')
while IFS="$TAB" read -r rid _rurl _rclaim; do
  [ -n "$rid" ] || continue
  awk -F'\t' -v k="$rid" '$1 == k { found = 1 } END { exit !found }' "$TMP/lock.tsv" || {
    echo "refresh.sh: ref \"$rid\" has no entry in $LOCK_FILE_IN; add it by hand (a ref without a lock baseline is rejected)" >&2
    exit 2
  }
done < "$TMP/refs.tsv"

FETCHED_AT=$(date -u +%Y-%m-%dT%H:%M:%SZ)

hits=0
changed=0
failed=0

while IFS="$TAB" read -r id url claim; do
  [ -n "$id" ] || continue

  locksha=$(awk -F'\t' -v k="$id" '$1 == k { print $2; exit }' "$TMP/lock.tsv")
  lockstatus=$(awk -F'\t' -v k="$id" '$1 == k { print $3; exit }' "$TMP/lock.tsv")

  body="$TMP/$id.body"
  err="$TMP/$id.err"
  # Outer timeout bounds total latency per fetch; curl flags/UA unchanged so
  # recorded hashes stay valid.
  if ! "$DOCREFS_TIMEOUT" "$FETCH_TIMEOUT" curl -fsS -L --max-time "$CURL_MAX_TIME" --retry 2 -A "$USER_AGENT" -o "$body" "$url" 2>"$err"; then
    echo "FETCH-FAIL $id"
    echo "  url:   $url"
    echo "  error: $(head -c 300 "$err" | tr '\n' ' ')"
    failed=$((failed + 1))
    continue
  fi

  newsha=$(sha256_of "$body")

  # Validation guarantees lockstatus is exactly "ok" or "fetch-failed" and
  # that an "ok" entry always carries a 64-hex sha256.
  if [ "$lockstatus" = 'fetch-failed' ]; then
    # No usable baseline (the lock says the URL could not be fetched when it
    # was written): a successful fetch is a change against "no known content".
    status='changed'
  elif [ "$newsha" = "$locksha" ]; then
    echo "CACHE-HIT $id (sha256 $newsha)"
    hits=$((hits + 1))
    continue
  else
    status='changed'
  fi

  # CHANGED: write the derived knowledge file — only on change, never on a
  # cache hit. Local artifact path (docs/ is gitignored); a human reviews the
  # claim, then updates the lock by hand. The full fetched body is NOT
  # persisted: only id, claim, old/new hashes and a bounded excerpt, so
  # remote-controlled bytes are never stored verbatim.
  mkdir -p "$ARTIFACT_DIR" || { echo "refresh.sh: cannot create $ARTIFACT_DIR" >&2; exit 2; }
  out="$ARTIFACT_DIR/$id.md"
  {
    printf '# %s — official doc changed\n\n' "$id"
    printf -- '- url: %s\n' "$url"
    printf -- '- claim: %s\n' "$claim"
    printf -- '- lock sha256 (previous): %s\n' "${locksha:-<none>}"
    printf -- '- fetched sha256 (new): %s\n' "$newsha"
    printf -- '- fetched_at: %s\n' "$FETCHED_AT"
    printf -- '- status: human review required; the lock file is NOT auto-updated\n\n'
    printf '## Fetched body excerpt (first %s bytes)\n\n' "$EXCERPT_BYTES"
    printf 'The full fetched body is deliberately NOT persisted here: remote-controlled bytes are kept to a bounded excerpt so the artifact cannot carry arbitrary content into the repo. Re-fetch the URL to inspect the full body.\n\n'
    head -c "$EXCERPT_BYTES" "$body"
    printf '\n'
  } > "$out" || { echo "refresh.sh: cannot write $out" >&2; exit 2; }
  echo "CHANGED $id"
  echo "  url: $url"
  echo "  lock sha256: ${locksha:-<none>}"
  echo "  new sha256:  $newsha"
  echo "  derived knowledge written to: $out"
  changed=$((changed + 1))
done < "$TMP/refs.tsv"

echo "summary: $hits cache hit(s), $changed changed, $failed fetch failure(s)"
if [ "$failed" -gt 0 ]; then
  echo 'result: FAIL — fetch failure(s); no hash was invented for the failed refs' >&2
  exit 2
fi
if [ "$changed" -gt 0 ]; then
  echo 'result: FAIL — official doc content changed; re-review the claim(s), then update .github/doc-refs.lock.json by hand' >&2
  exit 1
fi
echo 'result: OK — all refs are cache hits; derived knowledge unchanged'
exit 0