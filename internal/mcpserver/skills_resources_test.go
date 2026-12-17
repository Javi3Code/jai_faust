package mcpserver

// Skills-extension tests, second increment (odd/tasks/faust-mcp-skills-2.md,
// S1-S3): `skills/list` entries carry the `name`/`description` parsed from the
// document's YAML frontmatter (name falls back to the path-derived name,
// description is omitted when absent, malformed frontmatter is an MCP error
// naming the skill, absent frontmatter is fine), and every granted skill
// registers an MCP resource `skill://<repo-relative path>` (name, size,
// text/markdown) whose `resources/read` applies the same digest verification
// as `skills/get` (drift refuses with the content withheld; ungranted,
// expired or unknown is an MCP error naming the skill). Registration never
// reads the content — stat only.

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Javi3Code/faust/internal/grant"
	"github.com/Javi3Code/faust/internal/manifest"
	"github.com/Javi3Code/faust/internal/suite"
)

// fmManifest declares four skills: one with full frontmatter, one with a
// description but no name, one with no frontmatter at all, and one with
// malformed frontmatter. Paths are repo-relative SKILL.md documents.
const fmManifest = `version: 1
name: fmdemo
short: fmdemo
purpose: A demo repository for MCP skills frontmatter and resource tests.
path: "."
tooling:
  skills:
    - rich-domain/SKILL.md
    - nameless-domain/SKILL.md
    - plain-domain/SKILL.md
    - broken-domain/SKILL.md
`

const (
	richSkillContent     = "---\nname: Billing Expert\ndescription: Handles billing domain questions.\n---\n\n# Billing\n\nbilling skill document\n"
	namelessSkillContent = "---\ndescription: Only a description, no name key.\n---\n\nnameless skill document\n"
	plainSkillContent    = "plain skill document\n"
	brokenSkillContent   = "---\nname: [unclosed\n---\n\nbroken skill document\n"
)

// fmRepo writes the temp repo with the four documents and resolves the
// manifest through the real parser.
func fmRepo(t *testing.T) (string, []suite.Capability) {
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
	write("rich-domain/SKILL.md", richSkillContent)
	write("nameless-domain/SKILL.md", namelessSkillContent)
	write("plain-domain/SKILL.md", plainSkillContent)
	write("broken-domain/SKILL.md", brokenSkillContent)

	m, issues := manifest.Parse([]byte(fmManifest))
	if len(issues) != 0 {
		t.Fatalf("manifest issues: %v", issues)
	}
	return repo, suite.Resolve(m, repo)
}

// fmStore grants the named skill capabilities (active), leaves the rest
// ungranted.
func fmStore(t *testing.T, repo string, caps []suite.Capability, grantedIDs ...string) *grant.Store {
	t.Helper()
	st := grant.NewStore("grants.yml")
	for _, cap := range caps {
		if cap.Type != "skills" {
			continue
		}
		for _, id := range grantedIDs {
			if cap.ID == id {
				st.Add(cap.Fingerprint, repo, "skills", cap.Name, cap.Doc, "fmdemo", mcpFutureAt, "")
			}
		}
	}
	return st
}

// fmCap finds one declared capability by id.
func fmCap(t *testing.T, caps []suite.Capability, id string) suite.Capability {
	t.Helper()
	for _, cap := range caps {
		if cap.ID == id {
			return cap
		}
	}
	t.Fatalf("capability %q not declared", id)
	return suite.Capability{}
}

// TestSkillsListParsesFrontmatterNameAndDescription pins S1: a granted skill
// whose document carries YAML frontmatter lists with the frontmatter `name`
// and `description`; uri, size and sha256 keep their first-increment meaning.
func TestSkillsListParsesFrontmatterNameAndDescription(t *testing.T) {
	repo, caps := fmRepo(t)
	srv, err := NewMCPServer("test", fmStore(t, repo, caps, "skills/rich-domain/SKILL.md"), repo, caps)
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
		t.Fatalf("skills/list returned %d entries, want 1: %+v", len(res.Skills), res.Skills)
	}
	e := res.Skills[0]
	if e.Name != "Billing Expert" {
		t.Fatalf("name = %q, want the frontmatter name %q", e.Name, "Billing Expert")
	}
	if e.Description != "Handles billing domain questions." {
		t.Fatalf("description = %q, want the frontmatter description", e.Description)
	}
	if e.URI != "skill://rich-domain/SKILL.md" {
		t.Fatalf("uri = %q, want skill://rich-domain/SKILL.md", e.URI)
	}
	if e.Size != int64(len(richSkillContent)) {
		t.Fatalf("size = %d, want %d", e.Size, len(richSkillContent))
	}
	cap := fmCap(t, caps, "skills/rich-domain/SKILL.md")
	if want := cap.Doc["content_hash"].(string); e.SHA256 != want {
		t.Fatalf("sha256 = %q, want the capability's content digest %q", e.SHA256, want)
	}
}

// TestSkillsListFrontmatterFallbackAndOmittedDescription pins S1's fallbacks:
// frontmatter without a `name` falls back to the path-derived name; a missing
// `description` is omitted from the wire shape entirely; a document with no
// frontmatter at all is fine and lists with the path-derived name only.
func TestSkillsListFrontmatterFallbackAndOmittedDescription(t *testing.T) {
	repo, caps := fmRepo(t)
	srv, err := NewMCPServer("test",
		fmStore(t, repo, caps,
			"skills/rich-domain/SKILL.md",
			"skills/nameless-domain/SKILL.md",
			"skills/plain-domain/SKILL.md"),
		repo, caps)
	if err != nil {
		t.Fatalf("NewMCPServer: %v", err)
	}
	cs := connectMCPServer(t, srv)

	res, err := mcp.CallCustomMethod[*SkillsListParams, *SkillsListResult](
		context.Background(), cs, "skills/list", &SkillsListParams{})
	if err != nil {
		t.Fatalf("skills/list: %v", err)
	}
	byURI := map[string]SkillEntry{}
	for _, e := range res.Skills {
		byURI[e.URI] = e
	}
	if len(byURI) != 3 {
		t.Fatalf("skills/list returned %d entries, want 3: %+v", len(byURI), res.Skills)
	}

	// No `name` key: the path-derived name is the fallback.
	nameless := byURI["skill://nameless-domain/SKILL.md"]
	if nameless.Name != "nameless-domain" {
		t.Fatalf("nameless name = %q, want the path-derived fallback %q", nameless.Name, "nameless-domain")
	}
	if nameless.Description != "Only a description, no name key." {
		t.Fatalf("nameless description = %q, want the frontmatter description", nameless.Description)
	}

	// No frontmatter at all: path-derived name, no description — and the wire
	// shape omits the description key entirely (additive JSON: existing keys
	// keep their meaning, S4).
	plain := byURI["skill://plain-domain/SKILL.md"]
	if plain.Name != "plain-domain" {
		t.Fatalf("plain name = %q, want the path-derived name %q", plain.Name, "plain-domain")
	}
	if plain.Description != "" {
		t.Fatalf("plain description = %q, want empty", plain.Description)
	}
	wire, err := json.Marshal(plain)
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]any
	if err := json.Unmarshal(wire, &fields); err != nil {
		t.Fatal(err)
	}
	if _, present := fields["description"]; present {
		t.Fatalf("wire entry carries a description key for a document without one: %s", wire)
	}
	for _, key := range []string{"uri", "name", "size", "sha256"} {
		if _, present := fields[key]; !present {
			t.Fatalf("wire entry lost the first-increment key %q: %s", key, wire)
		}
	}

	// The rich entry keeps its frontmatter values beside the others.
	rich := byURI["skill://rich-domain/SKILL.md"]
	if rich.Name != "Billing Expert" || rich.Description != "Handles billing domain questions." {
		t.Fatalf("rich entry = %+v, want frontmatter name and description", rich)
	}
}

// TestSkillsListRefusesMalformedFrontmatter pins S1's fail-closed rule: a
// granted document whose frontmatter is present but malformed makes the whole
// skills/list call an MCP error naming the skill and its cause — never a
// partially parsed entry.
func TestSkillsListRefusesMalformedFrontmatter(t *testing.T) {
	repo, caps := fmRepo(t)
	srv, err := NewMCPServer("test",
		fmStore(t, repo, caps, "skills/rich-domain/SKILL.md", "skills/broken-domain/SKILL.md"),
		repo, caps)
	if err != nil {
		t.Fatalf("NewMCPServer: %v", err)
	}
	cs := connectMCPServer(t, srv)

	res, err := mcp.CallCustomMethod[*SkillsListParams, *SkillsListResult](
		context.Background(), cs, "skills/list", &SkillsListParams{})
	if err == nil {
		t.Fatalf("malformed frontmatter must be refused, got result: %+v", res)
	}
	if res != nil {
		t.Fatalf("the refusal must withhold the whole list, got: %+v", res)
	}
	if !strings.Contains(err.Error(), "skill://broken-domain/SKILL.md") {
		t.Fatalf("error = %q, want it to name the skill", err.Error())
	}
	if !strings.Contains(strings.ToLower(err.Error()), "frontmatter") {
		t.Fatalf("error = %q, want it to name the cause (frontmatter)", err.Error())
	}
	if strings.Contains(err.Error(), brokenSkillContent) {
		t.Fatalf("error leaked the document content: %q", err.Error())
	}
}

// TestSkillResourceRegisteredForGrantedOnly pins S2: every granted skill
// registers exactly one MCP resource — uri `skill://<repo-relative path>`,
// path-derived name, byte size, mime type text/markdown — and ungranted skills
// register nothing. Registration happens at connect time, so the initialize
// result already declares the resources capability.
func TestSkillResourceRegisteredForGrantedOnly(t *testing.T) {
	repo, caps := fmRepo(t)
	srv, err := NewMCPServer("test",
		fmStore(t, repo, caps, "skills/rich-domain/SKILL.md", "skills/plain-domain/SKILL.md"),
		repo, caps)
	if err != nil {
		t.Fatalf("NewMCPServer: %v", err)
	}
	cs := connectMCPServer(t, srv)

	if cs.InitializeResult().Capabilities.Resources == nil {
		t.Fatalf("the initialize result must declare the resources capability when a resource is registered")
	}
	list, err := cs.ListResources(context.Background(), &mcp.ListResourcesParams{})
	if err != nil {
		t.Fatalf("ListResources: %v", err)
	}
	if len(list.Resources) != 2 {
		t.Fatalf("resources = %d, want 2 (the two granted skills only): %+v", len(list.Resources), list.Resources)
	}
	byURI := map[string]*mcp.Resource{}
	for _, r := range list.Resources {
		byURI[r.URI] = r
	}
	rich, ok := byURI["skill://rich-domain/SKILL.md"]
	if !ok {
		t.Fatalf("resource skill://rich-domain/SKILL.md not registered: %v", list.Resources)
	}
	if rich.Name != "rich-domain" {
		t.Fatalf("resource name = %q, want the path-derived name", rich.Name)
	}
	if rich.MIMEType != "text/markdown" {
		t.Fatalf("resource mimeType = %q, want text/markdown", rich.MIMEType)
	}
	if rich.Size != int64(len(richSkillContent)) {
		t.Fatalf("resource size = %d, want %d", rich.Size, len(richSkillContent))
	}
	plain, ok := byURI["skill://plain-domain/SKILL.md"]
	if !ok {
		t.Fatalf("resource skill://plain-domain/SKILL.md not registered: %v", list.Resources)
	}
	if plain.Size != int64(len(plainSkillContent)) {
		t.Fatalf("resource size = %d, want %d", plain.Size, len(plainSkillContent))
	}
	// Ungranted and expired skills register no resource.
	if _, ok := byURI["skill://nameless-domain/SKILL.md"]; ok {
		t.Fatalf("ungranted skill must register no resource: %v", list.Resources)
	}
	if len(byURI) != 2 {
		t.Fatalf("resources = %v, want exactly the two granted skills", list.Resources)
	}
}

// TestSkillRegistrationIsStatOnly pins S2's "registration never reads the
// content (stat only)" and S6's stat-only probe: with the document present but
// unreadable, the server still builds, still registers the resource with the
// stat-derived size, and resources/list still works — no content read happens
// at registration or at list time.
func TestSkillRegistrationIsStatOnly(t *testing.T) {
	repo, caps := fmRepo(t)
	doc := filepath.Join(repo, "rich-domain/SKILL.md")
	if err := os.Chmod(doc, 0o000); err != nil {
		t.Skipf("cannot make the document unreadable on this platform: %v", err)
	}
	t.Cleanup(func() { _ = os.Chmod(doc, 0o644) })

	srv, err := NewMCPServer("test", fmStore(t, repo, caps, "skills/rich-domain/SKILL.md"), repo, caps)
	if err != nil {
		t.Fatalf("NewMCPServer with an unreadable document must succeed (stat only): %v", err)
	}
	cs := connectMCPServer(t, srv)

	list, err := cs.ListResources(context.Background(), &mcp.ListResourcesParams{})
	if err != nil {
		t.Fatalf("ListResources with an unreadable document: %v", err)
	}
	if len(list.Resources) != 1 {
		t.Fatalf("resources = %d, want 1", len(list.Resources))
	}
	if list.Resources[0].Size != int64(len(richSkillContent)) {
		t.Fatalf("resource size = %d, want the stat-derived %d", list.Resources[0].Size, len(richSkillContent))
	}
}

// TestSkillResourceReadReturnsContent pins S2: resources/read returns the
// document content for a granted skill, with the same uri and a markdown mime
// type.
func TestSkillResourceReadReturnsContent(t *testing.T) {
	repo, caps := fmRepo(t)
	srv, err := NewMCPServer("test", fmStore(t, repo, caps, "skills/plain-domain/SKILL.md"), repo, caps)
	if err != nil {
		t.Fatalf("NewMCPServer: %v", err)
	}
	cs := connectMCPServer(t, srv)

	res, err := cs.ReadResource(context.Background(), &mcp.ReadResourceParams{URI: "skill://plain-domain/SKILL.md"})
	if err != nil {
		t.Fatalf("ReadResource: %v", err)
	}
	if len(res.Contents) != 1 {
		t.Fatalf("contents = %d, want 1: %+v", len(res.Contents), res.Contents)
	}
	c := res.Contents[0]
	if c.URI != "skill://plain-domain/SKILL.md" {
		t.Fatalf("content uri = %q, want skill://plain-domain/SKILL.md", c.URI)
	}
	if c.Text != plainSkillContent {
		t.Fatalf("content = %q, want %q", c.Text, plainSkillContent)
	}
	if c.MIMEType != "text/markdown" {
		t.Fatalf("content mimeType = %q, want text/markdown", c.MIMEType)
	}
}

// TestSkillResourceReadRefusesDrift pins S2: a drifted document makes
// resources/read an MCP error naming the skill and the cause, with the content
// withheld — the same verification skills/get applies.
func TestSkillResourceReadRefusesDrift(t *testing.T) {
	repo, caps := fmRepo(t)
	srv, err := NewMCPServer("test", fmStore(t, repo, caps, "skills/plain-domain/SKILL.md"), repo, caps)
	if err != nil {
		t.Fatalf("NewMCPServer: %v", err)
	}
	cs := connectMCPServer(t, srv)

	drifted := "a drifted skill document\n"
	if err := os.WriteFile(filepath.Join(repo, "plain-domain/SKILL.md"), []byte(drifted), 0o644); err != nil {
		t.Fatal(err)
	}

	res, err := cs.ReadResource(context.Background(), &mcp.ReadResourceParams{URI: "skill://plain-domain/SKILL.md"})
	if err == nil {
		t.Fatalf("drifted content must be refused, got result: %+v", res)
	}
	if res != nil && len(res.Contents) != 0 {
		t.Fatalf("drift must withhold the content, got: %+v", res)
	}
	if !strings.Contains(err.Error(), "drift") {
		t.Fatalf("error = %q, want it to name the cause (drift)", err.Error())
	}
	if !strings.Contains(err.Error(), "skill://plain-domain/SKILL.md") {
		t.Fatalf("error = %q, want it to name the skill", err.Error())
	}
	if strings.Contains(err.Error(), drifted) {
		t.Fatalf("error leaked the drifted content: %q", err.Error())
	}
}

// TestSkillResourceReadRefusesRevokedUnknown pins S2/S3: a grant revoked while
// the server runs makes the next resources/read an MCP error naming the skill;
// an ungranted or unknown uri is an MCP error too, and no refusal returns
// content.
func TestSkillResourceReadRefusesRevokedUnknown(t *testing.T) {
	repo, caps := fmRepo(t)
	st := fmStore(t, repo, caps, "skills/rich-domain/SKILL.md")
	srv, err := NewMCPServer("test", st, repo, caps)
	if err != nil {
		t.Fatalf("NewMCPServer: %v", err)
	}
	cs := connectMCPServer(t, srv)
	ctx := context.Background()

	// Revocation mid-session: the resource was registered while granted; the
	// read re-checks and refuses with the skill named.
	granted := fmCap(t, caps, "skills/rich-domain/SKILL.md")
	if !st.Revoke(granted.Fingerprint) {
		t.Fatal("fixture lost the active grant to revoke")
	}
	res, err := cs.ReadResource(ctx, &mcp.ReadResourceParams{URI: "skill://rich-domain/SKILL.md"})
	if err == nil {
		t.Fatalf("revoked grant must refuse the read, got result: %+v", res)
	}
	if res != nil && len(res.Contents) != 0 {
		t.Fatalf("a refused read must withhold the content, got: %+v", res)
	}
	if !strings.Contains(err.Error(), "skills/rich-domain/SKILL.md") {
		t.Fatalf("error = %q, want it to name the skill", err.Error())
	}
	if strings.Contains(err.Error(), richSkillContent) {
		t.Fatalf("error leaked the skill content: %q", err.Error())
	}

	// Ungranted skill: no resource was ever registered for it; the read is an
	// MCP error and no content comes back.
	nameless := "skill://nameless-domain/SKILL.md"
	res, err = cs.ReadResource(ctx, &mcp.ReadResourceParams{URI: nameless})
	if err == nil {
		t.Fatalf("ungranted skill uri must be refused, got result: %+v", res)
	}
	if res != nil && len(res.Contents) != 0 {
		t.Fatalf("a refused read must withhold the content, got: %+v", res)
	}

	// Unknown uri: also an MCP error, no content.
	res, err = cs.ReadResource(ctx, &mcp.ReadResourceParams{URI: "skill://nope/SKILL.md"})
	if err == nil {
		t.Fatalf("unknown uri must be refused, got result: %+v", res)
	}
	if res != nil && len(res.Contents) != 0 {
		t.Fatalf("a refused read must withhold the content, got: %+v", res)
	}
}
