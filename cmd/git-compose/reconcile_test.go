package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/natanaelnascimento/git-compose/internal/composition"
	"github.com/natanaelnascimento/git-compose/internal/config"
)

func TestReconcileCLIReportsReadyAndConflictWithoutDuplicating(t *testing.T) {
	for _, conflict := range []bool{false, true} {
		t.Run(map[bool]string{false: "ready", true: "conflict"}[conflict], func(t *testing.T) {
			i, d := cliFixture(t, conflict)
			sharedCLI(t, 0, nil, "share", "--config", i, "--definition", d, "--target", "compose/hml-01/app", "--expected", "absent")
			code := 0
			if conflict {
				code = 1
			}
			var first, repeated composition.Report
			args := []string{"reconcile", "--config", i, "--repository", "app", "--composition", "sample"}
			sharedCLI(t, code, &first, args...)
			if first.Reconciliation == nil || first.Reconciliation.Reused || !first.Preserved {
				t.Fatal("initial candidate not preserved")
			}
			var before, after sharedView
			sharedCLI(t, 0, &before, "inspect", "--config", i, "--repository", "app")
			sharedCLI(t, code, &repeated, args...)
			sharedCLI(t, 0, &after, "inspect", "--config", i, "--repository", "app")
			if !repeated.Reconciliation.Reused || repeated.RevisionID != first.RevisionID || repeated.RunID == first.RunID || before.Version != after.Version {
				t.Fatal("CLI did not reuse canonical revision")
			}
			if len(after.State.Revisions) != 1 || len(after.State.Targets) != 0 {
				t.Fatal("CLI duplicated or promoted candidate")
			}
			data, err := os.ReadFile(repeated.ReportPath)
			if err != nil {
				t.Fatal(err)
			}
			var saved composition.Report
			if json.Unmarshal(data, &saved) != nil || !saved.Reconciliation.Reused || saved.RevisionID != first.RevisionID {
				t.Fatal("reconciliation report not saved")
			}
		})
	}
}

func TestReconcileRoundWiresOptionalEvidenceAndSavesBlockedDiagnostic(t *testing.T) {
	i, d := cliFixture(t, false)
	sharedCLI(t, 0, nil, "share", "--config", i, "--definition", d, "--target", "compose/hml-01/app", "--mode", "automatic", "--expected", "absent")
	var first composition.Report
	sharedCLI(t, 0, &first, "reconcile", "--config", i, "--repository", "app", "--composition", "sample")
	installation, err := config.LoadInstallation(i)
	if err != nil {
		t.Fatal(err)
	}
	remote := installation.Remote("app")
	before := watchGit(t, remote, "show-ref")
	watchGit(t, remote, "update-ref", "-d", "refs/heads/feature/one")
	absent := watchGit(t, remote, "show-ref")
	if before == absent {
		t.Fatal("fixture source was not removed")
	}
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if strings.HasSuffix(r.URL.Path, "/merge_requests") {
			if r.URL.Query().Get("source_branch") != "feature/one" || r.URL.Query().Get("target_branch") != "main" {
				t.Error("wrong MR query")
			}
			fmt.Fprint(w, "[]")
		} else {
			fmt.Fprint(w, `{"id":42,"path_with_namespace":"team/app"}`)
		}
	}))
	defer server.Close()
	// Production settings require HTTPS and matching remote identity. Inject
	// only this local test endpoint after loading the bare fixture's catalog.
	for index := range installation.Repositories {
		if installation.Repositories[index].ID == "app" {
			installation.Repositories[index].GitLab = &config.GitLab{URL: server.URL, Project: "team/app"}
		}
	}
	run, r, err := reconcileRound(context.Background(), installation, "app", "sample", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	var out, stderr strings.Builder
	if code := saveSharedReport(run, r, "json", &out, &stderr); code != 4 {
		t.Fatalf("missing source became successful: %d %s", code, stderr.String())
	}
	var saved composition.Report
	data, err := os.ReadFile(filepath.Join(run.Directory, "report.json"))
	if err != nil || json.Unmarshal(data, &saved) != nil {
		t.Fatal("diagnostic was not saved")
	}
	if calls != 2 || saved.Reconciliation.Changes[1].MergeRequests.State != "not_found" || !strings.Contains(out.String(), "mergeRequests") {
		t.Fatalf("provider not connected to local output: %d %s", calls, out.String())
	}
	if absent != watchGit(t, remote, "show-ref") {
		t.Fatal("optional diagnostic altered publication or control")
	}
}

func TestReconcileCLIBlockedExitAndMissingDefinition(t *testing.T) {
	i, d := cliFixture(t, false)
	sharedCLI(t, 0, nil, "share", "--config", i, "--definition", d, "--target", "compose/hml-01/app", "--expected", "absent")
	var first composition.Report
	sharedCLI(t, 0, &first, "reconcile", "--config", i, "--repository", "app", "--composition", "sample")
	remote := filepath.Join(filepath.Dir(i), "remote.git")
	cmd := exec.Command("git", "-c", "core.hooksPath="+os.DevNull, "--git-dir="+remote, "update-ref", "-d", "refs/heads/feature/one")
	for _, item := range os.Environ() {
		if !strings.HasPrefix(item, "GIT_") {
			cmd.Env = append(cmd.Env, item)
		}
	}
	cmd.Env = append(cmd.Env, "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+os.DevNull)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("remove fixture source: %s %v", out, err)
	}
	var blocked composition.Report
	sharedCLI(t, 4, &blocked, "reconcile", "--config", i, "--repository", "app", "--composition", "sample")
	if blocked.State != "blocked" || blocked.Preserved || blocked.Reconciliation.Changes[1].State != "missing" {
		t.Fatal("missing source not blocked")
	}
	var absent composition.Report
	sharedCLI(t, 4, &absent, "reconcile", "--config", i, "--repository", "app", "--composition", "unknown")
	if absent.Failure == nil || absent.Failure.Code != "missing_definition" {
		t.Fatal("missing definition not diagnosed")
	}
	// The previous snapshot remains inspectable after source deletion.
	var view sharedView
	sharedCLI(t, 0, &view, "inspect", "--config", i, "--repository", "app")
	if len(view.State.Revisions) != 1 || view.State.Revisions[first.RevisionID].Report.Snapshot.Inputs[1].SHA == "" {
		t.Fatal("old snapshot lost")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	var out, stderr strings.Builder
	if code := execute(ctx, []string{"reconcile", "--config", i, "--repository", "app", "--composition", "sample"}, &out, &stderr); code != 130 {
		t.Fatalf("cancelled reconcile: %d %s", code, &stderr)
	}
}
