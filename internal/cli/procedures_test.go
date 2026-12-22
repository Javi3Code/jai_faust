package cli

// Intelligent triggers + auto-injectable procedures (T1 of
// odd/tasks/faust-harness-major.md, Spec S1): the additive `match` field on
// prompts[] and the new `procedures[]` surface. These golden tests pin,
// through the public interface (Main):
//
//   (a) match: substring reproduces today's behavior byte-identically —
//       an entry declaring match: substring renders exactly like the same
//       entry without match;
//   (b) match: regex and match: glob match correctly and deterministically
//       (same input, same verdict, byte-identical reruns);
//   (c) a procedures entry injects its document on match in show --task
//       --json, session --task --json and in text mode;
//   (d) the preservation floor: a manifest without procedures or match
//       renders byte-identically — the new keys are absent, not empty;
//   (e) an invalid regex/glob pattern (or an out-of-enum match value) is a
//       decode error: exit 2;
//   (f) a procedures path escaping the repo (or missing) is a containment
//       violation: exit 2, on validate and on session;
//   (g) idempotency: reruns are byte-identical.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// procDocContent is the procedure document the fixtures point at.
const procDocContent = "# Release runbook\n\nCut the release from main.\nTag it vNext.\n"

// procDocTrimmed is the content the faces carry: the document with its
// trailing newline trimmed — the one convention both injection faces and
// the session document keep, so a rendered document never ends in a blank
// line and the same bytes ride on every face.
const procDocTrimmed = "# Release runbook\n\nCut the release from main.\nTag it vNext."

// procManifest declares one procedures entry (regex trigger) and one prompts
// entry (match declared). The fixture repo carries docs/release.md.
const procManifest = `version: 1
name: demo
short: demo
purpose: A demo repository.
path: "."
commands:
  build: go build ./...
  test: go test ./...
context:
  tasks:
    - id: release
      triggers: [release, ship]
      sections: [commands.build]
procedures:
  - id: release-runbook
    triggers: ["release-\\d+"]
    match: regex
    when: task_match
    path: docs/release.md
prompts:
  - id: deploy-help
    triggers: [deploy]
    match: substring
    when: task_match
    text: Check the deploy runbook.
`

// procManifestMatchSubstring declares match: substring explicitly on the
// prompt and the procedure entry: the declared default.
const procManifestMatchSubstring = `version: 1
name: demo
short: demo
purpose: A demo repository.
path: "."
commands:
  build: go build ./...
context:
  tasks:
    - id: release
      triggers: [release, ship]
      sections: [commands.build]
procedures:
  - id: release-runbook
    triggers: [release]
    match: substring
    when: task_match
    path: docs/release.md
prompts:
  - id: deploy-help
    triggers: [deploy]
    match: substring
    when: task_match
    text: Check the deploy runbook.
`

// procManifestMatchAbsent is procManifestMatchSubstring with every match
// field removed: the absent default must match and render byte-identically
// to the declared substring (the preservation floor of (a): today's
// behavior is the substring default, and the existing suite pins it).
const procManifestMatchAbsent = `version: 1
name: demo
short: demo
purpose: A demo repository.
path: "."
commands:
  build: go build ./...
context:
  tasks:
    - id: release
      triggers: [release, ship]
      sections: [commands.build]
procedures:
  - id: release-runbook
    triggers: [release]
    when: task_match
    path: docs/release.md
prompts:
  - id: deploy-help
    triggers: [deploy]
    when: task_match
    text: Check the deploy runbook.
`

// plainProcManifest declares neither procedures nor match: the preservation
// floor of (d).
const plainProcManifest = `version: 1
name: demo
short: demo
purpose: A demo repository.
path: "."
commands:
  build: go build ./...
context:
  tasks:
    - id: build
      triggers: [build]
      sections: [commands.build]
prompts:
  - id: deploy-help
    triggers: [deploy]
    when: task_match
    text: Check the deploy runbook.
`

// procFixtureRepo writes a hermetic repo carrying the given manifest plus
// docs/release.md with the procedure document content.
func procFixtureRepo(t *testing.T, manifestYAML string) string {
	t.Helper()
	dir := envelopeFixtureRepo(t, manifestYAML)
	if err := os.MkdirAll(filepath.Join(dir, "docs"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "docs", "release.md"), []byte(procDocContent), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

// procTaskData decodes the show --task --json data face.
type procTaskData struct {
	Task       string `json:"task"`
	Route      string `json:"route"`
	Content    string `json:"content"`
	Procedures []struct {
		ID      string `json:"id"`
		Path    string `json:"path"`
		When    string `json:"when"`
		Match   string `json:"match"`
		Content string `json:"content"`
	} `json:"procedures"`
}

// procTaskDataFrom decodes the faust/v1 envelope and returns its data face.
func procTaskDataFrom(t *testing.T, stdout string) procTaskData {
	t.Helper()
	var env struct {
		Data procTaskData `json:"data"`
	}
	if err := json.Unmarshal([]byte(stdout), &env); err != nil {
		t.Fatal(err)
	}
	return env.Data
}

// --- (a) match: substring is byte-identical to an absent match ------------

func TestProceduresMatchSubstringByteIdentical(t *testing.T) {
	hermeticCLI(t)
	declared := procFixtureRepo(t, procManifestMatchSubstring)
	absent := procFixtureRepo(t, procManifestMatchAbsent)

	// The text face is byte-identical: a declared substring match renders
	// and matches exactly like the absent default — the match annotation
	// rides only for a non-default mode, and the verdict is the same for
	// every task (matching, injection and the declarative listing).
	for _, task := range []string{"release now", "ship it", "deploy now", "build", "nothing here"} {
		code, a := runCLI(t, "show", "--task", task, declared)
		if code != 0 {
			t.Fatalf("exit = %d, want 0\n%s", code, a)
		}
		code, b := runCLI(t, "show", "--task", task, absent)
		if code != 0 {
			t.Fatalf("exit = %d, want 0\n%s", code, b)
		}
		if a != b {
			t.Fatalf("match: substring must render byte-identically to the absent default for task %q:\nA: %s\nB: %s", task, a, b)
		}
	}

	// The verdict is identical: the same task injects the same procedures on
	// both faces (pinned explicitly beside the byte-identity above).
	code, ta := runCLI(t, "show", "--task", "release now", "--json", declared)
	if code != 0 {
		t.Fatalf("exit = %d, want 0\n%s", code, ta)
	}
	code, tb := runCLI(t, "show", "--task", "release now", "--json", absent)
	if code != 0 {
		t.Fatalf("exit = %d, want 0\n%s", code, tb)
	}
	da, db := procTaskDataFrom(t, ta), procTaskDataFrom(t, tb)
	if len(da.Procedures) != 1 || da.Procedures[0].ID != "release-runbook" ||
		len(db.Procedures) != 1 || db.Procedures[0].ID != "release-runbook" {
		t.Fatalf("the substring verdict must be identical on both faces:\nA: %s\nB: %s", ta, tb)
	}

	// The JSON declaration face carries the declared value; the absent
	// manifest carries no match key at all (the additive declared face).
	code, ja := runCLI(t, "show", "--json", declared)
	if code != 0 {
		t.Fatalf("exit = %d, want 0\n%s", code, ja)
	}
	if !strings.Contains(ja, `"match":"substring"`) {
		t.Fatalf("a declared match must ride in the JSON declaration face:\n%s", ja)
	}
	code, jb := runCLI(t, "show", "--json", absent)
	if code != 0 {
		t.Fatalf("exit = %d, want 0\n%s", code, jb)
	}
	if strings.Contains(jb, `"match"`) {
		t.Fatalf("an absent match must not ride in the JSON declaration face:\n%s", jb)
	}
}

// --- (b) regex and glob match correctly and deterministically -------------

func TestProceduresRegexGlobMatch(t *testing.T) {
	hermeticCLI(t)
	repo := procFixtureRepo(t, `version: 1
name: demo
short: demo
purpose: A demo repository.
path: "."
procedures:
  - id: re
    triggers: ["release-\\d+"]
    match: regex
    when: task_match
    path: docs/release.md
  - id: gl
    triggers: ["*deploy*"]
    match: glob
    when: task_match
    path: docs/release.md
`)

	// regex: "release-42" matches, "release" alone does not.
	code, out := runCLI(t, "show", "--task", "cut release-42 now", "--json", repo)
	if code != 0 {
		t.Fatalf("exit = %d, want 0\n%s", code, out)
	}
	d := procTaskDataFrom(t, out)
	if len(d.Procedures) != 1 || d.Procedures[0].ID != "re" {
		t.Fatalf("regex trigger must match release-42 only: %s", out)
	}
	code, out2 := runCLI(t, "show", "--task", "cut release now", "--json", repo)
	if code != 0 {
		t.Fatalf("exit = %d, want 0\n%s", code, out2)
	}
	d = procTaskDataFrom(t, out2)
	if len(d.Procedures) != 0 {
		t.Fatalf("regex trigger must not match bare 'release': %s", out2)
	}

	// glob: "*deploy*" matches the phrase "please deploy it".
	code, out3 := runCLI(t, "show", "--task", "please deploy it", "--json", repo)
	if code != 0 {
		t.Fatalf("exit = %d, want 0\n%s", code, out3)
	}
	d = procTaskDataFrom(t, out3)
	if len(d.Procedures) != 1 || d.Procedures[0].ID != "gl" {
		t.Fatalf("glob trigger must match the phrase: %s", out3)
	}

	// Determinism: the same input serves byte-identical output twice.
	code, again := runCLI(t, "show", "--task", "please deploy it", "--json", repo)
	if code != 0 || again != out3 {
		t.Fatalf("regex/glob matching is not deterministic:\n%s\nvs\n%s", out3, again)
	}
}

// --- (c) a procedures entry injects its document on match -----------------

func TestProceduresInjectOnMatch(t *testing.T) {
	hermeticCLI(t)
	repo := procFixtureRepo(t, procManifest)

	// show --task --json: the matched procedure rides as the additive
	// data.procedures record with its content, and the text face carries it.
	code, out := runCLI(t, "show", "--task", "release-42 now", "--json", repo)
	if code != 0 {
		t.Fatalf("exit = %d, want 0\n%s", code, out)
	}
	d := procTaskDataFrom(t, out)
	if len(d.Procedures) != 1 {
		t.Fatalf("want exactly one injected procedure: %s", out)
	}
	inj := d.Procedures[0]
	if inj.ID != "release-runbook" || inj.Path != "docs/release.md" ||
		inj.When != "task_match" || inj.Match != "regex" || inj.Content != procDocTrimmed {
		t.Fatalf("injected procedure face wrong: %+v\n%s", inj, out)
	}
	if !strings.Contains(d.Content, "procedure: release-runbook (when: task_match) docs/release.md:") {
		t.Fatalf("injected procedure header missing from content:\n%s", d.Content)
	}
	// The document renders indented two spaces under its header line.
	if !strings.Contains(d.Content, "  Cut the release from main.") {
		t.Fatalf("injected procedure content missing from content:\n%s", d.Content)
	}

	// show --task text mode: the document renders in the slice.
	code, text := runCLI(t, "show", "--task", "release-42 now", repo)
	if code != 0 {
		t.Fatalf("exit = %d, want 0\n%s", code, text)
	}
	if !strings.Contains(text, "procedure: release-runbook (when: task_match) docs/release.md:") ||
		!strings.Contains(text, "Cut the release from main.") {
		t.Fatalf("procedure document missing from the text slice:\n%s", text)
	}

	// session --task --json: the matched procedure rides in the task slice.
	code, sout := runCLI(t, "session", "--task", "release-42 now", "--json", repo)
	if code != 0 {
		t.Fatalf("exit = %d, want 0\n%s", code, sout)
	}
	var sdoc struct {
		Data struct {
			TaskSlice struct {
				Procedures []struct {
					ID      string `json:"id"`
					Path    string `json:"path"`
					When    string `json:"when"`
					Match   string `json:"match"`
					Content string `json:"content"`
				} `json:"procedures"`
				Content string `json:"content"`
			} `json:"task_slice"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(sout), &sdoc); err != nil {
		t.Fatal(err)
	}
	if len(sdoc.Data.TaskSlice.Procedures) != 1 ||
		sdoc.Data.TaskSlice.Procedures[0].ID != "release-runbook" ||
		sdoc.Data.TaskSlice.Procedures[0].Content != procDocTrimmed {
		t.Fatalf("session task slice must carry the injected procedure: %s", sout)
	}
	if !strings.Contains(sdoc.Data.TaskSlice.Content, "Cut the release from main.") {
		t.Fatalf("session task slice content must carry the document:\n%s", sdoc.Data.TaskSlice.Content)
	}

	// session --task text mode.
	code, stext := runCLI(t, "session", "--task", "release-42 now", repo)
	if code != 0 {
		t.Fatalf("exit = %d, want 0\n%s", code, stext)
	}
	if !strings.Contains(stext, "Cut the release from main.") {
		t.Fatalf("session text slice must carry the document:\n%s", stext)
	}

	// session --json: the resolved session document carries the procedures
	// section with the resolved content and provenance.
	code, sj := runCLI(t, "session", "--json", repo)
	if code != 0 {
		t.Fatalf("exit = %d, want 0\n%s", code, sj)
	}
	var sess struct {
		Data struct {
			Procedures []struct {
				ID       string   `json:"id"`
				Triggers []string `json:"triggers"`
				Match    string   `json:"match"`
				When     string   `json:"when"`
				Path     string   `json:"path"`
				Content  string   `json:"content"`
				Source   struct {
					Repo string `json:"repo"`
					Path string `json:"path"`
				} `json:"source"`
			} `json:"procedures"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(sj), &sess); err != nil {
		t.Fatal(err)
	}
	if len(sess.Data.Procedures) != 1 {
		t.Fatalf("session document must carry the procedures section: %s", sj)
	}
	pr := sess.Data.Procedures[0]
	if pr.ID != "release-runbook" || pr.Match != "regex" || pr.Content != procDocTrimmed ||
		pr.Source.Repo != "nearest" || pr.Path != "docs/release.md" {
		t.Fatalf("session procedures face wrong: %+v", pr)
	}

	// A task that matches no trigger injects nothing.
	code, nomatch := runCLI(t, "show", "--task", "build the thing", "--json", repo)
	if code != 0 {
		t.Fatalf("exit = %d, want 0\n%s", code, nomatch)
	}
	if strings.Contains(nomatch, `"procedures"`) || strings.Contains(nomatch, "procedure: release-runbook") {
		t.Fatalf("an unmatched task must inject nothing: %s", nomatch)
	}
}

// --- (d) preservation floor: absent procedures/match render byte-identically

func TestProceduresAbsentPreservationFloor(t *testing.T) {
	hermeticCLI(t)
	repo := procFixtureRepo(t, plainProcManifest)

	// show --json: no procedures key, no match key on the prompt entry.
	code, out := runCLI(t, "show", "--json", repo)
	if code != 0 {
		t.Fatalf("exit = %d, want 0\n%s", code, out)
	}
	if strings.Contains(out, `"procedures"`) {
		t.Fatalf("an undeclared procedures section must not ride: %s", out)
	}
	if strings.Contains(out, `"match"`) {
		t.Fatalf("an absent match must not ride: %s", out)
	}

	// session --json: no procedures key, no match key on the prompt entry.
	code, sj := runCLI(t, "session", "--json", repo)
	if code != 0 {
		t.Fatalf("exit = %d, want 0\n%s", code, sj)
	}
	if strings.Contains(sj, `"procedures"`) {
		t.Fatalf("an undeclared procedures section must not ride in session: %s", sj)
	}
	if strings.Contains(sj, `"match"`) {
		t.Fatalf("an absent match must not ride in session: %s", sj)
	}

	// Text faces: no procedures line at all.
	code, text := runCLI(t, "show", repo)
	if code != 0 {
		t.Fatalf("exit = %d, want 0\n%s", code, text)
	}
	if strings.Contains(text, "procedures") {
		t.Fatalf("an undeclared procedures section must not render: %s", text)
	}
	code, stext := runCLI(t, "session", repo)
	if code != 0 {
		t.Fatalf("exit = %d, want 0\n%s", code, stext)
	}
	if strings.Contains(stext, "procedures") {
		t.Fatalf("an undeclared procedures section must not render in session text: %s", stext)
	}

	// show --task --json on the plain manifest: no procedures key.
	code, tj := runCLI(t, "show", "--task", "build it", "--json", repo)
	if code != 0 {
		t.Fatalf("exit = %d, want 0\n%s", code, tj)
	}
	if strings.Contains(tj, `"procedures"`) {
		t.Fatalf("an undeclared procedures section must not ride in the task slice: %s", tj)
	}
}

// --- (e) invalid regex/glob (or match value) is exit 2 --------------------

func TestProceduresInvalidPatternExit2(t *testing.T) {
	hermeticCLI(t)
	cases := []struct {
		name     string
		manifest string
	}{
		{"invalid regex", `version: 1
name: demo
short: demo
purpose: A demo repository.
path: "."
procedures:
  - id: bad
    triggers: ["release-("]
    match: regex
    when: task_match
    path: docs/release.md
`},
		{"invalid glob", `version: 1
name: demo
short: demo
purpose: A demo repository.
path: "."
procedures:
  - id: bad
    triggers: ["["]
    match: glob
    when: task_match
    path: docs/release.md
`},
		{"out-of-enum match on procedures", `version: 1
name: demo
short: demo
purpose: A demo repository.
path: "."
procedures:
  - id: bad
    triggers: [x]
    match: fuzzy
    when: task_match
    path: docs/release.md
`},
		{"out-of-enum match on prompts", `version: 1
name: demo
short: demo
purpose: A demo repository.
path: "."
prompts:
  - id: bad
    triggers: [x]
    match: fuzzy
    when: task_match
    text: t
`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			repo := procFixtureRepo(t, tc.manifest)
			code, out := runCLI(t, "validate", "--json", repo)
			if code != 2 {
				t.Fatalf("exit = %d, want 2\n%s", code, out)
			}
			if !strings.Contains(out, "invalid_trigger_pattern") && !strings.Contains(out, "invalid_match") {
				t.Fatalf("the violation must name the pattern/match cause:\n%s", out)
			}
		})
	}
}

// --- (f) a procedures path escaping the repo (or missing) is exit 2 -------

func TestProceduresPathContainmentExit2(t *testing.T) {
	hermeticCLI(t)
	cases := []struct {
		name string
		path string
	}{
		{"dot-dot escape", "../escape.md"},
		{"absolute path", "/etc/passwd"},
		{"missing file", "docs/missing.md"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			repo := procFixtureRepo(t, `version: 1
name: demo
short: demo
purpose: A demo repository.
path: "."
procedures:
  - id: bad
    triggers: [release]
    when: task_match
    path: "`+tc.path+`"
`)
			code, out := runCLI(t, "validate", "--json", repo)
			if code != 2 {
				t.Fatalf("exit = %d, want 2\n%s", code, out)
			}
			if !strings.Contains(out, "containment_violation") {
				t.Fatalf("the violation must be containment_violation:\n%s", out)
			}
			// session fails closed on the same manifest (exit 2), the same
			// class every core reader serves.
			code, sout := runCLI(t, "session", "--json", repo)
			if code != 2 {
				t.Fatalf("session exit = %d, want 2\n%s", code, sout)
			}
		})
	}
}

// --- (h) the new faces: plan --json session, --agents-md, --toolkit -------
//
// The declared procedures ride additively on three more faces (the additive
// follow-up to harness-major T1): plan --json's session object (the exact
// show declaration shape), the --agents-md compiled block (a Procedures:
// section, one procedureLine per entry, after Prompts) and the --toolkit
// block (one procedure record per entry, after report). A manifest without
// procedures renders byte-identically on all three faces: the session key is
// absent, the blocks carry no extra line.

// TestProceduresPlanSessionCarriesDeclared: plan --json's session object
// carries the declared procedures[] in the exact JSON shape show --json
// serves under data.procedures — {id, triggers, match, when, path}, match
// only when declared — in declaration order.
func TestProceduresPlanSessionCarriesDeclared(t *testing.T) {
	hermeticCLI(t)
	repo := procFixtureRepo(t, procManifest)

	code, out := runCLI(t, "plan", "--json", repo)
	if code != 0 {
		t.Fatalf("exit = %d, want 0\n%s", code, out)
	}
	var env struct {
		Data struct {
			Session struct {
				Procedures []struct {
					ID       string   `json:"id"`
					Triggers []string `json:"triggers"`
					Match    string   `json:"match"`
					When     string   `json:"when"`
					Path     string   `json:"path"`
				} `json:"procedures"`
			} `json:"session"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(out), &env); err != nil {
		t.Fatal(err)
	}
	procs := env.Data.Session.Procedures
	if len(procs) != 1 {
		t.Fatalf("plan session must carry the declared procedure: %s", out)
	}
	pr := procs[0]
	if pr.ID != "release-runbook" || pr.Match != "regex" || pr.When != "task_match" || pr.Path != "docs/release.md" ||
		len(pr.Triggers) != 1 || pr.Triggers[0] != `release-\d+` {
		t.Fatalf("plan session procedures face wrong: %+v\n%s", pr, out)
	}
	// The exact declaration shape and key order show --json serves: the same
	// struct, the same bytes.
	want := `"procedures":[{"id":"release-runbook","triggers":["release-\\d+"],"match":"regex","when":"task_match","path":"docs/release.md"}]`
	if !strings.Contains(out, want) {
		t.Fatalf("plan session procedures must carry the exact show declaration shape:\nwant: %s\nout:  %s", want, out)
	}

	// Determinism: the second run is byte-identical.
	code, again := runCLI(t, "plan", "--json", repo)
	if code != 0 || again != out {
		t.Fatalf("plan --json is not byte-identical on repeat:\n%s\nvs\n%s", out, again)
	}
}

// TestProceduresAgentsMDCarriesDeclared: the --agents-md compiled block
// carries a Procedures: section — one procedureLine per declared entry, in
// declaration order — after Prompts (the manifest's own encode order) and
// before the degraded-mode fallback line.
func TestProceduresAgentsMDCarriesDeclared(t *testing.T) {
	hermeticCLI(t)
	repo := procFixtureRepo(t, procManifest)

	code, out := runCLI(t, "show", "--agents-md", repo)
	if code != 0 {
		t.Fatalf("exit = %d, want 0\n%s", code, out)
	}
	wantLine := "- release-runbook (when: task_match) triggers: release-\\d+ (match: regex) path: docs/release.md\n"
	if !strings.Contains(out, "Procedures:\n"+wantLine) {
		t.Fatalf("the compiled block must carry the Procedures: section with the declaration line:\n%s", out)
	}
	promIdx := strings.Index(out, "Prompts:\n")
	procIdx := strings.Index(out, "Procedures:\n")
	fallbackIdx := strings.Index(out, agentsDegradedModeLine)
	if promIdx < 0 || procIdx <= promIdx || fallbackIdx <= procIdx {
		t.Fatalf("Procedures: must ride after Prompts: and before the fallback line:\n%s", out)
	}
}

// TestProceduresToolkitCarriesDeclared: the --toolkit block carries one
// procedure record per declared entry after the report records: the id, the
// declared when, the triggers, the declared match mode and the document
// path, every value line-safe and missing values as "-" (the toolkit
// convention). Two runs are byte-identical.
func TestProceduresToolkitCarriesDeclared(t *testing.T) {
	hermeticCLI(t)
	repo := procFixtureRepo(t, procManifest)

	code, out := runCLI(t, "show", "--toolkit", repo)
	if code != 0 {
		t.Fatalf("exit = %d, want 0\n%s", code, out)
	}
	want := "toolkit: v1\n" +
		"procedure release-runbook when=task_match triggers=release-\\d+ match=regex path=docs/release.md\n"
	if out != want {
		t.Fatalf("show --toolkit stdout =\n%q\nwant =\n%q", out, want)
	}
	code, again := runCLI(t, "show", "--toolkit", repo)
	if code != 0 || again != out {
		t.Fatalf("show --toolkit is not byte-identical on repeat:\n%q\nvs\n%q", out, again)
	}
}

// TestProceduresToolkitMatchAbsentRidesAsDash: the toolkit convention — a
// missing value renders as "-": an entry without a declared match carries
// match=-, the same bytes the grammar serves for every other absent value.
func TestProceduresToolkitMatchAbsentRidesAsDash(t *testing.T) {
	hermeticCLI(t)
	repo := procFixtureRepo(t, procManifestMatchAbsent)

	code, out := runCLI(t, "show", "--toolkit", repo)
	if code != 0 {
		t.Fatalf("exit = %d, want 0\n%s", code, out)
	}
	want := "toolkit: v1\n" +
		"procedure release-runbook when=task_match triggers=release match=- path=docs/release.md\n"
	if out != want {
		t.Fatalf("show --toolkit stdout =\n%q\nwant =\n%q", out, want)
	}
}

// TestProceduresAbsentFloorNewFaces: the preservation floor on the three new
// faces — a manifest without procedures renders byte-identically: plan
// --json's session object keeps its exact pre-change key set (no procedures
// key), the --agents-md block is byte-identical to the pre-change block
// (golden pin, no Procedures: section, no procedure line), and the --toolkit
// block is exactly the header it rendered before.
func TestProceduresAbsentFloorNewFaces(t *testing.T) {
	hermeticCLI(t)
	repo := procFixtureRepo(t, plainProcManifest)

	// plan --json: the session object carries no procedures key — the exact
	// pre-change key set.
	code, out := runCLI(t, "plan", "--json", repo)
	if code != 0 {
		t.Fatalf("exit = %d, want 0\n%s", code, out)
	}
	var env struct {
		Data struct {
			Session map[string]json.RawMessage `json:"session"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(out), &env); err != nil {
		t.Fatal(err)
	}
	if _, present := env.Data.Session["procedures"]; present {
		t.Fatalf("an undeclared procedures section must not ride in plan session: %s", out)
	}
	wantKeys := []string{"capabilities", "contract_generation", "prompts", "rules", "subagents", "tools"}
	gotKeys := make([]string, 0, len(env.Data.Session))
	for k := range env.Data.Session {
		gotKeys = append(gotKeys, k)
	}
	sort.Strings(gotKeys)
	if strings.Join(gotKeys, ",") != strings.Join(wantKeys, ",") {
		t.Fatalf("session keys = %v, want %v", gotKeys, wantKeys)
	}

	// show --agents-md: the block between the markers is byte-identical to
	// the pre-change block, and no procedure line rides anywhere in the
	// output (the note tail is machine state, never part of the block).
	code, md := runCLI(t, "show", "--agents-md", repo)
	if code != 0 {
		t.Fatalf("exit = %d, want 0\n%s", code, md)
	}
	if strings.Contains(md, "Procedures:") || strings.Contains(md, "procedure ") {
		t.Fatalf("an undeclared procedures section must not render in the block:\n%s", md)
	}
	begin := strings.Index(md, agentsBeginMarker)
	end := strings.Index(md, agentsEndMarker)
	if begin < 0 || end < begin {
		t.Fatalf("block markers missing:\n%s", md)
	}
	block := md[begin : end+len(agentsEndMarker)]
	wantBlock := agentsBeginMarker + "\n" +
		"## jai_faust\n" +
		"\n" +
		"Commands:\n" +
		"- build: `go build ./...`\n" +
		"\n" +
		"Attribution:\n" +
		"- baseline: `jai_faust baseline` records what each declared check returned at this tree.\n" +
		"- delta: `jai_faust delta` names the declared checks that newly fail against that record.\n" +
		"- check: `jai_faust check` measures the declared checks and attributes them against that record in one invocation.\n" +
		"\n" +
		"Prompts:\n" +
		"- deploy-help (when: task_match) triggers: deploy: Check the deploy runbook.\n" +
		"\n" +
		agentsDegradedModeLine + "\n" +
		agentsEndMarker
	if block != wantBlock {
		t.Fatalf("the block must be byte-identical to the pre-change block:\ngot:\n%s\nwant:\n%s", block, wantBlock)
	}

	// show --toolkit: exactly the header — byte-identical to before.
	code, tk := runCLI(t, "show", "--toolkit", repo)
	if code != 0 {
		t.Fatalf("exit = %d, want 0\n%s", code, tk)
	}
	if tk != "toolkit: v1\n" {
		t.Fatalf("show --toolkit stdout = %q, want exactly %q", tk, "toolkit: v1\n")
	}
}

// --- (g) idempotency: reruns are byte-identical ----------------------------

func TestProceduresIdempotency(t *testing.T) {
	hermeticCLI(t)
	repo := procFixtureRepo(t, procManifest)

	for _, args := range [][]string{
		{"show", "--task", "release-42 now", "--json", repo},
		{"show", "--task", "release-42 now", repo},
		{"session", "--json", repo},
		{"session", "--task", "release-42 now", "--json", repo},
		{"validate", "--json", repo},
	} {
		c1, o1 := runCLI(t, args...)
		c2, o2 := runCLI(t, args...)
		if c1 != c2 || o1 != o2 {
			t.Fatalf("rerun of %v is not byte-identical:\nexit %d vs %d\n%s\nvs\n%s", args, c1, c2, o1, o2)
		}
	}
}
