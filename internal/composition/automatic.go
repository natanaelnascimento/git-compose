package composition

import (
	"context"
	"errors"
	"fmt"
	"slices"
)

func automaticPromote(ctx context.Context, git ReconciliationGit, control Control, req ReconcileRequest, report *Report) {
	d := control.Definitions[req.Composition]
	if d.Mode != "automatic" || report.State != "ready" || !report.Preserved {
		return
	}
	evidence := &AutomaticPublication{State: "blocked", Target: d.Target}
	report.Reconciliation.Publication = evidence
	stop := func(err error) {
		failReport(report, err)
		evidence.State = "failed"
		if report.Failure.Code == "automatic_blocked" {
			report.State, evidence.State = "blocked", "blocked"
		}
	}

	// Anchor safety to the published snapshot, never the most recent candidate:
	// preserving a divergent candidate must not make the next round eligible.
	if publication, ok := control.Targets[d.Target]; ok {
		previous := control.Revisions[publication.Revision]
		evidence.PreviousRevision = previous.ID
		if err := git.RestoreRevision(ctx, req.Remote, previous); err != nil {
			stop(err)
			return
		}
		changes, err := inputChanges(ctx, git, previous, report.Snapshot.Inputs)
		if err != nil {
			stop(err)
			return
		}
		evidence.Changes = changes
		for _, change := range changes {
			if change.State != "new" && change.State != "unchanged" && change.State != "advanced" {
				stop(sharedFailure("automatic_blocked", fmt.Sprintf("entrada %q: histórico divergiu da revisão publicada ou não pôde ser comprovado; inspecione e promova manualmente se apropriado", change.Name)))
				return
			}
		}
	}
	// This is an observation, not a lock on input branches. Publication CAS
	// fences definition/control and target together, as in manual promotion.
	branches := append([]string{d.Definition.Base}, d.Definition.Sources...)
	observed, err := git.Observe(ctx, req.Remote, branches)
	if err != nil {
		stop(err)
		return
	}
	evidence.ObservedAt = observed.ObservedAt
	if !slices.Equal(observed.Inputs, report.Snapshot.Inputs) {
		stop(sharedFailure("snapshot_changed", "entradas mudaram após preparar a candidata; publicação preservada, inicie nova rodada"))
		return
	}
	next, err := Promote(ctx, git, req.Remote, control, report.RevisionID, report.ControlVersion, req.RunID)
	if err != nil {
		var failure *Failure
		if errors.As(err, &failure) && failure.Code == "same_result" {
			// The adapter checked both remote control and the managed target.
			// No-op target pushes cannot fence new publication metadata.
			evidence.State, evidence.Revision = "unchanged", control.Targets[d.Target].Revision
			return
		}
		stop(err)
		return
	}
	report.ControlVersion = next.Version
	evidence.State, evidence.Revision = "promoted", report.RevisionID
}
