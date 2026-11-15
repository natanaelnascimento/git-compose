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

func TestAutomaticCLIOptInAndManualDefault(t *testing.T) {
	i, d := cliFixture(t, false)
	var view sharedView
	sharedCLI(t, 0, &view, "share", "--config", i, "--definition", d, "--target", "compose/hml-01/app", "--mode", "automatic", "--expected", "absent")
	if view.State.Definitions["sample"].Mode != "automatic" {
		t.Fatal("automatic policy not canonical")
	}
	var prepared composition.Report
	sharedCLI(t, 0, &prepared, "prepare", "--config", i, "--repository", "app", "--composition", "sample")
	sharedCLI(t, 0, &view, "inspect", "--config", i, "--repository", "app")
	if len(view.State.Targets) != 0 {
		t.Fatal("prepare automatically published")
	}
	var published composition.Report
	sharedCLI(t, 0, &published, "reconcile", "--config", i, "--repository", "app", "--composition", "sample")
	if published.RevisionID != prepared.RevisionID || !published.Reconciliation.Reused || published.Reconciliation.Publication.State != "promoted" {
		t.Fatal("ready preserved revision not promoted")
	}
	data, err := os.ReadFile(published.ReportPath)
	if err != nil || !bytes.Contains(data, []byte(`"promoted"`)) {
		t.Fatal("publication evidence not persisted locally")
	}
	sharedCLI(t, 0, &view, "share", "--config", i, "--definition", d, "--target", "compose/hml-01/app", "--expected", published.ControlVersion)
	if view.State.Definitions["sample"].Mode != "manual" {
		t.Fatal("omitted mode did not default to manual")
	}
	version := view.Version
	var out, stderr bytes.Buffer
	if code := execute(context.Background(), []string{"share", "--config", i, "--definition", d, "--target", "compose/hml-01/app", "--expected", version, "--mode", "PRIVATE-TOKEN"}, &out, &stderr); code != 2 || strings.Contains(stderr.String(), "PRIVATE-TOKEN") {
		t.Fatal("invalid mode accepted or exposed")
	}
	sharedCLI(t, 0, &view, "inspect", "--config", i, "--repository", "app")
	if view.Version != version {
		t.Fatal("invalid mode mutated control")
	}
}

func TestWatchAutomaticPromotesOnceAndStopsWhenHistoryDiverges(t *testing.T) {
	i, d := cliFixture(t, false)
	sharedCLI(t, 0, nil, "share", "--config", i, "--definition", d, "--target", "compose/hml-01/app", "--mode", "automatic", "--expected", "absent")
	seed, remote := filepath.Join(filepath.Dir(i), "seed"), filepath.Join(filepath.Dir(i), "remote.git")
	var refs, commit string
	runWatchCLI(t, i, func(event watchEvent, cancel context.CancelFunc) {
		if event.ExitCode != 0 || event.Report == nil {
			t.Fatalf("unexpected watch event: %+v", event)
		}
		p := event.Report.Reconciliation.Publication
		if event.Round == 1 {
			if p == nil || p.State != "promoted" {
				t.Fatal("watch did not promote automatic composition")
			}
			refs = watchGit(t, remote, "show-ref")
			commit = event.Report.ResultCommit
		} else {
			if p.State != "unchanged" || refs != watchGit(t, remote, "show-ref") {
				t.Fatal("watch republished unchanged snapshot")
			}
			cancel()
		}
	})
	watchGit(t, seed, "checkout", "feature/one")
	watchGit(t, seed, "reset", "--hard", "main")
	if err := os.WriteFile(filepath.Join(seed, "rewritten.txt"), []byte("different history\n"), 0600); err != nil {
		t.Fatal(err)
	}
	watchGit(t, seed, "add", "rewritten.txt")
	watchGit(t, seed, "commit", "-m", "rewrite source")
	watchGit(t, seed, "push", "--force", remote, "feature/one")
	var event watchEvent
	writer := &watchWriter{onEvent: func(e watchEvent) { event = e }}
	var stderr bytes.Buffer
	code := execute(context.Background(), []string{"watch", "--config", i, "--repository", "app", "--composition", "sample", "--format", "json"}, writer, &stderr)
	if code != 4 || event.Round != 1 || event.NextDelay != "" || event.Failure.Code != "automatic_blocked" || stderr.Len() != 0 {
		t.Fatalf("blocked watch continued: %d %+v %s", code, event, &stderr)
	}
	if watchGit(t, remote, "rev-parse", "refs/heads/compose/hml-01/app") != commit {
		t.Fatal("divergent watch changed publication")
	}
}
