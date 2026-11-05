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

func Run(ctx context.Context, git Git, req Request) (report Report) {
	d := req.Definition
	started := time.Now().UTC().Truncate(time.Second)
	report = Report{
		SchemaVersion: 1, RunID: req.RunID, Composition: d.ID, Repository: d.Repository,
		StartedAt: started, State: "capturing", Workspace: req.Workspace,
		Strategy: "ort", MergeOptions: []string{"--no-ff", "--no-edit", "--no-gpg-sign", "--no-verify"},
		CommitIdentity: "Git Compose <git-compose@localhost>", CommitDate: started,
		Steps: []Step{},
	}
	defer func() { report.FinishedAt = time.Now().UTC() }()
	fail := func(err error) {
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
	if err := d.Validate(); err != nil {
		report.Failure = &Failure{Code: "invalid_input", Message: err.Error()}
		report.State = "failed"
		return
	}
	branches := append([]string{d.Base}, d.Sources...)
	captured, err := git.Capture(ctx, req.Remote, branches)
	if err != nil {
		fail(err)
		return
	}
	report.GitVersion = captured.GitVersion
	report.Snapshot = &Snapshot{DefinitionDigest: d.Digest(), DefinitionVersion: req.DefinitionVersion, ObservedAt: captured.ObservedAt, ObjectFormat: captured.ObjectFormat, Inputs: captured.Inputs}
	if err = git.Checkout(ctx, captured.Inputs[0].SHA); err != nil {
		fail(err)
		return
	}
	report.State = "composing"
	report.LastValidCommit = captured.Inputs[0].SHA
	composeRemaining(ctx, git, &report, captured.Inputs[1:])
	return
}

func composeRemaining(ctx context.Context, git Git, report *Report, inputs []Input) {
	fail := func(err error) {
		report.State = "failed"
		var f *Failure
		switch {
		case errors.Is(err, context.Canceled):
			report.State, report.Failure = "cancelled", &Failure{Code: "cancelled", Message: "execução cancelada"}
		case errors.Is(err, context.DeadlineExceeded):
			report.Failure = &Failure{Code: "timeout", Message: "tempo limite da execução excedido"}
		case errors.As(err, &f):
			report.Failure = f
		default:
			report.Failure = &Failure{Code: "operational", Message: "falha operacional na composição"}
		}
	}
	for _, input := range inputs {
		step := Step{Input: input, Before: report.LastValidCommit, State: "failed"}
		result, mergeErr := git.Merge(ctx, input.SHA, report.CommitDate)
		if mergeErr != nil {
			report.Steps = append(report.Steps, step)
			fail(mergeErr)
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
		fail(err)
		return
	}
	report.ResultCommit, report.ResultTree = commit, tree
	report.State = "ready"
}
