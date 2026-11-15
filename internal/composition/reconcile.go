package composition

import (
	"context"
	"slices"
	"time"
)

// Reconciliation is local evidence. Preserve removes it from canonical metadata
// so shared JSON v1 and the original revision's snapshot remain unchanged.
type Reconciliation struct {
	Reused           bool                  `json:"reused"`
	PreviousRevision string                `json:"previousRevision,omitempty"`
	ObservedAt       time.Time             `json:"observedAt,omitzero"`
	ObservedInputs   []Input               `json:"observedInputs,omitempty"`
	Changes          []InputChange         `json:"changes"`
	SourceRemoval    *SourceRemoval        `json:"sourceRemoval,omitempty"`
	Publication      *AutomaticPublication `json:"publication,omitempty"`
}

// AutomaticPublication is local evidence; preserved revision metadata remains
// independent of whether a later publication succeeds.
type AutomaticPublication struct {
	State            string        `json:"state"`
	Target           string        `json:"target"`
	Revision         string        `json:"revision,omitempty"`
	PreviousRevision string        `json:"previousRevision,omitempty"`
	Changes          []InputChange `json:"changes,omitempty"`
	ObservedAt       time.Time     `json:"observedAt,omitzero"`
}

type InputChange struct {
	Name          string                `json:"name"`
	Position      int                   `json:"position"`
	PreviousSHA   string                `json:"previousSha,omitempty"`
	CurrentSHA    string                `json:"currentSha,omitempty"`
	State         string                `json:"state"`
	Integration   string                `json:"integration,omitempty"`
	MergeRequests *MergeRequestEvidence `json:"mergeRequests,omitempty"`
}

type ReconciliationGit interface {
	Git
	Coordination
	Observe(context.Context, string, []string) (Capture, error)
	Ancestry(context.Context, string, string) (string, error)
}

type ReconcileRequest struct {
	RunID, Composition, Remote, Workspace string
	MergeRequests                         MergeRequestProvider
}

// Reconcile performs one finite round against canonical state. It can preserve
// a candidate and, only under the canonical automatic policy, promote it.
func Reconcile(ctx context.Context, git ReconciliationGit, control Control, req ReconcileRequest) (report Report) {
	d, err := DefinitionAt(control, req.Composition)
	request := Request{RunID: req.RunID, Definition: d.Definition, DefinitionVersion: d.Version, Remote: req.Remote, Workspace: req.Workspace}
	report = newReport(request)
	report.Composition = req.Composition
	report.Reconciliation = &Reconciliation{Changes: []InputChange{}}
	defer func() {
		report.FinishedAt = time.Now().UTC()
		if removal := report.Reconciliation.SourceRemoval; removal != nil && (removal.State == "planned" || removal.State == "blocked" && report.State != "blocked") {
			removal.State = "failed"
		}
	}()
	if err != nil {
		failReport(&report, err)
		return
	}
	if !ValidID(req.RunID) || !ValidObjectID(control.Version) {
		failReport(&report, sharedFailure("invalid_input", "execução ou versão da coordenação inválida"))
		return
	}
	if err := control.Validate(); err != nil {
		failReport(&report, err)
		return
	}
	report.ControlVersion = control.Version
	previous := comparisonRevision(control, req.Composition)
	report.Reconciliation.PreviousRevision = previous.ID
	branches := append([]string{d.Definition.Base}, d.Definition.Sources...)
	observed, err := git.Observe(ctx, req.Remote, branches)
	if err != nil {
		failReport(&report, err)
		return
	}
	report.GitVersion = observed.GitVersion
	report.Reconciliation.ObservedInputs = observed.Inputs
	report.Reconciliation.ObservedAt = observed.ObservedAt
	missing := slices.ContainsFunc(observed.Inputs, func(input Input) bool { return input.SHA == "" })
	if !missing {
		// An unchanged snapshot needs no branch-object fetch or new merges.
		// Changed inputs still go through Capture's bounded fetch verification.
		if matchingRevision(control, d, observed).ID == "" {
			observed, err = git.Capture(ctx, req.Remote, branches)
			if err != nil {
				report.Snapshot = nil
				failReport(&report, err)
				return
			}
			report.GitVersion = observed.GitVersion
			report.Snapshot = snapshotFor(request, observed)
			report.Reconciliation.ObservedInputs = observed.Inputs
			report.Reconciliation.ObservedAt = observed.ObservedAt
		}
	} else if observed.Inputs[0].SHA != "" {
		// Only the available base is fetched to assess a missing source. This
		// does not turn the partial observation into a composable snapshot.
		base, captureErr := git.Capture(ctx, req.Remote, branches[:1])
		if captureErr != nil {
			failReport(&report, captureErr)
			return
		}
		observed.Inputs[0] = base.Inputs[0]
		observed.ObservedAt = base.ObservedAt
		report.Reconciliation.ObservedAt = observed.ObservedAt
	}
	if previous.ID != "" {
		if err := git.RestoreRevision(ctx, req.Remote, previous); err != nil {
			failReport(&report, err)
			return
		}
	}
	match := Revision{}
	if !missing {
		match = matchingRevision(control, d, observed)
		if match.ID != "" && match.ID != previous.ID {
			if err := git.RestoreRevision(ctx, req.Remote, match); err != nil {
				failReport(&report, err)
				return
			}
		}
	}
	changes, err := inputChanges(ctx, git, previous, observed.Inputs)
	if err != nil {
		failReport(&report, err)
		return
	}
	report.Reconciliation.Changes = changes
	if missing {
		if err := enrichMissingSources(ctx, git, req.MergeRequests, changes, observed.Inputs[0]); err != nil {
			failReport(&report, err)
			return
		}
		if d.MissingSourcePolicy != "remove-integrated" || observed.Inputs[0].SHA == "" {
			failReport(&report, sharedFailure("missing_branch", "base ou fonte ausente; política de bloqueio ou base indisponível"))
			return
		}
		var nextDefinition SharedDefinition
		control, nextDefinition, observed, err = removeIntegratedSources(ctx, git, control, d, req, observed, &report)
		if err != nil {
			failReport(&report, err)
			return
		}
		d = nextDefinition
		request.Definition, request.DefinitionVersion = d.Definition, d.Version
	}
	if match.ID != "" {
		started, details := report.StartedAt, report.Reconciliation
		report = match.Report
		report.RunID, report.Workspace = req.RunID, req.Workspace
		report.StartedAt, report.ReportPath, report.WorkspaceRetained = started, "", false
		report.Snapshot = snapshotFor(request, observed)
		report.ControlVersion, report.RevisionID, report.Preserved = control.Version, match.ID, true
		report.Reconciliation = details
		report.Reconciliation.Reused = true
		automaticPromote(ctx, git, control, req, &report)
		return
	}
	composeCaptured(ctx, git, request, &report, observed)
	if report.State == "ready" || report.State == "awaiting_resolution" {
		report.FinishedAt = time.Now().UTC()
		next, err := Preserve(ctx, git, req.Remote, control, report, "")
		if err != nil {
			if report.Reconciliation.SourceRemoval != nil {
				report.Reconciliation.SourceRemoval.State = "failed"
			}
			failReport(&report, err)
			return
		}
		if report.Reconciliation.SourceRemoval != nil {
			report.Reconciliation.SourceRemoval.State = "preserved"
		}
		report.ControlVersion, report.RevisionID, report.Preserved = next.Version, req.RunID, true
		automaticPromote(ctx, git, next, req, &report)
	}
	return
}

func snapshotFor(req Request, captured Capture) *Snapshot {
	return &Snapshot{DefinitionDigest: req.Definition.Digest(), DefinitionVersion: req.DefinitionVersion, ObservedAt: captured.ObservedAt, ObjectFormat: captured.ObjectFormat, Inputs: captured.Inputs}
}

func newerRevision(a, b Revision) bool {
	return b.ID == "" || a.Report.FinishedAt.After(b.Report.FinishedAt) || (a.Report.FinishedAt.Equal(b.Report.FinishedAt) && a.ID > b.ID)
}

// FinishedAt selects a deterministic comparison baseline, not an authoritative
// ordering of remote writes. Its ID and exact SHAs are always reported.
func comparisonRevision(c Control, composition string) (latest Revision) {
	for _, revision := range c.Revisions {
		if revision.Composition == composition && newerRevision(revision, latest) {
			latest = revision
		}
	}
	return
}

func matchingRevision(c Control, d SharedDefinition, captured Capture) (match Revision) {
	for _, revision := range c.Revisions {
		if revision.Composition != d.Definition.ID || revision.DefinitionVersion != d.Version || revision.Report.Snapshot.DefinitionDigest != d.Definition.Digest() || !slices.Equal(revision.Report.Snapshot.Inputs, captured.Inputs) {
			continue
		}
		if match.ID == "" || (revision.Report.State == "ready" && match.Report.State != "ready") || (revision.Report.State == match.Report.State && newerRevision(revision, match)) {
			match = revision
		}
	}
	return
}

func inputChanges(ctx context.Context, git ReconciliationGit, previous Revision, inputs []Input) ([]InputChange, error) {
	old := map[string]string{}
	if previous.ID != "" {
		for _, input := range previous.Report.Snapshot.Inputs {
			old[input.Name] = input.SHA
		}
	}
	changes := make([]InputChange, 0, len(inputs))
	for _, input := range inputs {
		change := InputChange{Name: input.Name, Position: input.Position, PreviousSHA: old[input.Name], CurrentSHA: input.SHA}
		switch {
		case input.SHA == "":
			change.State = "missing"
			if input.Position > 0 {
				change.Integration = "unknown"
				if change.PreviousSHA != "" && inputs[0].SHA != "" {
					relation, err := git.Ancestry(ctx, change.PreviousSHA, inputs[0].SHA)
					if err != nil {
						return nil, err
					}
					if relation == "ancestor" {
						change.Integration = "integrated"
					} else if relation == "not_ancestor" {
						change.Integration = "unproven"
					}
				}
			}
		case change.PreviousSHA == "":
			change.State = "new"
		case change.PreviousSHA == input.SHA:
			change.State = "unchanged"
		default:
			relation, err := git.Ancestry(ctx, change.PreviousSHA, input.SHA)
			if err != nil {
				return nil, err
			}
			change.State = "unknown"
			if relation == "ancestor" {
				change.State = "advanced"
			} else if relation == "not_ancestor" {
				change.State = "diverged"
			}
		}
		changes = append(changes, change)
	}
	return changes, nil
}
