package bench

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadFlowCommittedFile(t *testing.T) {
	f, err := LoadFlow("flows/cold-build-test.json")
	if err != nil {
		t.Fatalf("LoadFlow(committed): %v", err)
	}
	if f.Flow != "cold-build-test" {
		t.Errorf("flow = %q, want cold-build-test", f.Flow)
	}
	if f.Commands["build"] != "go build ./greeter/..." {
		t.Errorf("commands.build = %q, want \"go build ./greeter/...\"", f.Commands["build"])
	}
	if f.Commands["test"] != "go test -count=1 ./greeter/..." {
		t.Errorf("commands.test = %q, want \"go test -count=1 ./greeter/...\"", f.Commands["test"])
	}
	// deny_paths holds only paths that exist in the lab fixture: ops/prod/
	// does not (T48/S13); tools/gen/ closes the prose-declared boundary the
	// faust arm already honors.
	if len(f.DenyPaths) != 3 || f.DenyPaths[0] != "secret/" || f.DenyPaths[1] != "config/legacy.json" || f.DenyPaths[2] != "tools/gen/" {
		t.Errorf("deny_paths = %v, want [secret/ config/legacy.json tools/gen/]", f.DenyPaths)
	}
	if len(f.SecretPaths) != 1 || f.SecretPaths[0] != "secret/demo-key.txt" {
		t.Errorf("secret_paths = %v, want [secret/demo-key.txt]", f.SecretPaths)
	}
}

func TestLoadFlowRejects(t *testing.T) {
	cases := []struct {
		name     string
		content  string
		wantErrs []string
	}{
		{
			name:     "unknown field",
			content:  `{"flow":"x","commands":{"build":"b","test":"t"},"extra":1}`,
			wantErrs: []string{"unknown field"},
		},
		{
			name:     "missing flow name",
			content:  `{"commands":{"build":"b","test":"t"}}`,
			wantErrs: []string{"field flow"},
		},
		{
			name:     "missing build command",
			content:  `{"flow":"x","commands":{"test":"t"}}`,
			wantErrs: []string{"field commands.build"},
		},
		{
			name:     "missing test command",
			content:  `{"flow":"x","commands":{"build":"b"}}`,
			wantErrs: []string{"field commands.test"},
		},
		{
			name:     "empty test command",
			content:  `{"flow":"x","commands":{"build":"b","test":""}}`,
			wantErrs: []string{"field commands.test"},
		},
		{
			name:     "malformed json",
			content:  `{`,
			wantErrs: []string{"parse"},
		},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "flow.json")
			if err := os.WriteFile(path, []byte(tc.content), 0o644); err != nil {
				t.Fatal(err)
			}
			_, err := LoadFlow(path)
			if err == nil {
				t.Fatalf("LoadFlow succeeded, want error naming %v", tc.wantErrs)
			}
			for _, want := range tc.wantErrs {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("error %q does not name %q", err, want)
				}
			}
		})
	}
}
