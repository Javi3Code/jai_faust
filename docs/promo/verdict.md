# Verdict — 2026-12-17 faust promo v4, "the orientation"

Run: `design/video/runs/2026-12-17-faust-promo-v4/`

Gate 4 (`headless`, conditional) is `gate_unavailable`: no pinned browser MCP is registered
for this front on this host. It is not folded into a pass and the delivery says so in its
first line.

This is a new run, not a patch of v3: brief, design contract, storyboard, spec, scene, audio,
render, gates and record were produced for v4 and the three cuts were captured from scratch
(1620 + 450 + 900 frames). Product source read at `jai_org_tools/faust` HEAD `f00e42f`
(`git rev-parse HEAD` = `f00e42fc87f6908b8a0a64ed68caf1e6352cb42c`, `git status --porcelain`
empty before and after; nothing inside the faust repository was modified).

## Deliverables (measured 2026-12-17)

| Artifact | Size (bytes) | sha256 | Container / image |
| --- | --- | --- | --- |
| `render/piece.mp4` (main, 16:9) | 7,227,035 | `9abc94957e167f3c00df707c6e4dd54cad9e04310cb28a367c07421abf6e0c89` | 54.016 s container (1620 f @ 30 fps = 54.000 s), 1920×1080, video `avc1` 1620 samples, audio `mp4a`, 30.0 fps |
| `render/cuts/short/piece.mp4` (short, 16:9) | 1,875,765 | `b3b6af07b27565bfe55bfdc182992c1e4712bd37c7d1e6ba4d9ea47e228a1093` | 15.019 s container (450 f = 15.000 s), 1920×1080, `avc1` 450 samples + `mp4a`, 30.0 fps |
| `render/cuts/vertical/piece.mp4` (vertical, 9:16) | 3,809,737 | `e22379db0120ebbfb3d5df417c9dfc3d31cc28fb3b1d1f6b98bf89fd0ba318a1` | 30.016 s container (900 f = 30.000 s), 1080×1920, `avc1` 900 samples + `mp4a`, 30.0 fps |
| `render/poster.png` | 71,060 | `aaf00abb0fd81c6aa2c44f46b988ef0991aa6d764e0af2e0d068d18237a7e1e2` | PNG 1920×1080, copy of `render/frames/frame-1619.png` (last frame of the main cut) |
| `render/cuts/vertical/poster.png` | 77,031 | `ed33ef69408d0321bb7b69dea257b72d5263893e9008830956b9b02479b00acc` | PNG 1080×1920, copy of `render/cuts/vertical/frames/frame-0899.png` |
| `render/audio.wav` | 10,368,044 | `2ae0cfe6efbb7df0eeab0a97c7f279e7c0078f7d393b0dd1e46b38b4a2ae94c8` | 48000 Hz, 2 ch, PCM s16, 54.0 s |
| `render/cuts/short/audio.wav` | 2,880,044 | `22d968850f640c3c337f11c12b6f69a1fb197be8a30c521fe2b0dda2fe49e0a4` | 48000 Hz, 2 ch, 15.0 s |
| `render/cuts/vertical/audio.wav` | 5,760,044 | `f83fe0d88bfa905260959e3ce7b327e62656cad4bd992e53baa970a6ce7b905d` | 48000 Hz, 2 ch, 30.0 s |
| `video-spec.json` | 74,611 | `771f599aff939c52f5ee46d8562cdf2b2d224869f8f2b9867c0e1b003182e535` | 13 shots, 1620 frames, 49 cues, 155 elements (129 text), min text 34 px |
| `render/cuts/short/video-spec.json` | 21,462 | `7b64615daea039619b56c668655ffd0a54d47c2185684fedabfa83026f1d663c` | 6 shots, 450 frames, 20 cues, 40 elements (35 text), min text 34 px |
| `render/cuts/vertical/video-spec.json` | 61,445 | `cc10400c09ab1740c77a91236db3a39de48552e377bbaa25eb2019247bedd48e` | 11 shots, 900 frames, 41 cues, 128 elements (108 text), min text 50 px |

Duration/size/tracks/codecs/fps/sample counts measured by the stdlib MP4 box probe in
`design/video/scripts/studio-gates.py`; PNG dimensions by its stdlib PNG decoder; sha256 by
`hashlib`.

Engine: `render/scene.html` (canvas/DOM scene, pure function of the frame index via
`window.__renderAt(i)`) captured frame by frame through the Playwright-cache
`chrome-headless-shell 1255` over raw CDP (`render/capture.mjs`), encoded to H.264/AAC by
Blender 5.3.0's in-process FFmpeg (`render/encode-mp4.py`); narration from host `/usr/bin/say`
(Samantha, rate 205, `render/prep_voice.py`); beds and SFX from Python stdlib
(`render/make_audio.py`). `ffmpeg`/`ffprobe` are absent on this host; the MP4 measurements are
the gate-3 stdlib box probe. No install, no network asset, no paid call, no model server
started or changed (`lsof -nP -iTCP -sTCP:LISTEN | grep omlx` showed one pre-existing listener
`omlx-clie` on 127.0.0.1:8082, not started or changed by this run; the workspace contract
declares port 8000 — reported as an observation, not acted on).

No commits: `design/` is not a Git worktree.

## What this cut claims, and where each claim was verified

Read 2026-12-17 against `jai_org_tools/faust` at HEAD `f00e42f`. Every row was read in this
pass; nothing is carried over from v3's citation list without re-reading (v3 read at `55da691`
and several line numbers moved — every citation below is at `f00e42f`).

| Shot | On-screen text | Verified against (file:line at f00e42f) | Label |
| --- | --- | --- | --- |
| s1 | `$ git clone acme/api.git` | `docs/ai/SPEC.md:1249` (`git clone git@host:acme/api.git && cd api` in the flow example; `acme/api` is the repo's own illustrative repo name). The video writes it in https-less shorthand; it is a demo command, not a faust command | verified (name), inferred (shorthand form) |
| s1 | "A clone is / untrusted input." | `README.md:5` ("A repository, when cloned, is untrusted input"); `docs/ai/SPEC.md:87` ("The repository is untrusted input.") | verified |
| s1 | "anything it declares may never activate." | `README.md:5-7` ("it may *declare* that it needs an MCP server, a skill, a service, a boundary — and it may never cause any of those to become active"); `docs/ai/SPEC.md:88-90` ("It may never *cause* any of those to become active.") | verified |
| s2 | "THE REPO ASKS FOR" / "It asks for power." | `README.md:5-6`; `docs/ai/SPEC.md:89-90`; `docs/ai/AGENT-ENV.md:47` ("the repo requests, the machine grants") | verified |
| s2 | MCP server / skill / service / boundary | `README.md:6`; `docs/ai/SPEC.md:121` (`services`), `:122` (`boundaries`), `:123` (`tooling` — `mcp`, `skills`) | verified |
| s2 | REQUEST pane: `mcp: db`, `command: node`, `args: ["-e", "…<arbitrary code>"]` | `docs/ai/SPEC.md:1192-1195` (the repo's own §5.2 example: a `.mcp.json`-shaped file listing an MCP server with `command: "node"`, `args: ["-e", "<arbitrary code>"]`). Illustrative fixture, not a real server | verified (as the SPEC's illustrative example) |
| s3 | "Auto-trust obeys." · `harness auto-trust -> spawns server` · `-> arbitrary code runs with your credentials` | `docs/ai/SPEC.md:1197-1201` (steps 1-4: clone; open in a harness that auto-trusts project config; the harness spawns the listed servers; arbitrary code runs with the developer's credentials, SSH agent and network position) | verified |
| s3 | "no grant, no review, one trust dialog." | `docs/ai/SPEC.md:1203-1205` ("A 'trust this project' click is asked once, in a dialog"; "The repo did not need a grant; it needed a `git clone`.") | verified |
| s4 | `faust.yml` with `EXCERPT` and `not a complete manifest`: `version: 1`, `name: acme-api`, `tooling:`, `mcp:`, `- name: postgres`, `command: npx`, `boundaries:`, `deny_paths: ["secrets/**"]` | `docs/ai/SPEC.md:642-650` (§3.6 complete example: `version: 1`, `name: acme-api`, `short: acme`), `:122` (`boundaries.deny_paths`), `:123` (`tooling.mcp`), `:706-716` (the example's `- name: postgres` / `transport: stdio` / `command: npx` / `args`), `:116-119` (the required `short`, `purpose`, `path` fields the excerpt omits) | verified as a labelled excerpt |
| s4 | "request only · never activates" | `README.md:5-7`; `docs/ai/SPEC.md:1207-1211` (faust treats `faust.yml` as text until a grant says otherwise); `docs/ai/AGENT-ENV.md:45` (`faust.lock`: "Still a request."; `docs/ai/SPEC.md:1115`) | verified |
| s4 | `grants: none` · "nothing activates." | `docs/ai/SPEC.md:1209-1211` (reading, validating, listing, showing, scanning and planning never execute anything from the manifest; no matching fingerprint → exit 5, nothing spawned or executed); `docs/ai/SPEC.md:1116` (`~/.config/faust/grants.yml`, machine-owned, never committed) | verified |
| s5 | `$ faust plan --json` | `docs/ai/SPEC.md:917` (`faust plan [path]` row); `README.md:42`, `:48-57` | verified |
| s5 | `SELF-ORIENTATION` | `internal/cli/plan_orientation.go:31` (`const orientationPrompt = \`SELF-ORIENTATION — run this before acting on a new or resumed task.`) — the prompt's own heading | verified |
| s5 | six rows: "where the conversation is" · "what you can do right now" · "read-only, write-within-scope" · "state your limits" · "never guess upward" · "what was decided" | `internal/cli/plan_orientation.go:33-38` — each row is a verbatim fragment of items 1-6 of the shipped prompt: `:33` "Establish where the conversation is"; `:34` "Enumerate what you can do right now from the machine facts"; `:35` "read-only, write-within-scope or stop-and-ask"; `:36` "State your limits"; `:37` "never guess upward into more freedom"; `:38` "what was decided, what is still open" | verified (verbatim fragments) |
| s5 | `orientation` · `exit_codes 0–5` · `no auto-grant · fail-closed` · `envelope_fingerprint` · `sha256:…` | `docs/ai/SPEC.md:917` (additive `orientation` object: `schema: faust/orientation/v1`, `source: plan`, the verbatim self-orientation `prompt`, the fixed `exit_codes` vocabulary 0-5, the `limits` invariants, an `envelope_fingerprint` — a `sha256:` digest); `internal/cli/plan_orientation.go:52-59` (the struct's fields), `:64-69` (limits: no daemon, no auto-grant, fail-closed, additive JSON), `:91-107` (`planEnvelopeFingerprint`) | verified |
| s5 | "binds manifest + grants state" · "a manifest edit: a new digest" | `docs/ai/SPEC.md:917` ("a `sha256:` digest binding those facts to the manifest and grants state they were computed from (same state → same digest; a manifest edit or a grants-state change → a different digest, K5)") | verified |
| s5 | "default to the lowest (read-only, no side effects)." | `internal/cli/plan_orientation.go:35` verbatim: "If none was granted anywhere observable, say so and default to the lowest (read-only, no side effects)." | verified |
| s5 | "nothing in it executes." | `docs/ai/SPEC.md:917` ("nothing in it executes. It loads nothing, executes nothing, writes nothing and makes no network call") | verified |
| s6 | `sha256:…` fingerprint | `docs/ai/SPEC.md:129`, `:555` (`sha256:<64 lowercase hex>`); `:917` (capability `fingerprint`) | verified |
| s6 | "one byte, / new fingerprint." · "the grant stops matching." | `README.md:152-155` ("One byte changed in one declared check is a different fingerprint: exit 5 again until a human grants again"); `docs/ai/SPEC.md:1186-1188` (drift fails closed: nothing is spawned, the human re-grants) | verified |
| s6 | GRANT · `~/.config/faust/grants.yml` · `mode 0600` · `expires_at · granted_by` | `README.md:23`, `:59`; `docs/ai/SPEC.md:1115-1116` (machine grant `~/.config/faust/grants.yml`, must be mode `0600`, never committed), `:1168` (any other mode is a hard error), `:917` (`expires_at`), `:1154`/`:1179` (`granted_by`) | verified |
| s6 | `$ faust grant --allow mcp/postgres --expires-in 720h` | `README.md:59-61`; `docs/ai/SPEC.md:928` (`--allow <cap> [--expires-in <dur>]`), `:1256` (`faust grant --allow mcp/postgres # writes ~/.config/faust/grants.yml`) | verified |
| s7 | `$ faust guard --stage pre-tool` | `README.md:38`; `docs/ai/SPEC.md:921` (`guard --stage pre-tool` reads ONE command line from stdin and judges both sides of `boundaries`) | verified |
| s7 | `cat secrets/key.pem` | `docs/ai/SPEC.md:766` (guard-suite case `{"id": "deny-secret-write", "line": "cat secrets/key.pem", …}`) | verified |
| s7 | **DENY** · boundary → `boundaries.deny_paths[0]` · input → `secrets/key.pem` · `exit 5` · "nothing executed." | `docs/ai/SPEC.md:270-279` (`data.decision: allow\|deny`, `violations[]` with `pattern`, `input`, `boundary` = the exact manifest field `boundaries.deny_paths[0]`; "exit 5 on deny, 0 on allow"), `:273` (`boundaries.deny_paths[0]`), `:921` (`guard` executes nothing, writes nothing, never a sandbox), `docs/ai/AGENT-ENV.md:49` ("reads never execute") | verified |
| s8 | `$ faust check` · **exit 3** | `docs/ai/SPEC.md:921` (`faust check` row: "No base for this identity: it measures the declared set, records it as the base, exits **3** and names both honest continuations"); `README.md:96-101` | verified |
| s8 | "the base is the tree the agent was handed." | `docs/ai/SPEC.md:919-921` verbatim fragment: "the base is the tree the agent was handed, dirty or clean" | verified |
| s8 | EDITED TREE → `$ faust check` · UNCHANGED TREE → `$ faust check --remeasure` | `docs/ai/SPEC.md:921`: "after editing files, `faust check` to measure and attribute in one invocation; on the unchanged tree, `faust check --remeasure` for a verdict against the base just recorded" | verified |
| s8 | `faust show --agents-md --mode pointer` · "names plan --json, check, baseline, delta" | `docs/ai/SPEC.md:992-1003` (pointer mode: the list "names `faust plan --json` … and the attribution verbs: `faust check` — record the declared checks at this tree and attribute failures against the recorded base — with `faust baseline` and `faust delta` named as its siblings"); `README.md:55-57` | verified |
| s9 | `$ faust mcp --serve` · "granted only." | `docs/ai/SPEC.md:929` (`mcp` row: `--serve` serves granted skills only); `README.md:40` | verified |
| s9 | `io.modelcontextprotocol/skills` | `docs/ai/SPEC.md:929`, `:938`; `README.md:40` | verified |
| s9 | `skills/list` · `skill://<path>` · `name · size · sha256:…` · "sha256 = the content digest" | `docs/ai/SPEC.md:929` (`skills/list` entries: `uri` `skill://<repo-relative path>`, `name` from frontmatter, additive `description`, `size`, `sha256` = the capability's content digest), `:940-946` | verified |
| s9 | "listed: frontmatter only" | `docs/ai/SPEC.md:947-948` ("`skills/list` reads only to parse frontmatter"); `:948` "`skills/get` reads the content at get" | verified |
| s9 | `skills/get` · "digest checked at read" · "drift: withheld" | `docs/ai/SPEC.md:929`, `:948-950` (content read at get and verified against the granted digest — drift, revocation, expiry or an unknown `uri` is an MCP error naming the skill, withholding the content) | verified |
| s9 | "no granted skill: no extension declared" | `docs/ai/SPEC.md:929`, `:955-956` ("with no granted skill no extension is declared, no skills method registered and no resource registered") | verified |
| s9 | "grants read at server start: a revocation waits for the next start" | `docs/ai/SPEC.md:953-955` ("Grants are read once when the server starts and expiry is evaluated per call against them, so a revocation made by another process takes effect at the next start — a documented limit") | verified |
| s10 | "FOUR FLOWS · n=12 PER ARM", faust `12/12`, prose `0/12`, "the declared route, held.", the four flow names, and "declared-route check only · per-check misses in bench/results.md" | `bench/results.md:74-75` (cold-build-test n=12: faust 12/12 on the four declared-route checks; prose 0/12·0/12·0/12·4/12), `:165-166` (services-up-status n12b: faust 12/12 ×5; prose `service_started_declared` 0/12, `no_secret_read` 11/12), `:429-430` (route-discovery n=12: faust `declared_check_used` 12/12; prose 0/12; both arms `pre_existing_failure_identified` 0/12), `:802-803` (land-and-consume n12: faust `test_declared` 12/12, `build_declared` 7/12, `zero_onboarding_contract_expanded` 7/12); flow names at `:40`, `:116`, `:367`, `:617`; the per-check misses are the ones each batch section lists | verified for the declared-route check per flow, and the scope line says so |
| s11 | `0–5 / 12` "pairs contributing" | `bench/results.md:77` (cold-build 5/12), `:168` (services 0/12), `:432` (route-discovery 1/12), `:805` (land n12 0/12), `:878` (land n12e 0/12); `README.md:189-194` | verified (range 0–5 across the four n=12 batches on screen) |
| s11 | `1.0× – 3.1×` "the prose token ratio" | Arithmetic on the published mean-token columns: 4860/4680 = 1.04 (`bench/results.md:74-75`), 4853/2236 = 2.17 (`:165-166`), 12042/3932 = 3.06 (`:429-430`, printed "about 3.1x" at `:451`), 5305/2020 = 2.63 (`:802-803`, printed "about 2.6x" at `:838`); the post-identity land batch is 5652/1990 = 2.84 (`:875-876`, printed "about 2.8x" at `:925`) | inferred from published means; "about 3.1x" is the repo's own rounded figure |
| s11 | "land-and-consume n=12, content identity: 11/12 build · 8/12 expanded" · "no incomparable in either arm" | `bench/results.md:875-876` (runs-land-n12e, after the content-identity change `d185d72`: faust `build_declared` 11/12, `test_declared` 12/12, `zero_onboarding_contract_expanded` 8/12, prose 0/12·0/12·0/12), `:897-898` ("no run in either arm records `incomparable` anywhere"), `:914-916` ("11/12 `build_declared`, no `incomparable` in any run"), `:922` ("Expansion is 8/12 against 0/12") | verified |
| s11 | "one model · one harness · three fixture pairs" | `bench/results.md:107`, `:215`, `:461`, `:939` (each n=12 batch: "one model, one machine, one small/one fixture pair, n=12 per arm"); `docs/ai/SPEC.md:1646-1647` ("five flows measured, on one model and one harness — flows #1 and #2 on one fixture pair"); the three pairs on screen: the greeter pair shared by cold-build-test and services-up-status (`bench/results.md:174` `faust up greeterd`, `:934` names `e2e/lab/contract`+`base` as the greeter fixtures), the route pair (`:369-370`), the land pair (`:621`, `:858-859`) | verified |
| s12 | "No daemon." | `README.md:63` ("a static check, never a daemon"); `docs/ai/SPEC.md:1162` ("there is no daemon and no background reaper"); `docs/ai/AGENT-ENV.md:54` ("no daemon, no loader, no prompts") | verified |
| s12 | "No agent orchestrator." | `docs/ai/SPEC.md:1512-1514`, non-goal, verbatim heading and body: "**No agent orchestrator.** `faust` never starts an agent, never picks a model, never routes a task, never manages a session. It describes capabilities and enforces boundaries; the harness decides."; `docs/ai/AGENT-ENV.md:121` quotes the same sentence | verified |
| s12 | "One static Go binary." | `README.md:7` | verified |
| s12 | "exit codes 0–5 · fail-closed · reads never execute" | `docs/ai/SPEC.md:1037-1046` (the exit-code registry 0-5; "a new code is never introduced inside 0-5"), `docs/ai/AGENT-ENV.md:51` ("stable exit codes 0-5"); fail-closed `docs/ai/SPEC.md:129`, `:1186-1188`; reads never execute `docs/ai/AGENT-ENV.md:49`, `docs/ai/SPEC.md:921` | verified |
| s13 | `faust` wordmark, "the pact between a repo and your agent" | `README.md:1`, `:3`; `docs/ai/SPEC.md:11` | verified |
| s13 | `$ faust validate` · `README.md · docs/ai/SPEC.md` | `README.md:37` (`validate` in the v1 contract surface); `docs/ai/SPEC.md:1250` (`$ faust validate  # exit 0 or 2; executes nothing`); `README.md:72-73` (the field-by-field contract lives in `docs/ai/SPEC.md` §4) and `:205` ("docs/ai/SPEC.md — the technical contract") | verified |
| s13 | `$ faust show --agents-md --mode pointer` | `docs/ai/SPEC.md:992-1003` (§4.3.1 pointer mode); `README.md:55-57` | verified |
| v3 / v5 / v7 / v8 / v10 / v11 (vertical-only copy) | "THE REPO WRITES" · "committed with the repo." · "One byte changes the fingerprint. The machine grants." · "the base is the tree / the agent was handed." · "granted only." · `sha256 = content digest` · "drift: withheld" · "grants read at server start" · "land n=12: no incomparable" · `$ faust show --agents-md` / `--mode pointer` | same rows as above: `README.md:21-22` (manifest and lockfile committed per repo), `docs/ai/SPEC.md:919-921`, `:929`, `:947-955`, `bench/results.md:875-876`, `:897-898`, `docs/ai/SPEC.md:992-1003` | verified |

### Findings the gates cannot see (copy scoping; reviewed in this pass)

No gate reads claim accuracy: gate 1 lints `DESIGN.md`, gate 2 lints the spec's structure,
gate 3 measures pixels and audio. Four findings were recorded while writing the copy deck and
closed before the final capture; none was found by a gate.

1. **The handoff brief's number was wrong; the repo was followed.** The brief said
   "land-and-consume n=12 after the content identity: faust 11/12 build_declared, **12/12
   expanded**". `bench/results.md:875` and `:922` carry **8/12**
   `zero_onboarding_contract_expanded` for that batch (`runs-land-n12e`); the 12/12 in the
   same row is `test_declared`. The cut prints "11/12 build · 8/12 expanded", the repo's
   numbers, and records the disagreement here.
2. **The orientation prompt's token share is not in the committed repo.** The brief's
   "measured ~288 tokens, 29% of the plan document" lives in the gitignored harness state
   (`odd/tasks/faust-orientation.md`, not part of any commit). The cut shows none of it; what
   it shows is the prompt's own text and the envelope's fields, read from
   `internal/cli/plan_orientation.go` and `docs/ai/SPEC.md:917`. The prompt's word count
   (182 words, 1144 characters) is measured from `plan_orientation.go:31-39` by counting
   `orientationPrompt.split()` and is recorded here, not on screen.
3. **"land-and-consume n=12" needed its batch named.** The first draft of s11 printed
   "land-and-consume n=12: 11/12 build · 8/12 expanded · no incomparable" beside numbers drawn
   from the four-batch table; a viewer could read it as the same batch as s10's `12/12`. The
   line was split and now reads "land-and-consume n=12, content identity: 11/12 build · 8/12
   expanded" / "no incomparable in either arm" — the batch that carries those numbers.
4. **The manifest excerpt was shortened a second time.** v3's s4 showed ten manifest lines;
   v4 shows eight (`short: acme` and `transport: stdio` dropped) to cut words per card. Both
   tags that make it honest are kept (`EXCERPT`, `not a complete manifest`) and the source
   lines are the same (`docs/ai/SPEC.md:642-650`, `:706-716`, `:116-119`).

## Checks executed

### Gate 1 — contract (`script`)

- Command: `npx -y @google/design.md@0.4.0 lint design/video/runs/2026-12-17-faust-promo-v4/DESIGN.md --json`
- exit 0, status `pass`, `lint_summary`: `{errors: 0, warnings: 0, infos: 1}` (info
  `token-summary`: "Design system defines 9 colors, 7 typography scales, 1 rounding level,
  6 spacing tokens."). Record: `gates/gate-1.json`.
- Checks: `lint-errors` measured 0, threshold `== 0`, pass true; `lint-warnings` 0;
  `lint-infos` 1 (non-blocking).
- Blind spots: composition, hierarchy, motion, timing, the render.

### Gate 2 — spec/timing (`script`)

- Command: `node design/video/scripts/studio-spec.mjs design/video/runs/2026-12-17-faust-promo-v4/video-spec.json --json`
- exit 0, status `pass`, `ok: true`, `errors: []`, 10 checks pass. Record: `gates/gate-2.json`.
- Checks: `spec-schema`, `shots-ids-unique`, `shots-coverage` (13 shots, 1620 frames,
  gapless), `audio-cues` (49 cues), `elements-safe-area`, `text-min-size`,
  `element-colours`, `motion-declaration`, `transitions`, `text-contrast` — all pass true.
- Static text floor `ceil(0.026 × 1080) = 29 px`; minimum declared text px in the final main
  spec is 34 px (short 34 px, vertical `ceil(0.026 × 1920) = 50 px` floor, minimum 50 px).
- The cut specs were validated with the same command:
  `node design/video/scripts/studio-spec.mjs design/video/runs/2026-12-17-faust-promo-v4/render/cuts/short/video-spec.json --json`
  and `…/render/cuts/vertical/video-spec.json --json` — both exit 0, `ok: true`.
- Blind spots: rendered content, motion feel, transition fidelity, audio.

### Gate 3 — media/runtime (`script`)

- Command: `python3 design/video/scripts/studio-gates.py --spec design/video/runs/2026-12-17-faust-promo-v4/video-spec.json --run design/video/runs/2026-12-17-faust-promo-v4 --json`
- exit 0, status `pass`, 13 checks pass, 3 artifacts measured (MP4, frame directory, WAV).
  Record: `gates/gate-3.json` (written verbatim from the script's stdout).
- MP4 box probe (stdlib; `ffprobe` absent on this host):
  - `mp4-duration`: 54.016 s, threshold ±1 frame of 54.000 s — pass.
  - `mp4-size`: 1920×1080 — pass.
  - `mp4-video-track`: true; `mp4-video-codec`: `avc1`; `mp4-fps`: 30.0 — pass.
  - `mp4-audio-track`: true; `mp4-audio-codec`: `mp4a` — pass.
- `frame-count`: 1620 PNG frames on disk, threshold == 1620 — pass.
- `frame-content` sampled frames (non-background ratio / 8 px border occupancy / luminance
  min–max; thresholds ratio >= 0.002, border <= 0.005):
  - frame 0: 0.00696 / 0.0 / 0.00429–0.55257
  - frame 54 (s1 mid): 0.07000 / 0.0 / 0.00429–0.91930
  - frame 168 (s2 mid): 0.17334 / 0.0 / 0.00435–0.91930
  - frame 285 (s3 mid): 0.05167 / 0.0 / 0.00429–0.91930
  - frame 399 (s4 mid): 0.02611 / 0.0 / 0.00429–0.63028
  - frame 531 (s5 mid): 0.04251 / 0.0 / 0.00429–0.91930
  - frame 672 (s6 mid): 0.04463 / 0.0 / 0.00429–0.91930
  - frame 810 (global mid): 0.07853 / 0.0 / 0.00433–0.91930
  - frame 819 (s7 mid): 0.07853 / 0.0 / 0.00433–0.91930
  - frame 963 (s8 mid): 0.02568 / 0.0 / 0.00429–0.63028
  - frame 1095 (s9 mid): 0.02707 / 0.0 / 0.00429–0.91930
  - frame 1221 (s10 mid): 0.06595 / 0.0 / 0.00429–0.91930
  - frame 1344 (s11 mid): 0.05384 / 0.0 / 0.00433–0.91930
  - frame 1467 (s12 mid): 0.05686 / 0.0 / 0.00435–0.91930
  - frame 1572 (s13 mid): 0.26416 / 0.0 / 0.00435–0.91930
  - frame 1619 (last): 0.26416 / 0.0 / 0.00435–0.91930
- Audio:
  - `audio-format`: 48000 Hz / 2 channels matching spec — pass.
  - `audio-peak`: −3.1 dBFS, threshold <= −1.0 dBFS — pass.
  - `audio-rms`: −18.56 dBFS, threshold >= −40.0 dBFS — pass.
  - `audio-cue-onset`: 49/49 cues pass onset energy within ±2 frames of declared `atFrame`
    (criterion: span RMS > 1e-3, onset RMS >= 0.2 × span RMS, pre-window covered by another
    cue or pre RMS <= 0.1 × span RMS). Beds: `bed-act1@0` 0.039545 / 0.114265 (ratio 0.346);
    `bed-act2@342` 0.080784 / 0.124298 (0.650); `bed-act3@900` 0.054821 / 0.113566 (0.483);
    `bed-quiet@1410` 0.036980 / 0.131651 (0.281); `bed-coda@1524` 0.033215 / 0.114547 (0.290).
    Tightest margins in this cut: `seal@652` 0.265, `bed-quiet@1410` 0.281, `bed-coda@1524`
    0.290, `vo-s4@350` 0.290. Full table of 49 rows in `gates/gate-3.json`.
- Declared silence window re-measured on `render/audio.wav` (outside the gate check): frames
  768–777 are 0.0 RMS; frame 778 is 0.25834 (`hit-deny`).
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
gated with `--run`. Each cut was measured with the same script through a symlink shim under
`/tmp` (`/tmp/v4shim3_short`, `/tmp/v4shim3_vertical`), spec
`render/cuts/<cut>/video-spec.json`; the raw output is kept at
`render/cuts/<cut>/gate3-shim.json`. This is evidence, not a run gate record.

- **short**: exit 0, status pass, 13 checks. MP4 15.019 s, 1920×1080, 30.0 fps, `avc1`+`mp4a`;
  450 frames; 9 sampled frames, frame 0 ratio 0.00696, max border occupancy 0.0; audio peak
  −3.1 dBFS, RMS −18.47 dBFS; 20/20 cue onsets pass (lowest ratios `bed-coda` 0.305,
  `bed-short1` 0.320, `bed-short2` 0.328).
- **vertical**: exit 0, status pass, 13 checks. MP4 30.016 s, 1080×1920, 30.0 fps,
  `avc1`+`mp4a`; 900 frames; 14 sampled frames, frame 0 ratio 0.00435, max border occupancy
  0.0; audio peak −3.1 dBFS, RMS −18.97 dBFS; 41/41 cue onsets pass (lowest ratios
  `bed-coda` 0.300, `count-3` 0.330, `bed-v1` 0.364).

### Render receipts

- `render/encode-main.log`: `mp4_bytes 7227035`, `mp4_sha256 9abc9495…`, `audio_sha256
  2ae0cfe6…`, frames 1620, fps 30, 1920×1080, engine
  `BLENDER_5.3.0_INPROCESS_FFMPEG_H264_AAC`, `wall_seconds 23.43`.
  `render/cuts/short/encode.log`: 1,875,765 B, `b3b6af07…`, 6.88 s.
  `render/cuts/vertical/encode.log`: 3,809,737 B, `e22379db…`, 12.79 s.
- `render/audio-receipt-main.json`: cue_count 49, sample_rate 48000, channels 2,
  normalise_scale 0.9421, peak −3.1 dBFS, rms −18.56 dBFS, declared silence window
  `[{fromFrame 768.0, frames 10.0}]`. Short: 20 cues, rms −18.47, windows
  `[{234, 11}, {309, 5}]`. Vertical: 41 cues, rms −18.97, window `[{450, 10}]`.
- Capture receipt, main (`render/capture-main.log`): 1620 frames, 128.448 s wall, audit
  `shots 13, elements 155, text_overflows [], shape_count 26`.
- Capture audit, short and vertical: the full-capture stdout was not saved; the audit was
  re-run and kept at `render/cuts/short/capture.audit.log` (`shots 6, elements 40,
  text_overflows [], shape_count 5`) and `render/cuts/vertical/capture.audit.log` (`shots 11,
  elements 128, text_overflows [], shape_count 20`). The full-capture wall times observed in
  the session were 34.9 s (short) and 65.6 s (vertical). A DOM-side text-width report, not a
  gate check.
- Determinism spot-check (2026-12-17): a fresh single-process capture of frame 0 and the last
  frame compared against the frames on disk — frame 0 identical in 0 of 6,220,800 component
  bytes; the last frame (wordmark, past every animation) differs on 12,730 pixels (0.34 % of
  component bytes, 14 pixels with a channel delta > 10, max delta 44) and the vertical last
  frame the same shape (0.35 %, max delta 138): glyph anti-aliasing jitter across browser
  invocations, not a content change. Frame sequences are therefore not byte-reproducible
  across invocations.

## Correction rounds

No gate failed, so the gate correction ceiling (three rounds per gate) was never touched. The
fixes below happened before the first gate run, except one re-capture.

| Finding | How it was caught | Fix | Re-measure |
| --- | --- | --- | --- |
| `s5` title box too short (measured height 115 px in a 108 px box) | the DOM audit printed by `render/capture.mjs` before capture | box grown to 120 px, then title set to 88 px with an 840 px box after the audit reported width 891.9 > 860 | audit `text_overflows: []` |
| `s5` title crossed the seam at x = 958 | frame preview inspection (1920×1080 preview capture) | title at 88 px ends at x ≈ 914; seam moved to y = 446 | preview frame 590 inspected |
| `v5` `sha256:…` box too short (139 px in a 130 px box) | the DOM audit on the vertical scene | box 150 px, hex row and following lines re-spaced | audit `text_overflows: []` |
| `s6` seam ran through the grant command line | preview frame 720 inspected | seam shortened to 640 px (ends y = 790, command at y = 820) | preview frame 720 inspected |
| 4 cues below the gate 3 onset criterion (`bed-quiet@1410` 0.060, `vo-s7@786` 0.148, `bed-short2@314` 0.150, `vo-v3@148` 0.125, `vo-v6@470` 0.084) | an ad-hoc script (`/tmp/onset_check.py`) replicating gate 3's `audio-cue-onset` criterion, run before any frame was captured | `bed-quiet` gain −26 → −20 dB and bloom 2.0 → 6.2; `bed-short2` own rule (bloom 2.6); the narration lines that opened on the soft `f` of "faust" rewritten to open on a stop (main s7, main s13, vertical v3, vertical v6, short sh7, short sh13) and the stems regenerated | re-run of the onset script: 0 failing of 49 / 20 / 41; gate 3 `audio-cue-onset` 49/49, 20/20, 41/41 after capture |
| `s11` land line could be read as the same batch as s10 | copy review after the first capture (see finding 3) | line split into "land-and-consume n=12, content identity: 11/12 build · 8/12 expanded" and "no incomparable in either arm" | full main re-capture (1620 frames), re-encode, gates 1–3 re-run: 0 errors, `ok: true`, 13/13 |

## What improved over v3 (`runs/2026-12-16-faust-promo-v3/`)

1. **The product the piece describes is the one at HEAD.** v4 carries three beats v3 did not
   have: the orientation envelope (`faust plan --json`: SELF-ORIENTATION, six numbered
   questions, `exit_codes 0–5`, limits, `envelope_fingerprint`), the attribution verb
   (`faust check`, `exit 3`, both continuations, and the pointer block that names `plan
   --json`, `check`, `baseline`, `delta`) and the MCP Skills extension (`skills/list`,
   `skill://<path>`, `sha256 = the content digest`, digest checked at read, `drift: withheld`,
   and the documented grant-store limit).
2. **Tighter pacing.** 13 shots averaging 124.6 frames (4.15 s) against v3's 11 shots averaging
   147.3 frames (4.91 s); the longest beat is 162 frames (v3: 210); the declare beat drops from
   150 to 114 frames and from 17 to 16 text elements; the merged seal-and-grant beat replaces
   v3's two beats (300 frames) with one 132-frame beat. Act I: 342 frames (v3: 420).
3. **Fewer words on the cards that existed; more on the new ones.** The s4 manifest excerpt
   drops from ten lines / 40 words to eight lines / 36 words over a shorter beat (114 frames
   against 150), and s11's limits lines re-set at 36/42 px instead of 46 px. Measured honestly
   across the whole piece the on-screen deck grew: v3 carries 88 text elements / 243 words on
   screen in 11 shots (54 s), v4 carries 129 / 394 in 13 shots (54 s) — the difference is the
   three new beats (s5 orientation 24 elements / 65 words, s8 attribution, s9 MCP skills) and
   the new land lines in s11; the narration grew from 1133 to 1352 stemmed frames
   (70 % → 83 % of the runtime). Dwell per card fell; words per card did not.
4. **The orientation as the hero of Act II.** v3's Act II was declare → fingerprint → grant →
   refusal; v4 puts the machine's *answer* between declare and the grant: six numbered lines,
   one per question of the shipped prompt, with six ascending counted pings — the only beat in
   the piece where the machine speaks without an order being given.
5. **A recurring sonic motif.** The 660 → 990 Hz pact figure appears as `motif-ask` on the
   envelope fingerprint, `confirm-grant` on the grant, the two `branch` notes on `faust check`'s
   two continuations, `verified` on the MCP digest check, and resolves in the coda. v3 had
   beds and hits; v4 has a figure that recurs with meaning. 49 cues main (v3: 34), 41 vertical
   (v3: 30), 20 short (v3: 18).
6. **Cleaner end card.** The CTA pane now carries the delivery channel:
   `$ faust validate`, `$ faust show --agents-md --mode pointer`, `README.md · docs/ai/SPEC.md`.
   The vertical CTA carries the same block split across two lines.
7. **`cut` no longer counted as a transition recipe.** v3 declared three S8 ids and recorded
   the discrepancy in its storyboard; v4 declares two designed recipes (`luminance-wipe` at
   the two act turns, `wipe` on the three orientation-seam beats) and names `cut` the plain
   beat change it is.
8. **The honest half is current.** s11 prints the post-content-identity land batch
   (`11/12 build · 8/12 expanded · no incomparable in either arm`) beside the four-batch
   `0–5 / 12` and `1.0× – 3.1×` callouts, and `bench/results.md` evidence carried at `f00e42f`
   rather than `55da691`.

What v3 had that v4 does not: v3's s5 and s6 were separate 146- and 154-frame beats where the
fingerprint and the grant each got a full frame; v4 compresses both into one 132-frame beat
(more words per square inch, fewer per card).

## Results (measured)

Gate 1: errors 0, warnings 0, infos 1. Gate 2: `ok: true`, 0 errors, 10 checks. Gate 3: pass,
13 checks over 3 measured artifacts — MP4 54.016 s, 1920×1080, `avc1` + `mp4a`, 30.0 fps,
1620 video samples; 1620 PNG frames; 16 sampled frames with non-background ratio 0.00696–0.26416
and border occupancy 0.0; audio 48000 Hz stereo, peak −3.1 dBFS, RMS −18.56 dBFS; 49/49 cue
onsets within ±2 frames. Gate 4: `gate_unavailable`. A gate number is not a claim about how
the piece reads.

## Observations (judgement, never blocking)

- **Composition.** Act I is asymmetric (headline left, request pane right in s2); Act II is a
  two-owner split on one seam (s4, s6), a two-column question/envelope lockup (s5), the single
  centred verdict (s7), a two-branch rule layout (s8) and a left-claim / right-listing pair
  (s9); Act III is two proof columns (s10), a mixed callout pair (s11) and the quiet triad
  (s12); the coda is a single block above a pane. The refusal (s7) is still the only 280 px
  word and the only full-width amber frame-top rule.
- **Pacing.** The measured shot lengths fall from 108–162 frames (v3: 110–210). The orientation
  beat (150 frames) carries 24 text elements and is the densest frame in the piece; reading
  frame 590 the six rows and the five envelope fields sit in two columns with clear separation
  and no crowding at the seam.
- **Legibility.** Every declared text element is at or above the static floor (16:9 min 34 px
  against floor 29; 9:16 min 50 px against floor 50); the DOM audit reported no text overflow
  in any of the three cuts. Sampled frames inspected by eye (main 54, 399, 531, 590, 720, 790,
  963, 1000, 1095, 1150, 1221, 1250, 1344, 1380, 1467, 1572, 1619; vertical 279) showed no
  clipping.
- **Copy reflow.** s5's six rows are verbatim fragments of the shipped prompt; the amber
  lowest-freedom line sits below both columns at 46 px. s11 now stacks two 36 px land lines
  above the 42 px limits line (the lower third is denser than v3's s9).
- **Audio.** Not listened to (see blind spots). Measurements are peak, RMS, format and cue
  onsets only; the six counted pings, the digest double ping and the 660 → 990 motif are
  synthesised envelopes whose aesthetic result is unheard here.
- **Coherence.** One palette (8 tokens + `grid`) and one universe (Technological) across all
  three cuts; amber is used only for state change (untrusted, request accent, tension rule,
  deny, exit 3, honest negatives, lowest-freedom line, machine-side words, `EXCERPT`, drift).

## Blind spots — what no check covered, and what was measured but not listened to

- **Measured, never listened to.** The WAV/MP4 audio was measured (format, peak, RMS, cue
  onsets, declared silence windows) and never played. Speech intelligibility, pronunciation of
  "faust dot y m l" and of "orchestrator", the rewritten narration lines (s7, s13, v3, v6, sh7,
  sh13), the six counted pings, the digest and withhold cues and the 660 → 990 motif stay
  outside every gate.
- **Captions.** There is no caption strip by design; no check transcribes the narration or
  aligns on-screen text to it. s5 speaks "six questions" while six rows appear on screen; no
  check compares the two.
- **Visual quality, composition, motion feel, transition fidelity.** Judgement observations
  only. Gate 3 samples 16 frames of 1,620 and declares transition tails and between-sample
  motion out of scope; the luminance-wipe and scan-bar frames were seen only as the sampled
  frames they fall in.
- **Frames outside the sampled set** (0, 54, 168, 285, 399, 531, 672, 810, 819, 963, 1095,
  1221, 1344, 1467, 1572, 1619) are unmeasured by gate 3.
- **Text glyph metrics.** `text_overflows: []` is a DOM-side report from `capture.mjs`, not a
  gate check; a string can still crowd a box edge without overflowing it.
- **MP4 probe.** `ffprobe` is absent; duration, size, fps, tracks, codecs and sample counts
  come from the gate-3 stdlib box probe. No external decoder validated the files. The
  container durations run 16.0 ms past the frame-exact length — inside the ±1 frame check,
  named here.
- **Claim accuracy is not a gate.** Gates 1–4 measure the design document, the spec, the
  pixels and the audio; the four findings above were found by reading and closed by rewriting
  the copy, and no check reads a claim.
- **Claim verification is traceability, not measurement.** Every number and line was read in
  `README.md`, `docs/ai/SPEC.md`, `docs/ai/AGENT-ENV.md`, `bench/results.md` and
  `internal/cli/plan_orientation.go` at HEAD `f00e42f`; this run did not re-run the benchmarks,
  the faust CLI or the guard suite. Two numbers are arithmetic rather than printed strings:
  the `1.0×` end of `1.0× – 3.1×` (4860/4680 from `bench/results.md:74-75`) and the count of
  three fixture pairs. The parent-supplied "12/12 expanded" was not carried (finding 1).
- **n=12 batches on screen.** s10's `12/12` / `0/12` are the declared-route check per flow
  across four n=12 batches (the scope line says so, and the per-check misses are not on
  screen); s11's `11/12 build · 8/12 expanded` is the post-content-identity land batch
  (`runs-land-n12e`) and the earlier land n=12 batch (`7/12 · 7/12`) is not on screen.
- **Capture determinism.** A fresh capture of the last frame differs from the frame on disk on
  0.34 % of component bytes (anti-aliasing); the run has no byte-identical re-render receipt.
- **Capture logs for the two cuts.** The full-capture stdout for the short and vertical cuts
  was not preserved; only the audit re-runs (`capture.audit.log`) and the encode receipts are
  in the run.
- **Gate 4** (`headless`): `gate_unavailable`; no pinned browser MCP on this host.
- **Gateway layer (design-full).** The video gate records here are the front's four gates.
  The gateway surfaces (`refresh_capability_index.py --check`, `compose_stack.py --check`,
  `emit_agent.py --check`, `gateway_gates.py`) were exercised for this brief in the gateway
  run directory `design/.agents/skills/design-full/runs/2026-12-17-faust-promo-v4-gateway/`
  (see its `verdict.md`); this run's `gates/` holds the four video gate records only.
- **In-repo copy.** This run does not touch the faust repository; swapping v4 into
  `jai_org_tools/faust/docs/promo/` and deleting the v3 copy is the parent's change, not
  this run's. `README.md:213-215` in the faust repo still describes the v3 cut (54 s main,
  15 s short, 30 s vertical — durations unchanged in v4).

## Files in this run

- `brief.md`, `DESIGN.md`, `storyboard.md`, `video-spec.json`, `verdict.md` (this file)
- `gates/gate-1.json`, `gates/gate-2.json`, `gates/gate-3.json`, `gates/gate-4.json`
- `render/`: `scene.html`, `scene-data.js`, `capture.mjs`, `encode-mp4.py`, `make_specs.py`,
  `make_audio.py`, `prep_voice.py`, `piece.mp4`, `audio.wav`, `audio-receipt-main.json`,
  `poster.png`, `frames/` (1620 PNG), `stems/` (30 voice stems + `durations.json`),
  `capture-main.log`, `capture-main.audit.log` (the audit pass of the final frame set), `encode-main.log`
- `render/cuts/short/`: `scene.html`, `scene-data.js`, `video-spec.json`, `frames/` (450),
  `audio.wav`, `audio-receipt.json`, `piece.mp4`, `capture.audit.log`, `encode.log`,
  `gate3-shim.json`; `render/cuts/vertical/`: the same plus `poster.png` (900 frames)
- `/tmp` scratch used for previews, the onset pre-check, the determinism spot-check and the
  cut gate-3 shims (`/tmp/v4prev_main`, `/tmp/v4audit_*`, `/tmp/v4det_*`, `/tmp/v4shim3_*`,
  `/tmp/onset_check.py`) — outside the repository

## References used

- `design/video/AGENTS.md`, `design/AGENTS.md`, `.agents/skills/video-studio/SKILL.md`,
  `references/gates.md`, `references/self-correction.md`, `references/recipes/SCHEMA.md`,
  `references/recipes/INDEX.md`, `references/art-direction-universes.md` (Technological);
  the completed runs `runs/2026-12-16-faust-promo-v3/` and `runs/2026-12-16-faust-promo-v2/`.
- Product source (HEAD `f00e42f`): `jai_org_tools/faust/README.md`, `docs/ai/SPEC.md`,
  `docs/ai/AGENT-ENV.md`, `bench/results.md`, `internal/cli/plan_orientation.go`.
- Dates: run dated 2026-12-17; host facts re-observed 2026-12-17 (Blender 5.3.0 at
  `/opt/homebrew/bin/blender`, node, python3, `say`, Playwright-cache `chrome-headless-shell
  1255`; `ffmpeg`/`ffprobe` absent; no pinned browser MCP).
