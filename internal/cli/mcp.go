package cli

// mcp implements `jai_faust mcp --list|--serve` (T38/S10, v4).
// --list: read-only, lists declared MCP capabilities with granted state
// (granted | not_granted | expired).
// --serve: starts an MCP server (stdio transport, resident, bounded by invocation).
// Fail-closed: any ungranted MCP capability → exit 5, serve nothing (v4 criterion 1/3);
// an expired grant is refused as grant_expired, never as capability_not_granted.
// With at least one granted skill the server also declares the MCP Skills
// extension: skills/list and skills/get over granted skills only, one MCP
// resource per granted skill (skill://<repo-relative path>, stat-only
// registration), frontmatter name/description in skills/list
// (odd/tasks/faust-mcp-skills-2.md, S1-S2).
// The client side is out of scope (SPEC §6.2); serve tools return capability docs.

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/Javi3Code/jai_faust/v2/internal/grant"
	"github.com/Javi3Code/jai_faust/v2/internal/mcpserver"
	"github.com/Javi3Code/jai_faust/v2/internal/suite"
	"github.com/Javi3Code/jai_faust/v2/internal/validate"
)

// mcpGrantsLoadError reports the grants-file load failures SPEC §5.1 makes hard
// errors at load — a mode other than 0600, and an entry whose `expires_at`
// cannot be parsed — as exit 2 config_invalid, before any capability verdict.
// Collapsing them into `not_granted` or a missing grant would report a cause
// the machine never had. A missing file is not an error here.
func mcpGrantsLoadError(f flags, cmd string, err error, stdout io.Writer) (int, bool) {
	var modeErr *grant.ErrGrantsMode
	if errors.As(err, &modeErr) {
		return grantsModeError(f, cmd, modeErr, nil, stdout), true
	}
	var parseErr *grant.ErrGrantsParse
	if errors.As(err, &parseErr) {
		return grantLoadError(f, cmd, err, stdout), true
	}
	return 0, false
}

// grantsModeError is the single SPEC §5.1 refusal for a grants file whose mode
// is not 0600: exit 2, config_invalid, error.hint naming the exact chmod, and
// one by:user next entry carrying that command and a description naming the
// file. Every grant reader routes ErrGrantsMode through it so the envelope
// cannot drift between commands.
func grantsModeError(f flags, cmd string, err *grant.ErrGrantsMode, warnings []string, stdout io.Writer) int {
	msg := err.Error() + "; grants file mode must be 0600"
	if f.JSON {
		chmod := fmt.Sprintf("chmod 0600 %s", grant.GrantsPath())
		writeJSON(stdout, Envelope{
			Schema: "faust/v1", Command: cmd, OK: false,
			Error:    &EnvelopeError{Code: "config_invalid", Message: msg, Hint: chmod, Retryable: false},
			Warnings: nonNil(warnings),
			Meta:     Meta{ExitCode: 2},
			Next: []NextEntry{{
				By: "user", Command: strPtr(chmod),
				Description: "fix grants file permissions: " + chmod,
			}},
		})
	} else {
		fmt.Fprintln(stdout, msg)
	}
	return 2
}

// runMcp dispatches the mcp command.
func runMcp(f flags, prog string, stdout, stderr io.Writer, positional []string) int {
	if f.McpServe && f.McpList {
		return usageError(prog, f, "flags --list and --serve are mutually exclusive", "mcp", stdout, stderr)
	}
	if f.McpServe && f.JSON {
		return usageError(prog, f, "flags --json and --serve are mutually exclusive: --serve is stdio protocol", "mcp", stdout, stderr)
	}

	if !f.McpServe && !f.McpList {
		return usageError(prog, f, "mcp requires --list or --serve", "mcp", stdout, stderr)
	}

	if f.McpList {
		return runMcpList(f, prog, stdout, stderr, positional[1:])
	}
	return runMcpServe(f, prog, stdout, stderr, positional[1:])
}

// ---- mcp --list ----

func runMcpList(f flags, prog string, stdout, stderr io.Writer, positional []string) int {
	mp := resolveManifestPath(f, positional)
	res := validate.Run(validate.Options{ManifestPath: mp, ConfigPath: f.Config})
	if code := manifestFailure("mcp --list", f, res, stdout); code != 0 {
		return code
	}
	repoRoot := filepath.Dir(res.ManifestPath)
	caps := suite.Resolve(res.Manifest, repoRoot)

	store := grant.NewStore(grant.GrantsPath())
	if err := store.Load(); err != nil {
		// An unusable grants file is a named config error at load, never a
		// per-capability verdict (SPEC §5.1). A missing file is OK: no grants.
		if code, handled := mcpGrantsLoadError(f, "mcp --list", err, stdout); handled {
			return code
		}
	}

	result := mcpserver.NewListOutput(res.ManifestPath, caps, store)
	if f.JSON {
		writeJSON(stdout, Envelope{
			Schema: "faust/v1", Command: "mcp --list", OK: true,
			Data: result, Warnings: []string{}, Meta: Meta{ExitCode: 0}, Next: []NextEntry{},
		})
		return 0
	}
	// Text mode.
	fmt.Fprintf(stdout, "declared mcp capabilities:\n")
	for _, cap := range result.Capabilities {
		fmt.Fprintf(stdout, "  %s  %s  %s\n", cap.ID, cap.Status, cap.Fingerprint)
	}
	return 0
}

// ---- mcp --serve ----

func runMcpServe(f flags, prog string, stdout, stderr io.Writer, positional []string) int {
	mp := resolveManifestPath(f, positional)
	res := validate.Run(validate.Options{ManifestPath: mp, ConfigPath: f.Config})
	if code := manifestFailure("mcp --serve", f, res, stdout); code != 0 {
		return code
	}
	repoRoot := filepath.Dir(res.ManifestPath)
	caps := suite.Resolve(res.Manifest, repoRoot)

	store := grant.NewStore(grant.GrantsPath())
	if err := store.Load(); err != nil {
		// Wrong mode and an unparseable expires_at are hard errors at load
		// (SPEC §5.1); a missing file is OK (fail-closed below: exit 5).
		if code, handled := mcpGrantsLoadError(f, "mcp --serve", err, stdout); handled {
			return code
		}
	}

	var srv *mcpserver.Server
	var err error
	if len(caps) == 0 {
		srv, err = mcpserver.NewEmptyServer(res.ManifestPath)
	} else {
		srv, err = mcpserver.NewMCPServer("dev", store, repoRoot, caps, res.ManifestPath)
	}
	if err != nil {
		if ng, ok := err.(*mcpserver.NotGrantedError); ok {
			return grantNotGrantedErrorDetail(f, "mcp --serve", ng.ID, ng.Fingerprint, ng.ChangedTools, stdout)
		}
		if ex, ok := err.(*mcpserver.ExpiredError); ok {
			// An expired grant is refused as grant_expired (exit 5), never as a
			// missing one: same refusal shape as every other consumption point.
			return grantExpiredExit(f, "mcp --serve", []expiredGrantItem{
				{id: ex.ID, fingerprint: ex.Fingerprint, expiresAt: ex.ExpiresAt},
			}, stdout)
		}
		return runtimeExternal(f, "mcp --serve", err.Error(), false, stdout)
	}

	ctx := context.Background()
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	go func() {
		<-sigCh
		srv.Stop()
	}()

	err = srv.Run(ctx)
	if err != nil {
		return 4 // external_failure (transport error)
	}
	return 0
}

func grantNotGrantedError(f flags, cmd, capID string, stdout io.Writer) int {
	return grantNotGrantedErrorDetail(f, cmd, capID, "", nil, stdout)
}

// grantNotGrantedErrorDetail is the S3 additive refusal path: with no changed
// tools it is byte-identical to grantNotGrantedError; with declared tool
// digests that drifted it names the changed tool ids in the message and in
// error.details.changed_tools. The refusal still never names a runnable grant
// command and never rewrites grants.yml.
func grantNotGrantedErrorDetail(f flags, cmd, capID, fingerprint string, changedTools []string, stdout io.Writer) int {
	if len(changedTools) == 0 {
		if f.JSON {
			writeJSON(stdout, Envelope{
				Schema: "faust/v1", Command: cmd, OK: false,
				Error:    &EnvelopeError{Code: "capability_not_granted", Message: "ungranted capability: " + capID, Retryable: false},
				Warnings: []string{},
				// S28.1: ask-the-human entry — capability named, no runnable command.
				Meta: Meta{ExitCode: 5}, Next: []NextEntry{{By: "user", Command: nil, Description: "a human has to grant " + capID + " on this machine"}},
			})
		} else {
			fmt.Fprintf(stdout, "%s: capability not granted: %s\n", cmd, capID)
		}
		return 5
	}
	msg := fmt.Sprintf("ungranted capability: %s (changed tools: %s)", capID, strings.Join(changedTools, ", "))
	if f.JSON {
		details := map[string]any{"changed_tools": changedTools}
		if fingerprint != "" {
			details["fingerprint"] = fingerprint
		}
		writeJSON(stdout, Envelope{
			Schema: "faust/v1", Command: cmd, OK: false,
			Error:    &EnvelopeError{Code: "capability_not_granted", Message: msg, Retryable: false, Details: details},
			Warnings: []string{},
			Meta:     Meta{ExitCode: 5},
			Next: []NextEntry{{By: "user", Command: nil,
				Description: "a human has to grant " + capID + " on this machine (changed tools: " + strings.Join(changedTools, ", ") + ")"}},
		})
	} else {
		fmt.Fprintf(stdout, "%s: capability not granted: %s (changed tools: %s)\n", cmd, capID, strings.Join(changedTools, ", "))
	}
	return 5
}
