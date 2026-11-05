package main

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/natanaelnascimento/git-compose/internal/composition"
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
