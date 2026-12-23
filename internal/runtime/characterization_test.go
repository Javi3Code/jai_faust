package runtime

// Characterization tests for the pure runtime orchestration helpers (T4,
// faust-external-review-consolidation S5): the provisioning document
// assembly, the job dependency closure, the service selection and the signal
// parsing. They were written against the pre-extraction internal/cli code
// (green there) and pin the CURRENT behavior: they assert no new behavior —
// only what the code did before the move and still does.

import (
	"errors"
	"syscall"
	"testing"

	"github.com/Javi3Code/jai_faust/internal/manifest"
)

func TestCharacterizeAssembleProvisioningDocument(t *testing.T) {
	m := &manifest.Manifest{
		Tools: &manifest.Tools{Allowed: []manifest.ToolEntry{
			{Name: "zebra"}, {Name: "alpha"}, {Name: "middle"},
		}},
		Context: &manifest.Context{Docs: []string{"docs/a.md", "docs/b.md"}},
		Prompts: []manifest.Prompt{
			{ID: "always-one", When: "always", Triggers: []string{"x"}, Text: "always text"},
			{ID: "task-one", When: "task_match", Triggers: []string{"deploy"}, Match: "", Text: "task text"},
			{ID: "check-one", When: "check_failed", Triggers: []string{"deploy"}, Text: "check text"},
		},
	}
	ag := manifest.AgentDecl{
		Name: "worker", Why: "does the work", When: "on demand",
		Cmd: "echo hi", Cwd: ".", Env: map[string]string{"MODE": "test"},
	}

	// Without --task: only the always prompt is selected; tools sorted;
	// docs in declaration order; env carried as declared.
	doc := assembleProvisioningDocument(m, ag, "", false)
	if len(doc.Tools) != 3 || doc.Tools[0] != "alpha" || doc.Tools[1] != "middle" || doc.Tools[2] != "zebra" {
		t.Errorf("tools = %v, want sorted [alpha middle zebra]", doc.Tools)
	}
	if len(doc.Paths) != 2 || doc.Paths[0] != "docs/a.md" || doc.Paths[1] != "docs/b.md" {
		t.Errorf("paths = %v, want declaration order", doc.Paths)
	}
	if len(doc.Prompts) != 1 || doc.Prompts[0].ID != "always-one" {
		t.Errorf("prompts without --task = %+v, want only always-one", doc.Prompts)
	}
	if doc.Agent != "worker" || doc.Why != "does the work" || doc.When != "on demand" ||
		doc.Cmd != "echo hi" || doc.Cwd != "." || doc.Env["MODE"] != "test" {
		t.Errorf("agent declaration fields not carried verbatim: %+v", doc)
	}

	// With --task and a matching trigger: the task_match prompt joins.
	doc = assembleProvisioningDocument(m, ag, "ship the deploy pipeline", true)
	if len(doc.Prompts) != 2 || doc.Prompts[0].ID != "always-one" || doc.Prompts[1].ID != "task-one" {
		t.Errorf("prompts with matching --task = %+v, want always-one then task-one", doc.Prompts)
	}

	// With --task but no trigger match: the task_match prompt stays out.
	doc = assembleProvisioningDocument(m, ag, "unrelated task", true)
	if len(doc.Prompts) != 1 || doc.Prompts[0].ID != "always-one" {
		t.Errorf("prompts with non-matching --task = %+v, want only always-one", doc.Prompts)
	}

	// A nil agent env becomes an empty map (never null in the document).
	agNoEnv := ag
	agNoEnv.Env = nil
	doc = assembleProvisioningDocument(m, agNoEnv, "", false)
	if doc.Env == nil {
		t.Error("env = nil, want empty map")
	}
	if len(doc.Env) != 0 {
		t.Errorf("env = %v, want empty", doc.Env)
	}
}

func TestCharacterizeJobRunOrder(t *testing.T) {
	m := &manifest.Manifest{Jobs: []manifest.Job{
		{ID: "a", Cmd: "a", DependsOn: []string{"b"}},
		{ID: "b", Cmd: "b", DependsOn: []string{"c"}},
		{ID: "c", Cmd: "c"},
		{ID: "d", Cmd: "d"},
	}}

	order, ok := jobRunOrder(m, "a")
	if !ok {
		t.Fatal("jobRunOrder(a) = false, want true")
	}
	want := []string{"c", "b", "a"}
	if len(order) != len(want) {
		t.Fatalf("order = %v, want %v", orderIDs(order), want)
	}
	for i, id := range want {
		if order[i].ID != id {
			t.Fatalf("order = %v, want %v", orderIDs(order), want)
		}
	}

	// Diamond: dependencies explored in declaration order, requested job last.
	diamond := &manifest.Manifest{Jobs: []manifest.Job{
		{ID: "a", Cmd: "a", DependsOn: []string{"b", "c"}},
		{ID: "b", Cmd: "b", DependsOn: []string{"d"}},
		{ID: "c", Cmd: "c", DependsOn: []string{"d"}},
		{ID: "d", Cmd: "d"},
	}}
	order, ok = jobRunOrder(diamond, "a")
	if !ok {
		t.Fatal("jobRunOrder(diamond, a) = false, want true")
	}
	wantDiamond := []string{"d", "b", "c", "a"}
	if len(order) != len(wantDiamond) {
		t.Fatalf("diamond order = %v, want %v", orderIDs(order), wantDiamond)
	}
	for i, id := range wantDiamond {
		if order[i].ID != id {
			t.Fatalf("diamond order = %v, want %v", orderIDs(order), wantDiamond)
		}
	}

	// Unknown id: fail closed.
	if _, ok := jobRunOrder(m, "zzz"); ok {
		t.Error("jobRunOrder(zzz) = true, want false")
	}

	// Cycle: fail closed (impossible after the decoder, but the guard holds).
	cyclic := &manifest.Manifest{Jobs: []manifest.Job{
		{ID: "a", Cmd: "a", DependsOn: []string{"b"}},
		{ID: "b", Cmd: "b", DependsOn: []string{"a"}},
	}}
	if _, ok := jobRunOrder(cyclic, "a"); ok {
		t.Error("jobRunOrder(cyclic, a) = true, want false")
	}

	// Unknown dependency: fail closed.
	unknownDep := &manifest.Manifest{Jobs: []manifest.Job{
		{ID: "a", Cmd: "a", DependsOn: []string{"zzz"}},
	}}
	if _, ok := jobRunOrder(unknownDep, "a"); ok {
		t.Error("jobRunOrder(unknown dependency) = true, want false")
	}
}

func orderIDs(jobs []manifest.Job) []string {
	out := make([]string, len(jobs))
	for i, j := range jobs {
		out[i] = j.ID
	}
	return out
}

func TestCharacterizeSelectServices(t *testing.T) {
	m := &manifest.Manifest{Services: []manifest.Service{
		{Name: "web", Cmd: "web"},
		{Name: "api", Cmd: "api"},
	}}

	// Bare form (no names, not --all): every declared service.
	svcs, err := selectServices(m, nil, false)
	if err != nil || len(svcs) != 2 {
		t.Fatalf("selectServices(nil, false) = %v, %v, want all 2 services", svcs, err)
	}

	// --all is the explicit spelling of the same set.
	svcs, err = selectServices(m, nil, true)
	if err != nil || len(svcs) != 2 {
		t.Fatalf("selectServices(nil, true) = %v, %v, want all 2 services", svcs, err)
	}

	// Named selection: declaration order within the manifest, one per name.
	svcs, err = selectServices(m, []string{"api", "web"}, false)
	if err != nil || len(svcs) != 2 || svcs[0].Name != "api" || svcs[1].Name != "web" {
		t.Fatalf("selectServices([api web]) = %v, %v, want [api web]", svcs, err)
	}

	// Unknown name: notFoundError (exit 3), never a silent no-op.
	_, err = selectServices(m, []string{"zzz"}, false)
	var nf *NotFoundError
	if !errors.As(err, &nf) {
		t.Fatalf("selectServices([zzz]) error = %v, want *NotFoundError", err)
	}
}

func TestCharacterizeParseSignal(t *testing.T) {
	// Empty yields the SPEC §3.3 default.
	sig, err := parseSignal("")
	if err != nil || sig != syscall.SIGTERM {
		t.Errorf("parseSignal(\"\") = %v, %v, want SIGTERM", sig, err)
	}
	for _, s := range []string{"TERM", "SIGTERM", "term", "sigterm"} {
		sig, err := parseSignal(s)
		if err != nil || sig != syscall.SIGTERM {
			t.Errorf("parseSignal(%q) = %v, %v, want SIGTERM", s, sig, err)
		}
	}
	cases := map[string]syscall.Signal{
		"KILL": syscall.SIGKILL, "INT": syscall.SIGINT, "HUP": syscall.SIGHUP,
		"QUIT": syscall.SIGQUIT, "USR1": syscall.SIGUSR1, "USR2": syscall.SIGUSR2,
	}
	for name, want := range cases {
		for _, s := range []string{name, "SIG" + name} {
			sig, err := parseSignal(s)
			if err != nil || sig != want {
				t.Errorf("parseSignal(%q) = %v, %v, want %v", s, sig, err, want)
			}
		}
	}
	if _, err := parseSignal("FOO"); err == nil {
		t.Error("parseSignal(\"FOO\") = nil error, want refusal")
	}
}
