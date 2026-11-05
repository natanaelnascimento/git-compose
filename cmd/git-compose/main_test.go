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

func cliFixture(t *testing.T, conflict bool) (string, string) {
	t.Helper()
	dir := t.TempDir()
	seed, remote := filepath.Join(dir, "seed"), filepath.Join(dir, "remote.git")
	git := func(cwd string, args ...string) string {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = cwd
		for _, item := range os.Environ() {
			if !strings.HasPrefix(item, "GIT_") {
				cmd.Env = append(cmd.Env, item)
			}
		}
		cmd.Env = append(cmd.Env, "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_AUTHOR_NAME=Test", "GIT_AUTHOR_EMAIL=test@example.com", "GIT_COMMITTER_NAME=Test", "GIT_COMMITTER_EMAIL=test@example.com")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("fixture %v: %s", args, out)
		}
		return strings.TrimSpace(string(out))
	}
	write := func(path, text string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	git(dir, "init", "--bare", "--template=", remote)
	git(dir, "init", "--template=", "--initial-branch=main", seed)
	write(filepath.Join(seed, "shared.txt"), "base\n")
	git(seed, "add", ".")
	git(seed, "commit", "-m", "base")
	git(seed, "checkout", "-b", "feature/one")
	write(filepath.Join(seed, "shared.txt"), "source\n")
	git(seed, "add", ".")
	git(seed, "commit", "-m", "source")
	git(seed, "checkout", "main")
	if conflict {
		write(filepath.Join(seed, "shared.txt"), "main\n")
		git(seed, "add", ".")
		git(seed, "commit", "-m", "main")
	}
	git(seed, "push", remote, "--all")
	i, d := filepath.Join(dir, "installation.yaml"), filepath.Join(dir, "definition.yaml")
	// The unselected repository deliberately cannot be accessed.
	write(i, "schemaVersion: 1\nrepositories:\n  - id: unused\n    remote: ./nonexistent.git\n  - id: app\n    remote: ./remote.git\n")
	write(d, "schemaVersion: 1\nid: sample\nrepository: app\nbase: main\nsources: [feature/one]\n")
	return i, d
}

func TestComposeCLIReportsExitCodesAndRetention(t *testing.T) {
	for _, test := range []struct {
		name, keep string
		conflict   bool
		exit       int
		retained   bool
	}{
		{"success retained", "always", false, 0, true},
		{"success cleanup", "on-failure", false, 0, false},
		{"conflict retained", "on-failure", true, 1, true},
		{"conflict cleanup", "never", true, 1, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			i, d := cliFixture(t, test.conflict)
			var out, errOut bytes.Buffer
			copyPath := filepath.Join(filepath.Dir(i), "copy.json")
			exit := execute(context.Background(), []string{"compose", "--config", i, "--definition", d, "--format", "json", "--keep-workspace", test.keep, "--report", copyPath}, &out, &errOut)
			if exit != test.exit {
				t.Fatalf("exit %d want %d; %s\n%s", exit, test.exit, &out, &errOut)
			}
			var r composition.Report
			if err := json.Unmarshal(out.Bytes(), &r); err != nil {
				t.Fatal(err)
			}
			if r.WorkspaceRetained != test.retained {
				t.Fatalf("retention %+v", r)
			}
			_, statErr := os.Stat(r.Workspace)
			if test.retained && statErr != nil || !test.retained && !os.IsNotExist(statErr) {
				t.Fatal("workspace retention mismatch")
			}
			for _, path := range []string{r.ReportPath, copyPath} {
				data, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				if !bytes.Equal(data, out.Bytes()) {
					t.Fatal("saved report differs from JSON output")
				}
				info, _ := os.Stat(path)
				if info.Mode().Perm() != 0600 {
					t.Fatalf("report permissions: %v", info.Mode())
				}
			}
		})
	}
}

func TestCLIInputErrorsDoNotLeakSecretsOrOverwriteFiles(t *testing.T) {
	for _, args := range [][]string{{"wrong"}, {"compose", "--token=PRIVATE-TOKEN"}, {"compose", "--config", "x", "--definition", "y", "--timeout", "PRIVATE-TOKEN"}, {"compose", "--format", "xml"}} {
		var out, errOut bytes.Buffer
		if code := execute(context.Background(), args, &out, &errOut); code != 2 {
			t.Fatalf("exit %d", code)
		}
		if strings.Contains(out.String()+errOut.String(), "PRIVATE-TOKEN") {
			t.Fatal("secret leaked")
		}
	}
	i, d := cliFixture(t, false)
	existing := filepath.Join(filepath.Dir(i), "user.json")
	os.WriteFile(existing, []byte("user data"), 0600)
	var out, errOut bytes.Buffer
	if code := execute(context.Background(), []string{"compose", "--config", i, "--definition", d, "--report", existing}, &out, &errOut); code != 2 {
		t.Fatalf("exit %d", code)
	}
	b, _ := os.ReadFile(existing)
	if string(b) != "user data" {
		t.Fatal("overwrote user file")
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(i), ".git-compose")); !os.IsNotExist(err) {
		t.Fatal("created workspace for invalid input")
	}
}

func TestCLICancellationAndHumanOutput(t *testing.T) {
	i, d := cliFixture(t, false)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	var out, errOut bytes.Buffer
	if code := execute(ctx, []string{"compose", "--config", i, "--definition", d, "--keep-workspace", "never"}, &out, &errOut); code != 130 {
		t.Fatalf("exit %d: %s %s", code, &out, &errOut)
	}
	if !strings.Contains(out.String(), "cancelled") || !strings.Contains(out.String(), "Relatório local:") {
		t.Fatal("missing human cancellation report")
	}
}

func TestTwoRepositoriesCoexistWithoutCrossFetching(t *testing.T) {
	i1, d1 := cliFixture(t, false)
	i2, _ := cliFixture(t, false)
	remote1 := filepath.Join(filepath.Dir(i1), "remote.git")
	remote2 := filepath.Join(filepath.Dir(i2), "remote.git")
	cmd := exec.Command("git", "-c", "core.hooksPath="+os.DevNull, "--git-dir="+remote2, "branch", "-m", "feature/one", "feature/two")
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("rename fixture source: %s", b)
	}
	catalog := "schemaVersion: 1\nrepositories:\n  - id: app\n    remote: " + remote1 + "\n  - id: other\n    remote: " + remote2 + "\n"
	if err := os.WriteFile(i1, []byte(catalog), 0600); err != nil {
		t.Fatal(err)
	}
	d2 := filepath.Join(filepath.Dir(i1), "other.yaml")
	if err := os.WriteFile(d2, []byte("schemaVersion: 1\nid: second\nrepository: other\nbase: main\nsources: [feature/two]\n"), 0600); err != nil {
		t.Fatal(err)
	}
	var reports []composition.Report
	for _, definition := range []string{d1, d2} {
		var out, errOut bytes.Buffer
		if code := execute(context.Background(), []string{"compose", "--config", i1, "--definition", definition, "--format", "json"}, &out, &errOut); code != 0 {
			t.Fatalf("exit %d: %s %s", code, &out, &errOut)
		}
		var r composition.Report
		if err := json.Unmarshal(out.Bytes(), &r); err != nil {
			t.Fatal(err)
		}
		reports = append(reports, r)
	}
	if reports[0].Repository != "app" || reports[1].Repository != "other" || reports[0].Workspace == reports[1].Workspace || reports[1].Snapshot.Inputs[1].Name != "feature/two" {
		t.Fatal("catalog composition isolation failed")
	}
}
