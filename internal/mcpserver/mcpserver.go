// Package mcpserver implements `jai_faust mcp`: listing and serving capabilities
// over the MCP protocol.
//
// --list: read-only, lists declared MCP capabilities with granted state,
// no spawn. --serve: starts a stdio MCP server (resident, bounded by invocation).
// For each declared MCP capability, checks grants first: any ungranted capability
// causes exit code 5, serve nothing (fail-closed, v4 criterion 3/1). An expired
// grant is refused as its own cause, never as a missing one (SPEC §4.4, §5.1).
// Only granted capabilities are exposed as tools. The read-only guard
// verdict tool (N3/S5, odd/tasks/faust-open-loops.md) is the one additive
// exception: declarative knowledge of the server, never a capability —
// never granted, never fingerprinted — registered on every server built
// here, including the capability-less one.
//
// The client side is out of scope (SPEC §6.2); serve tools return the
// capability document as JSON text content (the harness loads).
// "A tool call to an ungranted capability returns an MCP error rather than
// spawning it." — since ungranted tools are not registered, the SDK returns
// "method not found" for unknown tool names (MCP error).
//
// Live grant revocation (S4): grants.yml is re-statted at every call through
// grant.Store.Refresh — a cheap mtime/size check, reusing the fail-closed load
// path when the file changed — so a grant revoked or expired by another process
// while the server runs is refused on the next call, naming the capability,
// without restarting the server. There is no daemon, no watcher and no new
// process (invariant 11): the stat happens inside the call that consumes the
// grant. The server still writes nothing. Honest limit (SPEC §4.3): no
// notifications/tools/list_changed is emitted when the granted set changes —
// the pinned MCP SDK exposes that notification only through tool
// registration/removal (Server.AddTool / Server.RemoveTools) and has no
// skills-list-changed surface at all; removing a revoked tool to fire it
// would degrade the next call from the named-capability refusal to method not
// found, so the tool, skill methods and resource stay registered and refuse
// per call with the capability named.
//
// When at least one skills capability is granted, the server also declares the
// MCP Skills extension (io.modelcontextprotocol/skills) and serves skills/list
// and skills/get over granted skills only; skill content is read at skills/get
// and at skills/list (frontmatter name/description only) and verified against
// the granted digest wherever content is served (drift refuses, content
// withheld). Every granted skill additionally registers an MCP resource
// `skill://<repo-relative path>` whose resources/read applies the same digest
// verification; registration never reads content (stat only).
// odd/tasks/faust-mcp-skills.md S1-S3, odd/tasks/faust-mcp-skills-2.md S1-S2.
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
	"gopkg.in/yaml.v3"

	"github.com/Javi3Code/jai_faust/v2/internal/grant"
	"github.com/Javi3Code/jai_faust/v2/internal/suite"
)

// SkillsExtensionID is the MCP Skills extension (SEP-2640) jai_faust declares in
// ServerOptions.Capabilities when at least one skills capability is granted
// (odd/tasks/faust-mcp-skills.md, S1). With none granted, no extension is
// declared and the skills methods are not registered.
const SkillsExtensionID = "io.modelcontextprotocol/skills"

// NotGrantedError is returned when a declared MCP capability has no grant.
// mcp --serve exits code 5. Fingerprint and ChangedTools are the additive S3
// surfaces: a changed declaration names the changed tool ids in the refusal,
// derived from declared metadata only (never from contacting a server).
type NotGrantedError struct {
	ID           string
	Fingerprint  string
	ChangedTools []string
}

func (e *NotGrantedError) Error() string {
	if len(e.ChangedTools) > 0 {
		return "capability not granted: " + e.ID + " (changed tools: " + strings.Join(e.ChangedTools, ", ") + ")"
	}
	return "capability not granted: " + e.ID
}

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
	ManifestPath string           `json:"manifest_path"`
	Capabilities []ListCapability `json:"capabilities"`
	GrantedCount int              `json:"granted_count"`
	Total        int              `json:"total"`
}

// ListCapability is one MCP capability's declared + granted state.
// Status is additive (`granted` | `not_granted` | `expired`): it carries the
// same expired distinction `grant --list` reports, so the two surfaces agree.
type ListCapability struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Transport   string `json:"transport"`
	Fingerprint string `json:"fingerprint"`
	Granted     bool   `json:"granted"`
	GrantedAt   string `json:"granted_at,omitempty"`
	Status      string `json:"status"`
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
// `skill://<repo-relative path>`, the name is the document's frontmatter
// `name` when it has one and the path-derived name otherwise, the description
// is the frontmatter `description` when present (omitted otherwise), and the
// sha256 is the content digest the capability fingerprint carries.
type SkillEntry struct {
	URI         string `json:"uri"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Size        int64  `json:"size"`
	SHA256      string `json:"sha256"`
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

// skillFrontmatter is the subset of a skill document's YAML frontmatter that
// skills/list exposes (odd/tasks/faust-mcp-skills-2.md, S1). Anything else in
// the block is none of jai_faust's business.
type skillFrontmatter struct {
	Name        string
	Description string
}

// parseSkillFrontmatter parses the YAML frontmatter of a skill document: a
// block delimited by `---` lines at the very start of the document.
//
//   - found=false: the document has no frontmatter at all — fine, the entry
//     lists with the path-derived name only (S1).
//   - found=true, err!=nil: a block is present but malformed (unterminated,
//     unparseable YAML, or a name/description that is not a string). The
//     caller refuses the whole call fail-closed, never partially parsed.
//
// The block is decoded as a mapping, not as a fixed struct: frontmatter may
// carry other keys (license and friends) and they are left alone.
func parseSkillFrontmatter(data []byte) (fm skillFrontmatter, found bool, err error) {
	lines := strings.Split(string(data), "\n")
	if len(lines) == 0 || strings.TrimSpace(lines[0]) != "---" {
		return skillFrontmatter{}, false, nil
	}
	end := -1
	for i := 1; i < len(lines); i++ {
		if strings.TrimSpace(lines[i]) == "---" {
			end = i
			break
		}
	}
	if end < 0 {
		return skillFrontmatter{}, true, fmt.Errorf("frontmatter block is not terminated by a closing --- line")
	}
	block := strings.Join(lines[1:end], "\n")
	var doc map[string]any
	if err := yaml.Unmarshal([]byte(block), &doc); err != nil {
		return skillFrontmatter{}, true, fmt.Errorf("frontmatter is not valid YAML: %w", err)
	}
	if doc == nil {
		doc = map[string]any{}
	}
	str := func(key string) (string, error) {
		v, present := doc[key]
		if !present || v == nil {
			return "", nil
		}
		s, ok := v.(string)
		if !ok {
			return "", fmt.Errorf("frontmatter key %q is not a string", key)
		}
		return strings.TrimSpace(s), nil
	}
	if fm.Name, err = str("name"); err != nil {
		return skillFrontmatter{}, true, err
	}
	if fm.Description, err = str("description"); err != nil {
		return skillFrontmatter{}, true, err
	}
	return fm, true, nil
}

// skillName derives the display name from the document path without parsing
// the document: a SKILL.md document is named after its enclosing folder (the
// SEP-2640 skill folder), any other document after its base name minus the
// extension. It is the fallback when the document's frontmatter carries no
// name (odd/tasks/faust-mcp-skills-2.md, S1).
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

// NewEmptyServer creates a server with no capability tools (no declared
// capabilities). The read-only guard verdict tool is still registered
// (N3/S5): it is declarative knowledge of the server, never a capability —
// never granted, never fingerprinted — so every served surface exposes it.
// manifestPath is the manifest the guard verdict tool judges against.
func NewEmptyServer(manifestPath string) (*Server, error) {
	srv := mcp.NewServer(&mcp.Implementation{Name: "jai_faust", Version: "dev"}, nil)
	registerGuardVerdictTool(srv, manifestPath)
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
// extension (S1-S3): skills/list and skills/get over granted skills only, and
// one MCP resource per granted skill (odd/tasks/faust-mcp-skills-2.md, S2).
// repoRoot locates the skill documents; content is read at skills/get and at
// skills/list (frontmatter only), never at connect or registration time —
// registration stats only (S3). If any declared MCP
// capability is not granted, returns NotGrantedError — or ExpiredError when
// the refusal is an expiry — and registers nothing (exit 5).
//
// The read-only guard verdict tool (N3/S5, odd/tasks/faust-open-loops.md) is
// registered on every server this constructor builds, after the capability
// tools: it is declarative knowledge of the server, never a capability —
// never granted, never fingerprinted, no grant surface, no fingerprint
// change (manifest.go:57-60 pattern). manifestPath is the manifest it judges
// against — the same discovered manifest the server was started with; it is
// re-read at call time and fails closed per call when unusable.
func NewMCPServer(version string, store *grant.Store, repoRoot string, caps []suite.Capability, manifestPath string) (*Server, error) {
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
			changed := store.StaleToolChanges(repoRoot, cap.Type, cap.Name, cap.Fingerprint, cap.Doc)
			return nil, &NotGrantedError{ID: cap.ID, Fingerprint: cap.Fingerprint, ChangedTools: changed}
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
	srv := mcp.NewServer(&mcp.Implementation{Name: "jai_faust", Version: version}, opts)

	// Register tools for each granted MCP capability.
	for _, cap := range mcpCaps {
		name := sanitizeToolName(cap.ID)
		desc := fmt.Sprintf("jai_faust capability %s: %s via %s", cap.ID, cap.Name, cap.Doc["transport"])
		fingerprint := cap.Fingerprint

		mcp.AddTool[any, any](srv, &mcp.Tool{
			Name:        name,
			Description: desc,
		}, func(_ context.Context, _ *mcp.CallToolRequest, params any) (*mcp.CallToolResult, any, error) {
			// Re-check grant at call time (fail-closed, v4 criterion 6),
			// re-statting grants.yml first so a revocation or expiry made by
			// another process is refused on this call (S4.1): the tool stays
			// registered, so the refusal names the capability.
			if state := grantStateAtCall(store, fingerprint); state != grant.GrantActive {
				if state == grant.GrantExpired {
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

	// The read-only guard verdict tool (N3/S5): registered after the
	// capability tools so their registration order is unchanged, and before
	// the skills extension. Declarative knowledge: no grant, no fingerprint.
	registerGuardVerdictTool(srv, manifestPath)

	if len(grantedSkillCaps) > 0 {
		if err := registerSkills(srv, store, repoRoot, allSkillCaps, grantedSkillCaps); err != nil {
			return nil, err
		}
	}

	return &Server{mcpServer: srv}, nil
}

// grantStateAtCall re-stats grants.yml (cheap mtime/size check, S4.1) and
// reports the grant state at this call. Any unusable grants file fails closed:
// Refresh clears the loaded grants, so the caller takes the same refusal path a
// missing grant always used. No daemon, no watcher, no new process (invariant
// 11).
func grantStateAtCall(store *grant.Store, fp string) grant.GrantState {
	if err := store.Refresh(); err != nil {
		return grant.GrantMissing
	}
	return store.State(fp)
}

// registerSkills serves the MCP Skills extension methods (S2, S3) over the
// declared skills: skills/list returns the granted ones only — with the
// frontmatter name/description parsed from each document (odd/tasks/faust-
// mcp-skills-2.md, S1) — and skills/get verifies the grant of the named skill
// at call time — an ungranted or expired declared skill is refused with its
// own cause, an undeclared uri as unknown, and no refusal reads content (S5).
// It also registers one MCP resource per granted skill (S2): uri
// `skill://<repo-relative path>`, path-derived name, stat-derived size, mime
// type text/markdown. Registration never reads the content — stat only.
func registerSkills(srv *mcp.Server, store *grant.Store, repoRoot string, skillCaps, grantedCaps []suite.Capability) error {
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
			// Re-stat grants.yml once for the whole list (S4.1): a grant revoked
			// or expired by another process drops the skill from this call, and
			// an unusable file fails closed (Refresh clears the grants).
			_ = store.Refresh()
			for _, uri := range order {
				cap := byURI[uri]
				if store.State(cap.Fingerprint) != grant.GrantActive {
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
				// Frontmatter name/description, parsed lazily at list time
				// (odd/tasks/faust-mcp-skills-2.md, S1). A document with no
				// frontmatter keeps the path-derived name and no description;
				// a document that cannot be read at all keeps the same
				// first-increment tolerance (it still lists, size 0 when the
				// stat failed). A document whose frontmatter is present but
				// malformed refuses the whole call, fail-closed, never
				// partially parsed.
				if data, err := os.ReadFile(filepath.Join(repoRoot, rel)); err == nil {
					fm, found, fmErr := parseSkillFrontmatter(data)
					if fmErr != nil {
						return nil, fmt.Errorf("skill %s: invalid frontmatter: %v", uri, fmErr)
					}
					if found {
						if fm.Name != "" {
							entry.Name = fm.Name
						}
						entry.Description = fm.Description
					}
				}
				res.Skills = append(res.Skills, entry)
			}
			return res, nil
		}); err != nil {
		return err
	}

	if err := mcp.AddReceivingCustomMethod(srv, "skills/get",
		func(_ context.Context, _ *mcp.ServerSession, params *SkillsGetParams) (*SkillsGetResult, error) {
			content, err := fetchSkillContent(store, repoRoot, byURI, params.URI)
			if err != nil {
				return nil, err
			}
			return &SkillsGetResult{URI: params.URI, Content: content}, nil
		}); err != nil {
		return err
	}

	// One MCP resource per granted skill (odd/tasks/faust-mcp-skills-2.md,
	// S2). Registration stats only — never reads the content — and the handler
	// re-checks the grant at read time exactly as skills/get does.
	for _, cap := range grantedCaps {
		rel := cap.Doc["path"].(string)
		uri := "skill://" + rel
		res := &mcp.Resource{
			URI:      uri,
			Name:     skillName(rel),
			MIMEType: "text/markdown",
		}
		if st, err := os.Stat(filepath.Join(repoRoot, rel)); err == nil {
			res.Size = st.Size()
		}
		srv.AddResource(res, func(_ context.Context, req *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
			content, err := fetchSkillContent(store, repoRoot, byURI, req.Params.URI)
			if err != nil {
				return nil, err
			}
			return &mcp.ReadResourceResult{
				Contents: []*mcp.ResourceContents{{
					URI:      req.Params.URI,
					MIMEType: "text/markdown",
					Text:     content,
				}},
			}, nil
		})
	}
	return nil
}

// fetchSkillContent is the single content path shared by skills/get and
// resources/read (odd/tasks/faust-mcp-skills-2.md, S2): the uri must name a
// declared skill, the grant is re-checked at call time — expiry its own cause,
// never collapsed into a missing one — and the bytes must still match the
// granted digest; a mismatch is drift: the error names the skill and the
// content is withheld. No refusal returns content.
func fetchSkillContent(store *grant.Store, repoRoot string, byURI map[string]suite.Capability, uri string) (string, error) {
	if uri == "" {
		return "", fmt.Errorf("skills/get requires a uri")
	}
	cap, ok := byURI[uri]
	if !ok {
		return "", fmt.Errorf("unknown skill: %s", uri)
	}
	// Re-check the grant at call time (fail-closed), re-statting grants.yml
	// first so a revocation or expiry made by another process is refused on
	// this call (S4.1): expiry is its own cause, never collapsed into a
	// missing grant.
	switch grantStateAtCall(store, cap.Fingerprint) {
	case grant.GrantActive:
	case grant.GrantExpired:
		return "", fmt.Errorf("grant expired: %s expired at %s", cap.ID, store.Expiry(cap.Fingerprint))
	default:
		return "", fmt.Errorf("capability not granted: %s", cap.ID)
	}
	rel := cap.Doc["path"].(string)
	data, err := os.ReadFile(filepath.Join(repoRoot, rel))
	if err != nil {
		return "", fmt.Errorf("cannot read skill %s: %v", uri, err)
	}
	// The bytes must still match the granted digest; a mismatch is drift: the
	// error names the skill and the content is withheld.
	sum := sha256.Sum256(data)
	if digest := hex.EncodeToString(sum[:]); digest != cap.Doc["content_hash"].(string) {
		return "", fmt.Errorf("skill content drift: %s no longer matches its granted digest %s",
			uri, cap.Doc["content_hash"].(string))
	}
	return string(data), nil
}

// sanitizeToolName converts a capability id like "mcp/postgres" to "mcp_postgres".
func sanitizeToolName(id string) string {
	n := strings.ReplaceAll(id, "/", "_")
	// Sanitize to [a-zA-Z0-9_-].
	var b strings.Builder
	for _, r := range n {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'z') ||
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
