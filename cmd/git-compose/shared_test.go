package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/natanaelnascimento/git-compose/internal/composition"
)

func sharedCLI(t *testing.T, code int, target any, args ...string) {
	t.Helper()
	var out, stderr bytes.Buffer
	got := execute(context.Background(), append(args, "--format", "json"), &out, &stderr)
	if got != code {
		t.Fatalf("%v: code %d want %d: %s %s", args, got, code, &out, &stderr)
	}
	if target != nil {
		if err := json.Unmarshal(out.Bytes(), target); err != nil {
			t.Fatalf("JSON: %v: %s", err, &out)
		}
	}
}

type sharedView struct {
	Version string              `json:"version"`
	State   composition.Control `json:"state"`
}

func TestSharedCLIUsesCanonicalRepositoryAndManualPromotion(t *testing.T) {
	i, d := cliFixture(t, false)
	var view sharedView
	sharedCLI(t, 0, &view, "share", "--config", i, "--definition", d, "--target", "compose/hml-01/app", "--expected", "absent")
	firstVersion := view.Version
	if view.State.RepositoryID == "app" || view.State.Definitions["sample"].Mode != "manual" {
		t.Fatal("missing canonical identity/manual policy")
	}
	// An independent installation can use a different local repository alias.
	other := filepath.Join(filepath.Dir(i), "other-installation.yaml")
	if err := os.WriteFile(other, []byte("schemaVersion: 1\nrepositories:\n  - id: other-alias\n    remote: ./remote.git\nstateDirectory: ./other-state\n"), 0600); err != nil {
		t.Fatal(err)
	}
	sharedCLI(t, 0, &view, "inspect", "--config", other, "--repository", "other-alias")
	if view.Version != firstVersion {
		t.Fatal("different shared state for local alias")
	}
	var r composition.Report
	sharedCLI(t, 0, &r, "prepare", "--config", other, "--repository", "other-alias", "--composition", "sample")
	if !r.Preserved || r.RevisionID != r.RunID || r.Snapshot.DefinitionVersion == "" {
		t.Fatal("candidate not preserved")
	}
	sharedCLI(t, 0, &view, "inspect", "--config", i, "--repository", "app")
	if len(view.State.Targets) != 0 {
		t.Fatal("prepare published without promotion")
	}
	sharedCLI(t, 4, nil, "promote", "--config", i, "--repository", "app", "--revision", r.RevisionID, "--expected", firstVersion)
	sharedCLI(t, 0, &view, "promote", "--config", i, "--repository", "app", "--revision", r.RevisionID, "--expected", r.ControlVersion)
	if view.State.Targets["compose/hml-01/app"].Commit != r.ResultCommit {
		t.Fatal("wrong publication")
	}
	sharedCLI(t, 4, nil, "share", "--config", i, "--definition", d, "--target", "compose/hml-01/app", "--expected", firstVersion)
}

func TestSharedCLIResumesConflictWithoutChangingPublishedState(t *testing.T) {
	i, d := cliFixture(t, true)
	sharedCLI(t, 0, nil, "share", "--config", i, "--definition", d, "--target", "compose/hml-01/app", "--expected", "absent")
	var checkpoint composition.Report
	sharedCLI(t, 1, &checkpoint, "prepare", "--config", i, "--repository", "app", "--composition", "sample")
	if !checkpoint.Preserved {
		t.Fatal("conflict not preserved")
	}
	if err := os.WriteFile(filepath.Join(checkpoint.Workspace, "shared.txt"), []byte("resolved\n"), 0600); err != nil {
		t.Fatal(err)
	}
	git := func(args ...string) string {
		t.Helper()
		prefix := []string{"-c", "core.hooksPath=" + os.DevNull, "-c", "commit.gpgsign=false", "-c", "user.name=Resolver", "-c", "user.email=resolver@example.com"}
		cmd := exec.Command("git", append(prefix, args...)...)
		cmd.Dir = checkpoint.Workspace
		for _, item := range os.Environ() {
			if !strings.HasPrefix(item, "GIT_") {
				cmd.Env = append(cmd.Env, item)
			}
		}
		cmd.Env = append(cmd.Env, "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+os.DevNull)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("resolve: %s", out)
		}
		return strings.TrimSpace(string(out))
	}
	git("add", "shared.txt")
	git("commit", "-m", "resolve")
	sha := git("rev-parse", "HEAD")
	sharedCLI(t, 4, nil, "resume", "--config", i, "--repository", "app", "--revision", checkpoint.RevisionID, "--resolution-repository", checkpoint.Workspace, "--resolution-commit", checkpoint.LastValidCommit)
	var resumed composition.Report
	sharedCLI(t, 0, &resumed, "resume", "--config", i, "--repository", "app", "--revision", checkpoint.RevisionID, "--resolution-repository", checkpoint.Workspace, "--resolution-commit", sha)
	if !resumed.Preserved || resumed.ResultCommit != sha || resumed.Steps[0].State != "resolved" {
		t.Fatal("invalid resumed report")
	}
	var view sharedView
	sharedCLI(t, 0, &view, "inspect", "--config", i, "--repository", "app")
	if len(view.State.Targets) != 0 || view.State.Revisions[resumed.RevisionID].ParentRevision != checkpoint.RevisionID {
		t.Fatal("resume changed publication or lost checkpoint")
	}
}

func TestSharedCLIRejectsMalformedArgumentsWithoutLeakingValues(t *testing.T) {
	for _, args := range [][]string{
		{"share", "--expected", "PRIVATE-TOKEN"},
		{"promote", "--revision", "PRIVATE-TOKEN"},
		{"resume", "--resolution-commit", "PRIVATE-TOKEN"},
		{"inspect", "--token", "PRIVATE-TOKEN"},
		{"reconcile", "--token", "PRIVATE-TOKEN"},
		{"reconcile", "--composition", "PRIVATE-TOKEN"},
	} {
		var out, stderr bytes.Buffer
		if code := execute(context.Background(), args, &out, &stderr); code != 2 {
			t.Fatalf("code %d", code)
		}
		if strings.Contains(out.String()+stderr.String(), "PRIVATE-TOKEN") {
			t.Fatal("argument value leaked")
		}
	}
}
