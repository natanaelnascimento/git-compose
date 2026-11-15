// Package composition implements the local composition use case, independently
// of configuration formats, process execution and user interfaces.
package composition

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"time"
)

type Definition struct {
	SchemaVersion int      `yaml:"schemaVersion" json:"schemaVersion"`
	ID            string   `yaml:"id" json:"id"`
	Repository    string   `yaml:"repository" json:"repository"`
	Base          string   `yaml:"base" json:"base"`
	Sources       []string `yaml:"sources" json:"sources"`
}

var identifier = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,99}$`)

func ValidID(s string) bool { return identifier.MatchString(s) }

// ValidBranch accepts short branch names, never revision expressions or options.
func ValidBranch(s string) bool {
	if s == "" || s == "HEAD" || s == "@" || strings.HasPrefix(s, "-") || strings.HasPrefix(s, "refs/") ||
		strings.Contains(s, "..") || strings.Contains(s, "@{") || strings.HasSuffix(s, ".") {
		return false
	}
	for _, c := range s {
		if c <= ' ' || c == 127 || strings.ContainsRune(`~^:?*[\`, c) {
			return false
		}
	}
	for _, part := range strings.Split(s, "/") {
		if part == "" || strings.HasPrefix(part, ".") || strings.HasSuffix(part, ".lock") {
			return false
		}
	}
	return true
}

func (d Definition) Validate() error {
	if d.SchemaVersion != 1 {
		return fmt.Errorf("schemaVersion da definição deve ser 1")
	}
	if !ValidID(d.ID) || !ValidID(d.Repository) {
		return fmt.Errorf("id e repository devem ter 1–100 caracteres: letras, números, ponto, hífen ou sublinhado; iniciar com letra ou número")
	}
	if !ValidBranch(d.Base) {
		return fmt.Errorf("base deve ser um nome curto de branch válido")
	}
	if d.Sources == nil {
		return fmt.Errorf("sources deve ser uma lista explícita; use [] para acompanhar somente a base")
	}
	seen := map[string]bool{d.Base: true}
	for i, source := range d.Sources {
		if !ValidBranch(source) || seen[source] {
			return fmt.Errorf("sources[%d] inválida, duplicada ou igual à base", i)
		}
		seen[source] = true
	}
	return nil
}

func (d Definition) Digest() string {
	b, _ := json.Marshal(d)
	h := sha256.Sum256(b)
	return "sha256:" + hex.EncodeToString(h[:])
}

type Input struct {
	Name     string `json:"name"`
	SHA      string `json:"sha"`
	Position int    `json:"position"` // Base is 0; sources start at 1.
}

type Snapshot struct {
	DefinitionDigest  string    `json:"definitionDigest"`
	DefinitionVersion string    `json:"definitionVersion,omitempty"`
	ObservedAt        time.Time `json:"observedAt"`
	ObjectFormat      string    `json:"objectFormat"`
	Inputs            []Input   `json:"inputs"`
}

type Failure struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (e *Failure) Error() string { return e.Message }

type Step struct {
	Input     Input    `json:"input"`
	Before    string   `json:"before"`
	After     string   `json:"after,omitempty"`
	State     string   `json:"state"`
	Conflicts []string `json:"conflicts,omitempty"`
}

type Report struct {
	SchemaVersion     int             `json:"schemaVersion"`
	RunID             string          `json:"runId"`
	Composition       string          `json:"composition"`
	Repository        string          `json:"repository"`
	StartedAt         time.Time       `json:"startedAt"`
	FinishedAt        time.Time       `json:"finishedAt"`
	State             string          `json:"state"`
	Snapshot          *Snapshot       `json:"snapshot,omitempty"`
	GitVersion        string          `json:"gitVersion,omitempty"`
	Strategy          string          `json:"strategy"`
	MergeOptions      []string        `json:"mergeOptions"`
	CommitIdentity    string          `json:"commitIdentity"`
	CommitDate        time.Time       `json:"commitDate"`
	Steps             []Step          `json:"steps"`
	LastValidCommit   string          `json:"lastValidCommit,omitempty"`
	ResultCommit      string          `json:"resultCommit,omitempty"`
	ResultTree        string          `json:"resultTree,omitempty"`
	Failure           *Failure        `json:"failure,omitempty"`
	Workspace         string          `json:"workspace"`
	WorkspaceRetained bool            `json:"workspaceRetained"`
	ReportPath        string          `json:"reportPath"`
	RevisionID        string          `json:"revisionId,omitempty"`
	ControlVersion    string          `json:"controlVersion,omitempty"`
	Preserved         bool            `json:"preserved,omitempty"`
	Reconciliation    *Reconciliation `json:"reconciliation,omitempty"`
}

type Capture struct {
	Inputs       []Input
	ObjectFormat string
	GitVersion   string
	ObservedAt   time.Time
}

type MergeResult struct {
	Commit    string
	Conflicts []string
}

// Git is the narrow port consumed by the local use case. Implementations must
// pin inputs, isolate their workspace and never write to the remote.
type Git interface {
	Capture(context.Context, string, []string) (Capture, error)
	Checkout(context.Context, string) error
	Merge(context.Context, string, time.Time) (MergeResult, error)
	Head(context.Context) (commit, tree string, err error)
}
