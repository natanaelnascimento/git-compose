package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/natanaelnascimento/git-compose/internal/composition"
	"github.com/natanaelnascimento/git-compose/internal/gitcli"
	"github.com/natanaelnascimento/git-compose/internal/gitlab"
	"github.com/natanaelnascimento/git-compose/internal/report"
	"github.com/natanaelnascimento/git-compose/internal/workspace"
)

type Engine struct{ Settings Settings }

type Inspection struct {
	Version      string              `json:"version"`
	State        composition.Control `json:"state"`
	ObservedRefs map[string]string   `json:"observedRefs"`
}

func validateScope(c composition.Control, scope Scope) error {
	d, err := composition.DefinitionAt(c, scope.Composition)
	if err != nil {
		return err
	}
	if d.Target != scope.Target {
		return &composition.Failure{Code: "scope_changed", Message: "destino remoto diverge do escopo autorizado"}
	}
	return nil
}

func (e Engine) Inspect(ctx context.Context, scope Scope) (inspection Inspection, err error) {
	ctx, cancel := context.WithTimeout(ctx, e.Settings.Timeout())
	defer cancel()
	run, err := workspace.Create(e.Settings.Installation.StateDirectory)
	if err != nil {
		return Inspection{}, err
	}
	owner := "inspection-" + run.ID
	if err := os.WriteFile(filepath.Join(run.Directory, serverRunMarker), []byte(owner), 0600); err != nil {
		return Inspection{}, fmt.Errorf("não foi possível registrar workspace de inspeção")
	}
	defer func() {
		if cleanupErr := removeServerRun(e.Settings.Installation.StateDirectory, run.ID, owner); cleanupErr != nil {
			inspection, err = Inspection{}, fmt.Errorf("não foi possível limpar workspace de inspeção")
		}
	}()
	git := gitcli.New(run.Directory)
	c, err := git.ReadControl(ctx, e.Settings.Installation.Remote(scope.Repository))
	if err != nil {
		return Inspection{}, err
	}
	if err = validateScope(c, scope); err != nil {
		return Inspection{}, err
	}
	// The whole repository control includes other compositions. Return only this
	// scope and its revisions; observed refs are restricted by the same boundary.
	filtered := c
	filtered.Definitions = map[string]composition.SharedDefinition{scope.Composition: c.Definitions[scope.Composition]}
	filtered.Revisions = map[string]composition.Revision{}
	filtered.Targets = map[string]composition.Publication{}
	for id, revision := range c.Revisions {
		if revision.Composition == scope.Composition {
			filtered.Revisions[id] = revision
		}
	}
	if publication, ok := c.Targets[scope.Target]; ok {
		filtered.Targets[scope.Target] = publication
	}
	return Inspection{Version: c.Version, State: filtered, ObservedRefs: git.ObservedSharedRefs(filtered)}, nil
}

func failureResult(err error) json.RawMessage { return operationFailure(err, "") }

func operationFailure(err error, operation string) json.RawMessage {
	failure := &composition.Failure{Code: "operation_failed", Message: "operação não confirmada; inspecione o remoto antes de decidir uma nova execução"}
	var known *composition.Failure
	if errors.As(err, &known) {
		failure = known
	}
	data, _ := json.Marshal(struct {
		Failure   *composition.Failure `json:"failure"`
		Operation string               `json:"operation,omitempty"`
	}{failure, operation})
	return data
}

// Execute never retries a Git write. Every invocation reads canonical state in
// its own workspace and relies on the existing multi-ref CAS protocol.
func (e Engine) Execute(ctx context.Context, j Job) (json.RawMessage, bool) {
	ctx, cancel := context.WithTimeout(ctx, e.Settings.Timeout())
	defer cancel()
	scope, ok := e.Settings.scope(j.Repository, j.Composition)
	if !ok {
		return failureResult(fmt.Errorf("escopo removido")), true
	}
	run, err := workspace.Create(e.Settings.Installation.StateDirectory)
	if err != nil {
		return failureResult(err), true
	}
	if err := os.WriteFile(filepath.Join(run.Directory, serverRunMarker), []byte(j.ID), 0600); err != nil {
		return failureResult(fmt.Errorf("não foi possível registrar workspace do servidor")), true
	}
	failed := func(err error) (json.RawMessage, bool) { return operationFailure(err, run.ID), true }
	git := gitcli.New(run.Directory)
	remote := e.Settings.Installation.Remote(j.Repository)
	c, err := git.ReadControl(ctx, remote)
	if err != nil {
		// Only this initial read can be retried automatically. No write has
		// been attempted. Failures after entering the Core remain conservative,
		// including response loss, CAS races and local report failures.
		var failure *composition.Failure
		if j.Trigger == "poll" && ctx.Err() == nil && errors.As(err, &failure) && (failure.Code == "git_failed" || failure.Code == "timeout") {
			data, _ := json.Marshal(struct {
				Failure   *composition.Failure `json:"failure"`
				Retryable bool                 `json:"retryable"`
			}{failure, true})
			return data, false
		}
		return failed(err)
	}
	if err = validateScope(c, scope); err != nil {
		return failed(err)
	}
	if j.Action == "promote" {
		revision, exists := c.Revisions[j.Revision]
		if !exists || revision.Composition != j.Composition {
			return failed(&composition.Failure{Code: "not_ready", Message: "revisão ausente ou fora do escopo"})
		}
		next, err := composition.Promote(ctx, git, remote, c, j.Revision, j.Expected, run.ID)
		if err != nil {
			return failed(err)
		}
		data, _ := json.Marshal(struct {
			Version     string                  `json:"version"`
			Publication composition.Publication `json:"publication"`
		}{next.Version, next.Targets[scope.Target]})
		return data, false
	}
	if j.Action != "reconcile" {
		return failed(fmt.Errorf("ação inválida"))
	}
	req := composition.ReconcileRequest{RunID: run.ID, Composition: j.Composition, Remote: remote, Workspace: run.Repository}
	if settings := e.Settings.Installation.GitLab(j.Repository); settings != nil {
		req.MergeRequests = gitlab.New(settings.URL, settings.Project, settings.TokenEnvironment)
	}
	r := composition.Reconcile(ctx, git, c, req)
	if info, err := os.Stat(run.Repository); err == nil {
		r.WorkspaceRetained = info.IsDir()
	}
	r.ReportPath = filepath.Join(run.Directory, "report.json")
	if err = report.Save(r.ReportPath, r); err != nil {
		return failed(err)
	}
	// Local paths stay in the local report, not in the HTTP/SQL projection.
	r.Workspace, r.ReportPath = "", ""
	data, err := json.Marshal(r)
	if err != nil || len(data) > 8<<20 {
		return failed(fmt.Errorf("relatório excede limite"))
	}
	return data, r.State != "ready" && r.State != "awaiting_resolution"
}
