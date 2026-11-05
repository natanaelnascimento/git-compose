package gitcli

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/natanaelnascimento/git-compose/internal/composition"
)

func reconcileShared(t *testing.T, f *fixture) (composition.Report, *Client) {
	t.Helper()
	g := f.client()
	c := readControl(t, f, g)
	return composition.Reconcile(sharedContext, g, c, composition.ReconcileRequest{
		RunID: filepath.Base(g.runDirectory), Composition: "sample", Remote: f.remote, Workspace: g.directory,
	}), g
}

type countedReconciler struct {
	*Client
	captures, merges int
	afterObserve     func()
}

func (g *countedReconciler) Observe(ctx context.Context, remote string, branches []string) (composition.Capture, error) {
	capture, err := g.Client.Observe(ctx, remote, branches)
	if err == nil && g.afterObserve != nil {
		g.afterObserve()
	}
	return capture, err
}

func (g *countedReconciler) Capture(ctx context.Context, remote string, branches []string) (composition.Capture, error) {
	g.captures++
	return g.Client.Capture(ctx, remote, branches)
}

func (g *countedReconciler) Merge(ctx context.Context, sha string, date time.Time) (composition.MergeResult, error) {
	g.merges++
	return g.Client.Merge(ctx, sha, date)
}

func TestReconcilePreservesOnceAndReusesAcrossInstallations(t *testing.T) {
	for _, format := range []string{"sha1", "sha256"} {
		t.Run(format, func(t *testing.T) {
			f := newFixture(t, format)
			one := f.branch("one", "main", "one.txt", "one\n")
			two := f.branch("two", "main", "two.txt", "two\n")
			f.push()
			share(t, f, "one", "two")
			first, g := reconcileShared(t, f)
			requireReady(t, first)
			if !first.Preserved || first.Reconciliation == nil || first.Reconciliation.Reused {
				t.Fatalf("first reconciliation: %+v", first)
			}
			assertParents(t, f, g.directory, first.Steps[0].After, first.Snapshot.Inputs[0].SHA, one)
			assertParents(t, f, g.directory, first.ResultCommit, first.Steps[0].After, two)
			c := readControl(t, f, f.client())
			if len(c.Revisions) != 1 || len(c.Targets) != 0 {
				t.Fatal("reconciliation duplicated or published")
			}
			data, err := json.Marshal(c)
			if err != nil || strings.Contains(string(data), "reconciliation") {
				t.Fatal("local reconciliation evidence leaked into shared JSON")
			}
			promoter := f.client()
			c = readControl(t, f, promoter)
			c, err = composition.Promote(sharedContext, promoter, f.remote, c, first.RevisionID, c.Version, "publish-first")
			if err != nil {
				t.Fatal(err)
			}
			before := f.git(f.remote, "show-ref")
			reuser := &countedReconciler{Client: f.client()}
			c = readControl(t, f, reuser.Client)
			repeated := composition.Reconcile(sharedContext, reuser, c, composition.ReconcileRequest{
				RunID: filepath.Base(reuser.runDirectory), Composition: "sample", Remote: f.remote, Workspace: reuser.directory,
			})
			requireReady(t, repeated)
			if !repeated.Preserved || !repeated.Reconciliation.Reused || repeated.RevisionID != first.RevisionID || repeated.RunID == first.RunID {
				t.Fatalf("not reused across installations: %+v", repeated)
			}
			if reuser.captures != 0 || reuser.merges != 0 || before != f.git(f.remote, "show-ref") {
				t.Fatal("unchanged inputs fetched branch objects, merged, or changed refs")
			}
			if f.git(reuser.directory, "rev-parse", repeated.ResultCommit+"^{tree}") != first.ResultTree {
				t.Fatal("reused objects differ")
			}
			if f.git(f.remote, "rev-parse", "refs/heads/one") != one || f.git(f.remote, "rev-parse", "refs/heads/two") != two {
				t.Fatal("source refs changed")
			}
		})
	}
}

func TestReconcileChangedInputsAndDefinitionRebuildFromBase(t *testing.T) {
	f := newFixture(t, "sha1")
	f.branch("one", "main", "one.txt", "one\n")
	f.branch("two", "main", "two.txt", "two\n")
	f.push()
	share(t, f, "one", "two")
	first, _ := reconcileShared(t, f)
	requireReady(t, first)
	f.git(f.seed, "checkout", "one")
	f.write("one.txt", "advanced\n")
	advanced := f.commit("advance")
	f.push()
	second, _ := reconcileShared(t, f)
	requireReady(t, second)
	if second.Reconciliation.Reused || second.Reconciliation.Changes[1].State != "advanced" || second.Snapshot.Inputs[1].SHA != advanced {
		t.Fatalf("advance not detected: %+v", second)
	}
	f.git(f.seed, "reset", "--hard", "main")
	f.write("rewritten.txt", "rewritten\n")
	rewritten := f.commit("different history")
	f.git(f.seed, "push", "--force", f.remote, "one")
	third, g := reconcileShared(t, f)
	requireReady(t, third)
	if third.Reconciliation.Changes[1].State != "diverged" || third.Snapshot.Inputs[1].SHA != rewritten {
		t.Fatal("divergence not identified")
	}
	if _, err := os.Stat(filepath.Join(g.directory, "one.txt")); !os.IsNotExist(err) {
		t.Fatal("candidate retained removed content")
	}
	f.git(f.seed, "checkout", "main")
	f.write("base-new.txt", "base advanced\n")
	newBase := f.commit("advance base")
	f.push()
	fourth, _ := reconcileShared(t, f)
	requireReady(t, fourth)
	if fourth.Reconciliation.Changes[0].State != "advanced" || fourth.Snapshot.Inputs[0].SHA != newBase {
		t.Fatal("base advance not detected")
	}
	// Even an edit with identical branch names receives a new definition
	// version; it must not reuse a revision of the previous version.
	share(t, f, "one", "two")
	fifth, _ := reconcileShared(t, f)
	requireReady(t, fifth)
	if fifth.Reconciliation.Reused || fifth.Snapshot.DefinitionVersion == fourth.Snapshot.DefinitionVersion {
		t.Fatal("definition version ignored")
	}
	share(t, f, "two")
	sixth, last := reconcileShared(t, f)
	requireReady(t, sixth)
	if _, err := os.Stat(filepath.Join(last.directory, "rewritten.txt")); !os.IsNotExist(err) {
		t.Fatal("removed source remained in composition")
	}
	c := readControl(t, f, f.client())
	if len(c.Revisions) != 6 || len(c.Targets) != 0 {
		t.Fatal("unexpected canonical revisions/publication")
	}
}

func TestReconcileMissingSourcesPreserveSnapshotAndPublication(t *testing.T) {
	for _, scenario := range []string{"unproven", "integrated", "squash", "unknown", "base_missing"} {
		t.Run(scenario, func(t *testing.T) {
			f := newFixture(t, "sha1")
			source := f.branch("one", "main", "one.txt", "one\n")
			f.push()
			share(t, f, "one")
			if scenario != "unknown" {
				r, _ := reconcileShared(t, f)
				requireReady(t, r)
				g := f.client()
				c := readControl(t, f, g)
				if _, err := composition.Promote(sharedContext, g, f.remote, c, r.RevisionID, c.Version, "publish-first"); err != nil {
					t.Fatal(err)
				}
			}
			if scenario == "integrated" {
				f.git(f.seed, "checkout", "main")
				f.git(f.seed, "merge", "--no-ff", "--no-edit", "one")
				f.push()
			}
			if scenario == "squash" {
				f.git(f.seed, "checkout", "main")
				f.git(f.seed, "merge", "--squash", "one")
				f.commit("squash source")
				f.push()
			}
			missing := "one"
			if scenario == "base_missing" {
				missing = "main"
			}
			f.git(f.remote, "update-ref", "-d", "refs/heads/"+missing)
			before := f.git(f.remote, "show-ref")
			r, _ := reconcileShared(t, f)
			if r.State != "blocked" || r.Preserved || r.Failure == nil || r.Failure.Code != "missing_branch" {
				t.Fatalf("missing branch not blocked: %+v", r)
			}
			position := 1
			if scenario == "base_missing" {
				position = 0
			}
			change := r.Reconciliation.Changes[position]
			if change.State != "missing" || change.CurrentSHA != "" || r.Snapshot != nil || r.Reconciliation.ObservedInputs[position].SHA != "" {
				t.Fatal("absence not explicit")
			}
			wantIntegration := scenario
			if scenario == "squash" {
				wantIntegration = "unproven"
			}
			if scenario != "base_missing" && change.Integration != wantIntegration {
				t.Fatalf("integration %s want %s", change.Integration, wantIntegration)
			}
			c := readControl(t, f, f.client())
			if before != f.git(f.remote, "show-ref") || len(c.Definitions["sample"].Definition.Sources) != 1 {
				t.Fatal("absence changed canonical state")
			}
			if scenario != "unknown" {
				if len(c.Revisions) != 1 || len(c.Targets) != 1 || c.Revisions[r.Reconciliation.PreviousRevision].Report.Snapshot.Inputs[1].SHA != source {
					t.Fatal("last snapshot/publication lost")
				}
			}
		})
	}
}

func TestReconcileConflictReusesCheckpointAndPrefersResolution(t *testing.T) {
	f := newFixture(t, "sha1")
	f.branch("one", "main", "shared.txt", "one\n")
	f.branch("two", "main", "shared.txt", "two\n")
	f.branch("three", "main", "three.txt", "three\n")
	f.push()
	share(t, f, "one", "two", "three")
	checkpoint, resolver := reconcileShared(t, f)
	if checkpoint.State != "awaiting_resolution" || !checkpoint.Preserved || len(checkpoint.Steps) != 2 {
		t.Fatalf("checkpoint: %+v", checkpoint)
	}
	repeated, _ := reconcileShared(t, f)
	if !repeated.Reconciliation.Reused || repeated.RevisionID != checkpoint.RevisionID || repeated.State != "awaiting_resolution" {
		t.Fatal("checkpoint duplicated")
	}
	if err := os.WriteFile(filepath.Join(resolver.directory, "shared.txt"), []byte("resolved\n"), 0600); err != nil {
		t.Fatal(err)
	}
	f.git(resolver.directory, "add", "shared.txt")
	f.git(resolver.directory, "commit", "-m", "resolve")
	resolution := f.git(resolver.directory, "rev-parse", "HEAD")
	g := f.client()
	c := readControl(t, f, g)
	original := c.Revisions[checkpoint.RevisionID]
	if err := g.RestoreRevision(sharedContext, f.remote, original); err != nil {
		t.Fatal(err)
	}
	resumed := composition.Resume(sharedContext, g, composition.ResumeRequest{
		RunID: filepath.Base(g.runDirectory), Remote: f.remote, Workspace: g.directory,
		Definition: c.Definitions["sample"], Checkpoint: original,
		ResolutionDirectory: resolver.directory, ResolutionCommit: resolution,
	})
	requireReady(t, resumed)
	if _, err := composition.Preserve(sharedContext, g, f.remote, c, resumed, original.ID); err != nil {
		t.Fatal(err)
	}
	// A later manual preparation may produce another checkpoint; the ready
	// resolution of the same snapshot still takes precedence.
	prepareShared(t, f)
	ready, _ := reconcileShared(t, f)
	requireReady(t, ready)
	if !ready.Reconciliation.Reused || ready.RevisionID != resumed.RunID || ready.ResultTree != resumed.ResultTree {
		t.Fatal("ready resolution not preferred over later checkpoint")
	}
	c = readControl(t, f, f.client())
	if len(c.Revisions) != 3 || len(c.Targets) != 0 {
		t.Fatal("reconciliation duplicated or published resolution")
	}
}

func TestReconcileConcurrentRunsLoseCASWithoutDuplicatingRevision(t *testing.T) {
	f := newFixture(t, "sha1")
	f.branch("one", "main", "one.txt", "one\n")
	f.push()
	share(t, f, "one")
	a, b := f.client(), f.client()
	ca, cb := readControl(t, f, a), readControl(t, f, b)
	results := make(chan composition.Report, 2)
	start := make(chan struct{})
	for _, entry := range []struct {
		git     *Client
		control composition.Control
	}{{a, ca}, {b, cb}} {
		go func() {
			<-start
			results <- composition.Reconcile(sharedContext, entry.git, entry.control, composition.ReconcileRequest{
				RunID: filepath.Base(entry.git.runDirectory), Composition: "sample", Remote: f.remote, Workspace: entry.git.directory,
			})
		}()
	}
	close(start)
	first, second := <-results, <-results
	if !first.Preserved {
		first, second = second, first
	}
	if !first.Preserved || first.State != "ready" || second.Preserved || second.Failure == nil || second.Failure.Code != "concurrent_update" {
		t.Fatalf("CAS results: %+v / %+v", first, second)
	}
	c := readControl(t, f, f.client())
	if len(c.Revisions) != 1 || len(c.Targets) != 0 {
		t.Fatal("concurrent run duplicated or published revision")
	}
	retry, _ := reconcileShared(t, f)
	if !retry.Reconciliation.Reused || retry.RevisionID != first.RevisionID {
		t.Fatal("next explicit invocation did not reuse CAS winner")
	}
}

func TestReconcileUsesVerifiedCaptureAfterObservationChanges(t *testing.T) {
	f := newFixture(t, "sha1")
	original := f.branch("one", "main", "one.txt", "one\n")
	f.push()
	share(t, f, "one")
	first, _ := reconcileShared(t, f)
	requireReady(t, first)
	f.write("one.txt", "advanced\n")
	f.commit("advance")
	f.push()
	g := &countedReconciler{Client: f.client()}
	c := readControl(t, f, g.Client)
	g.afterObserve = func() { f.git(f.remote, "update-ref", "refs/heads/one", original) }
	beforeVersion := c.Version
	r := composition.Reconcile(sharedContext, g, c, composition.ReconcileRequest{
		RunID: filepath.Base(g.runDirectory), Composition: "sample", Remote: f.remote, Workspace: g.directory,
	})
	requireReady(t, r)
	if !r.Reconciliation.Reused || r.Snapshot.Inputs[1].SHA != original || r.RevisionID != first.RevisionID || r.ControlVersion != beforeVersion || g.captures != 1 || g.merges != 0 {
		t.Fatal("unverified observation used instead of actual capture")
	}
}

func TestReconcileAccessFailureCancellationAndTamperedRevision(t *testing.T) {
	f := newFixture(t, "sha1")
	f.branch("one", "main", "one.txt", "one\n")
	f.push()
	share(t, f, "one")
	first, _ := reconcileShared(t, f)
	requireReady(t, first)
	g := f.client()
	c := readControl(t, f, g)
	if err := os.Rename(f.remote, f.remote+".offline"); err != nil {
		t.Fatal(err)
	}
	r := composition.Reconcile(sharedContext, g, c, composition.ReconcileRequest{
		RunID: "offline", Composition: "sample", Remote: f.remote, Workspace: g.directory,
	})
	if err := os.Rename(f.remote+".offline", f.remote); err != nil {
		t.Fatal(err)
	}
	if r.State != "failed" || r.Failure == nil || r.Failure.Code != "git_failed" || r.Snapshot != nil {
		t.Fatal("access failure misclassified as missing branch")
	}
	ctx, cancel := context.WithCancel(sharedContext)
	cancel()
	r = composition.Reconcile(ctx, g, c, composition.ReconcileRequest{
		RunID: "cancelled", Composition: "sample", Remote: f.remote, Workspace: g.directory,
	})
	if r.State != "cancelled" || r.Preserved {
		t.Fatal("cancellation ignored")
	}
	f.git(f.remote, "update-ref", composition.RevisionPrefix+first.RevisionID, first.ResultCommit)
	before := f.git(f.remote, "show-ref")
	tampered, _ := reconcileShared(t, f)
	if tampered.Preserved || tampered.Failure == nil || tampered.Failure.Code != "concurrent_update" || before != f.git(f.remote, "show-ref") {
		t.Fatal("tampered revision reused or overwritten")
	}
}

func TestAncestryUnavailableObjectIsInconclusive(t *testing.T) {
	f := newFixture(t, "sha1")
	g := f.client()
	capture, err := g.Capture(sharedContext, f.remote, []string{"main"})
	if err != nil {
		t.Fatal(err)
	}
	relation, err := g.Ancestry(sharedContext, strings.Repeat("f", 40), capture.Inputs[0].SHA)
	if err != nil || relation != "unknown" {
		t.Fatalf("unavailable object: %s %v", relation, err)
	}
	g.executable = filepath.Join(f.root, "unavailable-git")
	relation, err = g.Ancestry(sharedContext, capture.Inputs[0].SHA, capture.Inputs[0].SHA)
	if relation != "" {
		t.Fatal("operational error produced ancestry evidence")
	}
	requireCode(t, err, "git_failed")
}
