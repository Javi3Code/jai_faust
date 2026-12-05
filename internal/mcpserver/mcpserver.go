// Package mcpserver implements `faust mcp`: listing and serving capabilities
// over the MCP protocol.
//
// --list: read-only, lists declared MCP capabilities with granted state,
// no spawn. --serve: starts a stdio MCP server (resident, bounded by invocation).
// For each declared MCP capability, checks grants first: any ungranted capability
// causes exit code 5, serve nothing (fail-closed, v4 criterion 3/1).
// Only granted capabilities are exposed as tools.
//
// The client side is out of scope (SPEC §6.2); serve tools return the
// capability document as JSON text content (the harness loads).
// "A tool call to an ungranted capability returns an MCP error rather than
// spawning it." — since ungranted tools are not registered, the SDK returns
// "method not found" for unknown tool names (MCP error).
//
// Re-checks grants at call time: if grants.yml changes (human revoked) while
// the server runs, the next call returns an MCP error (fail-closed).
package mcpserver

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Javi3Code/faust/internal/grant"
	"github.com/Javi3Code/faust/internal/suite"
)

// NotGrantedError is returned when a declared MCP capability is not granted.
// mcp --serve exits code 5.
type NotGrantedError struct {
	ID string
}

func (e *NotGrantedError) Error() string { return "capability not granted: " + e.ID }

// ToolNotFound returns an MCP error for an ungranted (unregistered) tool.
// The SDK returns "method not found" for tools that don't exist, which is an
// MCP error — satisfying the criterion without explicit tool registration.
// This function is not exported; the SDK handles it automatically.

// ListOutput is the data for mcp --list --json.
type ListOutput struct {
	ManifestPath   string           `json:"manifest_path"`
	Capabilities   []ListCapability `json:"capabilities"`
	GrantedCount   int              `json:"granted_count"`
	Total          int              `json:"total"`
}

// ListCapability is one MCP capability's declared + granted state.
type ListCapability struct {
	ID          string         `json:"id"`
	Name        string         `json:"name"`
	Transport   string         `json:"transport"`
	Fingerprint string         `json:"fingerprint"`
	Granted     bool           `json:"granted"`
	GrantedAt   string         `json:"granted_at,omitempty"`
}

// ListResult holds the result of listing MCP capabilities.
type ListResult struct {
	ManifestPath string
	OK           bool
	Error        *mcpEnvelopeError
	Data         *ListOutput
}

type mcpEnvelopeError struct {
	Code    string
	Message string
}

// NewListOutput returns the data for mcp --list --json.
func NewListOutput(manifestPath string, caps []suite.Capability, store *grant.Store) *ListOutput {
	out := &ListOutput{ManifestPath: manifestPath, Capabilities: []ListCapability{}}
	var grantedCount int

	for _, cap := range caps {
		if cap.Type != "mcp" {
			continue
		}
		granted := store.IsGranted(cap.Fingerprint)
		if granted {
			grantedCount++
		}
		out.Capabilities = append(out.Capabilities, ListCapability{
			ID:          cap.ID,
			Name:        cap.Name,
			Transport:   cap.Doc["transport"].(string),
			Fingerprint: cap.Fingerprint,
			Granted:     granted,
		})
	}
	out.Total = len(out.Capabilities)
	out.GrantedCount = grantedCount
	return out
}

// --- serve ---

// Server wraps an MCP server instance for grant-gated capability serving.
type Server struct {
	mcpServer *mcp.Server
}

// NewEmptyServer creates a server with no tools (no declared capabilities).
func NewEmptyServer() (*Server, error) {
	srv := mcp.NewServer(&mcp.Implementation{Name: "faust", Version: "dev"}, nil)
	return &Server{mcpServer: srv}, nil
}

// Stop stops the server gracefully.
func (s *Server) Stop() {
	// For now, just a no-op. A full implementation would cancel the context.
}

// Run starts the MCP server (stdio transport). Runs until ctx cancellation.
func (s *Server) Run(ctx context.Context) error {
	t := &mcp.StdioTransport{}
	return s.mcpServer.Run(ctx, t)
}

// NewMCPServer creates a server exposing granted MCP capabilities as tools.
// If any declared MCP capability is not granted, returns NotGrantedError (exit code 5).
func NewMCPServer(version string, store *grant.Store, caps []suite.Capability) (*Server, error) {
	srv := mcp.NewServer(&mcp.Implementation{Name: "faust", Version: version}, nil)

	// Check all MCP capabilities are granted. Fail-closed.
	var mcpCaps []suite.Capability
	for _, cap := range caps {
		if cap.Type == "mcp" {
			mcpCaps = append(mcpCaps, cap)
		}
	}
	for _, cap := range mcpCaps {
		if !store.IsGranted(cap.Fingerprint) {
			return nil, &NotGrantedError{ID: cap.ID}
		}
	}

	// Register tools for each granted MCP capability.
	for _, cap := range mcpCaps {
		name := sanitizeToolName(cap.ID)
		desc := fmt.Sprintf("faust capability %s: %s via %s", cap.ID, cap.Name, cap.Doc["transport"])
		fingerprint := cap.Fingerprint

		mcp.AddTool[any, any](srv, &mcp.Tool{
			Name:        name,
			Description: desc,
		}, func(_ context.Context, _ *mcp.CallToolRequest, params any) (*mcp.CallToolResult, any, error) {
			// Re-check grant at call time (fail-closed, v4 criterion 6).
			if !store.IsGranted(fingerprint) {
				return nil, nil, fmt.Errorf("capability not granted: %s", cap.ID)
			}
			// Return the capability document as text content.
			docJSON, err := json.Marshal(cap.Doc)
			if err != nil {
				return nil, nil, fmt.Errorf("cannot encode doc: %w", err)
			}
			return &mcp.CallToolResult{
				Content: []mcp.Content{
					&mcp.TextContent{Text: string(docJSON)},
				},
			}, struct{}{}, nil
		})
	}

	return &Server{mcpServer: srv}, nil
}

// sanitizeToolName converts a capability id like "mcp/postgres" to "mcp_postgres".
func sanitizeToolName(id string) string {
	n := strings.ReplaceAll(id, "/", "_")
	// Sanitize to [a-zA-Z0-9_-].
	var b strings.Builder
	for _, r := range n {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') ||
			(r >= '0' && r <= '9') || r == '-' || r == '_' {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	s := b.String()
	if s == "" {
		s = "tool"
	}
	return s
}