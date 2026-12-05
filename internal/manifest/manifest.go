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
	Version    int                  `yaml:"version"`
	Name       string               `yaml:"name"`
	Short      string               `yaml:"short"`
	Purpose    string               `yaml:"purpose"`
	Path       string               `yaml:"path"`
	Stack      []string             `yaml:"stack"`
	Commands   map[string]*Command  `yaml:"-"`
	Services   []Service            `yaml:"services"`
	Boundaries *Boundaries          `yaml:"boundaries"`
	Tooling    *Tooling             `yaml:"tooling"`
	Context    *Context             `yaml:"context"`
}

// Command is commands.<key>. The YAML value is either a bare string
// (shorthand for {cmd: <string>}) or an object; Shorthand records the
// former.
type Command struct {
	Shorthand      string            `yaml:"-"`
	Cmd            string            `yaml:"cmd"`
	Cwd            string            `yaml:"cwd"`
	TimeoutS       *int              `yaml:"timeout_s"`
	Env            map[string]string `yaml:"env"`
	StdinMode      string            `yaml:"stdin_mode"`
	MaxOutputBytes *int              `yaml:"max_output_bytes"`
	RequireTools   []string          `yaml:"require_tools"`
}

// Service is one entry of services[].
type Service struct {
	Name      string            `yaml:"name"`
	Cmd       string            `yaml:"cmd"`
	Cwd       string            `yaml:"cwd"`
	Env       map[string]string `yaml:"env"`
	Readiness Readiness         `yaml:"readiness"`
	Stop      *Stop             `yaml:"stop"`
}

// Readiness carries exactly one of port, http or log (enforced by validate).
type Readiness struct {
	Port *int       `yaml:"port"`
	HTTP *HTTPProbe `yaml:"http"`
	Log  *LogProbe  `yaml:"log"`
}

type HTTPProbe struct {
	URL          string `yaml:"url"`
	ExpectStatus []any  `yaml:"expect_status"`
}

type LogProbe struct {
	Pattern string `yaml:"pattern"`
	Stream  string `yaml:"stream"`
}

type Stop struct {
	Signal   string `yaml:"signal"`
	TimeoutS *int   `yaml:"timeout_s"`
}

type Boundaries struct {
	DenyPaths    []string `yaml:"deny_paths"`
	DenyCommands []string `yaml:"deny_commands"`
}

type Tooling struct {
	MCP         []MCPServer  `yaml:"mcp"`
	Skills      []string     `yaml:"skills"`
	Subagents   []Subagent   `yaml:"subagents"`
	Permissions *Permissions `yaml:"permissions"`
	Model       *Model       `yaml:"model"`
}

type MCPServer struct {
	Name      string   `yaml:"name"`
	Transport string   `yaml:"transport"`
	Command   string   `yaml:"command"`
	Args      []string `yaml:"args"`
	URL       string   `yaml:"url"`
	EnvAllow  []string `yaml:"env_allow"`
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
	Links []Link   `yaml:"links"`
	Docs  []string `yaml:"docs"`
}

type Link struct {
	Title string `yaml:"title"`
	URL   string `yaml:"url"`
}

// rawManifest mirrors Manifest but keeps commands values as nodes so the
// string-or-object union can be decoded strictly per entry.
type rawManifest struct {
	Version    int                   `yaml:"version"`
	Name       string                `yaml:"name"`
	Short      string                `yaml:"short"`
	Purpose    string                `yaml:"purpose"`
	Path       string                `yaml:"path"`
	Stack      []string              `yaml:"stack"`
	Commands   map[string]yaml.Node `yaml:"commands"`
	Services   []Service             `yaml:"services"`
	Boundaries *Boundaries           `yaml:"boundaries"`
	Tooling    *Tooling              `yaml:"tooling"`
	Context    *Context              `yaml:"context"`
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
		Version:    raw.Version,
		Name:       raw.Name,
		Short:      raw.Short,
		Purpose:    raw.Purpose,
		Path:       raw.Path,
		Stack:      raw.Stack,
		Services:   raw.Services,
		Boundaries: raw.Boundaries,
		Tooling:    raw.Tooling,
		Context:    raw.Context,
		Commands:   map[string]*Command{},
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
