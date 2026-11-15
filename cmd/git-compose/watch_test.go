package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/natanaelnascimento/git-compose/internal/composition"
)

type watchWriter struct {
	pending []byte
	onEvent func(watchEvent)
}

func (w *watchWriter) Write(p []byte) (int, error) {
	w.pending = append(w.pending, p...)
	for {
		line, rest, found := bytes.Cut(w.pending, []byte{'\n'})
		if !found {
			return len(p), nil
		}
		var event watchEvent
		if err := json.Unmarshal(line, &event); err != nil {
			return 0, err
		}
		w.pending = rest
		w.onEvent(event)
	}
}

func watchGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-c", "core.hooksPath=" + os.DevNull, "-c", "commit.gpgsign=false"}, args...)...)
	cmd.Dir = dir
	for _, item := range os.Environ() {
		if !strings.HasPrefix(item, "GIT_") {
			cmd.Env = append(cmd.Env, item)
		}
	}
	cmd.Env = append(cmd.Env, "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_AUTHOR_NAME=Test", "GIT_AUTHOR_EMAIL=test@example.com", "GIT_COMMITTER_NAME=Test", "GIT_COMMITTER_EMAIL=test@example.com")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git fixture: %v: %s", err, out)
	}
	return strings.TrimSpace(string(out))
}

func runWatchCLI(t *testing.T, config string, onEvent func(watchEvent, context.CancelFunc)) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	writer := &watchWriter{onEvent: func(event watchEvent) { onEvent(event, cancel) }}
	var stderr bytes.Buffer
	code := execute(ctx, []string{"watch", "--config", config, "--repository", "app", "--composition", "sample", "--interval", "1s", "--jitter", "0", "--format", "json"}, writer, &stderr)
	if code != 130 || len(writer.pending) != 0 || stderr.Len() != 0 {
		t.Fatalf("exit=%d partial=%q stderr=%s", code, writer.pending, &stderr)
	}
}

func TestWatchReadsFreshControlDeduplicatesAndPreservesPublication(t *testing.T) {
	i, d := cliFixture(t, false)
	sharedCLI(t, 0, nil, "share", "--config", i, "--definition", d, "--target", "compose/hml-01/app", "--expected", "absent")
	dir := filepath.Dir(i)
	seed, remote := filepath.Join(dir, "seed"), filepath.Join(dir, "remote.git")
	userBefore := watchGit(t, seed, "status", "--porcelain=v1", "--branch")
	var events []watchEvent
	var refs, source string
	runWatchCLI(t, i, func(event watchEvent, cancel context.CancelFunc) {
		events = append(events, event)
		if event.Round != len(events) || (event.ExitCode != 0 && event.Round != 5) || event.Report == nil {
			t.Fatalf("unexpected event %+v", event)
		}
		r := event.Report
		if r.ReportPath == "" {
			t.Fatal("round report was not saved")
		}
		if _, err := os.Stat(r.ReportPath); err != nil {
			t.Fatal(err)
		}
		switch event.Round {
		case 1:
			refs = watchGit(t, remote, "show-ref")
		case 2:
			if !r.Reconciliation.Reused || refs != watchGit(t, remote, "show-ref") {
				t.Fatal("unchanged round wrote refs")
			}
			watchGit(t, seed, "checkout", "feature/one")
			if err := os.WriteFile(filepath.Join(seed, "new.txt"), []byte("new source\n"), 0600); err != nil {
				t.Fatal(err)
			}
			watchGit(t, seed, "add", "new.txt")
			watchGit(t, seed, "commit", "-m", "advance source")
			source = watchGit(t, seed, "rev-parse", "HEAD")
			watchGit(t, seed, "push", remote, "feature/one")
			watchGit(t, seed, "checkout", "main")
		case 3:
			if r.Reconciliation.Reused || r.Snapshot.Inputs[1].SHA != source || r.Reconciliation.Changes[1].State != "advanced" {
				t.Fatal("source update was not reconciled")
			}
			sharedCLI(t, 0, nil, "share", "--config", i, "--definition", d, "--target", "compose/hml-01/app", "--expected", r.ControlVersion)
		case 4:
			if r.Reconciliation.Reused || r.Snapshot.DefinitionVersion == events[2].Report.Snapshot.DefinitionVersion {
				t.Fatal("definition version was not reloaded")
			}
			refs = watchGit(t, remote, "show-ref")
			watchGit(t, remote, "update-ref", "-d", "refs/heads/feature/one")
		case 5:
			if event.ExitCode != 4 || r.State != "blocked" || r.Preserved || event.NextDelay != "1s" {
				t.Fatal("missing source was not blocked at normal interval")
			}
			watchGit(t, remote, "update-ref", "refs/heads/feature/one", source)
			if refs != watchGit(t, remote, "show-ref") {
				t.Fatal("blocked round wrote canonical state")
			}
		case 6:
			if !r.Reconciliation.Reused || r.RevisionID != events[3].Report.RevisionID {
				t.Fatal("restored source did not reuse revision")
			}
			cancel()
		default:
			t.Fatal("unexpected extra round")
		}
	})
	if len(events) != 6 {
		t.Fatalf("completed %d rounds", len(events))
	}
	for j, a := range events {
		for _, b := range events[j+1:] {
			if a.Report.RunID == b.Report.RunID || a.Report.Workspace == b.Report.Workspace {
				t.Fatal("rounds shared a workspace")
			}
		}
	}
	var view sharedView
	sharedCLI(t, 0, &view, "inspect", "--config", i, "--repository", "app")
	if len(view.State.Revisions) != 3 || len(view.State.Targets) != 0 || watchGit(t, seed, "status", "--porcelain=v1", "--branch") != userBefore {
		t.Fatal("duplicate revision, automatic publication or user checkout altered")
	}
}

func TestWatchRetriesTransportFailureWithFreshRound(t *testing.T) {
	i, d := cliFixture(t, false)
	sharedCLI(t, 0, nil, "share", "--config", i, "--definition", d, "--target", "compose/hml-01/app", "--expected", "absent")
	remote := filepath.Join(filepath.Dir(i), "remote.git")
	rounds := 0
	runWatchCLI(t, i, func(event watchEvent, cancel context.CancelFunc) {
		rounds++
		switch event.Round {
		case 1:
			if err := os.Rename(remote, remote+".offline"); err != nil {
				t.Fatal(err)
			}
		case 2:
			if event.ExitCode != 3 || event.Failure.Code != "git_failed" || event.Report != nil || event.NextDelay != "2s" {
				t.Fatalf("transport failure misclassified: %+v", event)
			}
			if err := os.Rename(remote+".offline", remote); err != nil {
				t.Fatal(err)
			}
		case 3:
			if event.ExitCode != 0 || !event.Report.Reconciliation.Reused || event.NextDelay != "1s" {
				t.Fatal("transport recovery did not reset backoff")
			}
			cancel()
		default:
			t.Fatal("unexpected extra round")
		}
	})
	if rounds != 3 {
		t.Fatalf("rounds %d", rounds)
	}
}

func TestWatchKeepsCheckingConflictWithoutNewCheckpoint(t *testing.T) {
	i, d := cliFixture(t, true)
	sharedCLI(t, 0, nil, "share", "--config", i, "--definition", d, "--target", "compose/hml-01/app", "--expected", "absent")
	var first string
	runWatchCLI(t, i, func(event watchEvent, cancel context.CancelFunc) {
		if event.ExitCode != 1 || event.Report == nil || !event.Report.Preserved || event.NextDelay != "1s" {
			t.Fatalf("unexpected conflict event %+v", event)
		}
		if event.Round == 1 {
			first = event.Report.RevisionID
		} else {
			if event.Round != 2 || event.Report.RevisionID != first || !event.Report.Reconciliation.Reused {
				t.Fatal("checkpoint duplicated")
			}
			cancel()
		}
	})
}

func TestWatchFailurePolicy(t *testing.T) {
	for _, code := range []string{"concurrent_update", "outcome_unknown", "revision_mismatch", "atomic_required", "report_write", "invalid_input", "local_failure"} {
		if continueWatching(watchEvent{ExitCode: 3, Failure: &composition.Failure{Code: code}}) {
			t.Fatalf("unsafe automatic retry for %s", code)
		}
	}
	for _, code := range []string{"missing_branch", "missing_definition", "git_failed", "timeout", "snapshot_changed"} {
		if !continueWatching(watchEvent{ExitCode: 3, Failure: &composition.Failure{Code: code}}) {
			t.Fatalf("recoverable round stopped for %s", code)
		}
	}
	if watchFailure(context.DeadlineExceeded).Code != "timeout" || watchFailure(context.Canceled).Code != "cancelled" {
		t.Fatal("context error classification")
	}
}

type failedWatchWriter struct{}

func (failedWatchWriter) Write([]byte) (int, error) { return 0, errors.New("closed output") }

func TestWatchValidationCancellationAndOutputFailure(t *testing.T) {
	for _, options := range [][]string{
		{"--token", "PRIVATE-TOKEN"}, {"--interval", "PRIVATE-TOKEN"}, {"--interval", "0"},
		{"--interval", "500ms"}, {"--interval", "10m"}, {"--max-backoff", "0"},
		{"--jitter", "NaN"}, {"--jitter", "1"}, {"--jitter", "-0.1"}, {"--timeout", "0"},
	} {
		var out, stderr bytes.Buffer
		args := append([]string{"watch", "--config", "absent", "--repository", "app", "--composition", "sample"}, options...)
		if code := execute(context.Background(), args, &out, &stderr); code != 2 {
			t.Fatalf("%v: exit %d", options, code)
		}
		if strings.Contains(out.String()+stderr.String(), "PRIVATE-TOKEN") {
			t.Fatal("argument leaked")
		}
	}
	i, d := cliFixture(t, false)
	args := []string{"watch", "--config", i, "--repository", "app", "--composition", "sample"}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if code := execute(ctx, args, io.Discard, io.Discard); code != 130 {
		t.Fatalf("cancelled watch exit %d", code)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(i), ".git-compose")); !os.IsNotExist(err) {
		t.Fatal("cancelled watch created state")
	}
	sharedCLI(t, 0, nil, "share", "--config", i, "--definition", d, "--target", "compose/hml-01/app", "--expected", "absent")
	if code := execute(context.Background(), args, failedWatchWriter{}, io.Discard); code != 3 {
		t.Fatalf("broken output exit %d", code)
	}
}
