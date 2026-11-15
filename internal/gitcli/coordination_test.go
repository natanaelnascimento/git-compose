package gitcli

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/natanaelnascimento/git-compose/internal/composition"
)

var sharedContext = context.Background()

func readControl(t *testing.T, f *fixture, g *Client) composition.Control {
	t.Helper()
	c, err := g.ReadControl(sharedContext, f.remote)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func share(t *testing.T, f *fixture, sources ...string) composition.Control {
	t.Helper()
	g := f.client()
	c := readControl(t, f, g)
	d := composition.Definition{SchemaVersion: 1, ID: "sample", Repository: "local-alias", Base: "main", Sources: sources}
	next, err := composition.Share(sharedContext, g, f.remote, c, d, "compose/hml-01/app", "manual", c.Version, filepath.Base(g.runDirectory))
	if err != nil {
		t.Fatal(err)
	}
	return next
}

func prepareShared(t *testing.T, f *fixture) (composition.Control, composition.Report, *Client) {
	t.Helper()
	g := f.client()
	c := readControl(t, f, g)
	d := c.Definitions["sample"]
	r := composition.Run(sharedContext, g, composition.Request{RunID: filepath.Base(g.runDirectory), Definition: d.Definition, DefinitionVersion: d.Version, Remote: f.remote, Workspace: g.directory})
	if r.State != "ready" && r.State != "awaiting_resolution" {
		t.Fatalf("prepare: %+v", r)
	}
	next, err := composition.Preserve(sharedContext, g, f.remote, c, r, "")
	if err != nil {
		t.Fatal(err)
	}
	return next, r, g
}

func requireCode(t *testing.T, err error, code string) {
	t.Helper()
	var f *composition.Failure
	if !errors.As(err, &f) || f.Code != code {
		t.Fatalf("error %v; expected %s", err, code)
	}
}

func TestSharedPreservationSurvivesDeletionAndGC(t *testing.T) {
	for _, format := range []string{"sha1", "sha256"} {
		t.Run(format, func(t *testing.T) {
			f := newFixture(t, format)
			one := f.branch("one", "main", "one.txt", "one\n")
			two := f.branch("two", "main", "two.txt", "two\n")
			f.push()
			share(t, f, "one", "two")
			c, r, g := prepareShared(t, f)
			if len(c.Targets) != 0 {
				t.Fatal("preservation published a target")
			}
			if c.Definitions["sample"].Definition.Repository != c.RepositoryID {
				t.Fatal("local alias used as shared identity")
			}
			metadata := c.Revisions[r.RunID].MetadataCommit
			parents := f.git(f.remote, "show", "-s", "--format=%P", metadata)
			for _, object := range []string{one, two, r.ResultCommit} {
				if !strings.Contains(parents, object) {
					t.Fatalf("unanchored object %s", object)
				}
			}
			if f.git(f.remote, "rev-parse", "refs/heads/one") != one || f.git(f.remote, "rev-parse", "refs/heads/two") != two {
				t.Fatal("source refs changed")
			}
			f.git(f.remote, "update-ref", "-d", "refs/heads/one")
			f.git(f.remote, "update-ref", "-d", "refs/heads/two")
			f.git(f.remote, "reflog", "expire", "--expire=now", "--all")
			f.git(f.remote, "gc", "--prune=now")
			if err := os.RemoveAll(g.runDirectory); err != nil {
				t.Fatal(err)
			}
			restored := f.client()
			state := readControl(t, f, restored)
			if err := restored.RestoreRevision(sharedContext, f.remote, state.Revisions[r.RunID]); err != nil {
				t.Fatal(err)
			}
			if f.git(restored.directory, "rev-parse", r.ResultCommit+"^{tree}") != r.ResultTree {
				t.Fatal("tree not recoverable")
			}
			if f.git(restored.directory, "show", r.ResultCommit+":one.txt") != "one" || f.git(restored.directory, "show", r.ResultCommit+":two.txt") != "two" {
				t.Fatal("content lost")
			}
			data, _ := json.Marshal(state)
			if strings.Contains(string(data), f.root) {
				t.Fatal("local paths leaked into shared metadata")
			}
		})
	}
}

func TestTwoInstallationsCASDefinitionAndPromotion(t *testing.T) {
	f := newFixture(t, "sha1")
	f.branch("one", "main", "one.txt", "one\n")
	f.push()
	c := share(t, f, "one")
	a, b := f.client(), f.client()
	ca, cb := readControl(t, f, a), readControl(t, f, b)
	d := ca.Definitions["sample"].Definition
	if _, err := composition.Share(sharedContext, a, f.remote, ca, d, "compose/hml-01/app", "manual", c.Version, "edit-a"); err != nil {
		t.Fatal(err)
	}
	_, err := composition.Share(sharedContext, b, f.remote, cb, d, "compose/hml-01/app", "manual", c.Version, "edit-b")
	requireCode(t, err, "concurrent_update")
	_, first, _ := prepareShared(t, f)
	f.git(f.seed, "checkout", "one")
	f.write("one.txt", "two\n")
	f.commit("advance")
	f.push()
	_, second, _ := prepareShared(t, f)
	a, b = f.client(), f.client()
	ca, cb = readControl(t, f, a), readControl(t, f, b)
	if _, err := composition.Promote(sharedContext, a, f.remote, ca, first.RunID, ca.Version, "promote-a"); err != nil {
		t.Fatal(err)
	}
	_, err = composition.Promote(sharedContext, b, f.remote, cb, second.RunID, cb.Version, "promote-b")
	requireCode(t, err, "concurrent_update")
	if f.git(f.remote, "rev-parse", "refs/heads/compose/hml-01/app") != first.ResultCommit {
		t.Fatal("CAS loser overwrote publication")
	}
	latest := readControl(t, f, f.client())
	if latest.Definitions["sample"].Version != "edit-a" || latest.Targets["compose/hml-01/app"].Revision != first.RunID {
		t.Fatal("lost canonical state")
	}
	// Reconciliation permits a new explicit attempt with the new control SHA,
	// including a legitimate non-fast-forward replacement of the result branch.
	check := exec.Command("git", "--git-dir="+f.remote, "merge-base", "--is-ancestor", first.ResultCommit, second.ResultCommit)
	check.Env = f.env
	if err := check.Run(); err == nil {
		t.Fatal("fixture results must diverge")
	} else if exit, ok := err.(*exec.ExitError); !ok || exit.ExitCode() != 1 {
		t.Fatal(err)
	}
	beforeTags := f.git(f.remote, "show-ref", "--tags")
	reconciled := f.client()
	current := readControl(t, f, reconciled)
	if _, err := composition.Promote(sharedContext, reconciled, f.remote, current, second.RunID, current.Version, "reconciled"); err != nil {
		t.Fatal(err)
	}
	if f.git(f.remote, "rev-parse", "refs/heads/compose/hml-01/app") != second.ResultCommit || beforeTags != f.git(f.remote, "show-ref", "--tags") {
		t.Fatal("reconciled replacement lost result or revisions")
	}
}

func TestTargetChangesBetweenPreflightAndAtomicPush(t *testing.T) {
	f := newFixture(t, "sha1")
	f.branch("one", "main", "one.txt", "one\n")
	f.push()
	share(t, f, "one")
	_, first, _ := prepareShared(t, f)
	g := f.client()
	c := readControl(t, f, g)
	if _, err := composition.Promote(sharedContext, g, f.remote, c, first.RunID, c.Version, "first"); err != nil {
		t.Fatal(err)
	}
	f.git(f.seed, "checkout", "one")
	f.write("one.txt", "next\n")
	f.commit("next")
	f.push()
	_, second, _ := prepareShared(t, f)
	g = f.client()
	c = readControl(t, f, g)
	external := f.git(f.remote, "rev-parse", "main")
	realGit, _ := exec.LookPath("git")
	g.executable = f.wrapper("if [ \"$1\" = push ]; then\n " + quoteShell(realGit) + " --git-dir=" + quoteShell(f.remote) + " -c core.hooksPath=" + quoteShell(os.DevNull) + " update-ref refs/heads/compose/hml-01/app " + external + " || exit 99\nfi")
	_, err := composition.Promote(sharedContext, g, f.remote, c, second.RunID, c.Version, "target-race")
	requireCode(t, err, "concurrent_update")
	if f.git(f.remote, "rev-parse", composition.ControlRef) != c.Version || f.git(f.remote, "rev-parse", "refs/heads/compose/hml-01/app") != external {
		t.Fatal("target race advanced control or overwrote external update")
	}
}

func TestDefinitionChangeBetweenValidationAndAtomicPush(t *testing.T) {
	f := newFixture(t, "sha1")
	f.branch("one", "main", "one.txt", "one\n")
	f.push()
	share(t, f, "one")
	_, r, _ := prepareShared(t, f)
	contender := f.client()
	next := readControl(t, f, contender)
	d := next.Definitions["sample"]
	d.Version = "changed-during-push"
	next.Definitions["sample"] = d
	competingSHA, err := contender.metadataCommit(sharedContext, "state.json", next, []string{next.Version})
	if err != nil {
		t.Fatal(err)
	}
	promoter := f.client()
	c := readControl(t, f, promoter)
	realGit, _ := exec.LookPath("git")
	promoter.executable = f.wrapper("if [ \"$1\" = push ]; then\n " + quoteShell(realGit) + " -C " + quoteShell(contender.directory) + " -c core.hooksPath=" + quoteShell(os.DevNull) + " push --atomic --force-with-lease=" + composition.ControlRef + ":" + c.Version + " " + quoteShell(f.remote) + " " + competingSHA + ":" + composition.ControlRef + " >/dev/null 2>&1 || exit 99\nfi")
	_, err = composition.Promote(sharedContext, promoter, f.remote, c, r.RunID, c.Version, "late-promoter")
	requireCode(t, err, "concurrent_update")
	if f.git(f.remote, "rev-parse", composition.ControlRef) != competingSHA {
		t.Fatal("definition update overwritten")
	}
	if strings.Contains(f.git(f.remote, "show-ref"), "refs/heads/compose/hml-01/app") {
		t.Fatal("stale candidate published")
	}
}

func TestUnmanagedAndDivergedTargetsAndProtectedNonFastForward(t *testing.T) {
	f := newFixture(t, "sha1")
	f.branch("one", "main", "one.txt", "one\n")
	f.push()
	share(t, f, "one")
	_, first, _ := prepareShared(t, f)
	f.git(f.remote, "update-ref", "refs/heads/compose/hml-01/app", f.git(f.remote, "rev-parse", "main"))
	g := f.client()
	c := readControl(t, f, g)
	before := f.git(f.remote, "show-ref")
	_, err := composition.Promote(sharedContext, g, f.remote, c, first.RunID, c.Version, "unmanaged")
	requireCode(t, err, "unmanaged_target")
	if before != f.git(f.remote, "show-ref") {
		t.Fatal("unmanaged target touched")
	}
	f.git(f.remote, "update-ref", "-d", "refs/heads/compose/hml-01/app")
	g = f.client()
	c = readControl(t, f, g)
	if _, err := composition.Promote(sharedContext, g, f.remote, c, first.RunID, c.Version, "first"); err != nil {
		t.Fatal(err)
	}
	f.git(f.seed, "checkout", "one")
	f.write("one.txt", "updated\n")
	f.commit("advance")
	f.push()
	_, second, _ := prepareShared(t, f)
	f.git(f.remote, "config", "receive.denyNonFastForwards", "true")
	g = f.client()
	c = readControl(t, f, g)
	before = f.git(f.remote, "show-ref")
	_, err = composition.Promote(sharedContext, g, f.remote, c, second.RunID, c.Version, "protected")
	requireCode(t, err, "concurrent_update")
	if before != f.git(f.remote, "show-ref") {
		t.Fatal("rejected promotion partially updated refs")
	}
	if f.git(f.remote, "rev-parse", composition.RevisionPrefix+second.RunID) == "" {
		t.Fatal("preserved candidate lost")
	}
	f.git(f.remote, "update-ref", "refs/heads/compose/hml-01/app", f.git(f.remote, "rev-parse", "one"))
	g = f.client()
	c = readControl(t, f, g)
	if g.ObservedSharedRefs(c)["refs/heads/compose/hml-01/app"] == c.Targets["compose/hml-01/app"].Commit {
		t.Fatal("inspection hid external target divergence")
	}
	_, err = composition.Promote(sharedContext, g, f.remote, c, second.RunID, c.Version, "diverged")
	requireCode(t, err, "unmanaged_target")
}

func TestLostPushResponseAndAtomicCapability(t *testing.T) {
	for _, atomic := range []bool{true, false} {
		t.Run(map[bool]string{true: "lost response", false: "unsupported atomic"}[atomic], func(t *testing.T) {
			f := newFixture(t, "sha1")
			f.branch("one", "main", "one.txt", "one\n")
			f.push()
			share(t, f, "one")
			g := f.client()
			c := readControl(t, f, g)
			d := c.Definitions["sample"]
			r := composition.Run(sharedContext, g, composition.Request{RunID: "preserve-once", Definition: d.Definition, DefinitionVersion: d.Version, Remote: f.remote, Workspace: g.directory})
			requireReady(t, r)
			before := f.git(f.remote, "show-ref")
			if atomic {
				realGit, _ := exec.LookPath("git")
				marker := filepath.Join(f.root, "pushes")
				g.executable = f.wrapper("if [ \"$1\" = push ]; then\n printf x >> " + quoteShell(marker) + "\n " + quoteShell(realGit) + " \"$@\"\n exit 1\nfi")
				next, err := composition.Preserve(sharedContext, g, f.remote, c, r, "")
				if err != nil || next.Revisions[r.RunID].MetadataCommit == "" {
					t.Fatalf("lost response not reconciled: %v", err)
				}
				count, _ := os.ReadFile(marker)
				if string(count) != "x" {
					t.Fatal("blind push retry")
				}
			} else {
				f.git(f.remote, "config", "receive.advertiseAtomic", "false")
				_, err := composition.Preserve(sharedContext, g, f.remote, c, r, "")
				requireCode(t, err, "atomic_required")
				if before != f.git(f.remote, "show-ref") {
					t.Fatal("partial write without atomic capability")
				}
			}
		})
	}
}

func TestResumeDurableCheckpointAndRejectStaleResolution(t *testing.T) {
	for _, scenario := range []string{"valid", "wrong parents", "changed source", "changed definition"} {
		t.Run(scenario, func(t *testing.T) {
			f := newFixture(t, "sha1")
			f.branch("one", "main", "shared.txt", "one\n")
			f.branch("two", "main", "shared.txt", "two\n")
			f.branch("three", "main", "third.txt", "third\n")
			f.push()
			share(t, f, "one", "two", "three")
			_, checkpoint, original := prepareShared(t, f)
			if checkpoint.State != "awaiting_resolution" {
				t.Fatal("expected conflict")
			}
			if err := os.WriteFile(filepath.Join(original.directory, "shared.txt"), []byte("resolved\n"), 0600); err != nil {
				t.Fatal(err)
			}
			f.git(original.directory, "add", "shared.txt")
			f.git(original.directory, "commit", "-m", "resolve")
			resolution := f.git(original.directory, "rev-parse", "HEAD")
			resolver := filepath.Join(f.root, "resolver")
			f.git(f.root, "clone", "--no-checkout", original.directory, resolver)
			if err := os.RemoveAll(original.runDirectory); err != nil {
				t.Fatal(err)
			}
			if scenario == "wrong parents" {
				resolution = checkpoint.LastValidCommit
			}
			if scenario == "changed source" {
				f.git(f.seed, "checkout", "two")
				f.write("shared.txt", "changed\n")
				f.commit("advance")
				f.push()
			}
			if scenario == "changed definition" {
				share(t, f, "two", "one", "three")
			}
			g := f.client()
			c := readControl(t, f, g)
			rev := c.Revisions[checkpoint.RunID]
			if err := g.RestoreRevision(sharedContext, f.remote, rev); err != nil {
				t.Fatal(err)
			}
			before := f.git(f.remote, "show-ref")
			r := composition.Resume(sharedContext, g, composition.ResumeRequest{RunID: filepath.Base(g.runDirectory), Remote: f.remote, Workspace: g.directory, Definition: c.Definitions["sample"], Checkpoint: rev, ResolutionDirectory: resolver, ResolutionCommit: resolution})
			if scenario != "valid" {
				code := "stale_resolution"
				if scenario == "wrong parents" {
					code = "invalid_resolution"
				}
				requireCode(t, r.Failure, code)
				if before != f.git(f.remote, "show-ref") {
					t.Fatal("invalid resolution wrote remote")
				}
				return
			}
			requireReady(t, r)
			if len(r.Steps) != 3 || r.Steps[1].State != "resolved" || r.Steps[1].After != resolution {
				t.Fatalf("resume steps: %+v", r.Steps)
			}
			assertParents(t, f, g.directory, resolution, checkpoint.LastValidCommit, checkpoint.Snapshot.Inputs[2].SHA)
			assertParents(t, f, g.directory, r.ResultCommit, resolution, checkpoint.Snapshot.Inputs[3].SHA)
			if f.git(g.directory, "show", "HEAD:shared.txt") != "resolved" || f.git(g.directory, "show", "HEAD:third.txt") != "third" {
				t.Fatal("incorrect resumed tree")
			}
			c, err := composition.Preserve(sharedContext, g, f.remote, c, r, checkpoint.RunID)
			if err != nil {
				t.Fatal(err)
			}
			if c.Revisions[r.RunID].ParentRevision != checkpoint.RunID || c.Revisions[checkpoint.RunID].Report.State != "awaiting_resolution" {
				t.Fatal("checkpoint overwritten")
			}
		})
	}
}

func TestStaleCandidateTamperedRevisionAndSameResult(t *testing.T) {
	f := newFixture(t, "sha1")
	f.branch("one", "main", "one.txt", "one\n")
	f.push()
	share(t, f, "one")
	_, r, _ := prepareShared(t, f)
	g := f.client()
	c := readControl(t, f, g)
	if _, err := composition.Promote(sharedContext, g, f.remote, c, r.RunID, c.Version, "first"); err != nil {
		t.Fatal(err)
	}
	g = f.client()
	c = readControl(t, f, g)
	before := f.git(f.remote, "show-ref")
	_, err := composition.Promote(sharedContext, g, f.remote, c, r.RunID, c.Version, "same")
	requireCode(t, err, "same_result")
	if before != f.git(f.remote, "show-ref") {
		t.Fatal("no-op publication advanced metadata")
	}
	share(t, f, "one")
	g = f.client()
	c = readControl(t, f, g)
	_, err = composition.Promote(sharedContext, g, f.remote, c, r.RunID, c.Version, "stale")
	requireCode(t, err, "stale_candidate")
	_, r, _ = prepareShared(t, f)
	f.git(f.remote, "update-ref", composition.RevisionPrefix+r.RunID, f.git(f.remote, "rev-parse", "main"))
	g = f.client()
	c = readControl(t, f, g)
	_, err = composition.Promote(sharedContext, g, f.remote, c, r.RunID, c.Version, "tampered")
	requireCode(t, err, "concurrent_update")
}

func TestSharedRefBoundariesAndRevisionIdempotence(t *testing.T) {
	f := newFixture(t, "sha1")
	f.branch("one", "main", "one.txt", "one\n")
	f.push()
	for _, target := range []string{"main", "one", "git-compose/control", "--force", "refs/heads/elsewhere"} {
		g := f.client()
		c := readControl(t, f, g)
		d := composition.Definition{SchemaVersion: 1, ID: "sample", Repository: "local", Base: "main", Sources: []string{"one"}}
		before := f.git(f.remote, "show-ref")
		_, err := composition.Share(sharedContext, g, f.remote, c, d, target, "manual", "absent", "invalid-target")
		requireCode(t, err, "invalid_input")
		if before != f.git(f.remote, "show-ref") {
			t.Fatal("invalid destination wrote refs")
		}
	}
	share(t, f, "one")
	c, r, g := prepareShared(t, f)
	before := f.git(f.remote, "show-ref")
	if _, err := composition.Preserve(sharedContext, g, f.remote, c, r, ""); err != nil {
		t.Fatal(err)
	}
	if before != f.git(f.remote, "show-ref") {
		t.Fatal("preservation retry changed immutable metadata")
	}
	r.Snapshot.Inputs = append([]composition.Input(nil), r.Snapshot.Inputs...)
	r.CommitIdentity = "different identity"
	_, err := composition.Preserve(sharedContext, g, f.remote, c, r, "")
	requireCode(t, err, "revision_collision")
	if before != f.git(f.remote, "show-ref") {
		t.Fatal("revision collision rewrote refs")
	}
	r.RunID = "occupied-revision"
	f.git(f.remote, "update-ref", composition.RevisionPrefix+r.RunID, f.git(f.remote, "rev-parse", "main"))
	g = f.client()
	c = readControl(t, f, g)
	before = f.git(f.remote, "show-ref")
	// Import only the result objects into this fresh transport repository.
	old := c.Revisions[filepath.Base(filepath.Dir(r.Workspace))]
	if err := g.RestoreRevision(sharedContext, f.remote, old); err != nil {
		t.Fatal(err)
	}
	_, err = composition.Preserve(sharedContext, g, f.remote, c, r, "")
	requireCode(t, err, "concurrent_update")
	if before != f.git(f.remote, "show-ref") {
		t.Fatal("occupied revision tag or control overwritten")
	}
}

func TestControlNamespaceDoesNotAdoptOrdinaryBranch(t *testing.T) {
	f := newFixture(t, "sha1")
	f.git(f.remote, "update-ref", composition.ControlRef, f.git(f.remote, "rev-parse", "main"))
	before := f.git(f.remote, "show-ref")
	_, err := f.client().ReadControl(sharedContext, f.remote)
	if err == nil {
		t.Fatal("ordinary branch accepted as managed control")
	}
	if before != f.git(f.remote, "show-ref") {
		t.Fatal("ordinary control branch overwritten")
	}
}
