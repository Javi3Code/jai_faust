// Package manifest models faust.yml: strict decode (unknown fields are
// errors), version enforcement, and the ${VAR} whitelist grammar of SPEC
// §3.4. It imports no other internal package, so the data layer stays
// testable without a filesystem graph.
package manifest

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

// Issue is one decode or grammar problem. Code is the stable code reported
// by faust validate (SPEC §3.5 plus the documented additions); Field is the
// manifest field path when known.
type Issue struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Field   string `json:"field,omitempty"`
}

// Manifest is the decoded faust.yml. Both directions of encode/decode use
// these structs so key order and formatting stay stable.
type Manifest struct {
	Version     int                  `yaml:"version"`
	Name        string               `yaml:"name"`
	Short       string               `yaml:"short"`
	Purpose     string               `yaml:"purpose"`
	Path        string               `yaml:"path"`
	Stack       []string             `yaml:"stack"`
	Commands    map[string]*Command  `yaml:"-"`
	Services    []Service            `yaml:"services"`
	Boundaries  *Boundaries          `yaml:"boundaries"`
	Tooling     *Tooling             `yaml:"tooling"`
	Context     *Context             `yaml:"context"`
	Setup       *Setup               `yaml:"setup,omitempty"`
	Verification *Verification       `yaml:"verification,omitempty"`
}

// Setup declares language, version pins, environment expectations, and
// deterministic validation commands that run after services are ready (T40/S11).
type Setup struct {
	Dependencies       Dependencies `yaml:"dependencies,omitempty"`
	Environment        []string     `yaml:"environment,omitempty"`
	ValidationCommands []string     `yaml:"validation_commands,omitempty"`
}

// Dependencies describes the project's language, version, and package manager.
type Dependencies struct {
	Language       string `yaml:"language,omitempty"`
	Version        string `yaml:"version,omitempty"`
	PackageManager string `yaml:"package_manager,omitempty"`
}

// Verification declares lightweight state-check commands that assert the
// repo/task state independently (T40/S11).
// faust does NOT execute these — reads never execute (invariant 9);
// execution belongs to the consumer/harness.
type Verification struct {
	Checks []string `yaml:"checks,omitempty"`
}

// Command is commands.<key>. The YAML value is either a bare string
// (shorthand for {cmd: <string>}) or an object; Shorthand records the
// former. Encode picks the form per SPEC §3.3: shorthand when nothing beyond
// cmd is set, the object form otherwise (MarshalYAML below).
type Command struct {
	Shorthand      string            `yaml:"-"`
	Cmd            string            `yaml:"cmd"`
	Cwd            string            `yaml:"cwd,omitempty"`
	TimeoutS       *int              `yaml:"timeout_s,omitempty"`
	Env            map[string]string `yaml:"env,omitempty"`
	StdinMode      string            `yaml:"stdin_mode,omitempty"`
	MaxOutputBytes *int              `yaml:"max_output_bytes,omitempty"`
	RequireTools   []string          `yaml:"require_tools,omitempty"`
}

// Service is one entry of services[].
type Service struct {
	Name      string            `yaml:"name"`
	Cmd       string            `yaml:"cmd"`
	Cwd       string            `yaml:"cwd,omitempty"`
	Env       map[string]string `yaml:"env,omitempty"`
	Readiness Readiness         `yaml:"readiness"`
	Stop      *Stop             `yaml:"stop,omitempty"`
}

// Readiness carries exactly one of port, http or log (enforced by validate).
type Readiness struct {
	Port *int       `yaml:"port,omitempty"`
	HTTP *HTTPProbe `yaml:"http,omitempty"`
	Log  *LogProbe  `yaml:"log,omitempty"`
}

type HTTPProbe struct {
	URL          string `yaml:"url"`
	ExpectStatus []any  `yaml:"expect_status,omitempty"`
}

type LogProbe struct {
	Pattern string `yaml:"pattern"`
	Stream  string `yaml:"stream,omitempty"`
}

type Stop struct {
	Signal   string `yaml:"signal,omitempty"`
	TimeoutS *int   `yaml:"timeout_s,omitempty"`
}

type Boundaries struct {
	DenyPaths    []string `yaml:"deny_paths,omitempty"`
	DenyCommands []string `yaml:"deny_commands,omitempty"`
}

type Tooling struct {
	MCP         []MCPServer  `yaml:"mcp,omitempty"`
	Skills      []string     `yaml:"skills,omitempty"`
	Subagents   []Subagent   `yaml:"subagents,omitempty"`
	Permissions *Permissions `yaml:"permissions,omitempty"`
	Model       *Model       `yaml:"model,omitempty"`
}

type MCPServer struct {
	Name      string   `yaml:"name"`
	Transport string   `yaml:"transport"`
	Command   string   `yaml:"command,omitempty"`
	Args      []string `yaml:"args,omitempty"`
	URL       string   `yaml:"url,omitempty"`
	EnvAllow  []string `yaml:"env_allow,omitempty"`
}

type Subagent struct {
	Name        string `yaml:"name"`
	Path        string `yaml:"path"`
	Description string `yaml:"description"`
}

type Permissions struct {
	Allow []string `yaml:"allow"`
	Deny  []string `yaml:"deny"`
}

type Model struct {
	Hint   string `yaml:"hint"`
	Reason string `yaml:"reason"`
}

type Context struct {
	Links []Link   `yaml:"links,omitempty"`
	Docs  []string `yaml:"docs,omitempty"`
}

type Link struct {
	Title string `yaml:"title"`
	URL   string `yaml:"url"`
}

// rawManifest mirrors Manifest but keeps commands values as nodes so the
// string-or-object union can be decoded strictly per entry.
type rawManifest struct {
	Version     int                   `yaml:"version"`
	Name        string                `yaml:"name"`
	Short       string                `yaml:"short"`
	Purpose     string                `yaml:"purpose"`
	Path        string                `yaml:"path"`
	Stack       []string              `yaml:"stack"`
	Commands    map[string]yaml.Node  `yaml:"commands"`
	Services    []Service             `yaml:"services"`
	Boundaries  *Boundaries           `yaml:"boundaries"`
	Tooling     *Tooling              `yaml:"tooling"`
	Context     *Context              `yaml:"context"`
	Setup       *Setup                `yaml:"setup,omitempty"`
	Verification *Verification        `yaml:"verification,omitempty"`
}

// Parse strictly decodes faust.yml. It never panics: every problem is
// returned as an Issue. Decode problems use the stable codes unknown_field
// (strict decode) and decode_error (syntax/type); version != 1 is
// unsupported_version. A nil *Manifest is returned only when the document
// could not be decoded at all; partial results after unknown_field errors
// are still usable so validate can report every violation it found.
func Parse(data []byte) (*Manifest, []Issue) {
	var raw rawManifest
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	var issues []Issue
	if err := dec.Decode(&raw); err != nil {
		var te *yaml.TypeError
		if errors.As(err, &te) {
			// yaml.v3 accumulates strict-decode and type errors; report all.
			for _, e := range te.Errors {
				if strings.Contains(e, "not found in type") {
					issues = append(issues, Issue{Code: "unknown_field", Message: e})
				} else {
					issues = append(issues, Issue{Code: "decode_error", Message: e})
				}
			}
		} else if errors.Is(err, io.EOF) {
			issues = append(issues, Issue{Code: "decode_error", Message: "manifest is empty"})
			return nil, issues
		} else {
			issues = append(issues, Issue{Code: "decode_error", Message: err.Error()})
			return nil, issues
		}
	}
	if raw.Version != 1 {
		issues = append(issues, Issue{
			Code:    "unsupported_version",
			Message: fmt.Sprintf("version must be 1, got %d", raw.Version),
			Field:   "version",
		})
	}

	m := &Manifest{
		Version:     raw.Version,
		Name:        raw.Name,
		Short:       raw.Short,
		Purpose:     raw.Purpose,
		Path:        raw.Path,
		Stack:       raw.Stack,
		Services:    raw.Services,
		Boundaries:  raw.Boundaries,
		Tooling:     raw.Tooling,
		Context:     raw.Context,
		Setup:       raw.Setup,
		Verification: raw.Verification,
		Commands:    map[string]*Command{},
	}

	keys := make([]string, 0, len(raw.Commands))
	for k := range raw.Commands {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, key := range keys {
		node := raw.Commands[key]
		cmd := &Command{}
		switch node.Kind {
		case yaml.ScalarNode:
			switch node.Tag {
			case "!!str", "!!null":
				cmd.Shorthand = node.Value
			default:
				issues = append(issues, Issue{
					Code:    "decode_error",
					Message: fmt.Sprintf("commands.%s must be a string or an object", key),
					Field:   "commands." + key,
				})
			}
		case yaml.MappingNode:
			b, merr := yaml.Marshal(node)
			if merr != nil {
				issues = append(issues, Issue{
					Code:    "decode_error",
					Message: fmt.Sprintf("commands.%s: %v", key, merr),
					Field:   "commands." + key,
				})
				break
			}
			sub := yaml.NewDecoder(bytes.NewReader(b))
			sub.KnownFields(true)
			if serr := sub.Decode(cmd); serr != nil {
				var ste *yaml.TypeError
				if errors.As(serr, &ste) {
					for _, e := range ste.Errors {
						code := "decode_error"
						if strings.Contains(e, "not found in type") {
							code = "unknown_field"
						}
						issues = append(issues, Issue{
							Code:    code,
							Message: e,
							Field:   "commands." + key,
						})
					}
				} else {
					issues = append(issues, Issue{
						Code:    "decode_error",
						Message: serr.Error(),
						Field:   "commands." + key,
					})
				}
			}
		default:
			issues = append(issues, Issue{
				Code:    "decode_error",
				Message: fmt.Sprintf("commands.%s must be a string or an object", key),
				Field:   "commands." + key,
			})
		}
		m.Commands[key] = cmd
	}
	return m, issues
}

var varNameRe = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// CheckVars reports SPEC §3.4 grammar and whitelist violations in s: only
// ${NAME} is a substitution, NAME must match the identifier grammar and be
// in allowed (REPO_ROOT is always allowed by the caller's map). A bare
// $NAME or $(...) is literal data, not an error: the manifest is data, not
// an expression, and nothing in it is ever executed by a read command.
func CheckVars(s string, allowed map[string]bool) []Issue {
	var issues []Issue
	rest := s
	for {
		i := strings.Index(rest, "${")
		if i < 0 {
			break
		}
		rest = rest[i+2:]
		j := strings.Index(rest, "}")
		if j < 0 {
			issues = append(issues, Issue{
				Code:    "env_var_invalid",
				Message: fmt.Sprintf("unterminated ${ in %q", s),
			})
			return issues
		}
		name := rest[:j]
		rest = rest[j+1:]
		if !varNameRe.MatchString(name) {
			issues = append(issues, Issue{
				Code:    "env_var_invalid",
				Message: fmt.Sprintf("unsupported ${%s} form in %q: only ${NAME} is allowed", name, s),
			})
			continue
		}
		if !allowed[name] {
			issues = append(issues, Issue{
				Code:    "env_var_invalid",
				Message: fmt.Sprintf("${%s} in %q is not in the machine whitelist (env_allowed)", name, s),
			})
		}
	}
	return issues
}

// ResolveVars expands ${NAME} in s using vars. Names that are not in vars
// (including malformed forms) are left literal and reported in the returned
// unresolved slice. Values are never re-parsed after interpolation.
func ResolveVars(s string, vars map[string]string) (string, []string) {
	var unresolved []string
	var b strings.Builder
	rest := s
	for {
		i := strings.Index(rest, "${")
		if i < 0 {
			b.WriteString(rest)
			break
		}
		b.WriteString(rest[:i])
		rest = rest[i+2:]
		j := strings.Index(rest, "}")
		if j < 0 {
			b.WriteString("${")
			b.WriteString(rest)
			rest = ""
			break
		}
		name := rest[:j]
		rest = rest[j+1:]
		if v, ok := vars[name]; ok && varNameRe.MatchString(name) {
			b.WriteString(v)
			continue
		}
		unresolved = append(unresolved, name)
		b.WriteString("${")
		b.WriteString(name)
		b.WriteString("}")
	}
	return b.String(), unresolved
}

// DefaultWhitelist is the SPEC §3.4 default env_allowed.
var DefaultWhitelist = []string{"HOME", "USER", "REPO_ROOT", "FAUST_STATE"}

type config struct {
	EnvAllowed []string `yaml:"env_allowed"`
	Roots      []string `yaml:"roots"`
}

// ConfigDir returns the machine config directory: $FAUST_CONFIG_DIR when
// set, else $HOME/.config/faust. Tests always override it so they never
// touch the real home dir.
func ConfigDir() string {
	if d := os.Getenv("FAUST_CONFIG_DIR"); d != "" {
		return d
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".config", "faust")
}

// LoadWhitelist reads env_allowed from configPath when given, else from
// <ConfigDir()>/config.yml. A missing file yields the SPEC defaults;
// REPO_ROOT is always allowed. An unreadable or malformed file is an error
// (machine config problems are config_invalid, exit 2).
func LoadWhitelist(configPath string) (map[string]bool, error) {
	path := configPath
	if path == "" {
		path = filepath.Join(ConfigDir(), "config.yml")
	}
	allowed := map[string]bool{}
	for _, n := range DefaultWhitelist {
		allowed[n] = true
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			allowed["REPO_ROOT"] = true
			return allowed, nil
		}
		return nil, fmt.Errorf("cannot read %s: %w", path, err)
	}
	var cfg config
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("cannot parse %s: %w", path, err)
	}
	if len(cfg.EnvAllowed) > 0 {
		allowed = map[string]bool{}
		for _, n := range cfg.EnvAllowed {
			allowed[n] = true
		}
	}
	allowed["REPO_ROOT"] = true
	return allowed, nil
}

// LoadRoots reads the optional scan roots from the machine config.
// When the config file is absent, the caller falls back to $HOME.
func LoadRoots(configPath string) ([]string, error) {
	path := configPath
	if path == "" {
		path = filepath.Join(ConfigDir(), "config.yml")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, fmt.Errorf("cannot read %s: %w", path, err)
	}
	var cfg config
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("cannot parse %s: %w", path, err)
	}
	if len(cfg.Roots) == 0 {
		return nil, nil
	}
	return cfg.Roots, nil
}

// ── encode path ─────────────────────────────────────────────────────────

// manifestOut mirrors Manifest for encoding with the SPEC §3.2 field order
// (version, name, short, purpose, path, stack, commands, services,
// boundaries, tooling, context, setup, verification) and omitempty on every
// optional field, so Encode is deterministic: stable key order, no timestamps
// (SPEC §4.3 init idempotency). Map keys are sorted by yaml.v3, struct fields
// marshal in declaration order.
type manifestOut struct {
	Version      int                 `yaml:"version"`
	Name         string              `yaml:"name"`
	Short        string              `yaml:"short"`
	Purpose      string              `yaml:"purpose"`
	Path         string              `yaml:"path"`
	Stack        []string            `yaml:"stack,omitempty"`
	Commands     map[string]*Command `yaml:"commands,omitempty"`
	Services     []Service           `yaml:"services,omitempty"`
	Boundaries   *Boundaries         `yaml:"boundaries,omitempty"`
	Tooling      *Tooling            `yaml:"tooling,omitempty"`
	Context      *Context            `yaml:"context,omitempty"`
	Setup        *Setup              `yaml:"setup,omitempty"`
	Verification *Verification       `yaml:"verification,omitempty"`
}

// MarshalYAML emits the manifest in the canonical SPEC field order.
func (m *Manifest) MarshalYAML() (any, error) {
	return &manifestOut{
		Version:      m.Version,
		Name:         m.Name,
		Short:        m.Short,
		Purpose:      m.Purpose,
		Path:         m.Path,
		Stack:        m.Stack,
		Commands:     m.Commands,
		Services:     m.Services,
		Boundaries:   m.Boundaries,
		Tooling:      m.Tooling,
		Context:      m.Context,
		Setup:        m.Setup,
		Verification: m.Verification,
	}, nil
}

// MarshalYAML encodes commands.<key> per SPEC §3.3: the bare-string
// shorthand when nothing beyond cmd is set, the object form otherwise.
// Field order in the object form is cmd, cwd, timeout_s, env, stdin_mode,
// max_output_bytes, require_tools — the struct order of SPEC §3.3.
func (c *Command) MarshalYAML() (any, error) {
	if c.Shorthand != "" && c.Cwd == "" && c.TimeoutS == nil && len(c.Env) == 0 &&
		c.StdinMode == "" && c.MaxOutputBytes == nil && len(c.RequireTools) == 0 {
		return c.Shorthand, nil
	}
	out := &yaml.Node{Kind: yaml.MappingNode}
	addStr := func(k, v string) {
		out.Content = append(out.Content,
			&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: k},
			&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: v})
	}
	addInt := func(k string, v int) {
		out.Content = append(out.Content,
			&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: k},
			&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!int", Value: fmt.Sprintf("%d", v)})
	}
	addStr("cmd", c.Cmd)
	if c.Cwd != "" {
		addStr("cwd", c.Cwd)
	}
	if c.TimeoutS != nil {
		addInt("timeout_s", *c.TimeoutS)
	}
	if len(c.Env) > 0 {
		env := &yaml.Node{Kind: yaml.MappingNode}
		keys := make([]string, 0, len(c.Env))
		for k := range c.Env {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			env.Content = append(env.Content,
				&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: k},
				&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: c.Env[k]})
		}
		out.Content = append(out.Content,
			&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "env"}, env)
	}
	if c.StdinMode != "" {
		addStr("stdin_mode", c.StdinMode)
	}
	if c.MaxOutputBytes != nil {
		addInt("max_output_bytes", *c.MaxOutputBytes)
	}
	if len(c.RequireTools) > 0 {
		seq := &yaml.Node{Kind: yaml.SequenceNode}
		for _, tool := range c.RequireTools {
			seq.Content = append(seq.Content,
				&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: tool})
		}
		out.Content = append(out.Content,
			&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "require_tools"}, seq)
	}
	return out, nil
}

// Encode marshals m to faust.yml bytes: stable key order, no timestamps,
// 2-space indent, trailing newline. Repeated encodes of equal manifests are
// byte-identical (SPEC §4.3 init idempotency).
func Encode(m *Manifest) ([]byte, error) {
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(m); err != nil {
		enc.Close()
		return nil, err
	}
	if err := enc.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
