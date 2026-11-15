package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/natanaelnascimento/git-compose/internal/composition"
)

func TestMissingSourcePolicyCLIAndWatch(t *testing.T) {
	i, d := cliFixture(t, false)
	var view sharedView
	sharedCLI(t, 0, &view, "share", "--config", i, "--definition", d, "--target", "compose/hml-01/app", "--missing-source", "remove-integrated", "--expected", "absent")
	if view.State.Definitions["sample"].MissingSourcePolicy != "remove-integrated" {
		t.Fatal("policy not canonical")
	}
	var r composition.Report
	sharedCLI(t, 0, &r, "prepare", "--config", i, "--repository", "app", "--composition", "sample")
	seed, remote := filepath.Join(filepath.Dir(i), "seed"), filepath.Join(filepath.Dir(i), "remote.git")
	watchGit(t, seed, "checkout", "main")
	watchGit(t, seed, "merge", "--no-ff", "--no-edit", "feature/one")
	watchGit(t, seed, "push", remote, "main")
	watchGit(t, remote, "update-ref", "-d", "refs/heads/feature/one")
	runWatchCLI(t, i, func(event watchEvent, cancel context.CancelFunc) {
		if event.ExitCode != 0 || event.Report == nil {
			t.Fatalf("removal round: %+v", event)
		}
		if event.Round == 1 {
			removal := event.Report.Reconciliation.SourceRemoval
			if removal == nil || removal.State != "preserved" {
				t.Fatal("watch did not apply explicit removal policy")
			}
			data, err := os.ReadFile(event.Report.ReportPath)
			if err != nil || !bytes.Contains(data, []byte(`"sourceRemoval"`)) {
				t.Fatal("proof not saved locally")
			}
		} else {
			if !event.Report.Reconciliation.Reused {
				t.Fatal("watch duplicated reduced candidate")
			}
			cancel()
		}
	})
	sharedCLI(t, 0, &view, "inspect", "--config", i, "--repository", "app")
	if len(view.State.Definitions["sample"].Definition.Sources) != 0 || len(view.State.Targets) != 0 {
		t.Fatal("manual policy or remaining source lost")
	}
	version := view.Version
	var out, stderr bytes.Buffer
	code := execute(context.Background(), []string{"share", "--config", i, "--definition", d, "--target", "compose/hml-01/app", "--missing-source", "PRIVATE-TOKEN", "--expected", version}, &out, &stderr)
	if code != 2 || strings.Contains(stderr.String(), "PRIVATE-TOKEN") {
		t.Fatal("invalid policy accepted or exposed")
	}
	sharedCLI(t, 0, &view, "inspect", "--config", i, "--repository", "app")
	if view.Version != version {
		t.Fatal("invalid policy wrote remote")
	}
	// Omitting the flag disables removal with a new canonical definition version.
	sharedCLI(t, 0, &view, "share", "--config", i, "--definition", d, "--target", "compose/hml-01/app", "--expected", version)
	if view.State.Definitions["sample"].MissingSourcePolicy != "" {
		t.Fatal("omitted flag did not restore blocking default")
	}
}

func TestBaseOnlyDefinitionLocalAndShared(t *testing.T) {
	i, d := cliFixture(t, false)
	data, err := os.ReadFile(d)
	if err != nil {
		t.Fatal(err)
	}
	data = []byte(strings.Replace(string(data), "sources: [feature/one]", "sources: []", 1))
	if err := os.WriteFile(d, data, 0600); err != nil {
		t.Fatal(err)
	}
	var out, stderr bytes.Buffer
	if code := execute(context.Background(), []string{"compose", "--config", i, "--definition", d, "--format", "json"}, &out, &stderr); code != 0 {
		t.Fatalf("base-only compose: %d %s %s", code, &out, &stderr)
	}
	sharedCLI(t, 0, nil, "share", "--config", i, "--definition", d, "--target", "compose/hml-01/app", "--expected", "absent")
	var r composition.Report
	sharedCLI(t, 0, &r, "prepare", "--config", i, "--repository", "app", "--composition", "sample")
	if len(r.Snapshot.Inputs) != 1 || len(r.Steps) != 0 || !r.Preserved {
		t.Fatal("base-only definition not preserved")
	}
	sharedCLI(t, 0, nil, "promote", "--config", i, "--repository", "app", "--revision", r.RevisionID, "--expected", r.ControlVersion)
}
