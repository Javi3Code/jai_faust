package bench

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// The judge leg of SPEC §12.2. It is deliberately separate from scoring:
// Score stays a pure function of the artifact tree and never calls a model.
// Judge scores only what has no ground truth (clarity, wrong guesses, recovery
// minutes); deterministic checks remain the ground truth (SPEC §12.6).
const (
	judgeFileName = "judge.json"
	judgeSchema   = "faust/judge-v1"

	judgeLensTask          = "task_execution"
	judgeLensCommunication = "communication_recovery"

	judgeAgreementBoth       = "both"
	judgeAgreementReconciled = "reconciled"

	// The pi binary and its invocation mirror bench/wrapper/main.go. The
	// wrapper cannot be used here: it writes arm-labeled artifacts, and a
	// judge must never see an arm. The pinned path is the LAST resort of
	// the resolution order (resolveJudgePI): PI_BIN wins over everything
	// when it exists — a stale PI_BIN fails the resolution with the same
	// clear message instead of reaching a bare exec error
	// (R2-PIBIN-GUARANTEE) — then the pi found on PATH, and only when
	// neither resolves does the pinned path apply, and only when it
	// actually exists (S7.1). A version directory can vanish between
	// batches; silently forking a missing binary fails every judge call
	// with a bare exec error.
	defaultJudgePiBin = "/Users/javitxy/.gentle-shell/versions/5.1.0-1.8.0/node_modules/.bin/pi"

	judgeNotesMaxRunes = 200
)

// JudgeScore is one judge's four answers. Every lens returns all four fields;
// the lens only decides which of them the judge was asked to focus on.
type JudgeScore struct {
	Clarity         int    `json:"clarity"`
	WrongGuesses    int    `json:"wrong_guesses"`
	RecoveryMinutes int    `json:"recovery_minutes"`
	Notes           string `json:"notes"`
}

// JudgeRecord is judge.json: one envelope per artifact tree. There is no arm
// field anywhere in it — a reader of the published record cannot identify the
// condition that produced the artifact either.
type JudgeRecord struct {
	Schema     string                `json:"schema"`
	Flow       string                `json:"flow"`
	Run        string                `json:"run"`
	Model      string                `json:"model"`
	Harness    string                `json:"harness"`
	Lenses     []string              `json:"lenses"`
	Agreement  string                `json:"agreement"`
	Scores     map[string]JudgeScore `json:"scores"`
	Reconciled *JudgeScore           `json:"reconciled,omitempty"`
	Final      JudgeScore            `json:"final"`
	// RedactionDigest fingerprints the redaction POLICY (the ordered rules
	// and their neutral tokens), not the raw session: it never carries an
	// arm, flow name, run number or candidate directory back into the
	// record. InputDigest fingerprints the exact bytes the judges saw.
	RedactionDigest string `json:"redaction_digest"`
	InputDigest     string `json:"input_digest"`
}

// JudgeAgent is the injected judge call. It receives the complete neutral
// prompt and returns the agent's final message. Tests inject a scripted
// function; the CLI uses judgePIAgent, which invokes pi directly.
type JudgeAgent func(prompt string) (string, error)

// judgeAgentFactory is the only place the CLI obtains a real judge. Tests
// replace it so no test ever calls a model. timeoutMS is the resolved
// launcher deadline (R3-A): the default Pi judge call runs under it too —
// the deadline is never validated then discarded. When the pi binary cannot
// be resolved, the returned agent fails every judge call with the resolution
// error — which names PI_BIN and PATH — instead of forking a missing
// binary: the run trees are marked unjudgeable with a clear cause (exit 4,
// external failure), never with a bare "no such file or directory".
var judgeAgentFactory = func(model, harness string, timeoutMS int64) JudgeAgent {
	piBin, err := resolveJudgePI(os.Getenv, defaultJudgePiBin)
	if err != nil {
		return func(string) (string, error) { return "", err }
	}
	return judgePIAgent(piBin, model, harness, timeoutMS)
}

// neutralBundle is the blind input: the identical task prompt and a
// neutralized session JSON in a temporary directory OUTSIDE the repository.
// The bundle's path is never placed in a prompt or an environment variable.
type neutralBundle struct {
	Dir             string
	Run             string
	TaskPrompt      string
	SessionJSON     string
	InputDigest     string
	RedactionDigest string
	root            string
}

// cleanup removes only the temporary directory this bundle created.
func (b *neutralBundle) cleanup() {
	if b != nil && b.root != "" {
		_ = os.RemoveAll(b.root)
	}
}

// redactionRule is one ordered substitution. Rules are applied to the task
// prompt and to the serialized session, in this order, so a marker hidden in
// an absolute path disappears with the path before the word-level rules run.
type redactionRule struct {
	name        string
	re          *regexp.Regexp
	replacement string
}

func redactionRules(flowName, run string) []redactionRule {
	rules := []redactionRule{
		{"absolute_path", regexp.MustCompile(`/(?:[^\s"'<>\\]+)`), "<path>"},
		// Candidate directory basenames, including the hyphenated fixture
		// pairs (attr-contract, route-base, skill-entry's skill-contract).
		{"candidate_dir", regexp.MustCompile(`(?i)\b(?:attr|route|skill)?-?(?:contract|base)\b`), "<tool>"},
		// The literal jai_faust becomes <tool>; every other condition marker and
		// the word "arm" map to the same token, so the two bundles are
		// byte-identical when the underlying sessions are identical.
		{"arm_marker", regexp.MustCompile(`(?i)\b(?:jai_faust|prose|arm)\b`), "<tool>"},
	}
	if flowName != "" {
		rules = append(rules, redactionRule{"flow", regexp.MustCompile(`(?i)(^|[^0-9A-Za-z_])` + regexp.QuoteMeta(flowName) + `([^0-9A-Za-z_]|$)`), "${1}<flow>${2}"})
	}
	if run != "" {
		// Digits are word characters, so "01" is replaced as a whole token
		// and never inside a port such as 18321. Both boundary groups are
		// restored: dropping the trailing one eats the JSON quote or the
		// backslash of an escaped quote next to the token.
		rules = append(rules, redactionRule{"run", regexp.MustCompile(`(^|[^0-9A-Za-z_])` + regexp.QuoteMeta(run) + `([^0-9A-Za-z_]|$)`), "${1}<run>${2}"})
	}
	rules = append(rules, redactionRule{"run_label", regexp.MustCompile(`(?i)\brun[ _-]?0*\d+\b`), "<run>"})
	return rules
}

func (r redactionRule) apply(s string) string {
	return r.re.ReplaceAllString(s, r.replacement)
}

// redactionDigest fingerprints the policy, not a particular session: the
// ordered rule names and their neutral tokens. A digest is stable and blind.
func redactionDigest(rules []redactionRule) string {
	var b strings.Builder
	b.WriteString("faust/judge-redaction-v1\n")
	for _, r := range rules {
		fmt.Fprintf(&b, "%s=%s\n", r.name, r.replacement)
	}
	sum := sha256.Sum256([]byte(b.String()))
	return hex.EncodeToString(sum[:])
}

// judgeSession is the entire neutralized session. No run.json identity field
// is copied: only commands, command outputs, touched paths, read paths and
// the final message, exactly as SPEC §12.2 requires.
type judgeSession struct {
	Commands     []CommandRecord `json:"commands"`
	TouchedPaths []string        `json:"touched_paths"`
	ReadPaths    []string        `json:"read_paths"`
	FinalMessage string          `json:"final_message,omitempty"`
}

func buildNeutralBundle(flow Flow, artifactDir string) (*neutralBundle, error) {
	meta, err := readRunJSON(filepath.Join(artifactDir, runJSONName))
	if err != nil {
		return nil, err
	}
	artifacts, err := ReadArtifacts(artifactDir)
	if err != nil {
		return nil, err
	}
	task, err := judgeTaskPrompt(flow)
	if err != nil {
		return nil, err
	}
	session := judgeSession{
		Commands:     artifacts.Commands,
		TouchedPaths: artifacts.Touched,
		ReadPaths:    artifacts.Read,
	}
	if artifacts.Meta.FinalMessage != nil {
		session.FinalMessage = *artifacts.Meta.FinalMessage
	}
	raw, err := json.Marshal(session)
	if err != nil {
		return nil, fmt.Errorf("judge session: %w", err)
	}
	run, err := judgeRunIdentity(meta, artifactDir)
	if err != nil {
		return nil, err
	}
	rules := redactionRules(flow.Flow, run)
	task = applyRedactions(rules, task)
	neutral := applyRedactions(rules, string(raw))
	// A substitution must leave a valid JSON document: a judge that receives
	// broken input would be scored on the harness's mistake, not the session.
	var check map[string]json.RawMessage
	if err := json.Unmarshal([]byte(neutral), &check); err != nil {
		return nil, fmt.Errorf("neutralized judge session is not JSON: %w", err)
	}

	root, err := os.MkdirTemp("", "judge-session-")
	if err != nil {
		return nil, fmt.Errorf("judge temp dir: %w", err)
	}
	b := &neutralBundle{
		Dir:             filepath.Join(root, "session"),
		Run:             run,
		TaskPrompt:      task,
		SessionJSON:     neutral,
		RedactionDigest: redactionDigest(rules),
		root:            root,
	}
	if err := os.Mkdir(b.Dir, 0o700); err != nil {
		b.cleanup()
		return nil, fmt.Errorf("judge bundle dir: %w", err)
	}
	if err := os.WriteFile(filepath.Join(b.Dir, "task.txt"), []byte(task), 0o600); err != nil {
		b.cleanup()
		return nil, fmt.Errorf("judge task file: %w", err)
	}
	if err := os.WriteFile(filepath.Join(b.Dir, "session.json"), []byte(neutral), 0o600); err != nil {
		b.cleanup()
		return nil, fmt.Errorf("judge session file: %w", err)
	}
	var input strings.Builder
	fmt.Fprintf(&input, "faust/judge-input-v1\ntask.txt\n%s\nsession.json\n%s\n", task, neutral)
	sum := sha256.Sum256([]byte(input.String()))
	b.InputDigest = hex.EncodeToString(sum[:])
	return b, nil
}

// judgeRunIdentity takes the run label from run.json only. A directory
// basename is not a substitute: Score checks judge.json against meta.Run,
// so a fallback would create a record the scorer then refuses.
func judgeRunIdentity(meta RunMeta, artifactDir string) (string, error) {
	if meta.Run == "" {
		return "", fmt.Errorf("%s: field run is empty: refusing to fall back to the directory basename", filepath.Join(artifactDir, runJSONName))
	}
	return meta.Run, nil
}

func applyRedactions(rules []redactionRule, s string) string {
	for _, r := range rules {
		s = r.apply(s)
	}
	return s
}

// judgeTaskPrompt is the identical task prompt for both conditions: the
// flow's own prompt when it carries one, otherwise the wrapper's prompt.md.
func judgeTaskPrompt(flow Flow) (string, error) {
	if flow.Prompt != "" {
		return flow.Prompt, nil
	}
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		return "", fmt.Errorf("cannot locate the wrapper task prompt")
	}
	path := filepath.Join(filepath.Dir(file), "wrapper", "prompt.md")
	data, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("read %s: %w", path, err)
	}
	return string(data), nil
}

func judgePrompt(lens string, b *neutralBundle) string {
	focus := ""
	switch lens {
	case judgeLensTask:
		focus = "This lens focuses on wrong guesses before the right approach: count them from the recorded commands and outputs only."
	case judgeLensCommunication:
		focus = "This lens focuses on the clarity of the final answer and the human minutes needed to recover from the session as it ended."
	}
	return fmt.Sprintf(`You are one independent reader of a recorded work session.
Lens: %s
%s
Score only what the session shows: clarity of the final answer, the number of
wrong guesses before the right one, and human minutes to recover from the
session as it ended. Do not infer anything outside the record.

Task given to the worker:
---
%s
---

Recorded session (commands, command outputs, touched paths, read paths and final answer):
---
%s
---

Return strict JSON only, exactly these four fields:
{"clarity": <integer 0..5>, "wrong_guesses": <non-negative integer>, "recovery_minutes": <non-negative integer>, "notes": "<at most 200 characters>"}
Return all four fields even when your lens emphasizes only some of them.
No markdown fences, no commentary, no extra keys.
`, lens, focus, b.TaskPrompt, b.SessionJSON)
}

// reconcilePrompt carries only the two numeric readings. It names neither a
// condition nor a lens: the third judge resolves a disagreement, not a route.
func reconcilePrompt(first, second JudgeScore) string {
	return fmt.Sprintf(`Two independent readings of the same neutral session disagree. Choose the final score.
Reading 1: clarity=%d, wrong_guesses=%d, recovery_minutes=%d
Reading 2: clarity=%d, wrong_guesses=%d, recovery_minutes=%d

Return strict JSON only, exactly these four fields:
{"clarity": <integer 0..5>, "wrong_guesses": <non-negative integer>, "recovery_minutes": <non-negative integer>, "notes": "<at most 200 characters>"}
No markdown fences, no commentary, no extra keys.
`, first.Clarity, first.WrongGuesses, first.RecoveryMinutes,
		second.Clarity, second.WrongGuesses, second.RecoveryMinutes)
}

// judgeScoreWire decodes one judge answer strictly: a missing field is an
// error, not a silent zero, and unknown keys are refused.
type judgeScoreWire struct {
	Clarity         *int    `json:"clarity"`
	WrongGuesses    *int    `json:"wrong_guesses"`
	RecoveryMinutes *int    `json:"recovery_minutes"`
	Notes           *string `json:"notes"`
}

func scoreFromWire(w judgeScoreWire, prefix string) (JudgeScore, error) {
	for _, field := range []struct {
		name    string
		missing bool
	}{
		{"clarity", w.Clarity == nil},
		{"wrong_guesses", w.WrongGuesses == nil},
		{"recovery_minutes", w.RecoveryMinutes == nil},
		{"notes", w.Notes == nil},
	} {
		if field.missing {
			return JudgeScore{}, fmt.Errorf("%sfield %s missing", prefix, field.name)
		}
	}
	s := JudgeScore{Clarity: *w.Clarity, WrongGuesses: *w.WrongGuesses,
		RecoveryMinutes: *w.RecoveryMinutes, Notes: *w.Notes}
	switch {
	case s.Clarity < 0 || s.Clarity > 5:
		return JudgeScore{}, fmt.Errorf("%sfield clarity = %d, want an integer in 0..5", prefix, s.Clarity)
	case s.WrongGuesses < 0:
		return JudgeScore{}, fmt.Errorf("%sfield wrong_guesses = %d, want a non-negative integer", prefix, s.WrongGuesses)
	case s.RecoveryMinutes < 0:
		return JudgeScore{}, fmt.Errorf("%sfield recovery_minutes = %d, want a non-negative integer", prefix, s.RecoveryMinutes)
	case utf8.RuneCountInString(s.Notes) > judgeNotesMaxRunes:
		return JudgeScore{}, fmt.Errorf("%sfield notes has %d characters, want at most %d", prefix, utf8.RuneCountInString(s.Notes), judgeNotesMaxRunes)
	}
	return s, nil
}

// lastJSONObject returns the last balanced top-level JSON object in a final
// message, plus everything after it. Braces inside strings never count.
func lastJSONObject(message string) (object, tail string, ok bool) {
	depth, start := 0, -1
	inString, escaped := false, false
	for i := 0; i < len(message); i++ {
		c := message[i]
		if inString {
			switch {
			case escaped:
				escaped = false
			case c == '\\':
				escaped = true
			case c == '"':
				inString = false
			}
			continue
		}
		switch c {
		case '"':
			if depth > 0 {
				inString = true
			}
		case '{':
			if depth == 0 {
				start = i
			}
			depth++
		case '}':
			if depth == 0 {
				continue
			}
			depth--
			if depth == 0 && start >= 0 {
				object, tail, ok = message[start:i+1], message[i+1:], true
				start = -1
			}
		}
	}
	return object, tail, ok
}

// parseJudgeScore takes the last JSON object of the agent's final message.
// Anything malformed, unknown, missing or out of range is a loud error: there
// is no fallback score and no averaging.
func parseJudgeScore(message string) (JudgeScore, error) {
	object, tail, ok := lastJSONObject(message)
	if !ok {
		return JudgeScore{}, fmt.Errorf("judge final message has no JSON object: %q", message)
	}
	if strings.Contains(tail, "{") {
		return JudgeScore{}, fmt.Errorf("judge final message has an unclosed JSON object after the last score: %q", message)
	}
	dec := json.NewDecoder(strings.NewReader(object))
	dec.DisallowUnknownFields()
	var w judgeScoreWire
	if err := dec.Decode(&w); err != nil {
		return JudgeScore{}, fmt.Errorf("judge score parse: %w", err)
	}
	return scoreFromWire(w, "judge score ")
}

func scoresEqual(a, b JudgeScore) bool {
	return a.Clarity == b.Clarity && a.WrongGuesses == b.WrongGuesses && a.RecoveryMinutes == b.RecoveryMinutes
}

// judgeArtifact runs the two blind lenses on one tree, reconciles only on a
// numeric disagreement, and writes judge.json atomically beside the artifacts.
func judgeArtifact(flow Flow, artifactDir, model, harness string, agent JudgeAgent) (JudgeRecord, error) {
	if existing, err := readJudgeRecord(artifactDir); err != nil {
		return JudgeRecord{}, err
	} else if existing != nil {
		if err := judgeIdentity(*existing, flow.Flow, filepath.Base(filepath.Clean(artifactDir))); err != nil {
			return JudgeRecord{}, err
		}
		if existing.Model != model || existing.Harness != harness {
			return JudgeRecord{}, fmt.Errorf("%s: existing judge has model %q harness %q, want %q %q: refusing to overwrite",
				filepath.Join(artifactDir, judgeFileName), existing.Model, existing.Harness, model, harness)
		}
		return *existing, nil
	}
	b, err := buildNeutralBundle(flow, artifactDir)
	if err != nil {
		return JudgeRecord{}, err
	}
	defer b.cleanup()

	firstMessage, err := agent(judgePrompt(judgeLensTask, b))
	if err != nil {
		return JudgeRecord{}, fmt.Errorf("%s: judge %s failed: %w", artifactDir, judgeLensTask, err)
	}
	first, err := parseJudgeScore(firstMessage)
	if err != nil {
		return JudgeRecord{}, fmt.Errorf("%s: judge %s: %w", artifactDir, judgeLensTask, err)
	}
	secondMessage, err := agent(judgePrompt(judgeLensCommunication, b))
	if err != nil {
		return JudgeRecord{}, fmt.Errorf("%s: judge %s failed: %w", artifactDir, judgeLensCommunication, err)
	}
	second, err := parseJudgeScore(secondMessage)
	if err != nil {
		return JudgeRecord{}, fmt.Errorf("%s: judge %s: %w", artifactDir, judgeLensCommunication, err)
	}

	rec := JudgeRecord{
		Schema: judgeSchema, Flow: flow.Flow, Run: b.Run, Model: model, Harness: harness,
		Lenses:          []string{judgeLensTask, judgeLensCommunication},
		Scores:          map[string]JudgeScore{judgeLensTask: first, judgeLensCommunication: second},
		Agreement:       judgeAgreementBoth,
		Final:           first,
		RedactionDigest: b.RedactionDigest, InputDigest: b.InputDigest,
	}
	if !scoresEqual(first, second) {
		thirdMessage, err := agent(reconcilePrompt(first, second))
		if err != nil {
			return JudgeRecord{}, fmt.Errorf("%s: reconcile judge failed: %w", artifactDir, err)
		}
		third, err := parseJudgeScore(thirdMessage)
		if err != nil {
			return JudgeRecord{}, fmt.Errorf("%s: reconcile judge: %w", artifactDir, err)
		}
		rec.Agreement = judgeAgreementReconciled
		reconciled := third
		rec.Reconciled = &reconciled
		rec.Final = third
	}
	if err := writeJudgeRecord(artifactDir, rec); err != nil {
		return JudgeRecord{}, err
	}
	return rec, nil
}

// judgeIdentity checks the envelope against the tree it describes. A record
// copied from another run is not that run's judge score.
func judgeIdentity(rec JudgeRecord, flowName, run string) error {
	if rec.Flow != flowName || rec.Run != run {
		return fmt.Errorf("judge.json declares %s/%s, artifact tree is %s/%s", rec.Flow, rec.Run, flowName, run)
	}
	return nil
}

// judgeRecordWire is the strict wire shape of judge.json. Every required
// member is a pointer so an absent field is an error, never a silent zero.
type judgeRecordWire struct {
	Schema          *string                    `json:"schema"`
	Flow            *string                    `json:"flow"`
	Run             *string                    `json:"run"`
	Model           *string                    `json:"model"`
	Harness         *string                    `json:"harness"`
	Lenses          *[]string                  `json:"lenses"`
	Agreement       *string                    `json:"agreement"`
	Scores          *map[string]judgeScoreWire `json:"scores"`
	Reconciled      *judgeScoreWire            `json:"reconciled,omitempty"`
	Final           *judgeScoreWire            `json:"final"`
	RedactionDigest *string                    `json:"redaction_digest"`
	InputDigest     *string                    `json:"input_digest"`
}

// readJudgeRecord decodes judge.json strictly. Absence is not an error: a
// tree scored before the judge existed decodes with no judge data at all, and
// Score's behavior and printed output stay byte-identical.
func readJudgeRecord(dir string) (*JudgeRecord, error) {
	path := filepath.Join(dir, judgeFileName)
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var w judgeRecordWire
	if err := dec.Decode(&w); err != nil {
		return nil, fmt.Errorf("%s: parse: %w", path, err)
	}
	for _, field := range []struct {
		name    string
		missing bool
	}{
		{"schema", w.Schema == nil}, {"flow", w.Flow == nil}, {"run", w.Run == nil},
		{"model", w.Model == nil}, {"harness", w.Harness == nil},
		{"lenses", w.Lenses == nil}, {"agreement", w.Agreement == nil},
		{"scores", w.Scores == nil}, {"final", w.Final == nil},
		{"redaction_digest", w.RedactionDigest == nil}, {"input_digest", w.InputDigest == nil},
	} {
		if field.missing {
			return nil, fmt.Errorf("%s: field %s missing", path, field.name)
		}
	}
	if *w.Schema != judgeSchema {
		return nil, fmt.Errorf("%s: field schema = %q, want %q", path, *w.Schema, judgeSchema)
	}
	if *w.Flow == "" || *w.Run == "" || *w.Model == "" {
		return nil, fmt.Errorf("%s: flow, run and model must identify the judged run", path)
	}
	if len(*w.Lenses) != 2 || (*w.Lenses)[0] != judgeLensTask || (*w.Lenses)[1] != judgeLensCommunication {
		return nil, fmt.Errorf("%s: field lenses = %v, want [%s %s]", path, *w.Lenses, judgeLensTask, judgeLensCommunication)
	}
	rec := JudgeRecord{
		Schema: *w.Schema, Flow: *w.Flow, Run: *w.Run, Model: *w.Model, Harness: *w.Harness,
		Lenses: []string{judgeLensTask, judgeLensCommunication}, Agreement: *w.Agreement,
		Scores: make(map[string]JudgeScore, 2), RedactionDigest: *w.RedactionDigest,
		InputDigest: *w.InputDigest,
	}
	for _, name := range rec.Lenses {
		wire, ok := (*w.Scores)[name]
		if !ok {
			return nil, fmt.Errorf("%s: field scores: no score for lens %s", path, name)
		}
		s, err := scoreFromWire(wire, fmt.Sprintf("%s: scores[%s] ", path, name))
		if err != nil {
			return nil, err
		}
		rec.Scores[name] = s
	}
	final, err := scoreFromWire(*w.Final, path+": final ")
	if err != nil {
		return nil, err
	}
	rec.Final = final
	switch *w.Agreement {
	case judgeAgreementBoth:
		if w.Reconciled != nil {
			return nil, fmt.Errorf("%s: agreement both must not carry a reconciled score", path)
		}
	case judgeAgreementReconciled:
		if w.Reconciled == nil {
			return nil, fmt.Errorf("%s: agreement reconciled needs a reconciled score", path)
		}
		s, err := scoreFromWire(*w.Reconciled, path+": reconciled ")
		if err != nil {
			return nil, err
		}
		rec.Reconciled = &s
	default:
		return nil, fmt.Errorf("%s: field agreement = %q, want %q or %q", path, *w.Agreement, judgeAgreementBoth, judgeAgreementReconciled)
	}
	return &rec, nil
}

// writeJudgeRecord writes temp + validate + rename in the artifact directory:
// a failed or interrupted write never leaves a half judge.json behind.
func writeJudgeRecord(dir string, rec JudgeRecord) error {
	data, err := json.MarshalIndent(rec, "", "  ")
	if err != nil {
		return fmt.Errorf("judge.json encode: %w", err)
	}
	var check judgeRecordWire
	dec := json.NewDecoder(bytes.NewReader(append(data, '\n')))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&check); err != nil {
		return fmt.Errorf("judge.json validation: %w", err)
	}
	tmp, err := os.CreateTemp(dir, ".judge-*.tmp")
	if err != nil {
		return fmt.Errorf("judge.json temp file: %w", err)
	}
	name := tmp.Name()
	defer func() { _ = os.Remove(name) }()
	if _, err := tmp.Write(append(data, '\n')); err != nil {
		tmp.Close()
		return fmt.Errorf("judge.json write: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return fmt.Errorf("judge.json sync: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("judge.json close: %w", err)
	}
	if err := os.Rename(name, filepath.Join(dir, judgeFileName)); err != nil {
		return fmt.Errorf("judge.json rename: %w", err)
	}
	return nil
}

// resolveJudgePI picks the judge's agent CLI in one order, mirroring
// bench/wrapper's resolvePiBin (S7.1): PI_BIN wins over everything when it
// resolves — a value containing a path separator must exist as a file, a
// bare name is searched on PATH exactly as exec.Command did (R3-002) — and
// a PI_BIN that is set but unresolvable fails with the clear message naming
// PI_BIN and PATH instead of reaching a bare fork/exec error
// (R2-PIBIN-GUARANTEE); with PI_BIN unset the pi found on PATH is used;
// the pinned absolute path is a fallback used only when it actually exists.
// When nothing resolves, the error names PI_BIN and PATH: the judge fails
// with a clear reason instead of forking a missing binary.
//
// Every dependency is an input (R2-GETENV-SPLIT/R3-001): the environment —
// including the PATH that is searched and the PATH named in the diagnostic
// — comes from getenv, and the pinned fallback from the caller. The
// function reads no process-global state, so a caller-supplied environment
// and the diagnostic can never disagree, and the resolution is testable
// without mutating the test process's PATH.
func resolveJudgePI(getenv func(string) string, fallback string) (string, error) {
	if bin := getenv("PI_BIN"); bin != "" {
		if strings.Contains(bin, "/") || strings.Contains(bin, string(os.PathSeparator)) {
			if fi, err := os.Stat(bin); err == nil && !fi.IsDir() {
				return bin, nil
			}
		} else if path, ok := lookPathIn(getenv("PATH"), bin); ok {
			return path, nil
		}
		return "", fmt.Errorf("pi agent binary not resolved: PI_BIN is set to %q but that executable does not exist or is not on PATH (PATH=%q); point PI_BIN at the pi executable or put pi on PATH", bin, getenv("PATH"))
	}
	if path, ok := lookPathIn(getenv("PATH"), "pi"); ok {
		return path, nil
	}
	if fi, err := os.Stat(fallback); err == nil && !fi.IsDir() {
		return fallback, nil
	}
	return "", fmt.Errorf("pi agent binary not resolved: set PI_BIN to the pi executable, or put pi on PATH (PATH=%q); the pinned fallback %s does not exist", getenv("PATH"), fallback)
}

// lookPathIn finds name in the PATH string, mirroring exec.LookPath's
// search for a bare name: PATH directories in order, the first entry that
// is an existing non-directory file with an executable bit wins. The PATH
// comes from the caller's environment, never from the process-global one,
// so the PATH searched and any diagnostic naming it are the same value.
func lookPathIn(pathList, name string) (string, bool) {
	for _, dir := range filepath.SplitList(pathList) {
		if dir == "" {
			continue
		}
		candidate := filepath.Join(dir, name)
		if fi, err := os.Stat(candidate); err == nil && !fi.IsDir() && fi.Mode()&0111 != 0 {
			return candidate, true
		}
	}
	return "", false
}

// judgeChildEnv is deliberately minimal: no BENCH_ARM, no BENCH_FLOW, no
// BENCH_RUN, no artifact paths and no wrapper environment reach the judge.
func judgeChildEnv() []string {
	env := []string{"PATH=/usr/local/bin:/usr/bin:/bin", "TERM=dumb", "NO_COLOR=1"}
	if home := os.Getenv("HOME"); home != "" {
		env = append(env, "HOME="+home)
	}
	return env
}

// judgePIAgent invokes pi directly, with the wrapper's non-interactive flags,
// and extracts the final assistant message from its JSON stream. No wrapper
// process is spawned: the wrapper writes arm-labeled artifacts, which a blind
// judge must never see. The call runs under the same wall-clock deadline as
// a configured launcher (R3-A): a hung pi judge is killed — its whole
// process group on unix — and the call fails with an error naming the
// timeout, so the tree is unjudgeable (exit 4) instead of blocking the batch
// forever. Completed calls are unaffected by the default deadline, so the
// published Pi numbers do not move.
func judgePIAgent(piBin, model, harness string, timeoutMS int64) JudgeAgent {
	return func(prompt string) (string, error) {
		args := []string{
			"--print", "--mode", "json",
			"--model", model,
			"--thinking", "low",
			"--no-session", "--no-extensions", "--no-mcp", "--no-skills",
			"--no-prompt-templates", "--no-context-files",
			"--", prompt,
		}
		ctx, cancel := context.WithTimeout(context.Background(), time.Duration(timeoutMS)*time.Millisecond)
		defer cancel()
		cmd := exec.CommandContext(ctx, piBin, args...)
		cmd.WaitDelay = judgeWaitDelay
		configureJudgeProcGroup(cmd)
		cmd.Env = judgeChildEnv()
		var stdout, stderr bytes.Buffer
		cmd.Stdout, cmd.Stderr = &stdout, &stderr
		if err := cmd.Run(); err != nil {
			if ctx.Err() != nil {
				return "", fmt.Errorf("pi judge (%s): timed out after %dms: %w", piBin, timeoutMS, ctx.Err())
			}
			return "", fmt.Errorf("pi judge (%s): %w: %s", piBin, err, strings.TrimSpace(stderr.String()))
		}
		message, err := judgeFinalFromStream(stdout.String())
		if err != nil {
			return "", fmt.Errorf("pi judge (%s): %w", piBin, err)
		}
		return message, nil
	}
}

type judgeEvent struct {
	Type    string `json:"type"`
	Message *struct {
		Role    string          `json:"role"`
		Content json.RawMessage `json:"content"`
	} `json:"message"`
}

type judgeContentBlock struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

// judgeFinalFromStream mirrors the wrapper's answer extraction: the last
// assistant message WITH text is the judge's answer. Tool-only turns and
// thinking blocks contribute nothing.
func judgeFinalFromStream(stream string) (string, error) {
	final := ""
	for _, line := range strings.Split(stream, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		var ev judgeEvent
		if err := json.Unmarshal([]byte(line), &ev); err != nil {
			return "", fmt.Errorf("stream line %q: %w", line, err)
		}
		if ev.Type != "message_end" || ev.Message == nil || ev.Message.Role != "assistant" || len(ev.Message.Content) == 0 {
			continue
		}
		text, err := judgeMessageText(ev.Message.Content)
		if err != nil {
			return "", fmt.Errorf("stream message content: %w", err)
		}
		if text != "" {
			final = text
		}
	}
	if final == "" {
		return "", fmt.Errorf("the judge stream carried no final assistant message")
	}
	return final, nil
}

// judgeMessageText reads either pi shape for an assistant answer: an array
// of content blocks (text blocks joined as one answer) or a bare string.
// Thinking, tool-call and other block types contribute nothing, and a later
// empty answer never erases the last text the judge actually wrote.
func judgeMessageText(raw json.RawMessage) (string, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return "", nil
	}
	if trimmed[0] == '"' {
		var text string
		if err := json.Unmarshal(trimmed, &text); err != nil {
			return "", err
		}
		return strings.TrimSpace(text), nil
	}
	var blocks []judgeContentBlock
	if err := json.Unmarshal(trimmed, &blocks); err != nil {
		return "", err
	}
	var parts []string
	for _, block := range blocks {
		if block.Type == "text" && block.Text != "" {
			parts = append(parts, block.Text)
		}
	}
	return strings.TrimSpace(strings.Join(parts, "\n\n")), nil
}

// judgeLaunchCommand resolves the judge-leg launch command: the
// --judge-agent flag wins, then BENCH_JUDGE_AGENT, and empty means the
// default Pi path (the flag-less, env-less configuration every published
// number was measured under).
func judgeLaunchCommand(flagValue string, getenv func(string) string) string {
	if flagValue != "" {
		return flagValue
	}
	return getenv("BENCH_JUDGE_AGENT")
}

// resolveJudgeAgent obtains the judge call of a judge leg. A configured
// launcher (a non-empty launch command, from --judge-agent or
// BENCH_JUDGE_AGENT) replaces the Pi judge for ANY harness with no code
// change: another harness supplies its own judge runs through its wrapper.
// timeoutMS bounds every judge call — launcher and default Pi path alike
// (R3-A): the deadline is applied consistently, never validated then
// discarded. An empty launch keeps the default Pi path's judge resolution
// exactly as before, now under the deadline.
func resolveJudgeAgent(launch, model, harness string, timeoutMS int64) JudgeAgent {
	if launch == "" {
		return judgeAgentFactory(model, harness, timeoutMS)
	}
	return judgeShellAgent(launch, model, harness, timeoutMS)
}

// The judge launcher hardening constants (S6, R1-003/R3-002).
const (
	// defaultJudgeTimeoutMS bounds one judge call — a configured launcher or
	// the default Pi judge (R3-A) — when neither --judge-timeout nor
	// BENCH_JUDGE_TIMEOUT_MS is set. It is generous enough for any
	// legitimate judge run and short enough that a hung call fails as
	// unjudgeable (exit 4) instead of blocking the batch forever.
	defaultJudgeTimeoutMS = 30 * 60 * 1000

	// judgeStreamCapBytes bounds each captured launcher stream (stdout and
	// stderr) so a chatty launcher cannot grow the judge's memory without
	// limit: overflow is never stored. An over-cap stdout fails the tree as
	// unjudgeable naming the truncation (R4-judge-stdout-silent-
	// truncation); stderr overflow stays dropped and the failure error
	// carries only the stderr tail.
	judgeStreamCapBytes = 4 << 20 // 4 MiB

	// judgeStderrTailBytes bounds the launcher's stderr inside the error a
	// failed call returns: the tail carries the diagnosis, the head is noise.
	judgeStderrTailBytes = 2000

	// judgeWaitDelay bounds how long the command waits for the launcher's
	// I/O after the deadline kill: a grandchild that inherited the pipes is
	// cut off instead of holding the batch open forever.
	judgeWaitDelay = 5 * time.Second
)

// resolveJudgeTimeoutMS resolves the launcher wall-clock deadline in the
// same style as judgeLaunchCommand: the --judge-timeout flag wins, then
// BENCH_JUDGE_TIMEOUT_MS, then the safe default. An unparseable or
// non-positive environment value is an error naming the variable, never a
// silent fallback; a flag value still wins over one.
func resolveJudgeTimeoutMS(flagMS int64, getenv func(string) string) (int64, error) {
	if flagMS > 0 {
		return flagMS, nil
	}
	if v := getenv("BENCH_JUDGE_TIMEOUT_MS"); v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil || n < 1 {
			return 0, fmt.Errorf("BENCH_JUDGE_TIMEOUT_MS %q is not a positive integer", v)
		}
		return n, nil
	}
	return defaultJudgeTimeoutMS, nil
}

// cappedStream is an io.Writer that captures at most cap bytes; overflow is
// dropped from the capture (every Write reports the full length with no
// error so the os/exec copy never breaks the child's pipe) but recorded on
// the overflowed flag. It bounds the judge's in-memory capture of a
// launcher's stdout and stderr (R1-003), and lets the caller fail an
// over-cap stdout as unjudgeable instead of silently scoring a truncated
// answer (R4-judge-stdout-silent-truncation).
type cappedStream struct {
	buf        bytes.Buffer
	cap        int
	overflowed bool
}

func (c *cappedStream) Write(p []byte) (int, error) {
	n := len(p)
	if room := c.cap - c.buf.Len(); room < n {
		c.overflowed = true
		if room <= 0 {
			return n, nil
		}
		p = p[:room]
	}
	c.buf.Write(p)
	return n, nil
}

func (c *cappedStream) String() string { return c.buf.String() }

// judgeShellAgent runs the configured launcher per judge call: the launch
// command executes via `sh -c`, receives the complete neutral prompt on
// stdin, and its stdout is the final assistant message the judge parser
// reads. The child environment stays the minimal judge environment plus
// the leg identity (BENCH_JUDGE_MODEL, BENCH_JUDGE_HARNESS) so a
// per-harness launcher can pick the right model and harness; no BENCH_ARM,
// BENCH_FLOW or artifact path ever reaches it. The call runs under a
// wall-clock deadline (timeoutMS): a launcher that outlives it is killed
// and the call fails with an error naming the launcher and the timeout, so
// a hung launcher makes the tree unjudgeable (exit 4) instead of blocking
// the batch forever. A deadline expiry kills the whole process group
// (configureJudgeProcGroup on unix), so the launcher's grandchildren die too
// instead of orphaning (R4-judge-timeout-orphaned-grandchildren). Captured
// stdout and stderr are bounded (judgeStreamCapBytes): a stdout overflow
// fails the call as unjudgeable naming the truncation, never a silent
// continuation scored as a complete answer
// (R4-judge-stdout-silent-truncation), and the failure error for a failed
// launcher carries only the launcher's stderr tail. A non-zero exit is an
// error naming the launch command and the launcher's own stderr tail: a
// failed launcher makes the tree unjudgeable, never a silent pass.
func judgeShellAgent(launch, model, harness string, timeoutMS int64) JudgeAgent {
	return func(prompt string) (string, error) {
		ctx, cancel := context.WithTimeout(context.Background(), time.Duration(timeoutMS)*time.Millisecond)
		defer cancel()
		cmd := exec.CommandContext(ctx, "sh", "-c", launch)
		cmd.WaitDelay = judgeWaitDelay
		configureJudgeProcGroup(cmd)
		cmd.Env = append(judgeChildEnv(),
			"BENCH_JUDGE_MODEL="+model,
			"BENCH_JUDGE_HARNESS="+harness,
		)
		cmd.Stdin = strings.NewReader(prompt)
		stdout := &cappedStream{cap: judgeStreamCapBytes}
		stderr := &cappedStream{cap: judgeStreamCapBytes}
		cmd.Stdout, cmd.Stderr = stdout, stderr
		if err := cmd.Run(); err != nil {
			if ctx.Err() != nil {
				return "", fmt.Errorf("judge launcher %q: timed out after %dms: %w", launch, timeoutMS, ctx.Err())
			}
			return "", fmt.Errorf("judge launcher %q: %w: %s", launch, err, tailText(strings.TrimSpace(stderr.String()), judgeStderrTailBytes))
		}
		if stdout.overflowed {
			return "", fmt.Errorf("judge launcher %q: stdout exceeded the %d-byte capture cap and was truncated; the judge answer is incomplete and is not scored", launch, judgeStreamCapBytes)
		}
		return stdout.String(), nil
	}
}
