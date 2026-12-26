package mcpserver

// Skills-extension tests (odd/tasks/faust-mcp-skills.md, S1-S3): `jai_faust mcp
// --serve` declares the MCP Skills extension `io.modelcontextprotocol/skills`
// when at least one skills capability is granted, and serves `skills/list`
// (granted only: uri, name, size, sha256 = the capability's content digest)
// and `skills/get` (granted only; content read at get and verified against
// the granted digest; drift, revocation, expiry or an unknown uri is an MCP
// error naming the skill, content withheld, nothing read). Exercised over the
// SDK's in-memory transport, the same wire a harness speaks.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Javi3Code/jai_faust/v2/internal/grant"
	"github.com/Javi3Code/jai_faust/v2/internal/manifest"
	"github.com/Javi3Code/jai_faust/v2/internal/suite"
)

// skillsManifest declares three skills: one granted, one expired and one
// ungranted. Paths are repo-relative SKILL.md documents (SEP-2640 shape);
// the documents stay opaque — no frontmatter is parsed (S4).
const skillsManifest = `version: 1
name: skilldemo
short: skilldemo
purpose: A demo repository for MCP skills tests.
path: "."
tooling:
  skills:
    - billing-domain/SKILL.md
    - sql-migrations/SKILL.md
    - redteam-tools/SKILL.md
`

const (
	billingSkillContent    = "billing skill document\n"
	sqlSkillContent        = "sql migration skill document\n"
	redteamSkillContent    = "red team skill document\n"
	undeclaredSkillPath    = "undeclared/SKILL.md"
	undeclaredSkillContent = "undeclared skill document\n"
)

// skillsRepo writes the temp repo: the three declared skills plus one
// existing but undeclared document (for the unknown-uri refusal), and
// resolves the manifest through the real parser.
func skillsRepo(t *testing.T) (string, []suite.Capability) {
	t.Helper()
	repo := t.TempDir()
	write := func(rel, content string) {
		t.Helper()
		p := filepath.Join(repo, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("billing-domain/SKILL.md", billingSkillContent)
	write("sql-migrations/SKILL.md", sqlSkillContent)
	write("redteam-tools/SKILL.md", redteamSkillContent)
	write(undeclaredSkillPath, undeclaredSkillContent)

	m, issues := manifest.Parse([]byte(skillsManifest))
	if len(issues) != 0 {
		t.Fatalf("manifest issues: %v", issues)
	}
	return repo, suite.Resolve(m, repo)
}

// skillsStore grants billing-domain (active) and sql-migrations (expired);
// redteam-tools stays ungranted.
func skillsStore(t *testing.T, repo string, caps []suite.Capability) *grant.Store {
	t.Helper()
	st := grant.NewStore("grants.yml")
	for _, cap := range caps {
		switch cap.ID {
		case "skills/billing-domain/SKILL.md":
			st.Add(cap.Fingerprint, repo, "skills", cap.Name, cap.Doc, "skilldemo", mcpFutureAt, "")
		case "skills/sql-migrations/SKILL.md":
			st.Add(cap.Fingerprint, repo, "skills", cap.Name, cap.Doc, "skilldemo", mcpExpiredAt, "")
		}
	}
	return st
}

func sha256Hex(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

// connectMCPServer runs the server over the SDK's in-memory transport and
// returns a connected client session, sending the two skills methods so the
// client can call them.
func connectMCPServer(t *testing.T, srv *Server) *mcp.ClientSession {
	t.Helper()
	ctx := context.Background()
	ct, st := mcp.NewInMemoryTransports()
	ss, err := srv.mcpServer.Connect(ctx, st, nil)
	if err != nil {
		t.Fatalf("server connect: %v", err)
	}
	t.Cleanup(func() { _ = ss.Close() })

	c := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "test"}, nil)
	for _, method := range []string{"skills/list", "skills/get"} {
		switch method {
		case "skills/list":
			if err := mcp.AddSendingCustomMethod[*SkillsListParams, *SkillsListResult](c, method); err != nil {
				t.Fatal(err)
			}
		case "skills/get":
			if err := mcp.AddSendingCustomMethod[*SkillsGetParams, *SkillsGetResult](c, method); err != nil {
				t.Fatal(err)
			}
		}
	}
	cs, err := c.Connect(ctx, ct, nil)
	if err != nil {
		t.Fatalf("client connect: %v", err)
	}
	t.Cleanup(func() { _ = cs.Close() })
	return cs
}

// TestSkillsExtensionDeclaredOnlyWhenAGrantExists pins S1: the extension
// `io.modelcontextprotocol/skills` is declared in the initialize result iff
// at least one skills capability is granted; with none granted (or with only
// mcp capabilities) no extension is declared.
func TestSkillsExtensionDeclaredOnlyWhenAGrantExists(t *testing.T) {
	repo, caps := skillsRepo(t)

	// At least one granted skill: the extension is declared.
	srv, err := NewMCPServer("test", skillsStore(t, repo, caps), repo, caps, filepath.Join(repo, "jai_faust.yml"))
	if err != nil {
		t.Fatalf("NewMCPServer: %v", err)
	}
	cs := connectMCPServer(t, srv)
	exts := cs.InitializeResult().Capabilities.Extensions
	if _, ok := exts[SkillsExtensionID]; !ok {
		t.Fatalf("extensions = %v, want %q declared when a skill is granted", exts, SkillsExtensionID)
	}

	// No skill granted: no extension.
	srv, err = NewMCPServer("test", grant.NewStore("grants.yml"), repo, caps, filepath.Join(repo, "jai_faust.yml"))
	if err != nil {
		t.Fatalf("NewMCPServer with no grants: %v", err)
	}
	cs = connectMCPServer(t, srv)
	if exts := cs.InitializeResult().Capabilities.Extensions; len(exts) != 0 {
		t.Fatalf("extensions = %v, want none declared when no skill is granted", exts)
	}

	// mcp-only capabilities: unchanged, no extension (S1: existing behaviour).
	var mcpOnly []suite.Capability
	for _, cap := range caps {
		if cap.Type == "mcp" {
			mcpOnly = append(mcpOnly, cap)
		}
	}
	if len(mcpOnly) != 0 {
		mcpOnly = append(mcpOnly, mcpCap("mcp/demo", "sha256:active"))
	}
	st := grant.NewStore("grants.yml")
	st.Add("sha256:active", repo, "mcp", "demo", map[string]any{"transport": "stdio"}, "demo", mcpFutureAt, "")
	srv, err = NewMCPServer("test", st, repo, mcpOnly, filepath.Join(repo, "jai_faust.yml"))
	if err != nil {
		t.Fatalf("NewMCPServer mcp-only: %v", err)
	}
	cs = connectMCPServer(t, srv)
	if exts := cs.InitializeResult().Capabilities.Extensions; len(exts) != 0 {
		t.Fatalf("extensions = %v, want none declared for mcp-only capabilities", exts)
	}
}

// TestSkillsListReturnsGrantedOnly pins S2: skills/list returns exactly the
// granted skills — uri `skill://<repo-relative path>`, name from the document
// path, size, and sha256 equal to the content digest the capability carries.
// Ungranted and expired skills never appear.
func TestSkillsListReturnsGrantedOnly(t *testing.T) {
	repo, caps := skillsRepo(t)
	srv, err := NewMCPServer("test", skillsStore(t, repo, caps), repo, caps, filepath.Join(repo, "jai_faust.yml"))
	if err != nil {
		t.Fatalf("NewMCPServer: %v", err)
	}
	cs := connectMCPServer(t, srv)

	res, err := mcp.CallCustomMethod[*SkillsListParams, *SkillsListResult](
		context.Background(), cs, "skills/list", &SkillsListParams{})
	if err != nil {
		t.Fatalf("skills/list: %v", err)
	}
	if len(res.Skills) != 1 {
		t.Fatalf("skills/list returned %d entries, want 1 (granted only): %+v", len(res.Skills), res.Skills)
	}
	e := res.Skills[0]
	wantURI := "skill://billing-domain/SKILL.md"
	if e.URI != wantURI {
		t.Fatalf("uri = %q, want %q", e.URI, wantURI)
	}
	if e.Name != "billing-domain" {
		t.Fatalf("name = %q, want billing-domain (from the document path)", e.Name)
	}
	if e.Size != int64(len(billingSkillContent)) {
		t.Fatalf("size = %d, want %d", e.Size, len(billingSkillContent))
	}
	// The sha256 is the same content digest the capability fingerprint carries.
	var granted *suite.Capability
	for i := range caps {
		if caps[i].ID == "skills/billing-domain/SKILL.md" {
			granted = &caps[i]
		}
	}
	if granted == nil {
		t.Fatal("fixture lost the granted capability")
	}
	wantDigest := granted.Doc["content_hash"].(string)
	if wantDigest != sha256Hex(billingSkillContent) {
		t.Fatalf("fixture digest %q != sha256 of content %q", wantDigest, billingSkillContent)
	}
	if e.SHA256 != wantDigest {
		t.Fatalf("sha256 = %q, want the capability's content digest %q", e.SHA256, wantDigest)
	}
}

// TestSkillsGetReturnsGrantedContent pins S3: skills/get returns the document
// content for a granted skill.
func TestSkillsGetReturnsGrantedContent(t *testing.T) {
	repo, caps := skillsRepo(t)
	srv, err := NewMCPServer("test", skillsStore(t, repo, caps), repo, caps, filepath.Join(repo, "jai_faust.yml"))
	if err != nil {
		t.Fatalf("NewMCPServer: %v", err)
	}
	cs := connectMCPServer(t, srv)

	res, err := mcp.CallCustomMethod[*SkillsGetParams, *SkillsGetResult](
		context.Background(), cs, "skills/get",
		&SkillsGetParams{URI: "skill://billing-domain/SKILL.md"})
	if err != nil {
		t.Fatalf("skills/get: %v", err)
	}
	if res.URI != "skill://billing-domain/SKILL.md" {
		t.Fatalf("uri = %q, want skill://billing-domain/SKILL.md", res.URI)
	}
	if res.Content != billingSkillContent {
		t.Fatalf("content = %q, want %q", res.Content, billingSkillContent)
	}
}

// TestSkillsGetRefusesDrift pins S3: when the bytes no longer match the
// granted digest, the call is an MCP error naming the skill and the content
// is withheld.
func TestSkillsGetRefusesDrift(t *testing.T) {
	repo, caps := skillsRepo(t)
	srv, err := NewMCPServer("test", skillsStore(t, repo, caps), repo, caps, filepath.Join(repo, "jai_faust.yml"))
	if err != nil {
		t.Fatalf("NewMCPServer: %v", err)
	}
	cs := connectMCPServer(t, srv)

	// Drift the document after resolution: the grant's digest is stale.
	drifted := "a drifted skill document\n"
	if err := os.WriteFile(filepath.Join(repo, "billing-domain/SKILL.md"), []byte(drifted), 0o644); err != nil {
		t.Fatal(err)
	}

	res, err := mcp.CallCustomMethod[*SkillsGetParams, *SkillsGetResult](
		context.Background(), cs, "skills/get",
		&SkillsGetParams{URI: "skill://billing-domain/SKILL.md"})
	if err == nil {
		t.Fatalf("drifted content must be refused, got result: %+v", res)
	}
	if res != nil {
		t.Fatalf("drift must withhold the content, got: %+v", res)
	}
	if !strings.Contains(err.Error(), "drift") {
		t.Fatalf("error = %q, want it to name the cause (drift)", err.Error())
	}
	if !strings.Contains(err.Error(), "skill://billing-domain/SKILL.md") {
		t.Fatalf("error = %q, want it to name the skill", err.Error())
	}
	if strings.Contains(err.Error(), drifted) {
		t.Fatalf("error leaked the drifted content: %q", err.Error())
	}
}

// TestSkillsGetRefusesUngrantedExpiredUnknown pins S3/S5: an ungranted,
// expired or unknown uri is an MCP error naming the skill and its cause, and
// nothing is read — the unknown uri points at a file that exists in the repo
// but is not declared, and its content must never come back.
func TestSkillsGetRefusesUngrantedExpiredUnknown(t *testing.T) {
	repo, caps := skillsRepo(t)
	srv, err := NewMCPServer("test", skillsStore(t, repo, caps), repo, caps, filepath.Join(repo, "jai_faust.yml"))
	if err != nil {
		t.Fatalf("NewMCPServer: %v", err)
	}
	cs := connectMCPServer(t, srv)
	ctx := context.Background()

	cases := []struct {
		name    string
		uri     string
		wantIn  string
		notWant string
	}{
		{
			name:    "ungranted",
			uri:     "skill://redteam-tools/SKILL.md",
			wantIn:  "skills/redteam-tools/SKILL.md",
			notWant: redteamSkillContent,
		},
		{
			name:    "expired",
			uri:     "skill://sql-migrations/SKILL.md",
			wantIn:  "skills/sql-migrations/SKILL.md",
			notWant: sqlSkillContent,
		},
		{
			name:    "unknown",
			uri:     "skill://" + undeclaredSkillPath,
			wantIn:  undeclaredSkillPath,
			notWant: undeclaredSkillContent,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res, err := mcp.CallCustomMethod[*SkillsGetParams, *SkillsGetResult](
				ctx, cs, "skills/get", &SkillsGetParams{URI: tc.uri})
			if err == nil {
				t.Fatalf("%s: want an MCP error, got result: %+v", tc.name, res)
			}
			if res != nil {
				t.Fatalf("%s: want no content, got: %+v", tc.name, res)
			}
			if !strings.Contains(err.Error(), tc.wantIn) {
				t.Fatalf("%s: error = %q, want it to name %q", tc.name, err.Error(), tc.wantIn)
			}
			if strings.Contains(err.Error(), tc.notWant) {
				t.Fatalf("%s: error leaked the skill content: %q", tc.name, err.Error())
			}
		})
	}

	// An empty uri is refused too, naming the cause (fail-closed, S5).
	if _, err := mcp.CallCustomMethod[*SkillsGetParams, *SkillsGetResult](
		ctx, cs, "skills/get", &SkillsGetParams{}); err == nil {
		t.Fatal("an empty uri must be refused, not served")
	}
}

// TestSkillsMethodsAbsentWithoutGrantedSkill pins S1's other half: with no
// granted skill the extension is not declared and the skills methods are not
// registered — calling them is an MCP error.
func TestSkillsMethodsAbsentWithoutGrantedSkill(t *testing.T) {
	repo, caps := skillsRepo(t)
	srv, err := NewMCPServer("test", grant.NewStore("grants.yml"), repo, caps, filepath.Join(repo, "jai_faust.yml"))
	if err != nil {
		t.Fatalf("NewMCPServer: %v", err)
	}
	cs := connectMCPServer(t, srv)

	if _, err := mcp.CallCustomMethod[*SkillsListParams, *SkillsListResult](
		context.Background(), cs, "skills/list", &SkillsListParams{}); err == nil {
		t.Fatal("skills/list must not exist when no skill is granted")
	}
	if _, err := mcp.CallCustomMethod[*SkillsGetParams, *SkillsGetResult](
		context.Background(), cs, "skills/get",
		&SkillsGetParams{URI: "skill://billing-domain/SKILL.md"}); err == nil {
		t.Fatal("skills/get must not exist when no skill is granted")
	}
}

// TestGrantedMCPToolsStillServed is the PRESERVE pin (S1): granted mcp
// capabilities keep their tools — registered, callable, and returning the
// capability document as text — beside the skills surface.
func TestGrantedMCPToolsStillServed(t *testing.T) {
	repo, caps := skillsRepo(t)
	all := append(append([]suite.Capability{}, mcpCap("mcp/demo", "sha256:active")), caps...)
	st := grant.NewStore("grants.yml")
	st.Add("sha256:active", repo, "mcp", "demo", map[string]any{"transport": "stdio"}, "demo", mcpFutureAt, "")
	for _, cap := range all {
		if cap.Type == "skills" && cap.ID == "skills/billing-domain/SKILL.md" {
			st.Add(cap.Fingerprint, repo, "skills", cap.Name, cap.Doc, "skilldemo", mcpFutureAt, "")
		}
	}

	srv, err := NewMCPServer("test", st, repo, all, filepath.Join(repo, "jai_faust.yml"))
	if err != nil {
		t.Fatalf("NewMCPServer: %v", err)
	}
	cs := connectMCPServer(t, srv)

	tools, err := cs.ListTools(context.Background(), &mcp.ListToolsParams{})
	if err != nil {
		t.Fatalf("ListTools: %v", err)
	}
	var found bool
	for _, tool := range tools.Tools {
		if tool.Name == "mcp_demo" {
			found = true
		}
	}
	if !found {
		t.Fatalf("tools = %v, want mcp_demo registered for the granted mcp capability", tools.Tools)
	}

	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: "mcp_demo"})
	if err != nil {
		t.Fatalf("CallTool: %v", err)
	}
	if res.IsError {
		t.Fatalf("CallTool returned an error result: %+v", res)
	}
	if len(res.Content) == 0 {
		t.Fatalf("CallTool returned no content: %+v", res)
	}
	text, ok := res.Content[0].(*mcp.TextContent)
	if !ok {
		t.Fatalf("content[0] = %T, want *mcp.TextContent", res.Content[0])
	}
	if !strings.Contains(text.Text, `"transport":"stdio"`) {
		t.Fatalf("tool result = %q, want the capability document JSON", text.Text)
	}
}
