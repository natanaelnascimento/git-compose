package composition

import (
	"context"
	"time"
)

type ResolutionGit interface {
	Git
	ImportResolution(ctx context.Context, directory, sha, first, second string) error
}

type ResumeRequest struct {
	RunID, Remote, Workspace              string
	Definition                            SharedDefinition
	Checkpoint                            Revision
	ResolutionDirectory, ResolutionCommit string
}

func Resume(ctx context.Context, git ResolutionGit, req ResumeRequest) (report Report) {
	r := req.Checkpoint.Report
	// Clone slices through append before changing a preserved checkpoint.
	report = r
	report.Steps = append([]Step(nil), r.Steps...)
	report.RunID, report.Workspace = req.RunID, req.Workspace
	report.RevisionID, report.ControlVersion, report.ReportPath = "", "", ""
	report.Preserved, report.WorkspaceRetained = false, false
	report.StartedAt = time.Now().UTC()
	defer func() { report.FinishedAt = time.Now().UTC() }()
	fail := func(err error) {
		report.State = "failed"
		if f, ok := err.(*Failure); ok {
			report.Failure = f
		} else {
			report.Failure = &Failure{Code: "resolution_failed", Message: "falha ao validar ou importar resolução"}
		}
		if ctx.Err() == context.Canceled {
			report.State, report.Failure = "cancelled", &Failure{Code: "cancelled", Message: "execução cancelada"}
		}
		if ctx.Err() == context.DeadlineExceeded {
			report.Failure = &Failure{Code: "timeout", Message: "tempo limite da execução excedido"}
		}
	}
	d := req.Definition
	if !validCheckpoint(r) || r.State != "awaiting_resolution" || req.Checkpoint.DefinitionVersion != d.Version || r.Snapshot.DefinitionDigest != d.Definition.Digest() {
		fail(sharedFailure("stale_resolution", "checkpoint incompatível com a versão atual da definição"))
		return
	}
	branches := append([]string{d.Definition.Base}, d.Definition.Sources...)
	captured, err := git.Capture(ctx, req.Remote, branches)
	if err != nil {
		fail(err)
		return
	}
	if len(captured.Inputs) != len(r.Snapshot.Inputs) {
		fail(sharedFailure("stale_resolution", "snapshot mudou; resolução antiga não será reutilizada"))
		return
	}
	for i, input := range captured.Inputs {
		if input != r.Snapshot.Inputs[i] {
			fail(sharedFailure("stale_resolution", "base ou fonte mudou; prepare nova candidata antes de resolver"))
			return
		}
	}
	report.GitVersion = captured.GitVersion
	last := len(report.Steps) - 1
	step := &report.Steps[last]
	if err := git.ImportResolution(ctx, req.ResolutionDirectory, req.ResolutionCommit, r.LastValidCommit, step.Input.SHA); err != nil {
		fail(err)
		return
	}
	if err := git.Checkout(ctx, req.ResolutionCommit); err != nil {
		fail(err)
		return
	}
	step.After, step.State, step.Conflicts = req.ResolutionCommit, "resolved", nil
	report.LastValidCommit = req.ResolutionCommit
	report.State = "composing"
	composeRemaining(ctx, git, &report, r.Snapshot.Inputs[step.Input.Position+1:])
	return
}
