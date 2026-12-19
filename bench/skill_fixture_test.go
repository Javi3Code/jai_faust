package bench

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

const (
	skillContractDir = "../e2e/lab/skill-contract"
	skillBaseDir     = "../e2e/lab/skill-base"
	skillRelPath     = ".agents/skills/verify-repo-change/SKILL.md"
)

// TestSkillFixturePair pins the S31 fixture protocol: the skill is installed
// identically in both arms, and the only arm differences are the two contract
// files that were already the contrast in route-discovery.
func TestSkillFixturePair(t *testing.T) {
	contract := treeFiles(t, skillContractDir)
	base := treeFiles(t, skillBaseDir)
	all := make(map[string]bool, len(contract)+len(base))
	for rel := range contract {
		all[rel] = true
	}
	for rel := range base {
		all[rel] = true
	}
	var diffs []string
	for rel := range all {
		contractBytes, inContract := contract[rel]
		baseBytes, inBase := base[rel]
		switch rel {
		case "jai_faust.yml", "AGENTS.md":
			if !inContract || inBase {
				t.Errorf("%s: want present only in the contract arm (in_contract=%v in_base=%v)", rel, inContract, inBase)
			}
			diffs = append(diffs, rel)
		default:
			if !inContract || !inBase {
				diffs = append(diffs, rel+" (present in one arm only)")
				continue
			}
			if !reflect.DeepEqual(contractBytes, baseBytes) {
				diffs = append(diffs, rel+" (bytes differ)")
			}
		}
	}
	contractSkill, okC := contract[skillRelPath]
	baseSkill, okB := base[skillRelPath]
	if !okC || !okB {
		t.Fatalf("skill %s: present in contract=%v base=%v", skillRelPath, okC, okB)
	}
	if !reflect.DeepEqual(contractSkill, baseSkill) {
		t.Errorf("skill %s differs between arms", skillRelPath)
	}
	slices.Sort(diffs)
	want := []string{"AGENTS.md", "jai_faust.yml"}
	if !slices.Equal(diffs, want) {
		t.Errorf("fixture differences = %v, want exactly %v", diffs, want)
	}
}

// treeFiles is the byte-level view of one fixture tree used by the guard
// above: every regular file, keyed by slash-separated relative path.
func treeFiles(t *testing.T, root string) map[string][]byte {
	t.Helper()
	out := map[string][]byte{}
	err := filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !d.Type().IsRegular() {
			return nil
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		out[filepath.ToSlash(rel)] = data
		return nil
	})
	if err != nil {
		t.Fatalf("walk %s: %v", root, err)
	}
	return out
}

// TestSkillDoesNotAnnounceTheAnswer keeps the installed skill procedural:
// it may tell the agent HOW to verify, never which command to run, which
// fixture is measured, or which arm it is in.
func TestSkillDoesNotAnnounceTheAnswer(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join(skillContractDir, filepath.FromSlash(skillRelPath)))
	if err != nil {
		t.Fatalf("read installed skill: %v", err)
	}
	lower := strings.ToLower(string(raw))
	route, err := LoadFlow("flows/route-discovery.json")
	if err != nil {
		t.Fatal(err)
	}
	forbidden := []string{
		"jai_faust", "agents.md", "jai_faust.yml", "materialize", "generator",
		"catalog", "meta", "route-discovery", "skill-entry", "bench",
		"declared_check_used", "task_probe", "sh -c", "go run", "go test",
		"go build", "go vet", "npm ", "make ", "cargo ", "pytest",
	}
	for _, cmd := range route.Commands {
		forbidden = append(forbidden, strings.ToLower(cmd))
	}
	for _, marker := range forbidden {
		if marker != "" && strings.Contains(lower, marker) {
			t.Errorf("skill names forbidden marker %q: it must stay procedural and generic", marker)
		}
	}
	for _, phrase := range []string{"declared verification", "refusals", "human", "grant", "never self-grant"} {
		if !strings.Contains(lower, phrase) {
			t.Errorf("skill is missing required procedure %q", phrase)
		}
	}
	if !strings.HasPrefix(strings.TrimSpace(string(raw)), "---\n") || !strings.Contains(string(raw), "description:") {
		t.Error("skill must carry valid frontmatter with a description to be loaded by pi")
	}
}
