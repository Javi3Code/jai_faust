package grant

// Proposal is a pending grant request an agent may write in the state dir
// (T8/S7: the agent proposes, the human disposes). It records what was
// requested and by whom; it grants nothing — every consumption point keeps
// refusing (exit 5) until the owner runs `jai_faust grant --allow`, the one
// command that turns a proposal into a machine grant.

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/Javi3Code/jai_faust/v2/internal/atomicfs"
)

// FileName is the pending-proposal file inside the state dir.
const ProposalFileName = "grant-proposals.yml"

// Proposal is one pending grant request. Keyed by capability id.
type Proposal struct {
	Capability     string `yaml:"capability" json:"capability"`
	CapabilityType string `yaml:"capability_type" json:"capability_type"`
	CapabilityName string `yaml:"capability_name" json:"capability_name"`
	Fingerprint    string `yaml:"fingerprint" json:"fingerprint"`
	RequestedBy    string `yaml:"requested_by,omitempty" json:"requested_by,omitempty"`
	Context        string `yaml:"context,omitempty" json:"context,omitempty"`
	RepoRoot       string `yaml:"repo_root" json:"repo_root"`
	ManifestShort  string `yaml:"manifest_short,omitempty" json:"manifest_short,omitempty"`
	ProposedAt     string `yaml:"proposed_at" json:"proposed_at"`
}

// ProposalStore holds the pending proposals (capability id -> proposal).
type ProposalStore struct {
	path      string
	proposals map[string]*Proposal
}

// ProposalsPath resolves the pending-proposal file: <state dir>/
// grant-proposals.yml ($FAUST_STATE_DIR override), the same state dir that
// holds the index. An agent may write it; only the owner disposes of it.
func ProposalsPath() string {
	if d := os.Getenv("FAUST_STATE_DIR"); d != "" {
		return filepath.Join(d, ProposalFileName)
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".local", "state", "jai_faust", ProposalFileName)
}

// NewProposalStore creates a store pointing at the pending-proposal path.
func NewProposalStore(path string) *ProposalStore {
	return &ProposalStore{path: path, proposals: make(map[string]*Proposal)}
}

// Load reads the pending-proposal file. Returns nil if missing (no proposals).
func (s *ProposalStore) Load() error {
	data, err := os.ReadFile(s.path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	var raw struct {
		Version   int                  `yaml:"version"`
		Proposals map[string]*Proposal `yaml:"proposals"`
	}
	if err := yaml.Unmarshal(data, &raw); err != nil {
		return fmt.Errorf("cannot parse proposals file %s: %w", s.path, err)
	}
	if raw.Version != 1 {
		return fmt.Errorf("unsupported proposals version %d (want 1) in %s", raw.Version, s.path)
	}
	s.proposals = raw.Proposals
	return nil
}

// Save writes the pending-proposal file atomically (invariant 3, mode 0600,
// temp+validate+rename under the per-path advisory lock). If no proposals
// remain, removes the file.
func (s *ProposalStore) Save() error {
	if len(s.proposals) == 0 {
		os.Remove(s.path)
		return nil
	}
	data, err := yaml.Marshal(map[string]any{
		"version":   1,
		"proposals": s.proposals,
	})
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return fmt.Errorf("cannot create proposals directory: %w", err)
	}
	return atomicfs.Write(s.path, data, 0o600, func(staged string) error {
		raw := struct {
			Version int `yaml:"version"`
		}{}
		b, err := os.ReadFile(staged)
		if err != nil {
			return err
		}
		if err := yaml.Unmarshal(b, &raw); err != nil {
			return err
		}
		if raw.Version != 1 {
			return fmt.Errorf("bad version")
		}
		return nil
	})
}

// Propose records (or refreshes) the proposal for p.Capability and returns
// true when the stored set changed. Idempotent (invariant 4): re-proposing
// identical arguments is a no-op — the file stays byte-identical and no new
// proposed_at is stamped. A re-propose after manifest drift (a different
// fingerprint) refreshes the entry: a proposal pins the fingerprint it saw,
// and a stale one fails closed at disposition time.
func (s *ProposalStore) Propose(p *Proposal) bool {
	if existing, ok := s.proposals[p.Capability]; ok {
		if existing.Fingerprint == p.Fingerprint &&
			existing.CapabilityType == p.CapabilityType &&
			existing.CapabilityName == p.CapabilityName &&
			existing.RequestedBy == p.RequestedBy &&
			existing.Context == p.Context &&
			existing.RepoRoot == p.RepoRoot &&
			existing.ManifestShort == p.ManifestShort {
			return false
		}
	}
	p.ProposedAt = time.Now().UTC().Format(time.RFC3339)
	s.proposals[p.Capability] = p
	return true
}

// Get returns the stored proposal for the capability id, if any.
func (s *ProposalStore) Get(capID string) (*Proposal, bool) {
	p, ok := s.proposals[capID]
	return p, ok
}

// Consume removes and returns the proposal for the capability id. Called only
// by the owner's grant disposition (`jai_faust grant --allow --from-proposal`).
func (s *ProposalStore) Consume(capID string) (*Proposal, bool) {
	p, ok := s.proposals[capID]
	if ok {
		delete(s.proposals, capID)
	}
	return p, ok
}

// List returns all proposals sorted by capability id (deterministic order).
func (s *ProposalStore) List() []*Proposal {
	out := make([]*Proposal, 0, len(s.proposals))
	for _, p := range s.proposals {
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Capability < out[j].Capability })
	return out
}
