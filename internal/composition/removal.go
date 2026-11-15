package composition

import (
	"context"
	"maps"
	"slices"
	"sort"
)

// SourceRemoval records the proposed definition transition locally. Its state
// becomes preserved only after the definition and candidate share one Git CAS.
type SourceRemoval struct {
	State           string         `json:"state"`
	PreviousVersion string         `json:"previousVersion"`
	Version         string         `json:"version"`
	Sources         []string       `json:"sources"`
	Evidence        []RemovalProof `json:"evidence"`
}

type RemovalProof struct {
	Revision string      `json:"revision"`
	Change   InputChange `json:"change"`
}

func removeIntegratedSources(ctx context.Context, git ReconciliationGit, c Control, d SharedDefinition, req ReconcileRequest, observed Capture, report *Report) (Control, SharedDefinition, Capture, error) {
	evidence := &SourceRemoval{State: "blocked", PreviousVersion: d.Version, Version: req.RunID, Sources: []string{}, Evidence: []RemovalProof{}}
	report.Reconciliation.SourceRemoval = evidence
	blocked := func() (Control, SharedDefinition, Capture, error) {
		return c, d, observed, sharedFailure("missing_branch", "remoção exige snapshots da versão vigente e integração comprovada de todos os SHAs preservados de cada fonte ausente")
	}
	missing := map[string]bool{}
	remaining := make([]string, 0, len(d.Definition.Sources))
	wanted := []Input{observed.Inputs[0]}
	for _, input := range observed.Inputs[1:] {
		if input.SHA == "" {
			missing[input.Name] = true
			evidence.Sources = append(evidence.Sources, input.Name)
		} else {
			remaining = append(remaining, input.Name)
			input.Position = len(wanted)
			wanted = append(wanted, input)
		}
	}
	// Timestamps are not a canonical write order. Check every preserved
	// snapshot of this definition version, including unresolved checkpoints.
	ids := []string{}
	for id, revision := range c.Revisions {
		if revision.Composition == req.Composition && revision.DefinitionVersion == d.Version && revision.Report.Snapshot.DefinitionDigest == d.Definition.Digest() {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)
	if len(ids) == 0 || len(missing) == 0 {
		return blocked()
	}
	allIntegrated := true
	for _, id := range ids {
		revision := c.Revisions[id]
		if err := git.RestoreRevision(ctx, req.Remote, revision); err != nil {
			return c, d, observed, err
		}
		changes, err := inputChanges(ctx, git, revision, observed.Inputs)
		if err != nil {
			return c, d, observed, err
		}
		if err := enrichMissingSources(ctx, git, req.MergeRequests, changes, observed.Inputs[0]); err != nil {
			return c, d, observed, err
		}
		for _, change := range changes {
			if missing[change.Name] {
				evidence.Evidence = append(evidence.Evidence, RemovalProof{Revision: id, Change: change})
				allIntegrated = allIntegrated && change.PreviousSHA != "" && change.Integration == "integrated"
			}
		}
	}
	if !allIntegrated {
		return blocked()
	}
	branches := append([]string{d.Definition.Base}, d.Definition.Sources...)
	checked, err := git.Observe(ctx, req.Remote, branches)
	if err != nil {
		return c, d, observed, err
	}
	if !slices.Equal(checked.Inputs, observed.Inputs) {
		return c, d, observed, sharedFailure("snapshot_changed", "entradas mudaram durante a prova de remoção; definição preservada, inicie nova rodada")
	}
	// Capture only the remaining refs, pinning their objects and comparing the
	// base with the SHA against which all integration proofs were established.
	captured, err := git.Capture(ctx, req.Remote, append([]string{d.Definition.Base}, remaining...))
	if err != nil {
		return c, d, observed, err
	}
	if !slices.Equal(captured.Inputs, wanted) {
		return c, d, observed, sharedFailure("snapshot_changed", "base ou fontes remanescentes mudaram durante captura; definição preservada, inicie nova rodada")
	}
	d.Version, d.Definition.Sources = req.RunID, remaining
	c.Definitions = maps.Clone(c.Definitions)
	c.Definitions[req.Composition] = d
	if err := c.Validate(); err != nil {
		return c, d, captured, err
	}
	evidence.State = "planned"
	// The caller composes and preserves against the ORIGINAL control.Version.
	// Operational failures before preservation therefore change no remote ref.
	return c, d, captured, nil
}
