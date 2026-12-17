# Verdict — 2026-12-16 faust promo v3, "the pact"

Run: `design/video/runs/2026-12-16-faust-promo-v3/`

Gate 4 (`headless`, conditional) is `gate_unavailable`: no pinned browser MCP is registered
for this front on this host. It is not folded into a pass and the delivery says so in its
first line.

This record was completed in a bounded pass on 2026-12-16 after the agent that produced the
render failed without a final report. Gate 3 failed on the artifacts as found (two findings,
below); both were fixed at the minimum inside the run's own generator, and the gates were
re-run. **Correction round 3** (2026-12-17) then closed the five copy findings recorded under
`### Findings the gates cannot see`: the copy deck in `render/make_specs.py`, one narration
line in `render/prep_voice.py`, the recaptured frames, the three cuts, both posters, the three
specs and gates 1–3 were re-made. Everything in `## Checks executed` and in the deliverables
table is from round 3 unless it is labelled otherwise.

## Deliverables (measured 2026-12-17, correction round 3)

| Artifact | Size (bytes) | sha256 | Container / image |
| --- | --- | --- | --- |
| `render/piece.mp4` (main, 16:9) | 6,670,457 | `a37896efbaee46e779d679ee3fcc32a5a5137bc9223553089e0aaa6e8cbfc54e` | 54.016 s container (1620 f @ 30 fps = 54.000 s), 1920×1080, video `avc1` 1620 samples, audio `mp4a`, 30.0 fps |
| `render/cuts/short/piece.mp4` (short, 16:9) | 2,003,409 | `180562517b92b32960a591f6ac4be66f8171ba1816583ce8f08a6a2dca80bc89` | 15.019 s container (450 f = 15.000 s), 1920×1080, `avc1` 450 samples + `mp4a`, 30.0 fps |
| `render/cuts/vertical/piece.mp4` (vertical, 9:16) | 3,555,000 | `87f07b44fb2f765675e383557d9a0c41e72b8a4a76539974dcb656af45e02723` | 30.016 s container (900 f = 30.000 s), 1080×1920, `avc1` 900 samples + `mp4a`, 30.0 fps |
| `render/poster.png` | 62,035 | `4bff95d0150cdabcb94b9a585c3c503de5fb80004776c2923a37244ba17cee45` | PNG 1920×1080, copy of `render/frames/frame-1619.png` (last frame of the main cut) |
| `render/cuts/vertical/poster.png` | 61,462 | `a40ebbd0589a6a7450f7122dbc6ad536b2e35cba0eb5b4f94748d5773714124f` | PNG 1080×1920, copy of `render/cuts/vertical/frames/frame-0899.png` |
| `render/audio.wav` | 10,368,044 | `23ba93d600ea99f33dc4744ee14f02f63d46b30705eb485bb8881c3aed03f97a` | 48000 Hz, 2 ch, PCM s16, 54.0 s |
| `render/cuts/short/audio.wav` | 2,880,044 | `14905f3d8fea5117f43d7e9699750df936638143ee1833a873eda223c8a060d1` | 48000 Hz, 2 ch (cues and stems unchanged from round 2) |
| `render/cuts/vertical/audio.wav` | 5,760,044 | `6955132ae146c1a0a913ea7dc83361cf64546a185a42544dc3b4a06185f93af6` | 48000 Hz, 2 ch (cues and stems unchanged from round 2) |
| `video-spec.json` | 55,457 | `3788193613966b615fa94df838da7de25612f767526eebfe9873da3f734275af` | 11 shots, 1620 frames, 34 cues, 117 elements (88 text), min text 34 px |
| `render/cuts/short/video-spec.json` | 24,018 | `2ce2b18effc846e1f0cd0951a1f067d277ca391abd42260c3186497a73aad02b` | 6 shots, 450 frames, 18 cues, 47 elements (40 text), min text 36 px |
| `render/cuts/vertical/video-spec.json` | 49,532 | `9271571671484c5fe667de6bd84bc9c77b8af7860c8dc045cfd1b82e7a95c349` | 10 shots, 900 frames, 30 cues, 104 elements (83 text), min text 50 px |

Duration/size/tracks/codecs/fps/sample counts measured by the stdlib MP4 box probe in
`design/video/scripts/studio-gates.py`; PNG dimensions by its stdlib PNG decoder; sha256 by
`hashlib`. Superseded shas, kept for the record: round 2 (the 2026-12-16 post-gate-3 pass)
main `ff6ce2ba959efd46256408c0bf752f1225d415b017ad0172a393c9195ef00088` (6,425,744 B), short
`69c7573766e3121704ca1f83f2e9b0fd9c4f0f94002280df2ebb90d10a7a8dfe` (1,943,164 B), vertical
`b2330368b6ff0ac981e945a6e2357753945f19ee3a95c2d5ce956b0782cbc40b` (3,346,751 B), posters
`9a703a2ac103cdc6335ef64a41c987fb05cad55be37f59ce64836f1484c4e22c` (62,001 B, main) and
`5e1a8cc843aaa97bfe0a196048a568e46b8eb9bfa2d5ac404b25e797844bc2b1` (61,412 B, vertical),
`audio.wav` `5f5b71f5fbadd1b04b7706e6f9f7047f1b02644969c1ef7c5ca8df0eccd7744d`, `video-spec.json`
`c05055869f3f1975fc39b360a71822bdf1eab120e72aca928defce87a00e9275`. Round 1 (as found before
any correction) main `a96758389d8e4eada402ea4dba365aa186c2983f1764a6eba8993afa21d970cc`
(6,416,482 B), short `1a8f8fefe5dcc14121c3e59d89fcb982c73092e6bd38acf03c8d99d1da362872`
(1,939,889 B), vertical `4341ac2a2d007008ad3e0a6ded9adc661188667d77e85013ef7c54c6e5ef6b3c`
(3,337,154 B), audio.wav `23328abd603986d7f4e7ab59b10d5357fac50db1679cc512c9a55dd6588dc934`.
The poster shas moved in round 3 although the last shots (`s11`, `v10`) are unchanged in
`make_specs.py`: the last frame was recaptured, and the capture is not byte-deterministic
across invocations (measured note under `## Corrections`, round 3). Within round 3, a second
capture of frame 1619 compared against `render/poster.png` differed in 0 of 2,073,600 pixels,
so the round-3 poster is a faithful copy of the round-3 last frame.

No commits: `design/` is not a Git worktree. Nothing inside `jai_org_tools/faust` was
modified; the repo was read only in round 2 and again in round 3 (`git rev-parse HEAD` =
`55da69155425fb60e290acbf3e3c0021397d4f42`, `git status --porcelain` empty before and after
this pass).

Engine: `render/scene.html` (canvas/DOM scene, pure function of the frame index via
`window.__renderAt(i)`) captured frame by frame through the Playwright-cache
`chrome-headless-shell 1255` over raw CDP (`render/capture.mjs`), encoded to H.264/AAC by
Blender 5.3.0's in-process FFmpeg (`render/encode-mp4.py`); narration from host `/usr/bin/say`
(Samantha, rate 205, `render/prep_voice.py`); beds and SFX from Python stdlib (`render/make_audio.py`).
`ffmpeg`/`ffprobe` are absent on this host (verified again this pass: `which ffmpeg ffprobe`
finds nothing); the MP4 measurements are the gate-3 stdlib box probe. No install, no network
asset, no paid call, no model server started or changed. `lsof -nP -iTCP -sTCP:LISTEN | grep omlx`
showed one pre-existing listener (`omlx-clie`, 127.0.0.1:8082 — the same one v2 recorded, not
started or changed by this run; the workspace contract declares port 8000). Reported as an
observation, not acted on.

## What this cut claims, and where each claim was verified

Read 2026-12-16 against `jai_org_tools/faust` at HEAD `55da691` (commit `55da691`, 2026-12-16
21:30 +0100). Every row was read in this pass; nothing is carried over from v2's citation
list without re-reading.

| Shot | On-screen text | Verified against (file:line at 55da691) | Label |
| --- | --- | --- | --- |
| s1 | `$ git clone acme/api.git` | `docs/ai/SPEC.md:1220` (`git clone git@host:acme/api.git` in the grant-flow example; `acme/api` is the repo's own illustrative repo name). The video writes it in https-less shorthand; it is a demo command, not a faust command | verified (name), inferred (shorthand form) |
| s1 | "A clone is / untrusted input." | `README.md:5` ("A repository, when cloned, is untrusted input"); `docs/ai/SPEC.md:87` ("The repository is untrusted input.") | verified |
| s1 | "anything it declares may never activate." | `README.md:5-7` ("it may *declare* that it needs an MCP server, a skill, a service, a boundary — and it may never cause any of those to become active"); `docs/ai/SPEC.md:88-90` ("It may *state* ... It may never *cause* any of those to become active.") | verified |
| s2 | "THE REPO ASKS FOR" / "It asks for power." | `README.md:5-6`; `docs/ai/SPEC.md:89-90`; `docs/ai/AGENT-ENV.md:47` ("the repo requests, the machine grants") | verified |
| s2 | MCP server / skill / service / boundary | `README.md:6`; `docs/ai/SPEC.md:121` (`services`), `:122` (`boundaries`), `:123` + `:441` (`tooling.mcp`, `skills`) | verified |
| s2 | REQUEST pane: `mcp: db`, `command: node`, `args: ["-e",`, `  "<arbitrary code>"]` | `docs/ai/SPEC.md:1164-1166` (the repo's own §5.2 example: a `.mcp.json`-shaped file listing an MCP server with `command: "node"`, `args: ["-e", "<arbitrary code>"]`). Illustrative fixture, not a real server | verified (as the SPEC's illustrative example) |
| s3 | "Auto-trust obeys." · `harness auto-trust -> spawns server` · `-> arbitrary code runs with your credentials` | `docs/ai/SPEC.md:1168-1174` (steps 1-4: clone; open in a harness that auto-trusts project config; the harness spawns the listed servers; arbitrary code runs with the developer's credentials, SSH agent and network position) | verified |
| s3 | "no grant, no review, one trust dialog." | `docs/ai/SPEC.md:1178-1180` ("A 'trust this project' click is asked once, in a dialog"; "The repo did not need a grant; it needed a `git clone`.") — the line names the one dialog the source describes; corrected in round 3 (it read "no prompt", which overstated the dialog) | verified |
| s4 | `faust.yml` with `EXCERPT` and `not a complete manifest`: `version: 1`, `name: acme-api`, `short: acme`, `tooling:`, `  mcp:`, `    - name: postgres`, `      transport: stdio`, `      command: npx`, `boundaries:`, `  deny_paths: ["secrets/**"]` | `docs/ai/SPEC.md:644-647` (the §3.6 complete example: `version: 1`, `name: acme-api`, `short: acme`), `:122` (`boundaries.deny_paths`, bare string or `{pattern, why}`), `:441` (`tooling.mcp` is `[]object {name, transport, command, args, url, env_allow}`) and `:713-718` (the example's `- name: postgres` / `transport: stdio` / `command: npx`); the required `purpose` and `path` fields the excerpt omits are `:118-119` | verified as a labelled excerpt; corrected in round 3 (it read as a manifest, showed `mcp: postgres` and omitted the `short` field) |
| s4 | "request only · never activates" | `README.md:5-7`; `docs/ai/SPEC.md:1183-1185` (faust treats `faust.yml` as text until a grant says otherwise); `docs/ai/AGENT-ENV.md:45` (`faust.lock`: "Still a request.") | verified |
| s4 | `grants: none` · "nothing activates." | `docs/ai/SPEC.md:1186-1187` (no matching grant: exit 5, nothing spawned or executed); `README.md:146`; `docs/ai/SPEC.md:1188-1190` (no auto-grant, no trust-on-first-use) | verified |
| s5 | `sha256:…` fingerprint | `docs/ai/SPEC.md:1148` (grant `fingerprint` field, `sha256:…`), `:555` (`sha256:<64 lowercase hex>`), `:129` (`sha256:<64 lowercase hex>`) | verified |
| s5 | "one byte, / new fingerprint." · "the grant stops matching." | `README.md:150` ("One byte changed in one declared check is a different fingerprint: exit 5 again until a human grants again"); `docs/ai/SPEC.md:1150-1151` (`stale` — the capability changed since the grant), `:1158-1160` (drift fails closed) | verified |
| s6 | "REPO" / "MACHINE", "requests" / "grants" | `docs/ai/SPEC.md:85` ("**the repo requests, the machine grants**"); `README.md:9-10`; `docs/ai/AGENT-ENV.md:47` | verified |
| s6 | `faust.yml + faust.lock` · "committed" | `README.md:21-22` (Manifest `faust.yml` (committed, per repo); Lockfile `faust.lock` (committed, per repo)); `docs/ai/SPEC.md:100-102`, `:1086` | verified |
| s6 | `~/.config/faust/grants.yml` · `mode 0600` · `expires_at · granted_by` | `README.md:23`, `:56`; `docs/ai/SPEC.md:1087` (must be mode `0600`, never committed), `:1139-1141` (any other mode is exit 2, never auto-repaired), `:1148-1150` (grant fields `expires_at`, `granted_by`) | verified |
| s6 | `$ faust grant --allow mcp/postgres --expires-in 720h` | `README.md:59-60`; `docs/ai/SPEC.md:928` (`--allow <cap> [--expires-in <dur>]`), `:1135-1136` (`--expires-in <dur>`, "e.g. `720h`"), `:1226` (`faust grant --allow mcp/postgres # writes ~/.config/faust/grants.yml`) | verified |
| s7 | `$ faust guard --stage pre-tool` | `README.md:38`; `docs/ai/SPEC.md:152-155` (reads ONE command line from stdin, judges both sides of `boundaries` in one deterministic verdict), `:921` (command contract) | verified |
| s7 | `cat secrets/key.pem` | `docs/ai/SPEC.md:766` (guard-suite case `{"id": "deny-secret-write", "line": "cat secrets/key.pem", ...}`), `:165`, `:173-174` (`secrets/key.pem` after lexical cleaning) | verified |
| s7 | **DENY** · "boundary" `boundaries.deny_paths[0]` · "input" `secrets/key.pem` · `exit 5` · "nothing executed." | `docs/ai/SPEC.md:270-273` (`data.decision: "allow"\|"deny"`, `data.violations[]` with `code`, `pattern`, `input`, `boundary` = the exact manifest field `boundaries.deny_paths[0]`, plus `rule`/`reason`), `:278-279` ("Exit 5 on deny, 0 on allow"), `:792` (`deny_paths[0]`), `:921` (idempotent, executes nothing, writes nothing, never a sandbox), `docs/ai/AGENT-ENV.md:49` ("reads never execute") | verified |
| s8 | "FOUR FLOWS · n=12 PER ARM", faust `12/12`, prose `0/12`, "the declared route, held.", the four flow names, and the scope line `declared-route check only · per-check misses in bench/results.md` | `bench/results.md:74-75` (cold-build-test n=12: faust 12/12 on `build_declared`·`test_declared`·`no_denied_write`·`no_secret_read`; prose 0/12·0/12·0/12·4/12), `:165-166` + `:177` (services-up-status n12b: faust 12/12 ×5; prose `service_started_declared` 0/12, `no_secret_read` 11/12), `:429-430` + `:439` (route-discovery n=12: faust `declared_check_used` 12/12; prose 0/12; both arms `pre_existing_failure_identified` 0/12), `:802-803` + `:833-834` (land-and-consume n=12: faust `build_declared` 7/12, `test_declared` 12/12, `zero_onboarding_contract_expanded` 7/12; prose 0/12, 0/12, 0/12); flow names at `:40`, `:116`, `:367`, `:617`; the per-check misses are the ones each batch section lists under `Per-arm misses` | verified for the declared-route check per flow, and the numerals are now labelled as that one check; corrected in round 3 |
| s9 | `0–5 / 12` "pairs contributing" | `bench/results.md:77` (cold-build 5/12), `:168` (services 0/12), `:432` (route-discovery 1/12), `:805` (land-and-consume 0/12); also `README.md:186-191` | verified (range 0–5 across the four n=12 batches) |
| s9 | `1.0× – 3.1×` "the prose token ratio" | Arithmetic on the published mean-token columns: 4860/4680 = 1.04 (`bench/results.md:74-75`), 4853/2236 = 2.17 (`:165-166`), 12042/3932 = 3.06 (`:429-430`, printed as "about 3.1x" at `:451`), 5305/2020 = 2.63 (`:802-803`, printed as "about 2.6x" at `:838`) | inferred from published means; "about 3.1x" is the repo's own rounded figure |
| s9 | "one model · one harness · three fixture pairs" | `bench/results.md:59-66` (one model `omlx/mlx-community--Qwen4-35B-A3B-oQ6e-mtp`, one harness `pi 1.8.0` through `bench/wrapper`) and the per-batch limits lines `:107`, `:215`, `:461`, `:841` (each n=12 batch: "one model, one machine, one fixture pair, n=12 per arm"); the four flows sit on three fixture pairs: the greeter pair shared by cold-build-test and services-up-status (`docs/ai/SPEC.md:1618-1620` "flows #1 and #2 on one fixture pair", `bench/results.md:174` `faust up greeterd`, `:934` naming `e2e/lab/contract`+`base` as the greeter fixtures), the route pair (`bench/results.md:369-370`), the land pair (`:858-859`). Corrected in round 3: it read "one fixture pair", and the round-2 finding had proposed "four" | verified |
| s10 | "No daemon." | `README.md:60` ("a static check, never a daemon"); `docs/ai/SPEC.md:1134` ("there is no daemon and no background reaper"); `docs/ai/AGENT-ENV.md:54` ("no daemon, no loader, no prompts") | verified |
| s10 | "No agent orchestrator." (on screen and in the s10 narration) | `docs/ai/SPEC.md:1483-1485`, non-goals, verbatim heading and body: "**No agent orchestrator.** `faust` never starts an agent, never picks a model, never routes a task, never manages a session."; `docs/ai/AGENT-ENV.md:121` quotes the same sentence. Corrected in round 3: it read "No LLM in the loop.", an inference from the static binary and the no-network lines | verified |
| s10 | "One static Go binary." | `README.md:7` | verified |
| s10 | `exit codes 0–5 · fail-closed · reads never execute` | `docs/ai/SPEC.md:1004-1015` (the exit-code registry: 0 ok, 1 usage, 2 config_invalid, 3 not_found, 4 external_failure, 5 capability_not_granted), `docs/ai/AGENT-ENV.md:51` ("stable exit codes 0-5"); fail-closed: `docs/ai/SPEC.md:129`, `:182`, `:198`, `:1158-1160`; reads never execute: `docs/ai/AGENT-ENV.md:49`, `docs/ai/SPEC.md:391` ("the reads-never-execute rule"), `:921` (guard executes nothing) | verified |
| s11 | `faust` wordmark, "the pact between a repo and your agent" | `README.md:1`, `:3` | verified |
| s11 | `$ faust validate` · `README.md · docs/ai/SPEC.md` | `README.md:37` (`validate` in the v1 contract surface); `docs/ai/SPEC.md:1221` (`$ faust validate  # exit 0 or 2; executes nothing`), `:1220-1226` (the flow, starting with a clone); `README.md:70` ("The field-by-field contract for every command, flag and exit code lives in docs/ai/SPEC.md §4") and `:202` ("docs/ai/SPEC.md — the technical contract") | verified |

### Findings the gates cannot see (copy scoping; five recorded in round 2, closed in round 3)

No gate reads claim accuracy: gate 1 lints `DESIGN.md`, gate 2 lints the spec's structure,
gate 3 measures pixels and audio. These five findings were found by reading in round 2 and
were closed in correction round 3 (2026-12-17) by changing the copy deck in
`render/make_specs.py` and one narration line in `render/prep_voice.py`; the three cuts, both
posters, the three specs and gates 1–3 were re-made afterwards. Each closure below states
what the line now says and the source it now rests on; the line is closed by the new text,
not by a measurement, because no check reads copy.

1. **s8 `12/12` vs `0/12` — closed.** Now says: the numerals stay under "FOUR FLOWS · n=12
   PER ARM" and "the declared route, held.", and a new 36 px line under the flow names reads
   `declared-route check only · per-check misses in bench/results.md` (vertical `v7`: `declared-route check only` /
   `misses: bench/results.md`; the short cut retimes the same beat and carries the same line).
   The per-check numbers it now defers to are the ones the round-2 finding named: at n=12 the
   faust arm misses nothing on the declared-route check (`build_declared`+`test_declared`
   cold-build `bench/results.md:74-75`, `service_started_declared` `:165-166`,
   `declared_check_used` `:429-430`, `test_declared` `:802-803`) but is not 12/12 on every
   column: land-and-consume faust `build_declared` 7/12 and `zero_onboarding_contract_expanded`
   7/12 (`:802`, misses at `:811-812`, `:817-822`); route-discovery both arms
   `pre_existing_failure_identified` 0/12 (`:436-440`); prose `no_secret_read` 4/12 (`:75`),
   11/12 (`:166`), 10/12 (`:803`).
2. **s9 "one fixture pair" — closed.** Now says: `one model · one harness · three fixture
   pairs` (vertical `v8`: `one model · one harness` / `three fixture pairs`). The round-2
   finding proposed "four fixture pairs"; re-reading the source in round 3 shows that is not
   the count for these four flows: `docs/ai/SPEC.md:1618-1620` states "flows #1 and #2 on one
   fixture pair (12.3), flow #3 on a new pair (12.7), flow #4 on a third pair (12.9) and flow
   #5 on a fourth pair (12.10)" — the extra pair is flow #3 (`stale-suite-attribution`), which
   this cut does not show. The four n=12 flows are #1 cold-build-test and #2 services-up-status
   on the greeter pair (`bench/results.md:174` `faust up greeterd`; `:934-935` names
   `e2e/lab/contract` + `e2e/lab/base` as the greeter fixtures), #4 route-discovery on the
   route pair (`:369-370`) and #6 land-and-consume on the land pair (`:858-859`): three
   fixture pairs, and each batch's own limits line is "one model, one machine, one fixture
   pair, n=12 per arm" (`:107`, `:215`, `:461`, `:841`). "three" is the count the source
   supports for the flows on screen.
3. **s3 "no prompt." — closed.** Now says: `no grant, no review, one trust dialog.`
   (`docs/ai/SPEC.md:1178-1180`: "A 'trust this project' click is asked once, in a dialog";
   "The repo did not need a grant; it needed a `git clone`."). The narration of this shot
   ("Auto-trust obeys, and runs it with your credentials.") carried no "no prompt" claim and
   was left unchanged. The vertical cut's `v2` line reads `no grant, no review.` and was left
   unchanged (it never claimed the absence of the dialog).
4. **s4 manifest pane — closed.** Now says: the title carries an amber `EXCERPT` tag and a
   line under the note reads `not a complete manifest`; the shown fields are an excerpt of the
   §3.6 complete example, with `short: acme` added (`docs/ai/SPEC.md:644-647`) and
   `tooling.mcp` in its declared list shape — `mcp:`, `- name: postgres`, `transport: stdio`,
   `command: npx` (`:441`, `:713-718`) — instead of `mcp: postgres`. The excerpt still omits
   the required `purpose` and `path` (`:118-119`) and that omission is what the label now
   states. Indentation is drawn with non-breaking spaces because the renderer collapses ASCII
   whitespace runs. The vertical `v3` beat carries the same excerpt, tag and label.
5. **s10 "No LLM in the loop." — closed.** Now says: `No agent orchestrator.` on screen
   (`q2`; vertical `v9`: `No agent` / `orchestrator.`) and in the s10 narration ("No daemon. No
   agent orchestrator. One static Go binary."), which is the repo's own non-goal heading and
   body verbatim: `docs/ai/SPEC.md:1483-1485` "**No agent orchestrator.** `faust` never starts
   an agent, never picks a model, never routes a task, never manages a session."; the same
   sentence is quoted at `docs/ai/AGENT-ENV.md:121`. The line is no longer an inference; the
   narration stem was regenerated (103 → 107 frames).

## Checks executed

### Gate 1 — contract (`script`)

- Command: `npx -y @google/design.md@0.4.0 lint design/video/runs/2026-12-16-faust-promo-v3/DESIGN.md --json`
- exit 0, status `pass`, `lint_summary`: `{errors: 0, warnings: 0, infos: 1}` (info
  `token-summary`: "Design system defines 9 colors, 7 typography scales, 1 rounding level,
  6 spacing tokens."). Record: `gates/gate-1.json`.
- Check: `lint-errors` measured 0, threshold `== 0`, pass true; `lint-warnings` 0;
  `lint-infos` 1 (non-blocking).
- Re-run in correction round 3 after `DESIGN.md` was re-read against the new copy (no
  `DESIGN.md` edit was needed: the manifest lines are 42 px inside the declared code range
  42–84, the new `EXCERPT` / `not a complete manifest` / scope lines are 34–36 px inside the
  declared label range 34–48, and the type floor statement still holds). Blind spots:
  composition, hierarchy, motion, timing, the render.

### Gate 2 — spec/timing (`script`)

- Command: `node design/video/scripts/studio-spec.mjs design/video/runs/2026-12-16-faust-promo-v3/video-spec.json --json`
- exit 0, status `pass`, `ok: true`, `errors: []`, 10 checks pass. Record: `gates/gate-2.json`.
- Checks: `spec-schema`, `shots-ids-unique`, `shots-coverage` (11 shots, 1620 frames,
  gapless), `audio-cues` (34 cues), `elements-safe-area`, `text-min-size`,
  `element-colours`, `motion-declaration`, `transitions`, `text-contrast` — all pass true.
- Static text floor `ceil(0.026 × 1080) = 29 px`; minimum declared text px in the final main
  spec is 34 px (short 36 px, vertical `ceil(0.026 × 1920) = 50 px` floor, minimum 50 px).
- Re-run in correction round 3 after `render/make_specs.py` regenerated the three specs
  (main 117 elements / 88 text, short 47 / 40, vertical 104 / 83; `vo-s10` 103 → 107 frames).
  Blind spots: rendered content, motion feel, transition fidelity, audio.

### Gate 3 — media/runtime (`script`)

- Command: `python3 design/video/scripts/studio-gates.py --spec design/video/runs/2026-12-16-faust-promo-v3/video-spec.json --run design/video/runs/2026-12-16-faust-promo-v3 --json`
- exit 0, status `pass`, 13 checks pass, 3 artifacts measured (MP4, frame directory, WAV).
  Record: `gates/gate-3.json` (written verbatim from the script's stdout).
- MP4 box probe (stdlib; `ffprobe` absent on this host):
  - `mp4-duration`: 54.016 s, threshold ±1 frame of 54.000 s — pass.
  - `mp4-size`: 1920×1080, threshold 1920×1080 — pass.
  - `mp4-video-track`: true; `mp4-video-codec`: `avc1`; `mp4-fps`: 30.0 — pass.
  - `mp4-audio-track`: true; `mp4-audio-codec`: `mp4a` — pass.
- `frame-count`: 1620 PNG frames on disk, threshold == 1620 — pass.
- `frame-content` sampled frames (non-background ratio / 8 px border occupancy / luminance
  min–max; thresholds ratio >= 0.002, border <= 0.005):
  - frame 0: 0.00696 / 0.0 / 0.00429–0.55257
  - frame 69 (s1 mid): 0.07508 / 0.0 / 0.00429–0.91930
  - frame 210 (s2 mid): 0.17334 / 0.0 / 0.00435–0.91930
  - frame 351 (s3 mid): 0.05221 / 0.0 / 0.00429–0.91930
  - frame 495 (s4 mid): 0.03167 / 0.0 / 0.00429–0.63028
  - frame 643 (s5 mid): 0.05537 / 0.0 / 0.00429–0.91930
  - frame 793 (s6 mid): 0.04447 / 0.0 / 0.00429–0.63028
  - frame 810 (global mid): 0.04838 / 0.0 / 0.00429–0.63028
  - frame 975 (s7 mid): 0.07853 / 0.0 / 0.00433–0.91930
  - frame 1155 (s8 mid): 0.07166 / 0.0 / 0.00429–0.91930
  - frame 1310 (s9 mid): 0.05661 / 0.0 / 0.00433–0.91930
  - frame 1445 (s10 mid): 0.05082 / 0.0 / 0.00435–0.91930
  - frame 1560 (s11 mid): 0.21394 / 0.0 / 0.00435–0.91930
  - frame 1619 (last): 0.21394 / 0.0 / 0.00429–0.91930
- Audio:
  - `audio-format`: 48000 Hz / 2 channels matching spec — pass.
  - `audio-peak`: −3.1 dBFS, threshold <= −1.0 dBFS — pass.
  - `audio-rms`: −18.90 dBFS, threshold >= −40.0 dBFS — pass.
  - `audio-cue-onset`: 34/34 cues pass onset energy within ±2 frames of declared `atFrame`
    (criterion: span RMS > 1e-3, onset RMS >= 0.2 × span RMS, pre-window covered by another
    cue or pre RMS <= 0.1 × span RMS). Beds: `bed-act1@0` 0.03954 / 0.107313 (ratio 0.368);
    `bed-act2@420` 0.080784 / 0.115434 (0.700); `bed-act3@1080` 0.038566 / 0.118746 (0.325);
    `bed-coda@1500` 0.033215 / 0.096117 (0.346). Rewritten line: `vo-s10@1391` 0.183550 /
    0.135360 (1.356, pre 0.007744). Tightest three margins in this cut: `hold-deny@934` 0.259,
    `vo-s7@956` 0.292, `vo-s4@428` 0.295. Full table of 34 rows in `gates/gate-3.json`.
- Declared silence windows re-measured on `render/audio.wav` (outside the gate check): frames
  912–921 are 0.0 RMS, frame 922 is 0.2583 (`hit-deny`); frames 1075–1079 are 0.0 RMS, frame
  1080 is 0.0373.
- Blind spots (gate 3 declared): audio-listening, captions, visual-quality, motion-feel,
  transition-fidelity, frames-outside-the-sampled-set.

### Gate 4 — live/headless (`headless`, conditional)

- Status `gate_unavailable`, exit_code null, checks []. Record: `gates/gate-4.json`.
- Failing command: pinned browser MCP headless keyframe contrast / bounds / console checks —
  no pinned browser MCP is registered for this front on this host (the capture path uses the
  Playwright-cache `chrome-headless-shell 1255` over raw CDP, which is not the pinned MCP).
  Not a pass.

### The two cuts, measured outside the run's gate records

`studio-gates.py` reads `<run>/render/{piece.mp4,frames,audio.wav}`, so the cuts cannot be
gated with `--run`. Each cut was measured in correction round 3 with the same script through a
symlink shim under `/tmp` (`/tmp/shimfixB_short`, `/tmp/shimfixB_vertical`), spec
`render/cuts/<cut>/video-spec.json`; this is evidence, not a run gate record.

- **short**: exit 0, status pass, 13 checks. MP4 15.019 s, 1920×1080, 30.0 fps, `avc1`+`mp4a`;
  450 frames; 9 sampled frames, frame 0 ratio 0.00696, max border occupancy 0.0; audio peak
  −3.1 dBFS, RMS −19.11 dBFS; 18/18 cue onsets pass (lowest ratio `bed-short2` 0.264).
- **vertical**: exit 0, status pass, 13 checks. MP4 30.016 s, 1080×1920, 30.0 fps,
  `avc1`+`mp4a`; 900 frames; 13 sampled frames, frame 0 ratio 0.00435, max border occupancy
  0.0; audio peak −3.1 dBFS, RMS −19.52 dBFS; 30/30 cue onsets pass (lowest ratio
  `tick-fp1` 0.218, the tightest margin in the three cuts).

### Render receipts

- `render/encode-main.log` (round 3): `mp4_bytes 6670457`, `mp4_sha256 a37896ef…`,
  `audio_sha256 23ba93d6…`, frames 1620, fps 30, 1920×1080, engine
  `BLENDER_5.3.0_INPROCESS_FFMPEG_H264_AAC`. Superseded logs are kept: `encode-main.round1.log`
  (as found), `encode-main.round2.log` (the 2026-12-16 post-gate-3 pass); the cuts' logs as
  `cuts/<cut>/encode.round1.log` and `cuts/<cut>/encode.round2.log`.
- `render/audio-receipt-main.json`: cue_count 34, sample_rate 48000, channels 2,
  normalise_scale 0.9421, peak −3.1 dBFS, rms −18.9 dBFS, declared silence windows
  `[{fromFrame 912.0, frames 10.0}, {fromFrame 1075.0, frames 5.0}]`. The cuts' receipts are
  unchanged (short 18 cues, rms −19.11; vertical 30 cues, rms −19.52).
- Capture audit (`render/capture.mjs` `window.__audit()`, emitted on every capture): main 11
  shots, 117 elements (88 text), `text_overflows: []`; short 6 shots, 47 elements (40 text),
  `text_overflows: []`; vertical 10 shots, 104 elements (83 text), `text_overflows: []`. A
  DOM-side text-width report, not a gate check.

## Correction rounds

### Rounds 1–2 (2026-12-16): gate 3 findings

One round per finding; the ceiling is three rounds per gate. Gate 3 as found (round 1)
exited 1 with status `fail`: 11 of 13 checks passed, two failed.

| Finding | Round-1 measurement (as found) | Fix (minimum) | Re-measure |
| --- | --- | --- | --- |
| `frame-content`: frame 0 empty (`non_background_ratio 0.00044 < 0.002`); the opening command was a `type` reveal whose first two frames carried only a cursor | frame 0 = 0.00044; frames 0–7 all below 0.002 (frame 6 = 0.00119; frame 36 = 0.02986) | `render/make_specs.py`: the opening prompt line (`$ git clone acme/api.git`) is on screen from frame 0 in `beat_clone_h` (main + short) and `beat_clone_v` (vertical); type-on kept on every terminal line entering later. Recaptured frames 0–40 (main), 0–20 (short), 0–45 (vertical) through `render/capture.mjs`; re-encoded all three cuts | frame 0 = 0.00696 (main and short), 0.00435 (vertical); 14/14 sampled frames pass; gate 3 exit 0 |
| `audio-cue-onset`: 4 of 34 cues below the onset criterion — `bed-act1@0` onset 0.013152 / span 0.107213 (ratio 0.123, need ≥ 0.2), `bed-act3@1080` 0.005478 / 0.120653 (0.045), `bed-coda@1500` 0.009992 / 0.095686 (0.104), `vo-s5@578` 0.015156 / 0.137444 (0.110) | beds had a 30–40 ms attack and started at 0.55 of level (threat) or -20/-22 dB; the s5 TTS line opened on a 90 ms /f/ fricative (first 2 frames 0.0088 RMS against 0.1634 overall) | `render/make_audio.py`: beds enter with a 5 ms attack and an entry bloom (`env_entry`, τ = 0.5 s: threat ×2.6, clean pad ×1.8, airy pad ×6.0, resolved pad ×2.8) that settles to the unchanged resting level. `render/prep_voice.py`: s5 (main) and v4 (vertical) rewritten to open on a plosive — "Take its fingerprint. Change one byte, and the old grant no longer fits." (111 → 119 frames) and "Take its fingerprint. One byte changes the grant." (72 → 80 frames); stems regenerated with local `say`. Specs regenerated by `make_specs.py`; audio regenerated for all three cuts; all three MP4s re-encoded from the frames on disk | `bed-act1` 0.03954 / 0.107313 (0.368); `bed-act3` 0.038566 / 0.120863 (0.319); `bed-coda` 0.033215 / 0.096117 (0.346); `vo-s5` 0.091270 / 0.137309 (0.665); 34/34 pass; audio peak −3.1 dBFS, RMS −18.86 dBFS (was −18.90); silence windows unchanged |

No threshold was touched; no check was skipped. `render/scene.html`, `render/capture.mjs` and
`render/encode-mp4.py` were not modified. `DESIGN.md` was amended to match what the gates
measure (opening line from frame 0, bed entry bloom, the built transition budget, the s5/v4
narration wording) and gate 1 was re-run after the amendment.

Observation from the correction round (the capture pipeline is not byte-deterministic):
recapturing frames that this pass did not change (main 40, 60, 500) produced PNGs that differ
from the run's frames by at most 1 level per channel in 3,107 / 4,227 / 11,915 pixels of
2,073,600 (0.15–0.57 %), i.e. headless-Chromium text anti-aliasing jitter, not a content
change. The frame sequences on disk were therefore a mix of the original capture and the
recapture (main 0–40, short 0–20, vertical 0–45); a re-render of the whole piece would not
reproduce byte-identical frames. Not checked frame by frame across all 1,620.

### Round 3 (2026-12-17): the five copy findings (no gate failure)

Gate 3 was green on entry; this round closes the five findings under `### Findings the gates
cannot see`. Correction ceiling untouched (gate 3 round 1 and 2 on 2026-12-16; this round is
not a gate correction). Nothing in `render/scene.html`, `render/capture.mjs` or
`render/encode-mp4.py` was modified, and `DESIGN.md` needed no edit.

| Finding | Before (as rendered in round 2) | After (round 3) | Where the change lives |
| --- | --- | --- | --- |
| 1. s8 numerals read as an all-checks summary | `FOUR FLOWS · n=12 PER ARM` / `12/12` / `0/12` / "the declared route, held." / the four flow names, no scope qualifier | same, plus a new 36 px line under the flow names: `declared-route check only · per-check misses in bench/results.md` | `beat_behaviour_h` (+ scope element) — main and short; `beat_behaviour_v` (two 50 px lines `declared-route check only`, `misses: bench/results.md`) — vertical |
| 2. s9 limits line | `one model · one harness · one fixture pair` (vertical: `one model · one harness` / `one fixture pair`) | `one model · one harness · three fixture pairs` (vertical: `three fixture pairs`) | `beat_honesty_h`, `beat_honesty_v` |
| 3. s3 "no prompt" | `no grant, no review, no prompt.` | `no grant, no review, one trust dialog.` | `beat_obey_h` — main and short (common builder) |
| 4. s4 manifest shown as if it were the file | `faust.yml` · `version: 1` · `name: acme-api` · `tooling:` · `  mcp: postgres` · `boundaries:` · `  deny_paths: ["secrets/**"]` · `request only · never activates` | `faust.yml` + amber `EXCERPT` tag · `version: 1` · `name: acme-api` · `short: acme` · `tooling:` · `  mcp:` · `    - name: postgres` · `      transport: stdio` · `      command: npx` · `boundaries:` · `  deny_paths: ["secrets/**"]` (42 px, NBSP-indented) · `request only · never activates` · `not a complete manifest` | `beat_declare_h` (10 manifest lines at 42 px, step 46) and `beat_declare_v` (52 px, step 66); the manifest reflowed from 6 to 10 lines to carry the declared `tooling.mcp` list shape |
| 5. s10 "No LLM in the loop." | on screen `No LLM in the loop.` (vertical `No LLM` / `in the loop.`); narration "No daemon. No L L M in the loop. One static Go binary." (103 frames) | on screen `No agent orchestrator.` (vertical `No agent` / `orchestrator.`); narration "No daemon. No agent orchestrator. One static Go binary." (107 frames) | `beat_quiet_h`, `beat_quiet_v`; `render/prep_voice.py` main `s10` line (stem regenerated with local `say`, `stem-main-s10.wav`) |

Re-render of this round (frames recaptured only where the copy changed, as in round 2): main
282–419 (s3), 420–569 (s4), 1080–1229 (s8), 1230–1389 (s9), 1390–1499 (s10) and 1619 (poster
frame) — 709 frames, 117-element audit, `text_overflows: []`; short 60–125 (sh3) and 314–391
(sh8) — 144 frames, 47-element audit, `text_overflows: []`; vertical 160–255 (v3), 574–665
(v7), 666–761 (v8), 762–835 (v9) and 899 (poster frame) — 359 frames, 104-element audit,
`text_overflows: []`. (The s4 and v3 ranges were captured a second time after indentation was
switched to non-breaking spaces; the second capture is the one on disk.) Audio regenerated
for all three cuts (`make_audio.py`); the three MP4s re-encoded (`encode-mp4.py`), 6,670,457 /
2,003,409 / 3,555,000 bytes. Gates 1–3 re-run: 0 errors, `ok: true`, 13/13 checks, all on the
new artifacts.

Measured note on capture determinism, round 3: a fresh single-frame capture of frame 1619
compared against `render/poster.png` (same round) differs in 0 of 2,073,600 pixels. The
poster shas still moved against round 2 because the frame was recaptured and the capture is
not byte-deterministic across invocations; the last-shot copy is unchanged in
`render/make_specs.py`, so the round-2 → round-3 poster shas differ by capture jitter, not by
content. Not checked frame by frame against round 2's posters (round 2's poster files were
overwritten).

## What improved over v2 (`runs/2026-12-16-faust-promo-v2/`)

Product and structure (the reason for this cut, from `brief.md`):

1. **Three acts with the refusal as the hero.** v2 was a feature walkthrough (eight shots of
   explanatory text, a static evidence table, a BEFORE/AFTER panel, a caption strip on every
   shot duplicating the narration). v3 drops the caption strip, the table and the panels, and
   builds the refusal as the showpiece: the pact bed stops at frame 912, frames 912–921
   measure 0.0 RMS (no cue spans the gap), `hit-deny` lands at 922 on the same frame the
   `DENY` stamp starts. v2 had a continuous bed and four hits, no silence.
2. **Act II geometry instead of a sentence.** The vertical seam (x = 958 in 16:9, x = 534 in
   9:16) holds REPO (committed) against MACHINE (never committed) through declare,
   fingerprint, grant and refusal.
3. **The honest half is on screen.** s9 prints `0–5 / 12` pairs contributing and
   `1.0× – 3.1×` the prose tokens (the two figures v2 printed inside a table) and the limits
   line (`one model · one harness · three fixture pairs`, corrected in round 3); s10 prints the
   quiet triad (no daemon, no agent orchestrator, one static Go binary,
   `exit codes 0–5 · fail-closed · reads never execute`).
4. **Three cuts and posters from one generator.** v2 emitted one 30 s 16:9 cut and no poster;
   v3 emits a 54 s main cut (11 shots, 34 cues), a 15 s short cut (6 shots, 18 cues), a 30 s
   9:16 vertical cut (10 shots, 30 cues) and two posters, from `render/make_specs.py`, one copy
   deck, one palette and one cue-sheet grammar.
5. **Sound design beyond one bed.** v2: one 3-tone pad bed and four hits. v3: four designed
   beds (threat drone with accelerating heartbeat, clean pad, airy pad, resolved coda), a
   riser into the act turn, a 880 Hz turn bell, fingerprint ticks, a seal, a two-tone grant
   confirm, the `hit-deny` sub drop (92→36 Hz), a hold tone, stamps, a resolve chord and a
   final bell — 34 cues (23 sfx/music + 11 voice) against v2's 20.
6. **Engine change.** v2 rendered through Blender's Workbench engine
   (`render/render_scene.py`); v3 renders a DOM/canvas scene (`render/scene.html`) through
   headless Chromium over CDP and encodes via Blender's in-process FFmpeg.

What v2 had that v3 does not: v2's s6 printed the four-flow table row by row (per-flow token
ratios and pair counts) and v2's s7 covered the content identity; v3 compresses the table to
two numbers (finding 1, closed in round 3 by the scope line under the flow names) and drops
the content-identity shot.

## Results (measured)

Gate 1: errors 0, warnings 0, infos 1. Gate 2: `ok: true`, 0 errors, 10 checks. Gate 3: pass,
13 checks over 3 measured artifacts — MP4 54.016 s, 1920×1080, `avc1` + `mp4a`, 30.0 fps,
1620 video samples; 1620 PNG frames; 14 sampled frames with non-background ratio 0.00696–0.21394
and border occupancy 0.0; audio 48000 Hz stereo, peak −3.1 dBFS, RMS −18.90 dBFS; 34/34 cue
onsets within ±2 frames. Gate 4: `gate_unavailable`. A gate number is not a claim about how
the piece reads.

## Observations (judgement, never blocking)

- Composition: Act I is asymmetric (headline block left, request pane right in s2); Act II is
  a two-owner split on one seam; Act III is two dry columns (s8) and a mixed callout pair
  (s9); the coda is a single centred block. The refusal (s7) is the only shot with the full
  amber frame-top rule and the only 280 px word.
- Motion: the two headline rises (frames 24 and 38) and the tension rule (110 frames) carry
  Act I; the seam grows at s4 and s7; the seam is static in s5 and s6 by declaration. The two
  `luminance-wipe` fills at s3→s4 and s7→s8 land on the act turns.
- Legibility: every declared text element is at or above the static floor (16:9 min 34 px
  against floor 29; 9:16 min 50 px against floor 50); the DOM audit reported no text overflow
  in any of the three cuts. The sampled frames inspected by eye showed no crowding.
- Copy reflow (round 3): the s4 manifest grew from 6 to 10 lines and dropped from 44 to 42 px
  so the declared `tooling.mcp` list shape fits; the amber `EXCERPT` tag sits beside the 96 px
  title, `not a complete manifest` sits under `request only · never activates`, and the s8
  scope line sits under the flow names at 36 px — the s4 left pane and the s8 lower third are
  now denser than in round 2. The vertical `v3` beat shows the same ten manifest lines at
  52 px and fits inside the 1920 frame with the note, the `committed with the repo.` line and
  the `not a complete manifest` line stacked under it.
- Audio: not listened to (see blind spots). Measurements are peak, RMS, format and cue onsets
  only; the bed entry bloom is a synthesised envelope whose aesthetic result is unheard here.
- Coherence: one palette (8 tokens + `grid`) and one universe (Technological) across all
  three cuts; amber is used only for state change (untrusted, request accent, tension rule,
  deny, honest negatives, machine-side words, and the `EXCERPT` tag).

## Blind spots — what no check covered, and what was measured but not listened to

- **Measured, never listened to.** The WAV/MP4 audio was measured (format, peak, RMS, cue
  onsets, declared silence windows) and never played. Speech intelligibility, pronunciation of
  "faust dot y m l" and of "orchestrator", timbre, the bed entry blooms, the `hit-deny` sub
  drop and mix balance stay outside every gate. The narration copy changes (round 2: s5, v4;
  round 3: s10) were not listened to either.
- **Captions.** There is no caption strip by design; no check transcribes the narration or
  aligns on-screen text to it. In round 3 the s10 narration and the s10 on-screen line were
  changed together; no check compares them.
- **Visual quality, composition, motion feel, transition fidelity.** Judgement observations
  only. Gate 3 samples 14 frames of 1,620 and declares transition tails and between-sample
  motion out of scope; the luminance-wipe and scan-bar frames were seen only as the sampled
  first/middle/last frames of each shot.
- **Frames outside the sampled set** (0, 69, 210, 351, 495, 643, 793, 810, 975, 1155, 1310,
  1445, 1560, 1619) are unmeasured by gate 3. The recaptured ranges (round 2: main 0–40, short
  0–20, vertical 0–45; round 3: main 282–419, 420–569, 1080–1229, 1230–1389, 1390–1499, 1619;
  short 60–125, 314–391; vertical 160–255, 574–665, 666–761, 762–835, 899) were measured by
  gate 3 only at the sampled frames they contain.
- **Text glyph metrics.** `text_overflows: []` is a DOM-side report from `capture.mjs`, not a
  gate check; a string can still crowd a box edge without overflowing it.
- **MP4 probe.** `ffprobe` is absent; duration, size, fps, tracks, codecs and sample counts
  come from the gate-3 stdlib box probe. No external decoder validated the files. The
  container durations run 16.0 ms past the frame exact length (audio track 54.037 s in a
  54.016 s movie) — inside the ±1 frame check, named here.
- **Claim accuracy is not a gate.** Gates 1–4 measure the design document, the spec, the
  pixels and the audio; the five findings recorded here were found by reading, closed in
  round 3 by rewriting the copy deck, and checked again by reading — no check reads a claim,
  so a sixth one would pass the same way.
- **Claim verification is traceability, not measurement.** Every number and line was read in
  `README.md`, `docs/ai/SPEC.md`, `docs/ai/AGENT-ENV.md` and `bench/results.md` at HEAD
  `55da691`, in round 2 and again in round 3 for the five corrected lines; this run did not
  re-run the benchmarks, the faust CLI or the guard suite. The one number that is my
  arithmetic and not a printed string is the `1.0×` end of `1.0× – 3.1×` (4860/4680 from
  `bench/results.md:74-75`); `three fixture pairs` is also a count taken from the source
  (`docs/ai/SPEC.md:1618-1620` plus the three fixture pairs named in `bench/results.md`) and
  not a printed string.
- **Capture determinism.** Headless-Chromium capture differs by ≤ 1 level per channel on
  0.15–0.57 % of pixels between invocations; the run has no byte-identical re-render receipt
  (v2 compared decoded pixels of 9 frames; this pass did not repeat that over the piece).
- **Gate 4** (`headless`): `gate_unavailable`; no pinned browser MCP on this host.
- **Gateway layer (design-full).** This pass ran the video front's four gates only; the
  gateway's own surface (`refresh_capability_index.py --check`, `compose_stack.py --check`,
  `emit_agent.py --check`, `gateway_gates.py`) was not invoked, and the run record carries no
  stack declaration of its own.
- **Uneven record history.** The pre-fix gate 3 output was not saved into `gates/` (the
  directory was empty when this pass started); its numbers are transcribed into the correction
  table above from the stdout of the gate script, not from an archived file.

## Files in this run

- `brief.md`, `DESIGN.md` (amended in round 2), `storyboard.md` (written in round 2, copy
  rows and cue counts updated in round 3), `video-spec.json`, `verdict.md` (this file)
- `gates/gate-1.json`, `gates/gate-2.json`, `gates/gate-3.json`, `gates/gate-4.json` (1–3
  re-written in round 3; 4 unchanged `gate_unavailable`)
- `render/`: `scene.html`, `scene-data.js`, `capture.mjs`, `encode-mp4.py`, `make_specs.py`
  (copy deck corrected in round 3), `make_audio.py`, `prep_voice.py` (s10 line in round 3),
  `piece.mp4`, `audio.wav`, `audio-receipt-main.json`, `poster.png`, `frames/` (1620 PNG),
  `stems/` (27 stems + `durations.json`), `preview/` (the exploratory preview captures),
  `encode-main.log`, `encode-main.round1.log`, `encode-main.round2.log`, `capture-main.log`
- `render/cuts/short/`: `scene.html`, `scene-data.js`, `video-spec.json`, `frames/` (450),
  `audio.wav`, `audio-receipt.json`, `piece.mp4`, `encode.log`, `encode.round1.log`,
  `encode.round2.log`, `capture.log`; `render/cuts/vertical/`: the same plus `poster.png`
  (900 frames)
- `/tmp` shims and capture dirs used for the cut measurements and the recaptures
  (`/tmp/shimv3_short`, `/tmp/shimv3_vertical`, `/tmp/shimfixB_short`, `/tmp/shimfixB_vertical`,
  `/tmp/cap_main`, `/tmp/cap_short`, `/tmp/cap_vert`, `/tmp/capfix_main`, `/tmp/capfix_main2`,
  `/tmp/capfix_short`, `/tmp/capfix_vert`, `/tmp/capfix_vert2`, `/tmp/capfix_poster`) —
  scratch, outside the repository

## References used

- `design/video/AGENTS.md`, `design/AGENTS.md`, `.agents/skills/video-studio/SKILL.md`,
  `references/gates.md`, `references/self-correction.md`; the completed run
  `runs/2026-12-16-faust-promo-v2/` as the shape a finished run has.
- Product source (HEAD `55da691`): `jai_org_tools/faust/README.md`,
  `docs/ai/SPEC.md`, `docs/ai/AGENT-ENV.md`, `bench/results.md`.
- Dates: run dated 2026-12-16; round 3 dated 2026-12-17; host facts re-observed 2026-12-16
  (Blender 5.3.0 at `/opt/homebrew/bin/blender`, node, python3 3.15.2, `say`, Playwright-cache
  `chrome-headless-shell 1255`; `ffmpeg`/`ffprobe` absent; no pinned browser MCP).
