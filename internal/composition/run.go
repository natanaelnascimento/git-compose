package composition

import (
	"context"
	"errors"
	"time"
)

type Request struct {
	RunID             string
	Definition        Definition
	Remote            string
	Workspace         string
	DefinitionVersion string
}

func newReport(req Request) Report {
	started := time.Now().UTC().Truncate(time.Second)
	return Report{
		SchemaVersion: 1, RunID: req.RunID, Composition: req.Definition.ID, Repository: req.Definition.Repository,
		StartedAt: started, State: "capturing", Workspace: req.Workspace,
		Strategy: "ort", MergeOptions: []string{"--no-ff", "--no-edit", "--no-gpg-sign", "--no-verify"},
		CommitIdentity: "Git Compose <git-compose@localhost>", CommitDate: started,
		Steps: []Step{},
	}
}

func failReport(report *Report, err error) {
	report.State = "failed"
	var f *Failure
	switch {
	case errors.Is(err, context.Canceled):
		report.State = "cancelled"
		report.Failure = &Failure{Code: "cancelled", Message: "execução cancelada"}
	case errors.Is(err, context.DeadlineExceeded):
		report.Failure = &Failure{Code: "timeout", Message: "tempo limite da execução excedido"}
	case errors.As(err, &f):
		report.Failure = f
		if f.Code == "missing_branch" {
			report.State = "blocked"
		}
	default:
		report.Failure = &Failure{Code: "operational", Message: "falha operacional na composição"}
	}
}

func Run(ctx context.Context, git Git, req Request) (report Report) {
	report = newReport(req)
	defer func() { report.FinishedAt = time.Now().UTC() }()
	if err := req.Definition.Validate(); err != nil {
		failReport(&report, &Failure{Code: "invalid_input", Message: err.Error()})
		return
	}
	branches := append([]string{req.Definition.Base}, req.Definition.Sources...)
	captured, err := git.Capture(ctx, req.Remote, branches)
	if err != nil {
		failReport(&report, err)
		return
	}
	composeCaptured(ctx, git, req, &report, captured)
	return
}

func composeCaptured(ctx context.Context, git Git, req Request, report *Report, captured Capture) {
	report.GitVersion = captured.GitVersion
	report.Snapshot = &Snapshot{DefinitionDigest: req.Definition.Digest(), DefinitionVersion: req.DefinitionVersion, ObservedAt: captured.ObservedAt, ObjectFormat: captured.ObjectFormat, Inputs: captured.Inputs}
	if err := git.Checkout(ctx, captured.Inputs[0].SHA); err != nil {
		failReport(report, err)
		return
	}
	report.State = "composing"
	report.LastValidCommit = captured.Inputs[0].SHA
	composeRemaining(ctx, git, report, captured.Inputs[1:])
}

func composeRemaining(ctx context.Context, git Git, report *Report, inputs []Input) {
	for _, input := range inputs {
		step := Step{Input: input, Before: report.LastValidCommit, State: "failed"}
		result, mergeErr := git.Merge(ctx, input.SHA, report.CommitDate)
		if mergeErr != nil {
			report.Steps = append(report.Steps, step)
			failReport(report, mergeErr)
			return
		}
		if len(result.Conflicts) > 0 {
			step.State, step.Conflicts = "conflict", result.Conflicts
			report.Steps = append(report.Steps, step)
			report.State = "awaiting_resolution"
			return
		}
		step.After, step.State = result.Commit, "merged"
		if step.Before == step.After {
			step.State = "unchanged"
		}
		report.LastValidCommit = result.Commit
		report.Steps = append(report.Steps, step)
	}
	commit, tree, err := git.Head(ctx)
	if err != nil {
		failReport(report, err)
		return
	}
	report.ResultCommit, report.ResultTree = commit, tree
	report.State = "ready"
}
