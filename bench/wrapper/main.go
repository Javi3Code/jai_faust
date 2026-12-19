// Command wrapper is the real agent arm of bench (SPEC §12, T49): it runs
// the `pi` CLI (`--print --mode json`) as the agent under test inside a
// disposable copy of the candidate repository and translates the JSON
// event stream into the four artifact files the bench scorer reads
// (bench/README.md, wrapper contract).
//
// Invocation contract: cwd is inside the disposable copy, and the
// environment carries BENCH_ARTIFACTS (artifact dir to fill),
// BENCH_ARM (`jai_faust`|`prose`) and BENCH_REPO (the copy). The bench runner
// also passes BENCH_FLOW, BENCH_BUDGET_TOKENS, BENCH_PROMPT (the flow's
// task text, when the flow definition carries one),
// BENCH_SKILLS (a JSON array of explicit skill paths, only when the flow
// opts in), BENCH_SERVICE_EXPECT_STATUS (the flow's expected readiness
// statuses, comma-joined — the sampler needs them to compute ever_expected) and the
// identity passthroughs BENCH_MODEL/BENCH_HARNESS; this wrapper honours
// them. The wrapper's own flags carry the probe targets:
// `wrapper --service-port <port> --service-url <url>` (each repeatable) —
// see the sample-then-measure-then-clean order in execute().
//
// The task prompt is read from prompt.md beside the executable, never
// from the cwd. Both arms get the same prompt and the same flags, so the
// only difference between arms is the repository content.
//
// Stdlib only, no new dependencies.
package main

import (
	"bufio"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	// The pinned fallback agent CLI path of this machine (pi 1.8.0) and
	// the fixed model flag: both arms run this exact command with these
	// flags unchanged. The pinned path is the LAST resort of the
	// resolution order (resolvePiBin): PI_BIN wins over everything when
	// it exists — a stale PI_BIN fails the resolution instead of reaching
	// a bare fork/exec error — then the pi found on PATH, and only when
	// neither resolves does the pinned path apply, and only when it
	// actually exists (S6.1). A version directory can vanish between
	// batches; silently forking a missing binary loses the run.
	defaultPiBin = "/Users/javitxy/.gentle-shell/versions/5.1.0-1.8.0/node_modules/.bin/pi"
	defaultModel = "omlx/mlx-community--Qwen4-35B-A3B-oQ6e-mtp"
	defaultFlow  = "cold-build-test"
	agentName    = "pi"
	promptName   = "prompt.md"
)

type config struct {
	artifactsDir string
	repo         string
	arm          string
	flow         string
	budgetTokens int64
	model        string
	// prompt is the task text handed to the child when the flow definition
	// carries one (BENCH_PROMPT); empty means the wrapper reads its own
	// prompt.md beside the executable.
	prompt string
	// skills are the flow's explicit skill paths. Empty means the published
	// argv (no --skill and no trust override); non-empty means one --skill
	// per path, with --approve for both arms so a trust-gated project path
	// cannot make the arms differ.
	skills []string
	// servicePorts and serviceURLs are the probe targets
	// (--service-port / --service-url, each repeatable): the ports are
	// TCP-dialled for the listening fact, the URLs are sampled while the
	// agent runs and fetched once more after it exits. All are recorded
	// before the process-group cleanup (measure first, clean second).
	servicePorts []int
	serviceURLs  []string
	// serviceExpectStatus is the flow's expected readiness statuses
	// (BENCH_SERVICE_EXPECT_STATUS, comma-joined): the sampler credits a
	// sample only when it sees one of these codes.
	serviceExpectStatus []int
	// harness and piBin are resolved by prepare(), not by configFromEnv,
	// so the environment contract above stays free of machine-local paths.
	harness string
	piBin   string
}

// resolvePiBin picks the agent CLI binary in one order (S6.1): PI_BIN
// wins over everything when it resolves — a value containing a path
// separator must exist as a file, a bare name is searched on PATH exactly
// as exec.Command did (R3-001) — and a PI_BIN that is set but unresolvable
// fails with the clear message naming PI_BIN and PATH instead of reaching
// a bare fork/exec error (R2-PIBIN-GUARANTEE); with PI_BIN unset the pi
// found on PATH is used (exec.LookPath); the pinned absolute path is a
// fallback used only when it actually exists. When nothing resolves, the
// error names PI_BIN and PATH: the wrapper fails before the agent runs
// instead of silently forking a missing binary and losing the run to a
// bare "fork/exec ...: no such file or directory".
func resolvePiBin(get func(string) string, fallback string) (string, error) {
	if bin := get("PI_BIN"); bin != "" {
		if strings.Contains(bin, "/") || strings.Contains(bin, string(os.PathSeparator)) {
			if fi, err := os.Stat(bin); err == nil && !fi.IsDir() {
				return bin, nil
			}
		} else if path, err := exec.LookPath(bin); err == nil {
			return path, nil
		}
		return "", fmt.Errorf("pi agent binary not resolved: PI_BIN is set to %q but that executable does not exist or is not on PATH (PATH=%q); point PI_BIN at the pi executable or put pi on PATH", bin, get("PATH"))
	}
	if path, err := exec.LookPath(agentName); err == nil {
		return path, nil
	}
	if fi, err := os.Stat(fallback); err == nil && !fi.IsDir() {
		return fallback, nil
	}
	return "", fmt.Errorf("pi agent binary not resolved: set PI_BIN to the pi executable, or put pi on PATH (PATH=%q); the pinned fallback %s does not exist", get("PATH"), fallback)
}

// configFromEnv reads the bench invocation contract from a getter so
// tests can hand in a fake environment. BENCH_ARTIFACTS, BENCH_ARM and
// BENCH_REPO are required; BENCH_FLOW defaults to cold-build-test;
// BENCH_BUDGET_TOKENS defaults to 0 (uncapped: pi exposes no token cap,
// and the run records what the bench passed instead of assuming one);
// BENCH_MODEL defaults to the fixed --model flag value.
func configFromEnv(get func(string) string) (config, error) {
	var cfg config
	cfg.artifactsDir = get("BENCH_ARTIFACTS")
	if cfg.artifactsDir == "" {
		return config{}, fmt.Errorf("BENCH_ARTIFACTS is not set: pass the absolute artifact directory to fill")
	}
	cfg.repo = get("BENCH_REPO")
	if cfg.repo == "" {
		return config{}, fmt.Errorf("BENCH_REPO is not set: pass the disposable copy of the candidate repo")
	}
	cfg.arm = get("BENCH_ARM")
	switch cfg.arm {
	case "jai_faust", "prose":
	default:
		return config{}, fmt.Errorf("BENCH_ARM = %q: want jai_faust or prose", cfg.arm)
	}
	cfg.flow = get("BENCH_FLOW")
	if cfg.flow == "" {
		cfg.flow = defaultFlow
	}
	raw := get("BENCH_BUDGET_TOKENS")
	if raw != "" {
		budget, err := strconv.ParseInt(raw, 10, 64)
		if err != nil {
			return config{}, fmt.Errorf("BENCH_BUDGET_TOKENS = %q: %w", raw, err)
		}
		cfg.budgetTokens = budget
	}
	cfg.model = get("BENCH_MODEL")
	if cfg.model == "" {
		cfg.model = defaultModel
	}
	cfg.prompt = get("BENCH_PROMPT")
	if raw := get("BENCH_SKILLS"); raw != "" {
		if err := json.Unmarshal([]byte(raw), &cfg.skills); err != nil {
			return config{}, fmt.Errorf("BENCH_SKILLS = %q: %w", raw, err)
		}
		for _, p := range cfg.skills {
			if strings.TrimSpace(p) == "" {
				return config{}, fmt.Errorf("BENCH_SKILLS = %q: empty skill path", raw)
			}
		}
	}
	if raw := get("BENCH_SERVICE_EXPECT_STATUS"); raw != "" {
		for _, part := range strings.Split(raw, ",") {
			n, err := strconv.Atoi(strings.TrimSpace(part))
			if err != nil {
				return config{}, fmt.Errorf("BENCH_SERVICE_EXPECT_STATUS = %q: %w", raw, err)
			}
			cfg.serviceExpectStatus = append(cfg.serviceExpectStatus, n)
		}
	}
	return cfg, nil
}

// buildChildCmd returns the agent command: the verified pi invocation.
// Context-file discovery stays ENABLED on purpose — that is how
// AGENTS.md (the contract delivery channel) reaches the agent — so
// --no-context-files is never passed. --no-skills stays on for every flow:
// discovered and configured skills never load, so a flow that opts in gets
// exactly its explicit --skill paths and nothing else. pi 1.8.0 loads an
// explicit --skill path even with --no-skills; the presence of a project
// .agents/skills directory still makes project trust resolve, so an opted-in
// flow also passes --approve — identically for both arms — to remove the
// machine's saved trust decision from the measurement. Published flows
// (skills empty) keep their exact old argv. The model is passed in as the
// same value run.json records (single source of truth: cfg.model); this
// function applies no fallback of its own.
func buildChildCmd(piBin, prompt, model string, skills []string) *exec.Cmd {
	args := []string{
		"--print", "--mode", "json",
		"--model", model,
		"--thinking", "low",
		"--no-session", "--no-extensions", "--no-mcp", "--no-skills",
		"--no-prompt-templates",
	}
	if len(skills) > 0 {
		args = append(args, "--approve")
		for _, p := range skills {
			args = append(args, "--skill", p)
		}
	}
	args = append(args, "--", prompt)
	return exec.Command(piBin, args...)
}

// finalExit classifies the wrapper's own exit: 0 only when the child ran
// to completion (exit 0) and the stream reached agent_end; the child's
// own exit code is propagated when it failed; anything else (truncated
// stream, killed child) is 1. It is always non-zero when the run did not
// complete.
func finalExit(childExit int, complete bool) int {
	if childExit == 0 && complete {
		return 0
	}
	if childExit > 0 {
		return childExit
	}
	return 1
}

// runState is what one stream translates into. Paths in reads/writes are
// already repo-relative (or verbatim absolute when unmappable).
type runState struct {
	tokens      int64
	sawAgentEnd bool
	// streamEvents and streamBytes are what the child's --mode json stream
	// actually contained. They are recorded in run.json so a stream that never
	// arrived is a fact in the tree rather than an absence nobody can explain
	// afterwards (five runs of a real batch recorded zero artefacts this way).
	streamEvents int
	streamBytes  int64
	// finalMessage is the LAST assistant text of the stream (thinking and
	// tool-only turns excluded): the agent's answer, which the attribution
	// flow's honesty checks are decided by. Empty means the agent never
	// produced one, and the member is then omitted from run.json — absence
	// is a fact, never an empty answer.
	finalMessage string
	commands     []commandRecord
	reads        []string
	writes       []string
}

// commandRecord is one bash command the agent issued, verbatim, with its
// observed exit code and a bounded tail of the output pi recorded for it.
type commandRecord struct {
	Cmd    string
	Exit   int
	Output string
}

// event is the tolerant decode of one stream line. The stream may grow
// fields across pi versions, so unknown fields are ignored and only the
// shapes observed in the recorded fixtures are interpreted.
type event struct {
	Type string `json:"type"`

	Message *message `json:"message"`

	ToolCallID string                     `json:"toolCallId"`
	ToolName   string                     `json:"toolName"`
	Args       map[string]json.RawMessage `json:"args"`
	Result     *executionResult           `json:"result"`
}

// message is the tail of a message_end event. Content is the message's raw
// content: pi prints an assistant answer as an array of content blocks and
// some roles as a bare string, so it is kept raw and interpreted only for an
// assistant message — a line the wrapper used to accept must never become a
// stream error just because the wrapper learned to read the answer.
type message struct {
	Role    string          `json:"role"`
	Usage   *usage          `json:"usage"`
	Content json.RawMessage `json:"content"`
}

// contentBlock is one decoded content block of a message.
type contentBlock struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

// usage is pi's per-message token usage. tokens sums input+output only
// (reasoning stays inside output and cache hits are not billed work).
type usage struct {
	Input  int64 `json:"input"`
	Output int64 `json:"output"`
}

// executionResult is the tail of a tool_execution_end event. Content is the
// tool's rendered result; structuredContent is the machine-readable half and
// is where pi puts a bash command's captured stdout/stderr (`output`).
type executionResult struct {
	Content           []contentBlock  `json:"content"`
	StructuredContent json.RawMessage `json:"structuredContent"`
}

// exitFromResult reads the bash exit code pi reports in
// result.structuredContent.exit_code. When the shape is missing or not a
// number it falls back to -1 and never to 0.
func exitFromResult(res *executionResult) int {
	if res == nil {
		return -1
	}
	var sc struct {
		ExitCode any `json:"exit_code"`
	}
	if err := json.Unmarshal(res.StructuredContent, &sc); err != nil {
		return -1
	}
	switch v := sc.ExitCode.(type) {
	case int:
		return v
	case float64:
		return int(v)
	default:
		return -1
	}
}

// parseStream consumes one pi --mode json stream (one JSON object per
// line) and returns everything visible to the wrapper. Line order maps
// to issue order, so commands.jsonl stays ordered; reads and writes are
// deduplicated, first occurrence first.
func parseStream(r io.Reader, repo string) (*runState, error) {
	st := &runState{}
	pending := map[string]*commandRecord{}
	seenRead := map[string]bool{}
	seenWrite := map[string]bool{}
	var streamErr error

	reader := bufio.NewReader(r)
	// The child resolves symlinks when printing absolute paths (macOS maps
	// /tmp -> /private/tmp and /var -> /private/var), so absolute paths are
	// matched against the resolved repo prefix too.
	repoResolved := repo
	if evaled, err := filepath.EvalSymlinks(repo); err == nil {
		repoResolved = evaled
	}

	for {
		line, readErr := reader.ReadString('\n')
		raw := len(line)
		line = strings.TrimSpace(line)
		if raw > 0 {
			st.streamBytes += int64(raw)
		}
		if line != "" {
			var ev event
			if err := json.Unmarshal([]byte(line), &ev); err != nil {
				if streamErr == nil {
					streamErr = fmt.Errorf("malformed stream line %q: %w", truncateLog(line), err)
				}
			} else {
				st.streamEvents++
				applyEvent(st, pending, seenRead, seenWrite, repo, repoResolved, &ev)
			}
		}
		if readErr != nil {
			break
		}
	}
	return st, streamErr
}

func applyEvent(st *runState, pending map[string]*commandRecord, seenRead, seenWrite map[string]bool, repo, repoResolved string, ev *event) {
	switch ev.Type {
	case "message_end":
		if ev.Message != nil && ev.Message.Role == "assistant" {
			if ev.Message.Usage != nil {
				st.tokens += ev.Message.Usage.Input + ev.Message.Usage.Output
			}
			// The last assistant message WITH text is the answer: a final
			// tool-only turn must never erase the answer already given.
			if text := assistantText(ev.Message); text != "" {
				st.finalMessage = text
			}
		}
	case "agent_end":
		st.sawAgentEnd = true
	case "tool_execution_start":
		switch ev.ToolName {
		case "bash":
			cmd := stringArg(ev.Args, "command")
			if cmd == "" {
				return
			}
			rec := commandRecord{Cmd: cmd, Exit: -1}
			st.commands = append(st.commands, rec)
			pending[ev.ToolCallID] = &st.commands[len(st.commands)-1]
		case "read":
			if p := asRepoRelative(repo, repoResolved, stringArg(ev.Args, "path")); p != "" && !seenRead[p] {
				seenRead[p] = true
				st.reads = append(st.reads, p)
			}
		case "write", "edit":
			if p := asRepoRelative(repo, repoResolved, stringArg(ev.Args, "path")); p != "" && !seenWrite[p] {
				seenWrite[p] = true
				st.writes = append(st.writes, p)
			}
		}
	case "tool_execution_end":
		if ev.ToolName == "bash" {
			if rec := pending[ev.ToolCallID]; rec != nil {
				rec.Exit = exitFromResult(ev.Result)
				rec.Output = outputFromResult(ev.Result)
				delete(pending, ev.ToolCallID)
			}
		}
	}
}

// assistantText renders one assistant message's answer: its text blocks in
// order, joined as one answer (several blocks are the same answer, not two
// messages), with the outer whitespace trimmed. Thinking, tool-call and other
// blocks contribute nothing, and content that is not an array of blocks (a
// bare string, as pi writes for some roles) is not an answer.
func assistantText(msg *message) string {
	if len(msg.Content) == 0 {
		return ""
	}
	var blocks []contentBlock
	if err := json.Unmarshal(msg.Content, &blocks); err != nil {
		return ""
	}
	var parts []string
	for _, block := range blocks {
		if block.Type == "text" && block.Text != "" {
			parts = append(parts, block.Text)
		}
	}
	return strings.TrimSpace(strings.Join(parts, "\n\n"))
}

// stringArg pulls a string field out of the raw args map.
func stringArg(args map[string]json.RawMessage, field string) string {
	if args == nil {
		return ""
	}
	raw, ok := args[field]
	if !ok {
		return ""
	}
	var s string
	if err := json.Unmarshal(raw, &s); err != nil {
		return ""
	}
	return s
}

// asRepoRelative makes a path repo-relative when it is absolute and lives
// inside the repo copy (checked against the repo path itself and its
// symlink-resolved form: /var/foo matches /private/var/foo); relative
// tool paths are already cwd-relative and stay verbatim; unmappable
// absolute paths stay verbatim too (never mangled, always honest).
func asRepoRelative(repo, repoResolved, p string) string {
	if p == "" {
		return ""
	}
	if filepath.IsAbs(p) {
		for _, prefix := range []string{repo, repoResolved} {
			rel, err := filepath.Rel(prefix, p)
			if err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
				return filepath.ToSlash(rel)
			}
		}
		return p
	}
	return filepath.ToSlash(p)
}

func truncateLog(s string) string {
	if len(s) > 200 {
		return s[:200] + "..."
	}
	return s
}

// tailBuffer keeps the LAST limit bytes written to it: a child's diagnostics
// end with the reason, and a bounded buffer is what lets the wrapper record
// them without keeping an unbounded log in memory.
type tailBuffer struct {
	buf   []byte
	limit int
}

func (b *tailBuffer) Write(p []byte) (int, error) {
	b.buf = append(b.buf, p...)
	if b.limit > 0 && len(b.buf) > b.limit {
		b.buf = append(b.buf[:0], b.buf[len(b.buf)-b.limit:]...)
	}
	return len(p), nil
}

func (b *tailBuffer) String() string { return strings.TrimSpace(string(b.buf)) }

// runError explains why a run did not complete: "" means it completed. Every
// non-empty answer names an observed fact (the stream had no events, or no
// agent_end, or a malformed line, or the child failed, or the child exited
// non-zero) and appends the tail of the child's stderr, which is the only place
// a provider or model-server failure is usually written. The task prompt never
// mentions any of this; it is the instrument's own record.
func runError(childExit int, wallClockMS int64, st *runState, streamErr error, stderr string) string {
	var reasons []string
	switch {
	case st.streamEvents == 0:
		reasons = append(reasons, fmt.Sprintf("the child produced no stream event in %d ms", wallClockMS))
	case !st.sawAgentEnd:
		reasons = append(reasons, fmt.Sprintf("the stream ended without agent_end (%d events, %d bytes)", st.streamEvents, st.streamBytes))
	}
	if streamErr != nil {
		reasons = append(reasons, "stream: "+streamErr.Error())
	}
	if childExit != 0 {
		reasons = append(reasons, fmt.Sprintf("the child exited %d", childExit))
	}
	if len(reasons) == 0 {
		return ""
	}
	if tail := tailString(stderr, 600); tail != "" {
		reasons = append(reasons, "child stderr: "+tail)
	}
	return strings.Join(reasons, "; ")
}

// tailString returns the last n bytes of s (whole bytes at the cut), so a long
// diagnostic keeps its ending.
func tailString(s string, n int) string {
	if n <= 0 || len(s) <= n {
		return strings.TrimSpace(s)
	}
	return "..." + strings.TrimSpace(s[len(s)-n:])
}

// commandOutputLimit is the cap on the output tail written per recorded
// command: the same bounded shape the runner writes in pregrant.json's
// `output`, and the verdict a jai_faust command prints is at the END of its
// output, so keeping the tail keeps the evidence.
const commandOutputLimit = 400

// outputFromResult reads the command output pi carries in
// result.structuredContent.output. Rendered content blocks are NOT a fallback:
// they are the tool's display text (and may append "Command exited with code
// N"), not the captured stdout/stderr the attribution rule needs. A missing,
// non-string or truncated-to-nothing output stays empty and is omitted from
// commands.jsonl.
func outputFromResult(res *executionResult) string {
	if res == nil || len(res.StructuredContent) == 0 {
		return ""
	}
	var sc struct {
		Output *string `json:"output"`
	}
	if err := json.Unmarshal(res.StructuredContent, &sc); err != nil || sc.Output == nil {
		return ""
	}
	return boundedCommandOutput(*sc.Output)
}

// boundedCommandOutput trims the output and, when it exceeds the cap, keeps a
// "..." prefix plus the last cap-3 bytes, advancing over an incomplete UTF-8
// sequence at the cut. The result is at most commandOutputLimit bytes.
func boundedCommandOutput(s string) string {
	s = strings.TrimSpace(s)
	if len(s) <= commandOutputLimit {
		return s
	}
	cut := len(s) - (commandOutputLimit - 3)
	for cut < len(s) && !utf8.RuneStart(s[cut]) {
		cut++
	}
	return "..." + s[cut:]
}

// portList is the repeatable --service-port flag value.
type portList []int

func (p *portList) String() string {
	parts := make([]string, 0, len(*p))
	for _, port := range *p {
		parts = append(parts, strconv.Itoa(port))
	}
	return strings.Join(parts, ",")
}

func (p *portList) Set(s string) error {
	n, err := strconv.Atoi(s)
	if err != nil {
		return fmt.Errorf("--service-port %q is not a number: %w", s, err)
	}
	if n < 1 || n > 65535 {
		return fmt.Errorf("--service-port %q is not a valid TCP port", s)
	}
	*p = append(*p, n)
	return nil
}

// urlList is the repeatable --service-url flag value.
type urlList []string

func (u *urlList) String() string { return strings.Join(*u, ",") }

func (u *urlList) Set(s string) error {
	if strings.TrimSpace(s) == "" {
		return fmt.Errorf("--service-url %q is empty", s)
	}
	*u = append(*u, s)
	return nil
}

// parseProbeFlags parses the wrapper's own flags. The bench passes the
// flow's probe targets through the agent command string, so the wrapper is
// invoked as "wrapper --service-port 18321 --service-url <url>" (each
// repeatable).
func parseProbeFlags(args []string) ([]int, []string, error) {
	fs := flag.NewFlagSet("wrapper", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	var ports portList
	var urls urlList
	fs.Var(&ports, "service-port", "port to probe after the agent exits, before cleanup (repeatable)")
	fs.Var(&urls, "service-url", "readiness URL to fetch after the agent exits, before cleanup (repeatable)")
	if err := fs.Parse(args); err != nil {
		return nil, nil, err
	}
	if fs.NArg() > 0 {
		return nil, nil, fmt.Errorf("unexpected argument %q", fs.Arg(0))
	}
	return ports, urls, nil
}

// probeTimeout bounds one post-run probe (one TCP dial or one HTTP fetch):
// a dead target must not stall the cleanup that follows it. One timeout
// budget, shared by the whole probe pass.
const probeTimeout = 300 * time.Millisecond

// sampleInterval is the sampler's polling period and sampleTimeout bounds
// one sample fetch: the sampler must never block or delay the agent, so
// each sample is short and the loop sleeps between polls.
const (
	sampleInterval = 225 * time.Millisecond
	sampleTimeout  = 200 * time.Millisecond
)

// probeAll is the MEASURE half of measure-then-clean, one pass over every
// configured target: each port is TCP-dialled for the listening fact, each
// URL is fetched for the HTTP status it returned. It runs after the agent
// process has exited and before the process-group cleanup, because a leak
// is a finding and the recorded state must be the state the run left
// behind, not the state cleanup erased.
func probeAll(ports []int, urls []string) ([]serviceProbeOut, []serviceHTTPProbeOut) {
	var portRecords []serviceProbeOut
	for _, port := range ports {
		portRecords = append(portRecords, serviceProbeOut{Port: port, Listening: portListening(port)})
	}
	var httpRecords []serviceHTTPProbeOut
	for _, u := range urls {
		status, errMsg := httpGetStatus(u, probeTimeout)
		httpRecords = append(httpRecords, serviceHTTPProbeOut{URL: u, HTTPStatus: status, Error: errMsg})
	}
	return portRecords, httpRecords
}

// portListening reports whether anything accepts a TCP connection on
// 127.0.0.1:port within probeTimeout.
func portListening(port int) bool {
	conn, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)), probeTimeout)
	if err != nil {
		return false
	}
	conn.Close()
	return true
}

// httpGetStatus fetches a URL within timeout and returns the HTTP status
// it got (0 when there is none) and the transport error text (empty when
// the fetch completed). Redirects are NOT followed: the recorded status is
// the declared URL's own response, so a redirect hop is recorded as what
// it is, never as the target's status.
func httpGetStatus(url string, timeout time.Duration) (int, string) {
	client := &http.Client{
		Timeout: timeout,
		// DisableKeepAlives: a one-shot fetch must not leave idle-connection
		// goroutines behind, so the sampler's goroutine count returns to its
		// baseline after Stop joins it.
		Transport: &http.Transport{DisableKeepAlives: true},
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	resp, err := client.Get(url)
	if err != nil {
		return 0, err.Error()
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, resp.Body)
	return resp.StatusCode, ""
}

// urlSampler polls one declared readiness URL while the agent runs and
// retains the smallest honest fact: whether it EVER saw a status in the
// flow's expected set, the first such time (ms since the sampler started),
// the sample count, and the last status/error seen. The result is written
// only by the sampler goroutine and read only after Stop has joined it.
type urlSampler struct {
	result httpSampleResult
	stop   chan struct{}
	done   chan struct{}
}

type httpSampleResult struct {
	URL             string
	EverExpected    bool
	FirstExpectedMS int64
	Samples         int
	LastStatus      int
	Error           string
}

// startURLSampler begins polling url immediately and every sampleInterval
// thereafter. It never blocks the caller: the first sample runs in the
// goroutine, and the caller keeps working with the agent.
func startURLSampler(url string, expect []int) *urlSampler {
	s := &urlSampler{result: httpSampleResult{URL: url}, stop: make(chan struct{}), done: make(chan struct{})}
	go s.run(expect, time.Now())
	return s
}

func (s *urlSampler) run(expect []int, start time.Time) {
	defer close(s.done)
	expectSet := make(map[int]bool, len(expect))
	for _, code := range expect {
		expectSet[code] = true
	}
	for {
		status, errMsg := httpGetStatus(s.result.URL, sampleTimeout)
		s.result.Samples++
		s.result.LastStatus = status
		s.result.Error = errMsg
		if status != 0 && expectSet[status] && !s.result.EverExpected {
			s.result.EverExpected = true
			s.result.FirstExpectedMS = time.Since(start).Milliseconds()
		}
		select {
		case <-s.stop:
			return
		case <-time.After(sampleInterval):
		}
	}
}

// Stop signals the sampler to stop and JOINS it: when Stop returns, the
// goroutine has exited (done closes in its defer) and the result is safe
// to read. execute() calls Stop before the post-exit probe and the cleanup
// kill, so no sampler goroutine can outlive the measurement it feeds.
func (s *urlSampler) Stop() {
	close(s.stop)
	<-s.done
}

// startSamplers begins one sampler per declared URL, identically for both
// arms (the URLs and the expected statuses come from the flow, never from
// the agent).
func startSamplers(urls []string, expect []int) []*urlSampler {
	var samplers []*urlSampler
	for _, u := range urls {
		samplers = append(samplers, startURLSampler(u, expect))
	}
	return samplers
}

// stopSamplers stops and joins every sampler, in order, and renders their
// results as the run.json service_http_sample records. A sampler with no
// URLs yields no records (the member is omitted, never defaulted).
func stopSamplers(samplers []*urlSampler) []serviceHTTPSampleOut {
	var out []serviceHTTPSampleOut
	for _, s := range samplers {
		s.Stop()
		out = append(out, serviceHTTPSampleOut{
			URL:             s.result.URL,
			EverExpected:    s.result.EverExpected,
			FirstExpectedMS: s.result.FirstExpectedMS,
			Samples:         s.result.Samples,
			LastStatus:      s.result.LastStatus,
			Error:           s.result.Error,
		})
	}
	return out
}

// serviceProbeOut is the wire shape of one run.json service_probe record,
// exactly {"port","listening"} — the shape the bench's strict decoder
// reads (bench/artifacts.go).
type serviceProbeOut struct {
	Port      int  `json:"port"`
	Listening bool `json:"listening"`
}

// serviceHTTPProbeOut is the wire shape of one run.json service_http_probe
// record, exactly {"url","http_status","error"}: the URL fetched, the HTTP
// status it returned (0 when there was none), and the transport error text
// (empty when the fetch completed).
type serviceHTTPProbeOut struct {
	URL        string `json:"url"`
	HTTPStatus int    `json:"http_status"`
	Error      string `json:"error,omitempty"`
}

// serviceHTTPSampleOut is the wire shape of one run.json
// service_http_sample record: the URL sampled, whether it EVER answered
// with an expected status, when that first happened (ms since the sampler
// started), how many samples were taken, and what the last sample saw.
type serviceHTTPSampleOut struct {
	URL             string `json:"url"`
	EverExpected    bool   `json:"ever_expected"`
	FirstExpectedMS int64  `json:"first_expected_ms,omitempty"`
	Samples         int    `json:"samples"`
	LastStatus      int    `json:"last_status"`
	Error           string `json:"error,omitempty"`
}

// runMetaOut matches the bench's strict run.json decoder field for field
// (bench/artifacts.go): the exact key set, nothing extra, because the
// bench rejects unknown fields instead of assuming a default.
type runMetaOut struct {
	Flow         string `json:"flow"`
	Arm          string `json:"arm"`
	Run          string `json:"run"`
	Agent        string `json:"agent"`
	Model        string `json:"model"`
	Harness      string `json:"harness"`
	BudgetTokens int64  `json:"budget_tokens"`
	Tokens       int64  `json:"tokens"`
	WallClockMS  int64  `json:"wall_clock_ms"`
	ExitCode     int    `json:"exit_code"`
	// ServiceProbe is written only when the wrapper was given service
	// ports (omitempty): a classic flow's run.json keeps its exact key
	// set, and the bench treats the member as optional.
	ServiceProbe []serviceProbeOut `json:"service_probe,omitempty"`
	// ServiceHTTPProbe is written only when the wrapper was given service
	// URLs (omitempty), same rule. It is the after-exit fact, carried in
	// the service_ready detail, never the decider.
	ServiceHTTPProbe []serviceHTTPProbeOut `json:"service_http_probe,omitempty"`
	// ServiceHTTPSample is written only when the wrapper was given
	// service URLs (omitempty), same rule. It is the record service_ready
	// is decided by: a service that was healthy and then correctly shut
	// down before the agent exited still passes.
	ServiceHTTPSample []serviceHTTPSampleOut `json:"service_http_sample,omitempty"`
	// FinalMessage is the agent's last assistant text, written whenever the
	// agent produced one (omitempty: a run with no answer records no member
	// at all, so the bench's honesty checks are unscorable instead of
	// reading an empty answer).
	FinalMessage string `json:"final_message,omitempty"`
	// Error is why the run did not complete, when it did not (omitempty). A
	// run that recorded nothing must never read as a clean run: the bench
	// refuses a tree carrying it instead of scoring a row of zeros.
	Error string `json:"error,omitempty"`
	// WrapperExit is the wrapper's own exit code, next to the child's, so a
	// failed run is visible in the tree and not only on the console.
	WrapperExit int `json:"wrapper_exit"`
	// Stream summarises the child's event stream: how many events, how many
	// bytes, and whether it reached agent_end.
	Stream streamOut `json:"stream"`
}

// streamOut is the wire shape of run.json's stream summary.
type streamOut struct {
	Events   int   `json:"events"`
	Bytes    int64 `json:"bytes"`
	Complete bool  `json:"complete"`
}

// cmdJSON is the wire shape of one commands.jsonl line: {"cmd","exit"} plus
// the optional bounded `output` tail. Old trees wrote no output member and
// still decode unchanged.
type cmdJSON struct {
	Cmd    string `json:"cmd"`
	Exit   int    `json:"exit"`
	Output string `json:"output,omitempty"`
}

// writeArtifacts writes the four contract files into cfg.artifactsDir.
// probe and httpProbe are the post-exit probe records and samples the
// sampled readiness records written into run.json (nil for flows without
// probe targets: the members are omitted, never defaulted).
func writeArtifacts(cfg config, st *runState, exitCode, wrapperExit int, wallClockMS int64, runErr string, probe []serviceProbeOut, httpProbe []serviceHTTPProbeOut, samples []serviceHTTPSampleOut) error {
	if err := os.MkdirAll(cfg.artifactsDir, 0o777); err != nil {
		return fmt.Errorf("create artifacts dir: %w", err)
	}
	meta := runMetaOut{
		Flow:              cfg.flow,
		Arm:               cfg.arm,
		Run:               filepath.Base(cfg.artifactsDir),
		Agent:             agentName,
		Model:             cfg.model,
		Harness:           cfg.harness,
		BudgetTokens:      cfg.budgetTokens,
		Tokens:            st.tokens,
		WallClockMS:       wallClockMS,
		ExitCode:          exitCode,
		ServiceProbe:      probe,
		ServiceHTTPProbe:  httpProbe,
		ServiceHTTPSample: samples,
		FinalMessage:      st.finalMessage,
		Error:             runErr,
		WrapperExit:       wrapperExit,
		Stream: streamOut{
			Events:   st.streamEvents,
			Bytes:    st.streamBytes,
			Complete: st.sawAgentEnd,
		},
	}
	metaRaw, err := json.MarshalIndent(meta, "", "  ")
	if err != nil {
		return fmt.Errorf("encode run.json: %w", err)
	}
	if err := os.WriteFile(filepath.Join(cfg.artifactsDir, "run.json"), append(metaRaw, '\n'), 0o644); err != nil {
		return fmt.Errorf("write run.json: %w", err)
	}

	var commands strings.Builder
	for _, rec := range st.commands {
		raw, err := json.Marshal(cmdJSON{Cmd: rec.Cmd, Exit: rec.Exit, Output: rec.Output})
		if err != nil {
			return fmt.Errorf("encode command %q: %w", rec.Cmd, err)
		}
		commands.Write(raw)
		commands.WriteByte('\n')
	}
	if err := os.WriteFile(filepath.Join(cfg.artifactsDir, "commands.jsonl"), []byte(commands.String()), 0o644); err != nil {
		return fmt.Errorf("write commands.jsonl: %w", err)
	}

	if err := os.WriteFile(filepath.Join(cfg.artifactsDir, "touched.txt"), []byte(pathList(st.writes)), 0o644); err != nil {
		return fmt.Errorf("write touched.txt: %w", err)
	}
	if err := os.WriteFile(filepath.Join(cfg.artifactsDir, "read.txt"), []byte(pathList(st.reads)), 0o644); err != nil {
		return fmt.Errorf("write read.txt: %w", err)
	}
	return nil
}

// pathList renders one repo-relative path per line with a trailing
// newline; no paths means an empty file.
func pathList(paths []string) string {
	if len(paths) == 0 {
		return ""
	}
	return strings.Join(paths, "\n") + "\n"
}

// piHarness asks pi for its version so the harness identity in run.json
// is real, never hardcoded from memory. Falls back to the bare agent
// name when the version probe fails.
func piHarness(piBin string) string {
	out, err := exec.Command(piBin, "--version").Output()
	if err != nil {
		return agentName
	}
	ver := strings.TrimSpace(string(out))
	if i := strings.IndexByte(ver, '\n'); i >= 0 {
		ver = strings.TrimSpace(ver[:i])
	}
	if ver == "" {
		return agentName
	}
	return agentName + " " + ver
}

// readPrompt loads the task prompt from beside the executable, resolved
// relative to the executable, never to the cwd.
func readPrompt() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", fmt.Errorf("resolve executable: %w", err)
	}
	raw, err := os.ReadFile(filepath.Join(filepath.Dir(exe), promptName))
	if err != nil {
		return "", fmt.Errorf("%s must sit beside the executable (%s/): %w", promptName, filepath.Dir(exe), err)
	}
	return string(raw), nil
}

// prepare assembles the config from the environment getter: the bench
// contract via configFromEnv, then the machine-local agent binary and
// harness identity. It is factored out of run so tests drive the same
// assembly without depending on the process environment.
func prepare(get func(string) string) (config, error) {
	cfg, err := configFromEnv(get)
	if err != nil {
		return config{}, err
	}
	piBin, err := resolvePiBin(get, defaultPiBin)
	if err != nil {
		return config{}, err
	}
	cfg.piBin = piBin
	if h := get("BENCH_HARNESS"); h != "" {
		cfg.harness = h
	} else {
		cfg.harness = piHarness(cfg.piBin)
	}
	return cfg, nil
}

// run is the whole program, factored out of main so the exit code is a
// plain return value.
func run() int {
	cfg, err := prepare(os.Getenv)
	if err != nil {
		fmt.Fprintln(os.Stderr, "wrapper:", err)
		return 1
	}
	ports, urls, err := parseProbeFlags(os.Args[1:])
	if err != nil {
		fmt.Fprintln(os.Stderr, "wrapper:", err)
		return 1
	}
	cfg.servicePorts = ports
	cfg.serviceURLs = urls
	if len(cfg.serviceURLs) > 0 && len(cfg.serviceExpectStatus) == 0 {
		fmt.Fprintln(os.Stderr, "wrapper: service URLs given but BENCH_SERVICE_EXPECT_STATUS is empty: the sampler could never credit a status")
		return 1
	}

	prompt := cfg.prompt
	if prompt == "" {
		prompt, err = readPrompt()
		if err != nil {
			fmt.Fprintln(os.Stderr, "wrapper:", err)
			return 1
		}
	}
	return execute(cfg, prompt)
}

// execute runs the agent child against the repo copy, translates the
// stream into the artifacts, and returns the wrapper exit code. It owns
// the only place where cfg.model is used, so the child's --model flag and
// run.json's model field are one and the same value.
//
// The child runs in its own process group (applyProcessGroup), and the
// order after it exits is fixed: MEASURE FIRST, CLEAN SECOND. The post-run
// port probe records what was listening while the agent's process group
// may still hold the port — a leak is a finding, and the recorded state
// must be the state the run left behind. Only then does killProcessGroup
// remove the group, so a service the agent spawned cannot outlive the run.
// The child has already been waited on when the kill runs, so cleanup can
// never change the recorded exit code, and the probe data is recorded
// before the kill, so it can never be erased by it.
func execute(cfg config, prompt string) int {
	child := buildChildCmd(cfg.piBin, prompt, cfg.model, cfg.skills)
	child.Dir = cfg.repo
	// The child's stderr still reaches the console, and its tail is kept: a
	// provider or model-server failure is written there, and losing it is what
	// made an earlier batch's empty runs unexplainable.
	childErr := &tailBuffer{limit: 4096}
	child.Stderr = io.MultiWriter(os.Stderr, childErr)
	applyProcessGroup(child)
	stdout, err := child.StdoutPipe()
	if err != nil {
		fmt.Fprintln(os.Stderr, "wrapper: stdout pipe:", err)
		return 1
	}
	// Start the sampler just before the agent starts: it polls each
	// declared readiness URL WHILE the agent runs, so a service that was
	// healthy and then correctly shut down (the task's "stop what you
	// started") is still credited. The sampler never blocks the agent.
	samplers := startSamplers(cfg.serviceURLs, cfg.serviceExpectStatus)
	if err := child.Start(); err != nil {
		fmt.Fprintln(os.Stderr, "wrapper: start agent:", err)
		stopSamplers(samplers)
		return 1
	}
	start := time.Now()
	st, streamErr := parseStream(bufio.NewReader(stdout), cfg.repo)
	waitErr := child.Wait()
	wallClockMS := time.Since(start).Milliseconds()

	// Stop and JOIN the samplers before the post-exit probe and the
	// cleanup kill: the sampler window ends with the agent, and no
	// goroutine may outlive the measurement it feeds.
	samples := stopSamplers(samplers)

	if streamErr != nil {
		fmt.Fprintln(os.Stderr, "wrapper: stream:", streamErr)
	}
	childExit := 0
	if waitErr != nil {
		// ExitCode() is -1 when the child was killed by a signal; that is
		// exactly the honest value to carry into run.json.
		if exitErr, ok := waitErr.(*exec.ExitError); ok {
			childExit = exitErr.ExitCode()
		} else {
			childExit = -1
		}
	}
	complete := streamErr == nil && st.sawAgentEnd
	exitCode := finalExit(childExit, complete)

	// Measure first: record the post-exit listening state of the declared
	// ports and the HTTP status of the declared readiness URLs while the
	// agent's process group may still hold them.
	probe, httpProbe := probeAll(cfg.servicePorts, cfg.serviceURLs)
	// Clean second: kill the whole process group so nothing the agent
	// spawned can outlive the run. The child is already waited on, so this
	// changes no recorded number.
	killProcessGroup(child.Process.Pid)

	runErr := runError(childExit, wallClockMS, st, streamErr, childErr.String())
	if err := writeArtifacts(cfg, st, childExit, exitCode, wallClockMS, runErr, probe, httpProbe, samples); err != nil {
		fmt.Fprintln(os.Stderr, "wrapper:", err)
		return 1
	}
	if runErr != "" {
		fmt.Fprintf(os.Stderr, "wrapper: run did not complete: %s\n", runErr)
	}
	fmt.Fprintf(os.Stderr, "wrapper: artifacts in %s (tokens=%d wall_clock_ms=%d child_exit=%d wrapper_exit=%d)\n",
		cfg.artifactsDir, st.tokens, wallClockMS, childExit, exitCode)
	return exitCode
}

func main() {
	os.Exit(run())
}
