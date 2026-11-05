package gitcli

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/natanaelnascimento/git-compose/internal/composition"
)

type fixture struct {
	t                  *testing.T
	root, seed, remote string
	env                []string
}

func newFixture(t *testing.T, format string) *fixture {
	t.Helper()
	root := t.TempDir()
	f := &fixture{t: t, root: root, seed: filepath.Join(root, "seed"), remote: filepath.Join(root, "remote.git")}
	f.env = append(baseEnvironment(),
		"GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+os.DevNull,
		"GIT_AUTHOR_NAME=Test", "GIT_AUTHOR_EMAIL=test@example.com",
		"GIT_COMMITTER_NAME=Test", "GIT_COMMITTER_EMAIL=test@example.com",
		"GIT_AUTHOR_DATE=2026-01-01T00:00:00Z", "GIT_COMMITTER_DATE=2026-01-01T00:00:00Z",
	)
	f.git(root, "init", "--bare", "--template=", "--object-format="+format, f.remote)
	f.git(root, "init", "--template=", "--object-format="+format, "--initial-branch=main", f.seed)
	f.write("shared.txt", "base\n")
	f.commit("base")
	f.push()
	return f
}

func (f *fixture) git(dir string, args ...string) string {
	f.t.Helper()
	args = append([]string{"-c", "core.hooksPath=" + os.DevNull, "-c", "commit.gpgsign=false", "-c", "core.autocrlf=false"}, args...)
	cmd := exec.Command("git", args...)
	cmd.Dir, cmd.Env = dir, f.env
	out, err := cmd.CombinedOutput()
	if err != nil {
		f.t.Fatalf("fixture git %v: %s (%v)", args, out, err)
	}
	return strings.TrimSpace(string(out))
}

func (f *fixture) write(name, content string) {
	f.t.Helper()
	if err := os.WriteFile(filepath.Join(f.seed, name), []byte(content), 0600); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fixture) commit(message string) string {
	f.git(f.seed, "add", "--all")
	f.git(f.seed, "commit", "-m", message)
	return f.git(f.seed, "rev-parse", "HEAD")
}

func (f *fixture) branch(name, from, file, content string) string {
	f.git(f.seed, "checkout", "-b", name, from)
	f.write(file, content)
	return f.commit(name)
}

func (f *fixture) push() { f.git(f.seed, "push", f.remote, "--all") }

func (f *fixture) client() *Client {
	f.t.Helper()
	dir, err := os.MkdirTemp(f.root, "run-")
	if err != nil {
		f.t.Fatal(err)
	}
	return New(dir)
}

func (f *fixture) run(client *Client, sources ...string) composition.Report {
	return composition.Run(context.Background(), client, composition.Request{
		RunID: "test-run", Remote: f.remote, Workspace: client.directory,
		Definition: composition.Definition{SchemaVersion: 1, ID: "sample", Repository: "app", Base: "main", Sources: sources},
	})
}

func requireReady(t *testing.T, r composition.Report) {
	t.Helper()
	if r.State != "ready" {
		t.Fatalf("expected ready, got %s: %+v", r.State, r.Failure)
	}
}

func assertParents(t *testing.T, f *fixture, dir, commit string, expected ...string) {
	t.Helper()
	parents := strings.Fields(f.git(dir, "show", "-s", "--format=%P", commit))
	if strings.Join(parents, " ") != strings.Join(expected, " ") {
		t.Fatalf("parents %v; want %v", parents, expected)
	}
}

func TestOrderedMergesSnapshotAndRebuild(t *testing.T) {
	f := newFixture(t, "sha1")
	base := f.git(f.seed, "rev-parse", "main")
	one := f.branch("feature/one", "main", "one.txt", "one\n")
	two := f.branch("feature/two", "main", "two.txt", "two\n")
	f.git(f.seed, "branch", "feature/integrated", "main")
	f.push()
	f.git(f.seed, "checkout", "main")
	f.write("staged.txt", "staged\n")
	f.git(f.seed, "add", "staged.txt")
	f.write("shared.txt", "local dirty\n")
	f.write("untracked.txt", "untouched\n")
	indexBefore, _ := os.ReadFile(filepath.Join(f.seed, ".git", "index"))
	refsBefore := f.git(f.remote, "show-ref")
	headBefore := f.git(f.seed, "symbolic-ref", "HEAD")
	client := f.client()
	r := f.run(client, "feature/one", "feature/two", "feature/integrated")
	requireReady(t, r)
	if len(r.Steps) != 3 || r.Steps[0].State != "merged" || r.Steps[2].State != "unchanged" {
		t.Fatalf("steps: %+v", r.Steps)
	}
	if r.Snapshot.Inputs[0].SHA != base || r.Snapshot.Inputs[1].SHA != one || r.Snapshot.Inputs[2].SHA != two {
		t.Fatalf("incorrect snapshot: %+v", r.Snapshot)
	}
	assertParents(t, f, client.directory, r.Steps[0].After, base, one)
	assertParents(t, f, client.directory, r.Steps[1].After, r.Steps[0].After, two)
	if f.git(client.directory, "show", "HEAD:one.txt") != "one" || f.git(client.directory, "show", "HEAD:two.txt") != "two" {
		t.Fatal("incorrect composed tree")
	}
	if r.ResultTree != f.git(client.directory, "rev-parse", "HEAD^{tree}") {
		t.Fatal("incorrect reported tree")
	}
	if refsBefore != f.git(f.remote, "show-ref") || headBefore != f.git(f.seed, "symbolic-ref", "HEAD") {
		t.Fatal("input refs changed")
	}
	indexAfter, _ := os.ReadFile(filepath.Join(f.seed, ".git", "index"))
	if !bytes.Equal(indexBefore, indexAfter) {
		t.Fatal("user index changed")
	}
	for name, expected := range map[string]string{"shared.txt": "local dirty\n", "staged.txt": "staged\n", "untracked.txt": "untouched\n"} {
		b, _ := os.ReadFile(filepath.Join(f.seed, name))
		if string(b) != expected {
			t.Fatalf("user file changed: %q", name)
		}
	}
	// Removing a source must rebuild from the base, excluding its old content.
	rebuilt := f.client()
	r2 := f.run(rebuilt, "feature/two")
	requireReady(t, r2)
	if _, err := os.Stat(filepath.Join(rebuilt.directory, "one.txt")); !os.IsNotExist(err) {
		t.Fatal("removed source leaked into rebuild")
	}
	assertParents(t, f, rebuilt.directory, r2.ResultCommit, base, two)
	reversed := f.client()
	r3 := f.run(reversed, "feature/two", "feature/one")
	requireReady(t, r3)
	assertParents(t, f, reversed.directory, r3.Steps[0].After, base, two)
	assertParents(t, f, reversed.directory, r3.Steps[1].After, r3.Steps[0].After, one)
	// Advancing both the base and a source must capture their new SHAs.
	f.git(f.seed, "reset", "--hard", "main")
	f.git(f.seed, "clean", "-fd")
	f.write("base-next.txt", "base next\n")
	newBase := f.commit("advance base")
	f.git(f.seed, "checkout", "feature/two")
	f.write("two.txt", "two updated\n")
	newSource := f.commit("advance source")
	f.push()
	updated := f.client()
	r4 := f.run(updated, "feature/two")
	requireReady(t, r4)
	if r4.Snapshot.Inputs[0].SHA != newBase || r4.Snapshot.Inputs[1].SHA != newSource {
		t.Fatal("reused old snapshot")
	}
	assertParents(t, f, updated.directory, r4.ResultCommit, newBase, newSource)
	if f.git(updated.directory, "show", "HEAD:two.txt") != "two updated" || f.git(updated.directory, "show", "HEAD:base-next.txt") != "base next" {
		t.Fatal("rebuild missed updated inputs")
	}
}

func TestConflictStopsBeforeLaterSources(t *testing.T) {
	f := newFixture(t, "sha1")
	path := "name with spaces\nand\ttabs.txt"
	f.write(path, "base\n")
	f.commit("conflict base")
	f.branch("one", "main", path, "one\n")
	f.branch("two", "main", path, "two\n")
	f.branch("three", "main", "never.txt", "never\n")
	f.push()
	before := f.git(f.remote, "show-ref")
	client := f.client()
	r := f.run(client, "one", "two", "three")
	if r.State != "awaiting_resolution" || r.Failure != nil || len(r.Steps) != 2 {
		t.Fatalf("unexpected conflict report: %+v", r)
	}
	if len(r.Steps[1].Conflicts) != 1 || r.Steps[1].Conflicts[0] != path {
		t.Fatalf("incorrect conflict paths: %#v", r.Steps[1].Conflicts)
	}
	if r.LastValidCommit != r.Steps[0].After || r.ResultCommit != "" || r.ResultTree != "" {
		t.Fatal("incorrect checkpoint/result")
	}
	if f.git(client.directory, "rev-parse", "HEAD") != r.LastValidCommit {
		t.Fatal("HEAD moved past checkpoint")
	}
	if _, err := os.Stat(filepath.Join(client.directory, "never.txt")); !os.IsNotExist(err) {
		t.Fatal("applied source after conflict")
	}
	if before != f.git(f.remote, "show-ref") {
		t.Fatal("remote changed")
	}
}

func TestOperationalFailureIsNotMissingOrConflict(t *testing.T) {
	f := newFixture(t, "sha1")
	f.branch("one", "main", "one.txt", "one\n")
	f.push()
	r := f.run(f.client(), "missing")
	if r.State != "blocked" || r.Failure.Code != "missing_branch" {
		t.Fatalf("missing: %+v", r)
	}
	c := f.client()
	r = composition.Run(context.Background(), c, composition.Request{Remote: filepath.Join(f.root, "not-a-remote"), Definition: composition.Definition{SchemaVersion: 1, ID: "a", Repository: "app", Base: "main", Sources: []string{"one"}}})
	if r.State != "failed" || r.Failure.Code != "git_failed" {
		t.Fatalf("unavailable remote: %+v", r)
	}
	f.git(f.seed, "checkout", "--orphan", "unrelated")
	f.git(f.seed, "rm", "-rf", ".")
	f.write("unrelated.txt", "unrelated\n")
	f.commit("unrelated")
	f.push()
	r = f.run(f.client(), "unrelated")
	if r.State != "failed" || r.Failure.Code != "unrelated_history" || r.LastValidCommit == "" {
		t.Fatalf("unrelated: %+v", r)
	}
}

func TestSHA256AndConcurrentRuns(t *testing.T) {
	for _, format := range []string{"sha1", "sha256"} {
		t.Run(format, func(t *testing.T) {
			f := newFixture(t, format)
			f.branch("one", "main", "one.txt", "one\n")
			f.push()
			clients := []*Client{f.client(), f.client()}
			reports := make([]composition.Report, 2)
			var wg sync.WaitGroup
			for i := range clients {
				wg.Add(1)
				go func(i int) { defer wg.Done(); reports[i] = f.run(clients[i], "one") }(i)
			}
			wg.Wait()
			for i, r := range reports {
				requireReady(t, r)
				if r.Snapshot.ObjectFormat != format || f.git(clients[i].directory, "show", "HEAD:one.txt") != "one" {
					t.Fatal("incorrect format/tree")
				}
			}
			if clients[0].directory == clients[1].directory {
				t.Fatal("shared workspace")
			}
		})
	}
}

func TestRepositoryAndInheritedScriptsNeverRun(t *testing.T) {
	f := newFixture(t, "sha1")
	f.write(".gitattributes", "shared.txt merge=evil filter=evil\n")
	f.commit("attributes")
	f.branch("one", "main", "shared.txt", "one\n")
	f.branch("two", "main", "shared.txt", "two\n")
	f.push()
	f.git(f.seed, "config", "url."+filepath.Join(f.root, "wrong-remote")+".insteadOf", f.remote)
	f.git(f.seed, "config", "credential.helper", "SHOULD-NOT-IMPORT")
	sentinel := filepath.Join(f.root, "SCRIPT-RAN")
	script := filepath.Join(f.root, "evil")
	if err := os.WriteFile(script, []byte("#!/bin/sh\ntouch '"+sentinel+"'\nexit 0\n"), 0700); err != nil {
		t.Fatal(err)
	}
	hooks := filepath.Join(f.root, "hooks")
	os.Mkdir(hooks, 0700)
	for _, name := range []string{"pre-commit", "post-checkout", "post-merge", "prepare-commit-msg", "reference-transaction", "pre-push"} {
		b, _ := os.ReadFile(script)
		if err := os.WriteFile(filepath.Join(hooks, name), b, 0700); err != nil {
			t.Fatal(err)
		}
	}
	xdg := filepath.Join(f.root, "xdg")
	os.MkdirAll(filepath.Join(xdg, "git"), 0700)
	global := fmt.Sprintf("[core]\n hooksPath = %s\n fsmonitor = %s\n[merge \"evil\"]\n driver = %s\n[filter \"evil\"]\n process = %s\n required = true\n[commit]\n gpgsign = true\n[gpg]\n program = %s\n[credential]\n helper = ignored-for-local-transport\n", hooks, script, script, script, script)
	if err := os.WriteFile(filepath.Join(xdg, "git", "config"), []byte(global), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("XDG_CONFIG_HOME", xdg)
	t.Setenv("GIT_DIR", filepath.Join(f.seed, ".git"))
	t.Setenv("GIT_WORK_TREE", f.seed)
	t.Setenv("GIT_INDEX_FILE", filepath.Join(f.root, "foreign-index"))
	t.Setenv("GIT_CONFIG_COUNT", "1")
	t.Setenv("GIT_CONFIG_KEY_0", "core.fsmonitor")
	t.Setenv("GIT_CONFIG_VALUE_0", script)
	runDir, err := os.MkdirTemp(f.seed, "run-")
	if err != nil {
		t.Fatal(err)
	}
	client := New(runDir)
	r := f.run(client, "one", "two")
	if r.State != "awaiting_resolution" {
		t.Fatalf("expected normal text conflict, got %+v", r)
	}
	share(t, f, "one", "two")
	_, sharedReport, _ := prepareShared(t, f)
	if sharedReport.State != "awaiting_resolution" {
		t.Fatal("shared composition used external merge behavior")
	}
	if _, err := os.Stat(sentinel); !os.IsNotExist(err) {
		t.Fatal("external script executed")
	}
	if _, err := os.Stat(filepath.Join(f.root, "foreign-index")); !os.IsNotExist(err) {
		t.Fatal("inherited index used")
	}
	if len(client.auth) == 0 {
		t.Fatal("credential helper was not imported for transport")
	}
	for _, setting := range client.auth {
		if setting.value == "SHOULD-NOT-IMPORT" {
			t.Fatal("imported authentication from surrounding checkout")
		}
	}
}

func quoteShell(s string) string { return "'" + strings.ReplaceAll(s, "'", "'\\''") + "'" }

func (f *fixture) wrapper(body string) string {
	f.t.Helper()
	realGit, err := exec.LookPath("git")
	if err != nil {
		f.t.Fatal(err)
	}
	path := filepath.Join(f.root, "git-wrapper")
	script := "#!/bin/sh\n" + body + "\nexec " + quoteShell(realGit) + " \"$@\"\n"
	if err := os.WriteFile(path, []byte(script), 0700); err != nil {
		f.t.Fatal(err)
	}
	return path
}

func TestSnapshotRaceRetriesAndNeverFallsBack(t *testing.T) {
	for _, continuous := range []bool{false, true} {
		t.Run(strconv.FormatBool(continuous), func(t *testing.T) {
			f := newFixture(t, "sha1")
			old := f.branch("one", "main", "one.txt", "old\n")
			f.push()
			f.write("one.txt", "new\n")
			next := f.commit("next")
			f.git(f.seed, "push", f.remote, "HEAD:refs/heads/next")
			realGit, _ := exec.LookPath("git")
			update := quoteShell(realGit) + " --git-dir=" + quoteShell(f.remote) + " update-ref refs/heads/one "
			marker := filepath.Join(f.root, "fetch-marker")
			body := "if [ \"$1\" = fetch ]; then\n"
			if continuous {
				body += " current=$(" + quoteShell(realGit) + " --git-dir=" + quoteShell(f.remote) + " rev-parse refs/heads/one)\n if [ \"$current\" = " + quoteShell(old) + " ]; then " + update + quoteShell(next) + "; else " + update + quoteShell(old) + "; fi\n"
			} else {
				body += " if [ ! -f " + quoteShell(marker) + " ]; then\n " + update + quoteShell(next) + "\n fi\n"
			}
			body += " printf x >> " + quoteShell(marker) + "\nfi\n"
			client := f.client()
			client.executable = f.wrapper(body)
			r := f.run(client, "one")
			count, _ := os.ReadFile(marker)
			if continuous {
				if r.State != "failed" || r.Failure.Code != "snapshot_changed" || len(count) != 3 || r.Snapshot != nil {
					t.Fatalf("unbounded/stale snapshot: %+v (%d fetches)", r, len(count))
				}
			} else {
				requireReady(t, r)
				if r.Snapshot.Inputs[1].SHA != next || len(count) != 2 || f.git(client.directory, "show", "HEAD:one.txt") != "new" {
					t.Fatal("did not recapture snapshot")
				}
			}
		})
	}
}

func TestCancellationStopsGitAndChild(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("process-state assertion uses Linux /proc")
	}
	f := newFixture(t, "sha1")
	f.branch("one", "main", "one.txt", "one\n")
	f.push()
	pidFile := filepath.Join(f.root, "child-pid")
	client := f.client()
	client.executable = f.wrapper("if [ \"$1\" = fetch ]; then\n sleep 60 &\n printf '%s' \"$!\" > " + quoteShell(pidFile) + "\n wait\nfi\n")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan composition.Report, 1)
	go func() {
		done <- composition.Run(ctx, client, composition.Request{Remote: f.remote, Workspace: client.directory, Definition: composition.Definition{SchemaVersion: 1, ID: "a", Repository: "app", Base: "main", Sources: []string{"one"}}})
	}()
	deadline := time.Now().Add(5 * time.Second)
	var pid int
	for time.Now().Before(deadline) {
		b, _ := os.ReadFile(pidFile)
		pid, _ = strconv.Atoi(string(b))
		if pid > 0 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if pid == 0 {
		t.Fatal("blocking Git process did not start")
	}
	cancel()
	select {
	case r := <-done:
		if r.State != "cancelled" {
			t.Fatalf("not cancelled: %+v", r)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("Git did not stop after cancellation")
	}
	deadline = time.Now().Add(time.Second)
	for {
		stat, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
		if os.IsNotExist(err) {
			break
		}
		_, rest, _ := strings.Cut(string(stat), ") ")
		if strings.HasPrefix(rest, "Z ") || strings.HasPrefix(rest, "X ") {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("Git child still running: %s", rest)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestTransportErrorsAreRedactedAndTimeoutIsDistinct(t *testing.T) {
	f := newFixture(t, "sha1")
	f.branch("one", "main", "one.txt", "one\n")
	f.push()
	client := f.client()
	client.executable = f.wrapper("if [ \"$1\" = ls-remote ]; then\n printf '%s' 'https://user:PRIVATE-TOKEN@example.com/repo: denied' >&2\n exit 128\nfi\n")
	r := f.run(client, "one")
	b, _ := json.Marshal(r)
	if r.State != "failed" || r.Failure.Code != "git_failed" || bytes.Contains(b, []byte("PRIVATE-TOKEN")) {
		t.Fatalf("transport error not safely reported: %s", b)
	}
	ctx, cancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer cancel()
	r = composition.Run(ctx, f.client(), composition.Request{Remote: f.remote, Definition: composition.Definition{SchemaVersion: 1, ID: "a", Repository: "app", Base: "main", Sources: []string{"one"}}})
	if r.State != "failed" || r.Failure.Code != "timeout" {
		t.Fatalf("timeout: %+v", r)
	}
}
