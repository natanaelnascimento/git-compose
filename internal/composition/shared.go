package composition

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"regexp"
	"strings"
)

const ControlRef = "refs/heads/git-compose/control"
const RevisionPrefix = "refs/tags/git-compose/revisions/"

var objectID = regexp.MustCompile(`^(?:[0-9a-f]{40}|[0-9a-f]{64})$`)

func ValidObjectID(s string) bool { return objectID.MatchString(s) }

func ValidMode(s string) bool { return s == "manual" || s == "automatic" }

func ValidMissingSourcePolicy(s string) bool {
	return s == "" || s == "block" || s == "remove-integrated"
}

type SharedDefinition struct {
	Version             string     `json:"version"`
	Definition          Definition `json:"definition"`
	Target              string     `json:"target"`
	Mode                string     `json:"mode"`
	MissingSourcePolicy string     `json:"missingSourcePolicy,omitempty"`
}

type Revision struct {
	ID                string           `json:"id"`
	Composition       string           `json:"composition"`
	DefinitionVersion string           `json:"definitionVersion"`
	Definition        SharedDefinition `json:"definition"`
	ParentRevision    string           `json:"parentRevision,omitempty"`
	Report            Report           `json:"report"`
	MetadataCommit    string           `json:"metadataCommit,omitempty"`
}

type Publication struct {
	Composition string `json:"composition"`
	Revision    string `json:"revision"`
	Commit      string `json:"commit"`
	Operation   string `json:"operation"`
}

// Control is the canonical state in one repository, never a local database.
// Version is its enclosing commit and is excluded from its own JSON payload.
type Control struct {
	Version       string                      `json:"-"`
	SchemaVersion int                         `json:"schemaVersion"`
	RepositoryID  string                      `json:"repositoryId"`
	Definitions   map[string]SharedDefinition `json:"definitions"`
	Revisions     map[string]Revision         `json:"revisions"`
	Targets       map[string]Publication      `json:"targets"`
}

type TargetUpdate struct{ Branch, Expected, Commit string }

// Coordination is consumed only by shared use cases; the local Git port never
// gains a push operation. Commit must atomically CAS control and every extra ref.
type Coordination interface {
	ReadControl(context.Context, string) (Control, error)
	CommitControl(context.Context, string, Control, *Revision, *TargetUpdate) (Control, error)
	RestoreRevision(context.Context, string, Revision) error
}

func sharedFailure(code, message string) error { return &Failure{Code: code, Message: message} }

func writableBranch(s string) bool {
	return ValidBranch(s) && s != "git-compose" && !strings.HasPrefix(s, "git-compose/")
}

func (c Control) Validate() error {
	bad := func() error {
		return sharedFailure("invalid_control", "estado de coordenação inválido ou incompatível")
	}
	if c.SchemaVersion != 1 || !ValidID(c.RepositoryID) || c.Definitions == nil || c.Revisions == nil || c.Targets == nil {
		return bad()
	}
	inputs, targets := map[string]bool{}, map[string]bool{}
	for id, record := range c.Definitions {
		d := record.Definition
		if d.Validate() != nil || id != d.ID || d.Repository != c.RepositoryID || !ValidID(record.Version) || !ValidMode(record.Mode) || !ValidMissingSourcePolicy(record.MissingSourcePolicy) || !writableBranch(record.Target) || targets[record.Target] {
			return bad()
		}
		targets[record.Target] = true
		for _, b := range append([]string{d.Base}, d.Sources...) {
			if !writableBranch(b) {
				return bad()
			}
			inputs[b] = true
		}
	}
	for target := range targets {
		if inputs[target] {
			return bad()
		}
	}
	for id, r := range c.Revisions {
		if id != r.ID || !ValidID(id) || !ValidObjectID(r.MetadataCommit) || !ValidID(r.DefinitionVersion) || r.Report.Composition != r.Composition || r.Report.Repository != c.RepositoryID || r.Report.RunID != id {
			return bad()
		}
		if _, ok := c.Definitions[r.Composition]; !ok || !validCheckpoint(r.Report) {
			return bad()
		}
		if r.Report.Snapshot.DefinitionVersion != r.DefinitionVersion {
			return bad()
		}
		if r.Report.Workspace != "" || r.Report.ReportPath != "" || r.Report.ControlVersion != "" || r.Report.Reconciliation != nil || r.Report.WorkspaceRetained || !r.Report.Preserved || r.Report.RevisionID != id {
			return bad()
		}
		if r.Definition.Version != r.DefinitionVersion || r.Definition.Definition.Validate() != nil || r.Definition.Definition.ID != r.Composition || r.Definition.Definition.Repository != c.RepositoryID || r.Report.Snapshot.DefinitionDigest != r.Definition.Definition.Digest() || !ValidMode(r.Definition.Mode) || !ValidMissingSourcePolicy(r.Definition.MissingSourcePolicy) || !writableBranch(r.Definition.Target) {
			return bad()
		}
		branches := append([]string{r.Definition.Definition.Base}, r.Definition.Definition.Sources...)
		if len(branches) != len(r.Report.Snapshot.Inputs) {
			return bad()
		}
		for i, branch := range branches {
			if branch != r.Report.Snapshot.Inputs[i].Name {
				return bad()
			}
		}
		if r.ParentRevision != "" {
			if parent, ok := c.Revisions[r.ParentRevision]; !ok || parent.Report.State != "awaiting_resolution" || parent.Composition != r.Composition || parent.DefinitionVersion != r.DefinitionVersion {
				return bad()
			}
		}
	}
	for target, p := range c.Targets {
		d, ok := c.Definitions[p.Composition]
		r, exists := c.Revisions[p.Revision]
		if !ok || !exists || d.Target != target || r.Composition != p.Composition || r.Report.State != "ready" || r.Report.ResultCommit != p.Commit || !ValidID(p.Operation) {
			return bad()
		}
	}
	return nil
}

func validCheckpoint(r Report) bool {
	if r.SchemaVersion != 1 || r.Snapshot == nil || len(r.Snapshot.Inputs) < 1 || r.Failure != nil || !ValidObjectID(r.LastValidCommit) {
		return false
	}
	if r.State != "ready" && r.State != "awaiting_resolution" {
		return false
	}
	if r.Snapshot.ObjectFormat != "sha1" && r.Snapshot.ObjectFormat != "sha256" {
		return false
	}
	for i, input := range r.Snapshot.Inputs {
		if input.Position != i || !ValidBranch(input.Name) || !ValidObjectID(input.SHA) {
			return false
		}
	}
	if len(r.Steps) > len(r.Snapshot.Inputs)-1 {
		return false
	}
	previous := r.Snapshot.Inputs[0].SHA
	for i, step := range r.Steps {
		if step.Input != r.Snapshot.Inputs[i+1] || step.Before != previous {
			return false
		}
		if step.State == "conflict" {
			return r.State == "awaiting_resolution" && i == len(r.Steps)-1 && len(step.Conflicts) > 0 && r.LastValidCommit == previous && r.ResultCommit == "" && r.ResultTree == ""
		}
		if (step.State != "merged" && step.State != "unchanged" && step.State != "resolved") || !ValidObjectID(step.After) {
			return false
		}
		previous = step.After
	}
	return r.State == "ready" && len(r.Steps) == len(r.Snapshot.Inputs)-1 && r.LastValidCommit == previous && r.ResultCommit == previous && ValidObjectID(r.ResultTree)
}

func Share(ctx context.Context, store Coordination, remote string, c Control, d Definition, target, mode, expected, operation string) (Control, error) {
	return ShareWithPolicy(ctx, store, remote, c, d, target, mode, "block", expected, operation)
}

// ShareWithPolicy registers explicit publication and missing-source policies.
func ShareWithPolicy(ctx context.Context, store Coordination, remote string, c Control, d Definition, target, mode, missingSourcePolicy, expected, operation string) (Control, error) {
	if expected == "absent" {
		expected = ""
	}
	if expected != c.Version || (expected != "" && !ValidObjectID(expected)) {
		return c, sharedFailure("concurrent_update", "versão esperada diverge do remoto; inspecione e reconcilie a definição")
	}
	if !ValidID(operation) || d.Validate() != nil || !writableBranch(target) || !ValidMode(mode) || !ValidMissingSourcePolicy(missingSourcePolicy) {
		return c, sharedFailure("invalid_input", "definição, operação ou destino inválido")
	}
	if c.Version == "" {
		c = Control{SchemaVersion: 1, RepositoryID: "repo-" + operation, Definitions: map[string]SharedDefinition{}, Revisions: map[string]Revision{}, Targets: map[string]Publication{}}
	}
	if old, ok := c.Definitions[d.ID]; ok && old.Target != target {
		return c, sharedFailure("target_change", "destino de composição existente não pode ser trocado nesta etapa")
	}
	d.Repository = c.RepositoryID
	c.Definitions = maps.Clone(c.Definitions)
	if missingSourcePolicy == "block" {
		missingSourcePolicy = ""
	}
	c.Definitions[d.ID] = SharedDefinition{Version: operation, Definition: d, Target: target, Mode: mode, MissingSourcePolicy: missingSourcePolicy}
	if err := c.Validate(); err != nil {
		return c, sharedFailure("invalid_input", "destino, base ou fontes colidem com entradas, destinos ou namespace de coordenação")
	}
	return store.CommitControl(ctx, remote, c, nil, nil)
}

func Preserve(ctx context.Context, store Coordination, remote string, c Control, r Report, parent string) (Control, error) {
	d, ok := c.Definitions[r.Composition]
	if !ok || !validCheckpoint(r) || !ValidID(r.RunID) || r.Repository != c.RepositoryID || r.Snapshot.DefinitionVersion != d.Version || r.Snapshot.DefinitionDigest != d.Definition.Digest() {
		return c, sharedFailure("stale_candidate", "candidata inválida ou de outra versão da definição; prepare novamente")
	}
	if parent != "" {
		if _, ok := c.Revisions[parent]; !ok {
			return c, sharedFailure("invalid_input", "checkpoint anterior ausente")
		}
	}
	// Canonical metadata never contains installation paths or local credentials.
	r.Workspace, r.ReportPath, r.ControlVersion = "", "", ""
	r.Reconciliation = nil
	r.WorkspaceRetained, r.Preserved, r.RevisionID = false, true, r.RunID
	revision := Revision{ID: r.RunID, Composition: r.Composition, DefinitionVersion: d.Version, Definition: d, ParentRevision: parent, Report: r}
	if old, exists := c.Revisions[r.RunID]; exists {
		old.MetadataCommit = ""
		a, _ := json.Marshal(old)
		b, _ := json.Marshal(revision)
		if string(a) == string(b) {
			return c, nil
		}
		return c, sharedFailure("revision_collision", "ID de revisão já usado; ref preservada não será movida")
	}
	return store.CommitControl(ctx, remote, c, &revision, nil)
}

func Promote(ctx context.Context, store Coordination, remote string, c Control, revisionID, expected, operation string) (Control, error) {
	if expected != c.Version || !ValidObjectID(expected) {
		return c, sharedFailure("concurrent_update", "coordenação mudou; inspecione o remoto antes de promover")
	}
	r, ok := c.Revisions[revisionID]
	if !ok || r.Report.State != "ready" {
		return c, sharedFailure("not_ready", "promoção exige revisão preservada e pronta")
	}
	d := c.Definitions[r.Composition]
	if r.DefinitionVersion != d.Version || r.Report.Snapshot.DefinitionDigest != d.Definition.Digest() {
		return c, sharedFailure("stale_candidate", "definição mudou; candidata obsoleta não pode ser promovida")
	}
	if !ValidID(operation) {
		return c, sharedFailure("invalid_input", "operação inválida")
	}
	expectedTarget := ""
	if previous, exists := c.Targets[d.Target]; exists {
		if previous.Composition != r.Composition {
			return c, sharedFailure("unmanaged_target", "destino pertence a outra composição")
		}
		expectedTarget = previous.Commit
	}
	if err := store.RestoreRevision(ctx, remote, r); err != nil {
		return c, err
	}
	c.Targets = maps.Clone(c.Targets)
	c.Targets[d.Target] = Publication{Composition: r.Composition, Revision: r.ID, Commit: r.Report.ResultCommit, Operation: operation}
	return store.CommitControl(ctx, remote, c, nil, &TargetUpdate{Branch: d.Target, Expected: expectedTarget, Commit: r.Report.ResultCommit})
}

// DecodeControl is strict because remote state is untrusted input.
func DecodeControl(data []byte) (Control, error) {
	var c Control
	decoder := json.NewDecoder(strings.NewReader(string(data)))
	decoder.DisallowUnknownFields()
	if len(data) > 8<<20 || decoder.Decode(&c) != nil {
		return c, sharedFailure("invalid_control", "JSON de coordenação inválido ou excede 8 MiB")
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		return c, sharedFailure("invalid_control", "coordenação contém dados extras")
	}
	return c, c.Validate()
}

func DefinitionAt(c Control, id string) (SharedDefinition, error) {
	d, ok := c.Definitions[id]
	if !ok {
		return d, sharedFailure("missing_definition", fmt.Sprintf("composição %q ausente na coordenação", id))
	}
	return d, nil
}
