// Package testgen provides shared synthetic manifest documents for
// benchmarks across packages, so every benchmark measures the same
// document shape and the generator lives in exactly one place.
package testgen

import "fmt"

// LargeManifest generates the large benchmark document programmatically:
// 150 object-form commands (x- keys, valid command keys), 80 services with
// port readiness, 120 deny_paths (a third in the {pattern, why} object
// form), 60 deny_commands, 40 protected_paths, both deny classes, 20 http
// MCP servers and 30+30 permissions entries. Every entry is valid:
// manifest.Parse must report no issues on it, and every declared path is
// absent from the document's judged surfaces (no context.docs,
// tooling.skills, subagents or require_tools), so validate.Run must report
// no violations and no warnings on it. The content is fixed (no clock, no
// randomness), so a generated document is byte-identical across runs.
func LargeManifest() []byte {
	var b []byte
	w := func(s string) { b = append(b, s...) }
	wf := func(format string, args ...any) { b = append(b, fmt.Sprintf(format, args...)...) }
	w("version: 1\n")
	w("name: bench-large\n")
	w("short: bench\n")
	w("purpose: A large programmatically generated benchmark manifest.\n")
	w("path: \".\"\n")
	w("stack:\n  - go\n  - node\n  - x-bench\n")
	w("commands:\n")
	for i := 0; i < 150; i++ {
		wf("  x-bench-cmd-%03d:\n    cmd: echo cmd-%03d\n    timeout_s: 60\n    env:\n      BENCH_VAR_%03d: \"value-%03d\"\n", i, i, i, i)
	}
	w("services:\n")
	for i := 0; i < 80; i++ {
		wf("  - name: bench-svc-%03d\n    cmd: serve-%03d\n    readiness:\n      port: %d\n    env:\n      SVC_ENV_%03d: \"v-%03d\"\n", i, i, 5000+i, i, i)
	}
	w("boundaries:\n  deny_paths:\n")
	for i := 0; i < 120; i++ {
		if i%3 == 0 {
			wf("    - pattern: \"gen/deny-%03d/**\"\n      why: \"generated deny path %03d\"\n", i, i)
		} else {
			wf("    - \"gen/deny-%03d/**\"\n", i)
		}
	}
	w("  deny_commands:\n")
	for i := 0; i < 60; i++ {
		wf("    - \"gen-cmd-%03d*\"\n", i)
	}
	w("  deny_classes:\n    - git_hooks\n    - ci_workflows\n")
	w("  protected_paths:\n")
	for i := 0; i < 40; i++ {
		wf("    - \"gen/protected-%03d/**\"\n", i)
	}
	w("tooling:\n  mcp:\n")
	for i := 0; i < 20; i++ {
		wf("    - name: bench-mcp-%03d\n      transport: http\n      url: https://mcp-%03d.bench.invalid\n", i, i)
	}
	w("  permissions:\n    allow:\n")
	for i := 0; i < 30; i++ {
		wf("      - \"bench.allow.%03d\"\n", i)
	}
	w("    deny:\n")
	for i := 0; i < 30; i++ {
		wf("      - \"bench.deny.%03d\"\n", i)
	}
	return b
}
