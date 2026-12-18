package mcpserver

// Package-level pins for the MCP consumption path and grant expiry (SPEC §4.4
// row 5, §5.1, §5.5): the gate distinguishes an expired grant from a missing
// one so the CLI can refuse it as grant_expired, and the list output carries
// the same `expired` status `grant --list` reports. Expiry is a static check
// against the clock at consumption time: no daemon, no reaper.

import (
	"errors"
	"strings"
	"testing"

	"github.com/Javi3Code/faust/internal/grant"
	"github.com/Javi3Code/faust/internal/suite"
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
	srv, err := NewMCPServer("test", st, ".", caps)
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
	srv, err = NewMCPServer("test", mcpStore(nil), ".", caps)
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
	srv, err = NewMCPServer("test", st, ".", []suite.Capability{mcpCap("mcp/demo", "sha256:active")})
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

	srv, err := NewMCPServer("test", st, ".", caps)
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

	out := NewListOutput("faust.yml", caps, st)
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

	srv, err := NewMCPServer("test", st, ".", []suite.Capability{cap})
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
