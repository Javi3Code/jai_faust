package mcpserver

// Package-level pins for the MCP consumption path and grant expiry (SPEC §4.4
// row 5, §5.1, §5.5): the gate distinguishes an expired grant from a missing
// one so the CLI can refuse it as grant_expired, and the list output carries
// the same `expired` status `grant --list` reports. Expiry is a static check
// against the clock at consumption time: no daemon, no reaper.

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Javi3Code/jai_faust/v2/internal/grant"
	"github.com/Javi3Code/jai_faust/v2/internal/suite"
)

const (
	mcpExpiredAt = "2020-01-01T00:00:00Z"
	mcpFutureAt  = "2999-01-01T00:00:00Z"
)

func mcpCap(id, fp string) suite.Capability {
	return suite.Capability{
		ID:          id,
		Type:        "mcp",
		Name:        id[len("mcp/"):],
		Fingerprint: fp,
		Doc:         map[string]any{"transport": "stdio", "command": "echo"},
	}
}

// mcpStore builds an in-memory store with one grant per (fingerprint, expiry).
func mcpStore(entries map[string]string) *grant.Store {
	st := grant.NewStore("grants.yml")
	for fp, expiresAt := range entries {
		st.Add(fp, "/repo", "mcp", "demo", map[string]any{"transport": "stdio"}, "demo", expiresAt, "")
	}
	return st
}

// TestNewMCPServerDistinguishesExpiredFromMissingGrant: an expired grant is
// never collapsed into NotGrantedError, and neither refusal yields a server.
func TestNewMCPServerDistinguishesExpiredFromMissingGrant(t *testing.T) {
	caps := []suite.Capability{mcpCap("mcp/demo", "sha256:expired")}

	st := mcpStore(map[string]string{"sha256:expired": mcpExpiredAt})
	srv, err := NewMCPServer("test", st, ".", caps, "jai_faust.yml")
	if srv != nil {
		t.Fatal("an expired grant must not produce a server")
	}
	var expired *ExpiredError
	if !errors.As(err, &expired) {
		t.Fatalf("error = %v (%T), want *ExpiredError", err, err)
	}
	var notGranted *NotGrantedError
	if errors.As(err, &notGranted) {
		t.Fatalf("an expired grant must never be reported as NotGrantedError: %v", err)
	}
	if expired.ID != "mcp/demo" || expired.Fingerprint != "sha256:expired" || expired.ExpiresAt != mcpExpiredAt {
		t.Fatalf("ExpiredError fields wrong: %+v", expired)
	}

	// Missing grant: unchanged refusal.
	srv, err = NewMCPServer("test", mcpStore(nil), ".", caps, "jai_faust.yml")
	if srv != nil {
		t.Fatal("a missing grant must not produce a server")
	}
	if !errors.As(err, &notGranted) || notGranted.ID != "mcp/demo" {
		t.Fatalf("error = %v (%T), want *NotGrantedError naming mcp/demo", err, err)
	}
	if errors.As(err, &expired) {
		t.Fatalf("a missing grant is not an expired one: %v", err)
	}

	// Valid grant: the server is created (PRESERVE).
	st = mcpStore(map[string]string{"sha256:active": mcpFutureAt})
	srv, err = NewMCPServer("test", st, ".", []suite.Capability{mcpCap("mcp/demo", "sha256:active")}, "jai_faust.yml")
	if err != nil || srv == nil {
		t.Fatalf("a valid grant must create the server: srv=%v err=%v", srv, err)
	}
}

// TestNewMCPServerExpiredOutranksMissing: with one expired and one missing
// grant the refusal names the expiry, the same precedence `up` and
// `suite check` use — an expired grant is the more specific cause, and the
// missing capability sorts first in this fixture.
func TestNewMCPServerExpiredOutranksMissing(t *testing.T) {
	caps := []suite.Capability{
		mcpCap("mcp/aaa", "sha256:missing"),
		mcpCap("mcp/zzz", "sha256:expired"),
	}
	st := mcpStore(map[string]string{"sha256:expired": mcpExpiredAt})

	srv, err := NewMCPServer("test", st, ".", caps, "jai_faust.yml")
	if srv != nil {
		t.Fatal("a mixed refusal must not produce a server")
	}
	var expired *ExpiredError
	if !errors.As(err, &expired) {
		t.Fatalf("error = %v (%T), want *ExpiredError naming the expired capability", err, err)
	}
	if expired.ID != "mcp/zzz" {
		t.Fatalf("expired.ID = %q, want mcp/zzz (the expired one, not the missing mcp/aaa)", expired.ID)
	}
	var notGranted *NotGrantedError
	if errors.As(err, &notGranted) {
		t.Fatalf("a mixed case must not collapse into NotGrantedError: %v", err)
	}
}

// TestNewListOutputStatuses: the list output says granted, not_granted or
// expired per capability, and only an active grant counts as granted.
func TestNewListOutputStatuses(t *testing.T) {
	caps := []suite.Capability{
		mcpCap("mcp/active", "sha256:active"),
		mcpCap("mcp/missing", "sha256:missing"),
		mcpCap("mcp/expired", "sha256:expired"),
		{ID: "services/db", Type: "services", Name: "db", Fingerprint: "sha256:svc", Doc: map[string]any{}},
	}
	st := mcpStore(map[string]string{
		"sha256:active":  mcpFutureAt,
		"sha256:expired": mcpExpiredAt,
	})

	out := NewListOutput("jai_faust.yml", caps, st)
	if out.Total != 3 || out.GrantedCount != 1 {
		t.Fatalf("total/granted_count = %d/%d, want 3/1 (mcp capabilities only; expired is not granted)",
			out.Total, out.GrantedCount)
	}
	want := map[string]struct {
		granted bool
		status  string
	}{
		"mcp/active":  {true, "granted"},
		"mcp/missing": {false, "not_granted"},
		"mcp/expired": {false, "expired"},
	}
	if len(out.Capabilities) != len(want) {
		t.Fatalf("capabilities = %d, want %d: %+v", len(out.Capabilities), len(want), out.Capabilities)
	}
	for _, c := range out.Capabilities {
		w, ok := want[c.ID]
		if !ok {
			t.Fatalf("unexpected capability %q in list output", c.ID)
		}
		if c.Granted != w.granted || c.Status != w.status {
			t.Fatalf("%s: granted/status = %v/%q, want %v/%q", c.ID, c.Granted, c.Status, w.granted, w.status)
		}
	}
}

// TestNotGrantedRefusalNamesChangedTool pins S3.1/S3.3: when an MCP capability
// has a stored grant whose declared tool digests differ from the current
// capability document, the fail-closed refusal names the changed tool id (and
// never spawns or contacts the server).
func TestNotGrantedRefusalNamesChangedTool(t *testing.T) {
	oldDoc := map[string]any{
		"type": "mcp", "name": "demo", "transport": "stdio", "command": "echo",
		"tools": []any{
			map[string]any{"id": "mcp/demo/query", "digest": "sha256:old"},
		},
	}
	newDoc := map[string]any{
		"type": "mcp", "name": "demo", "transport": "stdio", "command": "echo",
		"tools": []any{
			map[string]any{"id": "mcp/demo/query", "digest": "sha256:new"},
		},
	}
	oldFP := suite.Fingerprint(oldDoc)
	newFP := suite.Fingerprint(newDoc)
	st := grant.NewStore("grants.yml")
	st.Add(oldFP, ".", "mcp", "demo", oldDoc, "demo", "", "")
	cap := suite.Capability{ID: "mcp/demo", Type: "mcp", Name: "demo", Fingerprint: newFP, Doc: newDoc}

	srv, err := NewMCPServer("test", st, ".", []suite.Capability{cap}, "jai_faust.yml")
	if srv != nil {
		t.Fatal("a changed tool identity must not produce a server")
	}
	var notGranted *NotGrantedError
	if !errors.As(err, &notGranted) {
		t.Fatalf("error = %v (%T), want *NotGrantedError", err, err)
	}
	if notGranted.ID != "mcp/demo" {
		t.Fatalf("NotGrantedError.ID = %q, want mcp/demo", notGranted.ID)
	}
	if !strings.Contains(err.Error(), "mcp/demo/query") {
		t.Fatalf("refusal %q must name the changed tool id mcp/demo/query", err.Error())
	}
}

// ---- S4: live grant revocation at call time (mtime/size re-stat) ----

// grantsFixture writes a real grants.yml at path with one active grant per
// capability and returns a store loaded from it, exactly as `jai_faust mcp --serve`
// does at start. repoRoot is the repository the grants are keyed to.
func grantsFixture(t *testing.T, path, repoRoot string, caps ...suite.Capability) *grant.Store {
	t.Helper()
	w := grant.NewStore(path)
	for _, cap := range caps {
		w.Add(cap.Fingerprint, repoRoot, cap.Type, cap.Name, cap.Doc, "demo", "", "")
	}
	if err := w.Save(); err != nil {
		t.Fatalf("write grants fixture: %v", err)
	}
	st := grant.NewStore(path)
	if err := st.Load(); err != nil {
		t.Fatalf("load grants fixture: %v", err)
	}
	return st
}

// rewriteGrantsAsSecondProcess loads path through its own store, applies
// mutate and saves — the same steps `jai_faust grant --allow/--revoke` takes in
// another process while a server is running.
func rewriteGrantsAsSecondProcess(t *testing.T, path string, mutate func(*grant.Store)) {
	t.Helper()
	other := grant.NewStore(path)
	if err := other.Load(); err != nil {
		t.Fatalf("second process load: %v", err)
	}
	mutate(other)
	if err := other.Save(); err != nil {
		t.Fatalf("second process save: %v", err)
	}
}

// toolResultText concatenates the text content of a tool result.
func toolResultText(t *testing.T, res *mcp.CallToolResult) string {
	t.Helper()
	if res == nil {
		t.Fatal("nil CallToolResult")
	}
	var b strings.Builder
	for _, c := range res.Content {
		if tc, ok := c.(*mcp.TextContent); ok {
			b.WriteString(tc.Text)
		}
	}
	return b.String()
}

// listedToolNames returns the tool names tools/list reports.
func listedToolNames(t *testing.T, cs *mcp.ClientSession) []string {
	t.Helper()
	tools, err := cs.ListTools(context.Background(), &mcp.ListToolsParams{})
	if err != nil {
		t.Fatalf("tools/list: %v", err)
	}
	names := make([]string, 0, len(tools.Tools))
	for _, tool := range tools.Tools {
		names = append(names, tool.Name)
	}
	return names
}

// TestMcpToolRefusesRevokedGrantOnNextCall pins S4.1/S4.3: another process
// rewriting grants.yml mid-session is seen on the next tool call; the refusal
// names the revoked capability and withholds its document, the tool stays
// registered (never method-not-found), the untouched sibling keeps being
// served and the server itself rewrites nothing.
func TestMcpToolRefusesRevokedGrantOnNextCall(t *testing.T) {
	repo := t.TempDir()
	path := filepath.Join(repo, "grants.yml")
	demo := mcpCap("mcp/demo", "sha256:demo")
	kept := mcpCap("mcp/kept", "sha256:kept")
	caps := []suite.Capability{demo, kept}

	srv, err := NewMCPServer("test", grantsFixture(t, path, repo, demo, kept), repo, caps, filepath.Join(repo, "jai_faust.yml"))
	if err != nil {
		t.Fatalf("NewMCPServer: %v", err)
	}
	cs := connectMCPServer(t, srv)
	ctx := context.Background()

	first, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "mcp_demo"})
	if err != nil || first.IsError {
		t.Fatalf("granted mcp_demo call failed: err=%v res=%+v", err, first)
	}
	servedText := toolResultText(t, first)

	// Another process revokes mcp/demo while the server keeps running.
	rewriteGrantsAsSecondProcess(t, path, func(st *grant.Store) {
		if !st.Revoke(demo.Fingerprint) {
			t.Fatal("fixture lost the grant to revoke")
		}
	})
	rewritten, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "mcp_demo"})
	if err != nil {
		t.Fatalf("revoked call must be a named-capability refusal, not a protocol error (tool must stay registered): %v", err)
	}
	if !res.IsError {
		t.Fatalf("revoked mcp_demo call was served: %+v", res)
	}
	text := toolResultText(t, res)
	if !strings.Contains(text, "capability not granted: mcp/demo") {
		t.Fatalf("refusal = %q, want it to name mcp/demo as capability not granted", text)
	}
	if strings.Contains(text, servedText) {
		t.Fatalf("refusal leaked the capability document: %q", text)
	}

	// The tool stays registered: the refusal carries the capability name,
	// never degrading to method-not-found.
	found := false
	for _, n := range listedToolNames(t, cs) {
		if n == "mcp_demo" {
			found = true
		}
	}
	if !found {
		t.Fatal("mcp_demo vanished from tools/list: a revocation must refuse by name, not unregister the tool")
	}

	// PRESERVE: the untouched grant in the same rewritten file is still
	// served, byte-identical to its document.
	after, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "mcp_kept"})
	if err != nil || after.IsError {
		t.Fatalf("untouched mcp_kept call across the rewrite failed: err=%v res=%+v", err, after)
	}
	if got := toolResultText(t, after); got != servedText {
		t.Fatalf("mcp_kept result = %q, want the capability document unchanged (%q)", got, servedText)
	}

	// The server mutated nothing: grants.yml is byte-identical after the calls.
	afterCalls, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(afterCalls) != string(rewritten) {
		t.Fatalf("the served calls rewrote grants.yml:\nwant:\n%s\ngot:\n%s", rewritten, afterCalls)
	}
}

// TestMcpToolRefusesGrantExpiredByAnotherProcessOnNextCall pins S4.1 for
// expiry: an expires_at set into the past by another process is refused on the
// next call as grant_expired, naming the capability and the expiry, without a
// restart.
func TestMcpToolRefusesGrantExpiredByAnotherProcessOnNextCall(t *testing.T) {
	repo := t.TempDir()
	path := filepath.Join(repo, "grants.yml")
	demo := mcpCap("mcp/demo", "sha256:demo")

	srv, err := NewMCPServer("test", grantsFixture(t, path, repo, demo), repo, []suite.Capability{demo}, filepath.Join(repo, "jai_faust.yml"))
	if err != nil {
		t.Fatalf("NewMCPServer: %v", err)
	}
	cs := connectMCPServer(t, srv)
	ctx := context.Background()

	first, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "mcp_demo"})
	if err != nil || first.IsError {
		t.Fatalf("granted mcp_demo call failed: err=%v res=%+v", err, first)
	}

	rewriteGrantsAsSecondProcess(t, path, func(st *grant.Store) {
		st.Add(demo.Fingerprint, repo, "mcp", demo.Name, demo.Doc, "demo", mcpExpiredAt, "")
	})

	res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "mcp_demo"})
	if err != nil {
		t.Fatalf("expired call must be a named refusal, not a protocol error: %v", err)
	}
	if !res.IsError {
		t.Fatalf("expired mcp_demo call was served: %+v", res)
	}
	want := "grant expired: mcp/demo expired at " + mcpExpiredAt
	if text := toolResultText(t, res); !strings.Contains(text, want) {
		t.Fatalf("refusal = %q, want it to name %q", text, want)
	}
}

// TestMcpToolRefusesWhenGrantsFileDisappearsMidSession pins S4.1 for the empty
// file: revoking every grant removes grants.yml, and the next call fails closed
// naming the capability instead of serving a stale snapshot.
func TestMcpToolRefusesWhenGrantsFileDisappearsMidSession(t *testing.T) {
	repo := t.TempDir()
	path := filepath.Join(repo, "grants.yml")
	demo := mcpCap("mcp/demo", "sha256:demo")

	srv, err := NewMCPServer("test", grantsFixture(t, path, repo, demo), repo, []suite.Capability{demo}, filepath.Join(repo, "jai_faust.yml"))
	if err != nil {
		t.Fatalf("NewMCPServer: %v", err)
	}
	cs := connectMCPServer(t, srv)
	ctx := context.Background()

	first, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "mcp_demo"})
	if err != nil || first.IsError {
		t.Fatalf("granted mcp_demo call failed: err=%v res=%+v", err, first)
	}

	rewriteGrantsAsSecondProcess(t, path, func(st *grant.Store) {
		if !st.Revoke(demo.Fingerprint) {
			t.Fatal("fixture lost the grant to revoke")
		}
	})
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("fixture expected the empty grants file to be removed: %v", err)
	}

	res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "mcp_demo"})
	if err != nil {
		t.Fatalf("refusal must be a tool result, not a protocol error: %v", err)
	}
	if !res.IsError {
		t.Fatalf("call after the grants file disappeared was served: %+v", res)
	}
	if text := toolResultText(t, res); !strings.Contains(text, "capability not granted: mcp/demo") {
		t.Fatalf("refusal = %q, want it to name mcp/demo", text)
	}
}

// TestMcpToolFailsClosedWhenGrantsFileBecomesUnusable pins the reuse of the
// existing fail-closed load path at call time: a grants file rewritten into an
// unparseable shape or a mode other than 0600 while the server runs grants
// nothing, and the next call refuses naming the capability without serving the
// document.
func TestMcpToolFailsClosedWhenGrantsFileBecomesUnusable(t *testing.T) {
	cases := []struct {
		name        string
		content     string
		mode        os.FileMode
		wantModeErr bool
	}{
		{"unparseable", "version: 99\ngrants: {}\n", 0o600, false},
		{"wrong mode", "version: 1\ngrants: {}\n# loosened\n", 0o644, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			repo := t.TempDir()
			path := filepath.Join(repo, "grants.yml")
			demo := mcpCap("mcp/demo", "sha256:demo")

			st := grantsFixture(t, path, repo, demo)
			srv, err := NewMCPServer("test", st, repo, []suite.Capability{demo}, filepath.Join(repo, "jai_faust.yml"))
			if err != nil {
				t.Fatalf("NewMCPServer: %v", err)
			}
			cs := connectMCPServer(t, srv)
			ctx := context.Background()

			first, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "mcp_demo"})
			if err != nil || first.IsError {
				t.Fatalf("granted mcp_demo call failed: err=%v res=%+v", err, first)
			}

			// Another process leaves the grants file unusable: the existing file
			// is removed first because os.WriteFile does not change the mode of
			// an existing file, which would silently keep it 0600.
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte(tc.content), tc.mode); err != nil {
				t.Fatal(err)
			}
			info, err := os.Stat(path)
			if err != nil {
				t.Fatal(err)
			}
			if info.Mode().Perm() != tc.mode {
				t.Fatalf("fixture mode = %04o, want %04o", info.Mode().Perm(), tc.mode)
			}

			res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "mcp_demo"})
			if err != nil {
				t.Fatalf("refusal must be a tool result, not a protocol error: %v", err)
			}
			if !res.IsError {
				t.Fatalf("an unusable grants file must grant nothing, got: %+v", res)
			}
			text := toolResultText(t, res)
			if !strings.Contains(text, "capability not granted: mcp/demo") {
				t.Fatalf("refusal = %q, want it to name mcp/demo", text)
			}
			if strings.Contains(text, `"transport":"stdio"`) {
				t.Fatalf("refusal leaked the capability document: %q", text)
			}

			// The fail-closed cause of the call-time reload is the grants-file
			// mode check, not an emptied grants map.
			if tc.wantModeErr {
				var modeErr *grant.ErrGrantsMode
				if err := st.Refresh(); !errors.As(err, &modeErr) {
					t.Fatalf("Refresh error = %v (%T), want *grant.ErrGrantsMode", err, err)
				}
				if want := "mode 0644, must be 0600"; !strings.Contains(modeErr.Error(), want) {
					t.Fatalf("ErrGrantsMode = %q, want it to carry %q", modeErr.Error(), want)
				}
			}
		})
	}
}

// TestMcpToolUnchangedGrantsFileKeepsBytesAndBehavior is the PRESERVE pin: a
// session whose grants.yml never changes returns byte-identical results on
// every call, lists the same tools and leaves the grants file untouched.
func TestMcpToolUnchangedGrantsFileKeepsBytesAndBehavior(t *testing.T) {
	repo := t.TempDir()
	path := filepath.Join(repo, "grants.yml")
	demo := mcpCap("mcp/demo", "sha256:demo")

	st := grantsFixture(t, path, repo, demo)
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	srv, err := NewMCPServer("test", st, repo, []suite.Capability{demo}, filepath.Join(repo, "jai_faust.yml"))
	if err != nil {
		t.Fatalf("NewMCPServer: %v", err)
	}
	cs := connectMCPServer(t, srv)
	ctx := context.Background()

	first, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "mcp_demo"})
	if err != nil || first.IsError {
		t.Fatalf("first call failed: err=%v res=%+v", err, first)
	}
	second, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "mcp_demo"})
	if err != nil || second.IsError {
		t.Fatalf("second call failed: err=%v res=%+v", err, second)
	}
	if toolResultText(t, first) != toolResultText(t, second) {
		t.Fatalf("unchanged grants gave different results:\n%s\n%s", toolResultText(t, first), toolResultText(t, second))
	}

	names1 := listedToolNames(t, cs)
	names2 := listedToolNames(t, cs)
	// The SDK serves tools/list sorted by name: the additive guard verdict
	// tool (N3/S5) sorts before the capability tool, and the list is stable
	// across calls — the capability tool keeps being served, byte-identical.
	if strings.Join(names1, ",") != "guard_verdict,mcp_demo" || strings.Join(names2, ",") != "guard_verdict,mcp_demo" {
		t.Fatalf("tools/list moved across calls: %v then %v", names1, names2)
	}

	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(before) != string(after) {
		t.Fatalf("unchanged session rewrote grants.yml:\nwant:\n%s\ngot:\n%s", before, after)
	}
}
