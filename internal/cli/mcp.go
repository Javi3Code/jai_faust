package cli

// mcp implements `faust mcp --list|--serve` (T38/S10, v4).
// --list: read-only, lists declared MCP capabilities with granted state.
// --serve: starts an MCP server (stdio transport, resident, bounded by invocation).
// Fail-closed: any ungranted MCP capability → exit 5, serve nothing (v4 criterion 1/3).
// The client side is out of scope (SPEC §6.2); serve tools return capability docs.

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"

	"github.com/Javi3Code/faust/internal/grant"
	"github.com/Javi3Code/faust/internal/mcpserver"
	"github.com/Javi3Code/faust/internal/suite"
	"github.com/Javi3Code/faust/internal/validate"
)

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
		// Missing grants file is OK (no grants yet).
		// Wrong mode: report but don't fail the list (list is read-only).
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
		granted := "not_granted"
		if cap.Granted {
			granted = "granted"
		}
		fmt.Fprintf(stdout, "  %s  %s  %s\n", cap.ID, granted, cap.Fingerprint)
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
	caps := suite.Resolve(res.Manifest, filepath.Dir(res.ManifestPath))

	store := grant.NewStore(grant.GrantsPath())
	if err := store.Load(); err != nil {
		if _, ok := err.(*grant.ErrGrantsMode); ok {
			// Wrong mode: hard error (SPEC:541-545).
			msg := err.Error() + "; grants file mode must be 0600"
			if f.JSON {
				writeJSON(stdout, Envelope{
					Schema: "faust/v1", Command: "mcp --serve", OK: false,
					Error: &EnvelopeError{Code: "config_invalid", Message: msg, Hint: fmt.Sprintf("chmod 0600 %s", grant.GrantsPath()), Retryable: false},
					Warnings: []string{},
					Meta:  Meta{ExitCode: 2}, Next: []NextEntry{{By: "user", Command: strPtr(fmt.Sprintf("chmod 0600 %s", grant.GrantsPath())), Description: "fix grants file permissions"}},
				})
			} else {
				fmt.Fprintln(stdout, msg)
			}
			return 2
		}
		// Missing file is OK (fail-closed below: no grants → exit 5).
	}

	var srv *mcpserver.Server
	var err error
	if len(caps) == 0 {
		srv, err = mcpserver.NewEmptyServer()
	} else {
		srv, err = mcpserver.NewMCPServer("dev", store, caps)
	}
	if err != nil {
		if ng, ok := err.(*mcpserver.NotGrantedError); ok {
			return grantNotGrantedError(f, "mcp --serve", ng.ID, stdout)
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
	if f.JSON {
		writeJSON(stdout, Envelope{
			Schema: "faust/v1", Command: cmd, OK: false,
			Error: &EnvelopeError{Code: "capability_not_granted", Message: "ungranted capability: " + capID, Retryable: false},
			Warnings: []string{},
			Meta:  Meta{ExitCode: 5}, Next: []NextEntry{{By: "user", Command: strPtr("faust grant --allow " + capID), Description: "grant the capability"}},
		})
	} else {
		fmt.Fprintf(stdout, "%s: capability not granted: %s\n", cmd, capID)
	}
	return 5
}