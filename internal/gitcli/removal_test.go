package gitcli

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/natanaelnascimento/git-compose/internal/composition"
)

func shareRemoval(t *testing.T, f *fixture, mode string, sources ...string) composition.Control {
	t.Helper()
	g := f.client()
	c := readControl(t, f, g)
	d := composition.Definition{SchemaVersion: 1, ID: "sample", Repository: "local-alias", Base: "main", Sources: sources}
	next, err := composition.ShareWithPolicy(sharedContext, g, f.remote, c, d, "compose/hml-01/app", mode, "remove-integrated", c.Version, filepath.Base(g.runDirectory))
	if err != nil {
		t.Fatal(err)
	}
	return next
}

func integrateAndDelete(t *testing.T, f *fixture, source string, squash bool) string {
	t.Helper()
	f.git(f.seed, "checkout", "main")
	if squash {
		f.git(f.seed, "merge", "--squash", source)
		f.commit("squash source")
	} else {
		f.git(f.seed, "merge", "--no-ff", "--no-edit", source)
	}
	f.push()
	f.git(f.remote, "update-ref", "-d", "refs/heads/"+source)
	f.git(f.seed, "branch", "-D", source)
	return f.git(f.seed, "rev-parse", "HEAD")
}

func TestRemovalAtomicallyVersionsDefinitionAndCandidate(t *testing.T) {
	for _, format := range []string{"sha1", "sha256"} {
		for _, mode := range []string{"manual", "automatic"} {
			t.Run(format+"/"+mode, func(t *testing.T) {
				f := newFixture(t, format)
				one := f.branch("one", "main", "one.txt", "one\n")
				two := f.branch("two", "main", "two.txt", "two\n")
				f.branch("three", "main", "three.txt", "three\n")
				f.push()
				original := shareRemoval(t, f, mode, "one", "two", "three").Definitions["sample"]
				first, _ := reconcileShared(t, f)
				requireReady(t, first)
				if mode == "manual" {
					promoter := f.client()
					c := readControl(t, f, promoter)
					published, err := composition.Promote(sharedContext, promoter, f.remote, c, first.RevisionID, c.Version, "manual-first")
					if err != nil {
						t.Fatal(err)
					}
					first.ControlVersion = published.Version
				}
				integrateAndDelete(t, f, "one", false)
				checkout := f.git(f.seed, "status", "--porcelain=v1", "--branch")
				removed, g := reconcileShared(t, f)
				requireReady(t, removed)
				c := readControl(t, f, f.client())
				d := c.Definitions["sample"]
				if !removed.Preserved || removed.Reconciliation.SourceRemoval.State != "preserved" || d.Version == original.Version || d.Version != removed.Snapshot.DefinitionVersion || !slices.Equal(d.Definition.Sources, []string{"two", "three"}) || len(c.Revisions) != 2 {
					t.Fatalf("invalid transition: %+v / %+v", removed, d)
				}
				commits := "1"
				if mode == "automatic" {
					commits = "2"
				}
				if f.git(g.directory, "rev-list", "--count", first.ControlVersion+".."+removed.ControlVersion) != commits {
					t.Fatal("unexpected intermediate definition write")
				}
				old := c.Revisions[first.RevisionID]
				if old.Definition.Version != original.Version || len(old.Definition.Definition.Sources) != 3 || old.Report.Snapshot.Inputs[1].SHA != one {
					t.Fatal("old snapshot changed")
				}
				if mode == "manual" && c.Targets["compose/hml-01/app"].Revision != first.RevisionID || mode == "automatic" && removed.Reconciliation.Publication.State != "promoted" {
					t.Fatal("publication mode ignored")
				}
				if f.git(f.remote, "rev-parse", "refs/heads/two") != two || checkout != f.git(f.seed, "status", "--porcelain=v1", "--branch") {
					t.Fatal("user/source state changed")
				}
				// Delete all remaining sources: the candidate becomes exactly the base.
				integrateAndDelete(t, f, "two", false)
				base := integrateAndDelete(t, f, "three", false)
				last, _ := reconcileShared(t, f)
				requireReady(t, last)
				if len(last.Snapshot.Inputs) != 1 || len(last.Steps) != 0 || last.ResultCommit != base {
					t.Fatal("last-source removal did not compose base only")
				}
				c = readControl(t, f, f.client())
				if c.Definitions["sample"].Definition.Sources == nil || len(c.Definitions["sample"].Definition.Sources) != 0 {
					t.Fatal("empty sources not explicit")
				}
				refs := f.git(f.remote, "show-ref")
				repeated, _ := reconcileShared(t, f)
				requireReady(t, repeated)
				if !repeated.Reconciliation.Reused || repeated.Reconciliation.SourceRemoval != nil || refs != f.git(f.remote, "show-ref") {
					t.Fatal("base-only repeat wrote refs")
				}
				data, err := json.Marshal(c)
				if err != nil || strings.Contains(string(data), "sourceRemoval") {
					t.Fatal("local proof leaked into canonical metadata")
				}
				restorer := f.client()
				readControl(t, f, restorer)
				if err := restorer.RestoreRevision(sharedContext, f.remote, old); err != nil {
					t.Fatal(err)
				}
				if f.git(restorer.directory, "cat-file", "-t", one) != "commit" {
					t.Fatal("removed source objects were lost")
				}
			})
		}
	}
}

func TestRemovalUsesAllSnapshotsAndRejectsAmbiguity(t *testing.T) {
	for _, scenario := range []string{"unproven", "no_snapshot", "new_version", "base_missing", "older_unintegrated", "squash_unavailable", "unknown"} {
		t.Run(scenario, func(t *testing.T) {
			f := newFixture(t, "sha1")
			f.branch("one", "main", "one.txt", "one\n")
			f.push()
			shareRemoval(t, f, "automatic", "one")
			var first composition.Report
			if scenario != "no_snapshot" {
				first, _ = reconcileShared(t, f)
				requireReady(t, first)
			}
			if scenario == "older_unintegrated" {
				f.git(f.seed, "reset", "--hard", "main")
				f.write("replacement.txt", "replacement\n")
				f.commit("rewritten source")
				f.git(f.seed, "push", "--force", f.remote, "one")
				rewritten, _ := reconcileShared(t, f)
				if !rewritten.Preserved {
					t.Fatal("missing rewritten snapshot")
				}
			}
			if scenario != "unproven" {
				integrateAndDelete(t, f, "one", scenario == "squash_unavailable")
			} else {
				f.git(f.remote, "update-ref", "-d", "refs/heads/one")
			}
			if scenario == "base_missing" {
				f.git(f.remote, "update-ref", "-d", "refs/heads/main")
			}
			if scenario == "new_version" {
				shareRemoval(t, f, "automatic", "one")
			}
			before := f.git(f.remote, "show-ref")
			g := &automaticRace{Client: f.client(), unknownAncestry: scenario == "unknown"}
			c := readControl(t, f, g.Client)

			r := composition.Reconcile(sharedContext, g, c, composition.ReconcileRequest{RunID: filepath.Base(g.runDirectory), Composition: "sample", Remote: f.remote, Workspace: g.directory})
			if r.State != "blocked" || r.Failure.Code != "missing_branch" || r.Preserved || before != f.git(f.remote, "show-ref") {
				t.Fatalf("unsafe %s removal: %+v", scenario, r)
			}
			if scenario == "older_unintegrated" && len(r.Reconciliation.SourceRemoval.Evidence) != 2 {
				t.Fatal("not all snapshots checked")
			}
		})
	}
}

type removalRace struct {
	*Client
	beforeCheck            func()
	beforeCapture          func()
	beforeCommit           func()
	failMerge              bool
	observations, captures int
}

func (g *removalRace) Observe(ctx context.Context, remote string, branches []string) (composition.Capture, error) {
	g.observations++
	if g.observations == 2 && g.beforeCheck != nil {
		g.beforeCheck()
	}
	return g.Client.Observe(ctx, remote, branches)
}
func (g *removalRace) Capture(ctx context.Context, remote string, branches []string) (composition.Capture, error) {
	g.captures++
	if g.captures == 2 && g.beforeCapture != nil {
		g.beforeCapture()
	}
	return g.Client.Capture(ctx, remote, branches)
}
func (g *removalRace) CommitControl(ctx context.Context, remote string, c composition.Control, r *composition.Revision, target *composition.TargetUpdate) (composition.Control, error) {
	if g.beforeCommit != nil {
		g.beforeCommit()
	}
	return g.Client.CommitControl(ctx, remote, c, r, target)
}
func (g *removalRace) Merge(ctx context.Context, sha string, date time.Time) (composition.MergeResult, error) {
	if g.failMerge {
		return composition.MergeResult{}, errors.New("injected merge failure")
	}
	return g.Client.Merge(ctx, sha, date)
}

func TestRemovalRacesAndOperationalFailureChangeNoDefinition(t *testing.T) {
	for _, scenario := range []string{"reappeared", "base_changed", "remaining_changed", "definition", "compose_failure", "cancelled"} {
		t.Run(scenario, func(t *testing.T) {
			f := newFixture(t, "sha1")
			one := f.branch("one", "main", "one.txt", "one\n")
			two := f.branch("two", "main", "two.txt", "two\n")
			f.push()
			shareRemoval(t, f, "manual", "one", "two")
			first, _ := reconcileShared(t, f)
			requireReady(t, first)
			integrateAndDelete(t, f, "one", false)
			g := &removalRace{Client: f.client()}
			c := readControl(t, f, g.Client)
			originalVersion := c.Definitions["sample"].Version
			expected := "snapshot_changed"
			ctx, cancel := context.WithCancel(sharedContext)
			defer cancel()
			switch scenario {
			case "reappeared":
				g.beforeCheck = func() { f.git(f.remote, "update-ref", "refs/heads/one", one) }
			case "base_changed":
				g.beforeCapture = func() { f.git(f.remote, "update-ref", "refs/heads/main", two) }
			case "remaining_changed":
				g.beforeCapture = func() { f.git(f.remote, "update-ref", "refs/heads/two", one) }
			case "definition":
				expected = "concurrent_update"
				g.beforeCommit = func() { shareRemoval(t, f, "manual", "one", "two") }
			case "compose_failure":
				expected = "operational"
				g.failMerge = true
			case "cancelled":
				expected = "cancelled"
				g.beforeCheck = cancel
			}
			r := composition.Reconcile(ctx, g, c, composition.ReconcileRequest{RunID: filepath.Base(g.runDirectory), Composition: "sample", Remote: f.remote, Workspace: g.directory})
			if r.Failure == nil || r.Failure.Code != expected || r.Preserved {
				t.Fatalf("race %s: %+v", scenario, r)
			}
			actual := readControl(t, f, f.client())
			if len(actual.Definitions["sample"].Definition.Sources) != 2 || len(actual.Revisions) != 1 || len(actual.Targets) != 0 {
				t.Fatal("failed operation partially wrote definition/revision/publication")
			}
			if scenario != "definition" && actual.Definitions["sample"].Version != originalVersion {
				t.Fatal("failed removal changed version")
			}
		})
	}
}

func TestRemovalWithCorrelatedSquashEvidence(t *testing.T) {
	f := newFixture(t, "sha1")
	source := f.branch("one", "main", "one.txt", "one\n")
	f.push()
	shareRemoval(t, f, "manual", "one")
	first, _ := reconcileShared(t, f)
	requireReady(t, first)
	result := integrateAndDelete(t, f, "one", true)
	provider := requestProvider(func(context.Context, string, string) ([]composition.MergeRequest, error) {
		return []composition.MergeRequest{{Project: "team/app", Number: 7, SourceSHA: source, SquashCommit: result}}, nil
	})
	g := f.client()
	c := readControl(t, f, g)
	r := composition.Reconcile(sharedContext, g, c, composition.ReconcileRequest{RunID: filepath.Base(g.runDirectory), Composition: "sample", Remote: f.remote, Workspace: g.directory, MergeRequests: provider})
	requireReady(t, r)
	proof := r.Reconciliation.SourceRemoval.Evidence[0]
	if !r.Preserved || r.ResultCommit != result || proof.Change.MergeRequests.State != "integrated" || proof.Revision != first.RevisionID {
		t.Fatal("correlated MR not used as explicit policy evidence")
	}
}

func TestConcurrentRemovalHasOneCanonicalWinner(t *testing.T) {
	f := newFixture(t, "sha1")
	f.branch("one", "main", "one.txt", "one\n")
	f.push()
	shareRemoval(t, f, "manual", "one")
	first, _ := reconcileShared(t, f)
	requireReady(t, first)
	integrateAndDelete(t, f, "one", false)
	a, b := f.client(), f.client()
	ca, cb := readControl(t, f, a), readControl(t, f, b)
	results := make(chan composition.Report, 2)
	for _, entry := range []struct {
		g *Client
		c composition.Control
	}{{a, ca}, {b, cb}} {
		go func() {
			results <- composition.Reconcile(sharedContext, entry.g, entry.c, composition.ReconcileRequest{RunID: filepath.Base(entry.g.runDirectory), Composition: "sample", Remote: f.remote, Workspace: entry.g.directory})
		}()
	}
	x, y := <-results, <-results
	if x.State != "ready" {
		x, y = y, x
	}
	if x.State != "ready" || y.Failure == nil || y.Failure.Code != "concurrent_update" {
		t.Fatalf("bad CAS results: %+v / %+v", x, y)
	}
	c := readControl(t, f, f.client())
	if len(c.Revisions) != 2 || c.Definitions["sample"].Version != x.RunID || len(c.Targets) != 0 {
		t.Fatal("concurrent removal lost canonical state")
	}
}

func TestRemovalPreservesConflictWithNewDefinitionAtomically(t *testing.T) {
	f := newFixture(t, "sha1")
	f.branch("one", "main", "one.txt", "one\n")
	f.branch("two", "main", "shared.txt", "two\n")
	f.branch("three", "main", "shared.txt", "three\n")
	f.push()
	shareRemoval(t, f, "automatic", "one", "two", "three")
	first, _ := reconcileShared(t, f)
	if first.State != "awaiting_resolution" || !first.Preserved {
		t.Fatal("missing initial checkpoint")
	}
	integrateAndDelete(t, f, "one", false)
	next, g := reconcileShared(t, f)
	if next.State != "awaiting_resolution" || !next.Preserved || next.Reconciliation.SourceRemoval.State != "preserved" || next.Reconciliation.Publication != nil {
		t.Fatalf("conflict transition: %+v", next)
	}
	c := readControl(t, f, f.client())
	if len(c.Targets) != 0 || len(c.Revisions) != 2 || len(c.Definitions["sample"].Definition.Sources) != 2 {
		t.Fatal("conflict modified publication or lost old checkpoint")
	}
	if f.git(g.directory, "rev-list", "--count", first.ControlVersion+".."+next.ControlVersion) != "1" {
		t.Fatal("definition and checkpoint were not one transaction")
	}
}

func TestUnknownMissingSourcePolicyFailsClosed(t *testing.T) {
	f := newFixture(t, "sha1")
	f.branch("one", "main", "one.txt", "one\n")
	f.push()
	shareRemoval(t, f, "manual", "one")
	r, _ := reconcileShared(t, f)
	requireReady(t, r)
	c := readControl(t, f, f.client())
	d := c.Definitions["sample"]
	d.MissingSourcePolicy = "invalid"
	c.Definitions["sample"] = d
	if c.Validate() == nil {
		t.Fatal("unknown canonical policy accepted")
	}
	d.MissingSourcePolicy = "remove-integrated"
	c.Definitions["sample"] = d
	old := c.Revisions[r.RevisionID]
	old.Definition.MissingSourcePolicy = "invalid"
	c.Revisions[r.RevisionID] = old
	if c.Validate() == nil {
		t.Fatal("unknown historical policy accepted")
	}
}

func TestRemovalNeverPartiallyDropsMissingSources(t *testing.T) {
	f := newFixture(t, "sha1")
	f.branch("one", "main", "one.txt", "one\n")
	f.branch("two", "main", "two.txt", "two\n")
	f.push()
	shareRemoval(t, f, "manual", "one", "two")
	first, _ := reconcileShared(t, f)
	requireReady(t, first)
	integrateAndDelete(t, f, "one", false)
	f.git(f.remote, "update-ref", "-d", "refs/heads/two")
	before := f.git(f.remote, "show-ref")
	r, _ := reconcileShared(t, f)
	if r.State != "blocked" || r.Preserved || r.Reconciliation.SourceRemoval.State != "blocked" || before != f.git(f.remote, "show-ref") {
		t.Fatalf("partial removal: %+v", r)
	}
	proofs := r.Reconciliation.SourceRemoval.Evidence
	if len(proofs) != 2 || proofs[0].Change.Integration != "integrated" || proofs[1].Change.Integration != "unproven" {
		t.Fatal("partial proof not visible")
	}
}
