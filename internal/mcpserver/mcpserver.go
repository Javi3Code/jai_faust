// Package mcpserver implements `faust mcp`: listing and serving capabilities
// over the MCP protocol.
//
// --list: read-only, lists declared MCP capabilities with granted state,
// no spawn. --serve: starts a stdio MCP server (resident, bounded by invocation).
// For each declared MCP capability, checks grants first: any ungranted capability
// causes exit code 5, serve nothing (fail-closed, v4 criterion 3/1). An expired
// grant is refused as its own cause, never as a missing one (SPEC §4.4, §5.1).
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
//
// When at least one skills capability is granted, the server also declares the
// MCP Skills extension (io.modelcontextprotocol/skills) and serves skills/list
// and skills/get over granted skills only; skill content is read only in
// skills/get and verified against the granted digest (drift refuses, content
// withheld). odd/tasks/faust-mcp-skills.md, S1-S3.
package mcpserver

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Javi3Code/faust/internal/grant"
	"github.com/Javi3Code/faust/internal/suite"
)

// SkillsExtensionID is the MCP Skills extension (SEP-2640) faust declares in
// ServerOptions.Capabilities when at least one skills capability is granted
// (odd/tasks/faust-mcp-skills.md, S1). With none granted, no extension is
// declared and the skills methods are not registered.
const SkillsExtensionID = "io.modelcontextprotocol/skills"

// NotGrantedError is returned when a declared MCP capability has no grant.
// mcp --serve exits code 5.
type NotGrantedError struct {
	ID string
}

func (e *NotGrantedError) Error() string { return "capability not granted: " + e.ID }

// ExpiredError is returned when a declared MCP capability has a grant whose
// expires_at is in the past: the entry exists, so the refusal names the expiry
// (`grant_expired`) instead of degrading into a missing grant (SPEC §4.4 row 5,
// §5.1, §5.5). mcp --serve exits code 5. Expiry is a static check here — no
// daemon, no watcher, no auto-renewal.
type ExpiredError struct {
	ID          string
	Fingerprint string
	ExpiresAt   string
}

func (e *ExpiredError) Error() string {
	return fmt.Sprintf("grant expired: %s expired at %s", e.ID, e.ExpiresAt)
}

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
// Status is additive (`granted` | `not_granted` | `expired`): it carries the
// same expired distinction `grant --list` reports, so the two surfaces agree.
type ListCapability struct {
	ID          string         `json:"id"`
	Name        string         `json:"name"`
	Transport   string         `json:"transport"`
	Fingerprint string         `json:"fingerprint"`
	Granted     bool           `json:"granted"`
	GrantedAt   string         `json:"granted_at,omitempty"`
	Status      string         `json:"status"`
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
		state := store.State(cap.Fingerprint)
		granted := state == grant.GrantActive
		status := "not_granted"
		switch state {
		case grant.GrantActive:
			grantedCount++
			status = "granted"
		case grant.GrantExpired:
			status = "expired"
		}
		out.Capabilities = append(out.Capabilities, ListCapability{
			ID:          cap.ID,
			Name:        cap.Name,
			Transport:   cap.Doc["transport"].(string),
			Fingerprint: cap.Fingerprint,
			Granted:     granted,
			Status:      status,
		})
	}
	out.Total = len(out.Capabilities)
	out.GrantedCount = grantedCount
	return out
}

// --- serve ---

// SkillsListParams is the (parameter-less) request for skills/list.
type SkillsListParams struct {
	mcp.ParamsBase
}

// SkillEntry is one granted skill as skills/list reports it: the uri is
// `skill://<repo-relative path>`, the name is derived from the document path,
// and the sha256 is the content digest the capability fingerprint carries.
type SkillEntry struct {
	URI    string `json:"uri"`
	Name   string `json:"name"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}

// SkillsListResult is the skills/list result: the granted skills only.
type SkillsListResult struct {
	mcp.ResultBase
	Skills []SkillEntry `json:"skills"`
}

// SkillsGetParams names the skill document to read.
type SkillsGetParams struct {
	mcp.ParamsBase
	URI string `json:"uri"`
}

// SkillsGetResult carries the document content for a granted skill whose
// bytes still match the granted digest.
type SkillsGetResult struct {
	mcp.ResultBase
	URI     string `json:"uri"`
	Content string `json:"content"`
}

// skillName derives the display name from the document path without parsing
// the document (S4: it stays opaque): a SKILL.md document is named after its
// enclosing folder (the SEP-2640 skill folder), any other document after its
// base name minus the extension.
func skillName(rel string) string {
	base := filepath.Base(rel)
	if base == "SKILL.md" {
		if dir := filepath.Base(filepath.Dir(rel)); dir != "." && dir != "/" && dir != "" {
			return dir
		}
	}
	return strings.TrimSuffix(base, filepath.Ext(base))
}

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

// NewMCPServer creates a server exposing granted MCP capabilities as tools,
// and — when at least one skills capability is granted — the MCP Skills
// extension (S1-S3): skills/list and skills/get over granted skills only.
// repoRoot locates the skill documents; their content is read only in
// skills/get, never at connect or list time (S3). If any declared MCP
// capability is not granted, returns NotGrantedError — or ExpiredError when
// the refusal is an expiry — and registers nothing (exit 5).
func NewMCPServer(version string, store *grant.Store, repoRoot string, caps []suite.Capability) (*Server, error) {
	// Check all MCP capabilities are granted. Fail-closed, and expired first
	// (S7): `up` and `suite check` collect expired grants before missing ones,
	// so the refusal names the more specific cause instead of whatever sorts
	// first. Nothing is registered before the verdict.
	var mcpCaps []suite.Capability
	for _, cap := range caps {
		if cap.Type == "mcp" {
			mcpCaps = append(mcpCaps, cap)
		}
	}
	for _, cap := range mcpCaps {
		if store.State(cap.Fingerprint) == grant.GrantExpired {
			return nil, &ExpiredError{ID: cap.ID, Fingerprint: cap.Fingerprint, ExpiresAt: store.Expiry(cap.Fingerprint)}
		}
	}
	for _, cap := range mcpCaps {
		if !store.IsGranted(cap.Fingerprint) {
			return nil, &NotGrantedError{ID: cap.ID}
		}
	}

	// The skills extension is declared iff at least one skills capability is
	// granted (S1). With none granted the server declares no extension and
	// registers no skills method; mcp tool behaviour is untouched either way.
	// The method index covers every declared skill so an ungranted or expired
	// uri is refused with its own cause, never as an unknown one (S3).
	var allSkillCaps, grantedSkillCaps []suite.Capability
	for _, cap := range caps {
		if cap.Type == "skills" {
			allSkillCaps = append(allSkillCaps, cap)
			if store.IsGranted(cap.Fingerprint) {
				grantedSkillCaps = append(grantedSkillCaps, cap)
			}
		}
	}

	var opts *mcp.ServerOptions
	if len(grantedSkillCaps) > 0 {
		serverCaps := &mcp.ServerCapabilities{Logging: &mcp.LoggingCapabilities{}}
		serverCaps.AddExtension(SkillsExtensionID, nil)
		opts = &mcp.ServerOptions{Capabilities: serverCaps}
	}
	srv := mcp.NewServer(&mcp.Implementation{Name: "faust", Version: version}, opts)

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
				if store.State(fingerprint) == grant.GrantExpired {
					return nil, nil, fmt.Errorf("grant expired: %s expired at %s", cap.ID, store.Expiry(fingerprint))
				}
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

	if len(grantedSkillCaps) > 0 {
		if err := registerSkills(srv, store, repoRoot, allSkillCaps); err != nil {
			return nil, err
		}
	}

	return &Server{mcpServer: srv}, nil
}

// registerSkills serves the MCP Skills extension methods (S2, S3) over the
// declared skills: skills/list returns the granted ones only, and skills/get
// verifies the grant of the named skill at call time — an ungranted or expired
// declared skill is refused with its own cause, an undeclared uri as unknown,
// and no refusal reads content (S5).
func registerSkills(srv *mcp.Server, store *grant.Store, repoRoot string, skillCaps []suite.Capability) error {
	byURI := make(map[string]suite.Capability, len(skillCaps))
	order := make([]string, 0, len(skillCaps))
	for _, cap := range skillCaps {
		uri := "skill://" + cap.Doc["path"].(string)
		byURI[uri] = cap
		order = append(order, uri)
	}

	if err := mcp.AddReceivingCustomMethod(srv, "skills/list",
		func(_ context.Context, _ *mcp.ServerSession, _ *SkillsListParams) (*SkillsListResult, error) {
			res := &SkillsListResult{Skills: []SkillEntry{}}
			for _, uri := range order {
				cap := byURI[uri]
				// Fail-closed: a grant revoked while the server runs drops the
				// skill from the list at the next call.
				if !store.IsGranted(cap.Fingerprint) {
					continue
				}
				rel := cap.Doc["path"].(string)
				entry := SkillEntry{
					URI:    uri,
					Name:   skillName(rel),
					SHA256: cap.Doc["content_hash"].(string),
				}
				// Metadata only: stat never reads the content (S3/S4).
				if st, err := os.Stat(filepath.Join(repoRoot, rel)); err == nil {
					entry.Size = st.Size()
				}
				res.Skills = append(res.Skills, entry)
			}
			return res, nil
		}); err != nil {
		return err
	}

	if err := mcp.AddReceivingCustomMethod(srv, "skills/get",
		func(_ context.Context, _ *mcp.ServerSession, params *SkillsGetParams) (*SkillsGetResult, error) {
			uri := params.URI
			if uri == "" {
				return nil, fmt.Errorf("skills/get requires a uri")
			}
			cap, ok := byURI[uri]
			if !ok {
				return nil, fmt.Errorf("unknown skill: %s", uri)
			}
			// Re-check the grant at call time (fail-closed): expiry is its own
			// cause, never collapsed into a missing grant.
			switch store.State(cap.Fingerprint) {
			case grant.GrantActive:
			case grant.GrantExpired:
				return nil, fmt.Errorf("grant expired: %s expired at %s", cap.ID, store.Expiry(cap.Fingerprint))
			default:
				return nil, fmt.Errorf("capability not granted: %s", cap.ID)
			}
			rel := cap.Doc["path"].(string)
			data, err := os.ReadFile(filepath.Join(repoRoot, rel))
			if err != nil {
				return nil, fmt.Errorf("cannot read skill %s: %v", uri, err)
			}
			// The bytes must still match the granted digest; a mismatch is
			// drift: the error names the skill and the content is withheld.
			sum := sha256.Sum256(data)
			if digest := hex.EncodeToString(sum[:]); digest != cap.Doc["content_hash"].(string) {
				return nil, fmt.Errorf("skill content drift: %s no longer matches its granted digest %s",
					uri, cap.Doc["content_hash"].(string))
			}
			return &SkillsGetResult{URI: uri, Content: string(data)}, nil
		}); err != nil {
		return err
	}
	return nil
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