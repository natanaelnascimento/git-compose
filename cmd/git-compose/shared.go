package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"time"

	"github.com/natanaelnascimento/git-compose/internal/composition"
	"github.com/natanaelnascimento/git-compose/internal/config"
	"github.com/natanaelnascimento/git-compose/internal/gitcli"
	"github.com/natanaelnascimento/git-compose/internal/gitlab"
	"github.com/natanaelnascimento/git-compose/internal/report"
	"github.com/natanaelnascimento/git-compose/internal/workspace"
)

func sharedError(stderr io.Writer, err error) int {
	fmt.Fprintln(stderr, err)
	return sharedErrorCode(err)
}

func sharedErrorCode(err error) int {
	var f *composition.Failure
	if errors.As(err, &f) {
		switch f.Code {
		case "invalid_input":
			return 2
		case "concurrent_update", "stale_candidate", "stale_resolution", "invalid_resolution", "unmanaged_target", "not_ready", "target_change", "revision_collision", "same_result", "missing_definition":
			return 4
		}
	}
	if errors.Is(err, context.Canceled) {
		return 130
	}
	return 3
}

func executeShared(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	command := args[0]
	flags := flag.NewFlagSet(command, flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	configPath := flags.String("config", "", "")
	format := flags.String("format", "text", "")
	timeout := flags.Duration("timeout", 5*time.Minute, "")
	var definitionPath, repository, compositionID, target, mode, missingSourcePolicy, expected, revisionID, resolutionDirectory, resolutionCommit string
	if command == "share" {
		flags.StringVar(&definitionPath, "definition", "", "")
		flags.StringVar(&target, "target", "", "")
		flags.StringVar(&mode, "mode", "manual", "")
		flags.StringVar(&missingSourcePolicy, "missing-source", "block", "")
	} else {
		flags.StringVar(&repository, "repository", "", "")
	}
	if command == "share" || command == "promote" {
		flags.StringVar(&expected, "expected", "", "")
	}
	if command == "prepare" || command == "reconcile" {
		flags.StringVar(&compositionID, "composition", "", "")
	}
	if command == "promote" || command == "resume" {
		flags.StringVar(&revisionID, "revision", "", "")
	}
	if command == "resume" {
		flags.StringVar(&resolutionDirectory, "resolution-repository", "", "")
		flags.StringVar(&resolutionCommit, "resolution-commit", "", "")
	}
	if err := flags.Parse(args[1:]); err != nil {
		if err == flag.ErrHelp {
			io.WriteString(stdout, usage)
			return 0
		}
		fmt.Fprintln(stderr, "Opções inválidas; consulte --help.")
		return 2
	}
	invalid := flags.NArg() != 0 || *configPath == "" || (*format != "text" && *format != "json") || *timeout <= 0
	if command == "share" {
		invalid = invalid || definitionPath == "" || !composition.ValidBranch(target) || !composition.ValidMode(mode) || (missingSourcePolicy != "block" && missingSourcePolicy != "remove-integrated") || (expected != "absent" && !composition.ValidObjectID(expected))
	} else {
		invalid = invalid || !composition.ValidID(repository)
	}
	if command == "prepare" || command == "reconcile" {
		invalid = invalid || !composition.ValidID(compositionID)
	}
	if command == "promote" || command == "resume" {
		invalid = invalid || !composition.ValidID(revisionID)
	}
	if command == "promote" {
		invalid = invalid || !composition.ValidObjectID(expected)
	}
	if command == "resume" {
		invalid = invalid || resolutionDirectory == "" || !composition.ValidObjectID(resolutionCommit)
	}
	if invalid {
		fmt.Fprintln(stderr, "Informe os argumentos obrigatórios válidos; consulte --help.")
		return 2
	}
	if runtime.GOOS != "linux" && runtime.GOOS != "darwin" {
		fmt.Fprintln(stderr, "Esta CLI suporta Linux e macOS.")
		return 3
	}
	var installation config.Installation
	var definition composition.Definition
	var err error
	if command == "share" {
		installation, definition, err = config.Load(*configPath, definitionPath)
		repository = definition.Repository
	} else {
		installation, err = config.LoadInstallation(*configPath)
	}
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 2
	}
	remote := installation.Remote(repository)
	if remote == "" {
		fmt.Fprintln(stderr, "Repositório não pertence ao catálogo.")
		return 2
	}
	if command == "resume" {
		resolutionDirectory, err = filepath.Abs(resolutionDirectory)
		if err != nil {
			fmt.Fprintln(stderr, "Caminho de resolução inválido.")
			return 2
		}
	}
	if command == "reconcile" {
		run, r, err := reconcileRound(ctx, installation, repository, compositionID, *timeout)
		if err != nil {
			return sharedError(stderr, err)
		}
		return saveSharedReport(run, r, *format, stdout, stderr)
	}
	run, err := workspace.Create(installation.StateDirectory)
	if err != nil {
		return sharedError(stderr, err)
	}
	ctx, cancel := context.WithTimeout(ctx, *timeout)
	defer cancel()
	git := gitcli.New(run.Directory)
	control, err := git.ReadControl(ctx, remote)
	if err != nil {
		return sharedError(stderr, err)
	}
	switch command {
	case "share":
		control, err = composition.ShareWithPolicy(ctx, git, remote, control, definition, target, mode, missingSourcePolicy, expected, run.ID)
	case "promote":
		control, err = composition.Promote(ctx, git, remote, control, revisionID, expected, run.ID)
	case "prepare", "resume":
		var r composition.Report
		parent := ""
		if command == "prepare" {
			d, readErr := composition.DefinitionAt(control, compositionID)
			if readErr != nil {
				return sharedError(stderr, readErr)
			}
			r = composition.Run(ctx, git, composition.Request{RunID: run.ID, Definition: d.Definition, DefinitionVersion: d.Version, Remote: remote, Workspace: run.Repository})
		} else {
			revision, ok := control.Revisions[revisionID]
			if !ok {
				fmt.Fprintln(stderr, "Revisão ausente na coordenação.")
				return 2
			}
			if err := git.RestoreRevision(ctx, remote, revision); err != nil {
				return sharedError(stderr, err)
			}
			d, readErr := composition.DefinitionAt(control, revision.Composition)
			if readErr != nil {
				return sharedError(stderr, readErr)
			}
			r = composition.Resume(ctx, git, composition.ResumeRequest{RunID: run.ID, Remote: remote, Workspace: run.Repository, Definition: d, Checkpoint: revision, ResolutionDirectory: resolutionDirectory, ResolutionCommit: resolutionCommit})
			parent = revisionID
		}
		preservationExit := 0
		if r.State == "ready" || r.State == "awaiting_resolution" {
			control, err = composition.Preserve(ctx, git, remote, control, r, parent)
			if err != nil {
				preservationExit = sharedError(stderr, err)
				r.Failure = &composition.Failure{Code: "preservation_failed", Message: "candidata permanece local; preservação remota não confirmada; consulte inspect"}
				r.State = "failed"
			} else {
				r.RevisionID, r.ControlVersion, r.Preserved = run.ID, control.Version, true
			}
		}
		code := saveSharedReport(run, r, *format, stdout, stderr)
		if preservationExit != 0 {
			return preservationExit
		}
		return code
	}
	if err != nil {
		fmt.Fprintf(stderr, "Operação compartilhada: %s\n", run.ID)
		return sharedError(stderr, err)
	}
	var observed map[string]string
	if command == "inspect" {
		observed = git.ObservedSharedRefs(control)
	}
	if *format == "json" {
		version := control.Version
		if version == "" {
			version = "absent"
		}
		encoder := json.NewEncoder(stdout)
		encoder.SetIndent("", "  ")
		if encoder.Encode(struct {
			Version      string              `json:"version"`
			State        composition.Control `json:"state"`
			ObservedRefs map[string]string   `json:"observedRefs,omitempty"`
		}{version, control, observed}) != nil {
			return 3
		}
	} else {
		version := control.Version
		if version == "" {
			version = "absent"
		}
		text := fmt.Sprintf("Coordenação: %s\nRepositório compartilhado: %s\n", version, control.RepositoryID)
		ids := make([]string, 0, len(control.Definitions))
		for id := range control.Definitions {
			ids = append(ids, id)
		}
		sort.Strings(ids)
		for _, id := range ids {
			d := control.Definitions[id]
			text += fmt.Sprintf("Composição %s; versão %s; destino %q; modo %s\n", id, d.Version, d.Target, d.Mode)
			policy := d.MissingSourcePolicy
			if policy == "" {
				policy = "block"
			}
			text += fmt.Sprintf("  Fonte ausente: %s\n", policy)
		}
		ids = ids[:0]
		for id := range control.Revisions {
			ids = append(ids, id)
		}
		sort.Strings(ids)
		for _, id := range ids {
			r := control.Revisions[id]
			text += fmt.Sprintf("Revisão %s; composição %s; %s\n", id, r.Composition, r.Report.State)
		}
		for _, id := range sortedTargets(control) {
			p := control.Targets[id]
			text += fmt.Sprintf("Publicação %q: %s (%s)\n", id, p.Revision, p.Commit)
		}
		keys := make([]string, 0, len(observed))
		for ref := range observed {
			keys = append(keys, ref)
		}
		sort.Strings(keys)
		for _, ref := range keys {
			value := observed[ref]
			if value == "" {
				value = "absent"
			}
			text += fmt.Sprintf("Ref observada %q: %s\n", ref, value)
		}
		if _, err := io.WriteString(stdout, text); err != nil {
			return 3
		}
	}
	return 0
}

// Each call owns its timeout, workspace and newly read canonical control. The
// finite command and continuous scheduler use exactly the same reconciliation.
func reconcileRound(ctx context.Context, installation config.Installation, repository, compositionID string, timeout time.Duration) (workspace.Run, composition.Report, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	if err := ctx.Err(); err != nil {
		return workspace.Run{}, composition.Report{}, err
	}
	run, err := workspace.Create(installation.StateDirectory)
	if err != nil {
		return run, composition.Report{}, err
	}
	git := gitcli.New(run.Directory)
	remote := installation.Remote(repository)
	control, err := git.ReadControl(ctx, remote)
	if err != nil {
		return run, composition.Report{}, err
	}
	request := composition.ReconcileRequest{RunID: run.ID, Composition: compositionID, Remote: remote, Workspace: run.Repository}
	if settings := installation.GitLab(repository); settings != nil {
		request.MergeRequests = gitlab.New(settings.URL, settings.Project, settings.TokenEnvironment)
	}
	r := composition.Reconcile(ctx, git, control, request)
	return run, r, nil
}

func sortedTargets(c composition.Control) []string {
	keys := make([]string, 0, len(c.Targets))
	for key := range c.Targets {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func saveSharedReport(run workspace.Run, r composition.Report, format string, stdout, stderr io.Writer) int {
	r, err := persistSharedReport(run, r)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 3
	}
	if format == "json" {
		err = report.WriteJSON(stdout, r)
	} else {
		err = report.WriteText(stdout, r)
	}
	if err != nil {
		return 3
	}
	return sharedReportCode(r)
}

func persistSharedReport(run workspace.Run, r composition.Report) (composition.Report, error) {
	if info, err := os.Stat(run.Repository); err == nil {
		r.WorkspaceRetained = info.IsDir()
	}
	r.ReportPath = filepath.Join(run.Directory, "report.json")
	if err := report.Save(r.ReportPath, r); err != nil {
		r.ReportPath = ""
		return r, fmt.Errorf("não foi possível salvar relatório local; consulte inspect para verificar preservação remota")
	}
	return r, nil
}

func sharedReportCode(r composition.Report) int {
	if r.State == "ready" {
		return 0
	}
	if r.State == "awaiting_resolution" {
		return 1
	}
	if r.State == "cancelled" {
		return 130
	}
	if r.State == "blocked" && r.Reconciliation != nil {
		return 4
	}
	if r.Failure != nil {
		return sharedErrorCode(r.Failure)
	}
	return 3
}
