package cli

// ls renders the contract surfaces of the loaded manifest: commands,
// services, boundaries and tooling (SPEC §4.3). Pure read: spawns nothing,
// no network call (invariant 9).

import (
	"fmt"
	"io"
	"sort"
	"strings"

	"github.com/Javi3Code/jai_faust/internal/manifest"
	"github.com/Javi3Code/jai_faust/internal/validate"
)

type lsData struct {
	ManifestPath string            `json:"manifest_path"`
	Short        string            `json:"short"`
	Name         string            `json:"name"`
	Commands     map[string]string `json:"commands"`
	Services     []string          `json:"services"`
	Boundaries   lsBoundaries      `json:"boundaries"`
	Tooling      lsTooling         `json:"tooling"`
}

type lsBoundaries struct {
	DenyPaths    []string `json:"deny_paths"`
	DenyCommands []string `json:"deny_commands"`
}

type lsTooling struct {
	MCP         []string   `json:"mcp"`
	Skills      []string   `json:"skills"`
	Subagents   []string   `json:"subagents"`
	Permissions *lsPerms   `json:"permissions"`
}

type lsPerms struct {
	Allow []string `json:"allow"`
	Deny  []string `json:"deny"`
}

func runLs(f flags, positional []string, stdout io.Writer) int {
	mp := resolveManifestPath(f, nil)
	res := validate.Run(validate.Options{ManifestPath: mp, Strict: f.Strict, ConfigPath: f.Config})
	if code := manifestFailure("ls", f, res, stdout); code != 0 {
		return code
	}
	applyIndexUniqueness(f, res)
	if code := manifestFailure("ls", f, res, stdout); code != 0 {
		return code
	}
	m := res.Manifest
	if f.JSON {
		writeJSON(stdout, Envelope{
			Schema:   "faust/v1",
			Command:  "ls",
			OK:       true,
			Data:     buildLsData(res),
			Warnings: nonNil(res.Warnings),
			Error:    nil,
			Meta:     Meta{ExitCode: 0},
			Next:     []NextEntry{},
		})
		return 0
	}
	renderLsText(m, res.Warnings, stdout)
	return 0
}

func buildLsData(res *validate.Result) lsData {
	m := res.Manifest
	d := lsData{
		ManifestPath: res.ManifestPath,
		Short:        m.Short,
		Name:         m.Name,
		Commands:     map[string]string{},
		Services:     []string{},
		Boundaries: lsBoundaries{
			DenyPaths:    []string{},
			DenyCommands: []string{},
		},
		Tooling: lsTooling{
			MCP:       []string{},
			Skills:    []string{},
			Subagents: []string{},
			Permissions: &lsPerms{
				Allow: []string{},
				Deny:  []string{},
			},
		},
	}
	for k, c := range m.Commands {
		d.Commands[k] = commandString(c)
	}
	for _, s := range m.Services {
		d.Services = append(d.Services, s.Name)
	}
	if m.Boundaries != nil {
		d.Boundaries.DenyPaths = nonNil(m.Boundaries.DenyPaths)
		d.Boundaries.DenyCommands = nonNil(m.Boundaries.DenyCommands)
	}
	if t := m.Tooling; t != nil {
		for _, s := range t.MCP {
			d.Tooling.MCP = append(d.Tooling.MCP, s.Name)
		}
		d.Tooling.Skills = nonNil(t.Skills)
		for _, sa := range t.Subagents {
			d.Tooling.Subagents = append(d.Tooling.Subagents, sa.Name)
		}
		if t.Permissions != nil {
			d.Tooling.Permissions = &lsPerms{
				Allow: nonNil(t.Permissions.Allow),
				Deny:  nonNil(t.Permissions.Deny),
			}
		}
	}
	return d
}

func renderLsText(m *manifest.Manifest, warnings []string, w io.Writer) {
	fmt.Fprintf(w, "%s (%s)\n", m.Short, m.Name)
	if len(m.Commands) > 0 {
		fmt.Fprintln(w, "\ncommands:")
		for _, k := range sortedKeys(m.Commands) {
			fmt.Fprintf(w, "  %s: %s\n", k, commandString(m.Commands[k]))
		}
	}
	if len(m.Services) > 0 {
		fmt.Fprintln(w, "\nservices:")
		for _, s := range m.Services {
			fmt.Fprintf(w, "  %s (%s)\n", s.Name, readinessSummary(s.Readiness))
		}
	}
	if m.Boundaries != nil {
		dp, dc := m.Boundaries.DenyPaths, m.Boundaries.DenyCommands
		if len(dp) > 0 || len(dc) > 0 {
			fmt.Fprintln(w, "\nboundaries:")
			if len(dp) > 0 {
				fmt.Fprintf(w, "  deny_paths: %s\n", strings.Join(dp, ", "))
			}
			if len(dc) > 0 {
				fmt.Fprintf(w, "  deny_commands: %s\n", strings.Join(dc, ", "))
			}
		}
	}
	if t := m.Tooling; t != nil {
		var lines []string
		if len(t.MCP) > 0 {
			var names []string
			for _, s := range t.MCP {
				names = append(names, fmt.Sprintf("%s (%s)", s.Name, s.Transport))
			}
			lines = append(lines, "  mcp: "+strings.Join(names, ", "))
		}
		if len(t.Skills) > 0 {
			lines = append(lines, "  skills: "+strings.Join(t.Skills, ", "))
		}
		if len(t.Subagents) > 0 {
			var names []string
			for _, s := range t.Subagents {
				names = append(names, s.Name)
			}
			lines = append(lines, "  subagents: "+strings.Join(names, ", "))
		}
		if t.Permissions != nil {
			lines = append(lines, fmt.Sprintf("  permissions: allow %d, deny %d", len(t.Permissions.Allow), len(t.Permissions.Deny)))
		}
		if len(lines) > 0 {
			fmt.Fprintln(w, "\ntooling:")
			for _, l := range lines {
				fmt.Fprintln(w, l)
			}
		}
	}
	for _, wmsg := range warnings {
		fmt.Fprintf(w, "warning: %s\n", wmsg)
	}
}

func commandString(c *manifest.Command) string {
	if c.Shorthand != "" {
		return c.Shorthand
	}
	return c.Cmd
}

func readinessSummary(r manifest.Readiness) string {
	switch {
	case r.Port != nil:
		return fmt.Sprintf("port %d", *r.Port)
	case r.HTTP != nil:
		return "http " + r.HTTP.URL
	case r.Log != nil:
		return "log " + r.Log.Pattern
	}
	return "unknown"
}

func sortedKeys[K ~string, V any](m map[K]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, string(k))
	}
	sort.Strings(keys)
	return keys
}