package gitcli

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/natanaelnascimento/git-compose/internal/composition"
)

func shareAutomatic(t *testing.T, f *fixture, sources ...string) composition.Control {
	t.Helper()
	g := f.client()
	c := readControl(t, f, g)
	d := composition.Definition{SchemaVersion: 1, ID: "sample", Repository: "local-alias", Base: "main", Sources: sources}
	next, err := composition.Share(sharedContext, g, f.remote, c, d, "compose/hml-01/app", "automatic", c.Version, filepath.Base(g.runDirectory))
	if err != nil {
		t.Fatal(err)
	}
	return next
}

func TestAutomaticPublicationAndUnchangedRounds(t *testing.T) {
	for _, format := range []string{"sha1", "sha256"} {
		t.Run(format, func(t *testing.T) {
			f := newFixture(t, format)
			one := f.branch("one", "main", "one.txt", "one\n")
			two := f.branch("two", "main", "two.txt", "two\n")
			f.push()
			shareAutomatic(t, f, "one", "two")
			userBefore := f.git(f.seed, "status", "--porcelain=v1", "--branch")
			first, g := reconcileShared(t, f)
			requireReady(t, first)
			if !first.Preserved || first.Reconciliation.Publication.State != "promoted" {
				t.Fatalf("not automatically published: %+v", first)
			}
			assertParents(t, f, g.directory, first.ResultCommit, first.Steps[0].After, two)
			c := readControl(t, f, f.client())
			if c.Version != first.ControlVersion || c.Targets["compose/hml-01/app"].Revision != first.RevisionID || f.git(f.remote, "rev-parse", "refs/heads/compose/hml-01/app") != first.ResultCommit {
				t.Fatal("publication refs and metadata disagree")
			}
			before := f.git(f.remote, "show-ref")
			repeated, _ := reconcileShared(t, f)
			requireReady(t, repeated)
			if !repeated.Reconciliation.Reused || repeated.Reconciliation.Publication.State != "unchanged" || before != f.git(f.remote, "show-ref") {
				t.Fatal("unchanged round wrote refs")
			}
			f.git(f.seed, "checkout", "one")
			f.write("one.txt", "advanced\n")
			advanced := f.commit("advance source")
			f.push()
			second, _ := reconcileShared(t, f)
			requireReady(t, second)
			if second.Reconciliation.Publication.State != "promoted" || second.Snapshot.Inputs[1].SHA != advanced || second.ResultCommit == first.ResultCommit {
				t.Fatal("advanced source not published")
			}
			if f.git(f.remote, "rev-parse", "refs/heads/one") != advanced || f.git(f.remote, "rev-parse", "refs/heads/two") != two || one == advanced {
				t.Fatal("source refs changed")
			}
			f.git(f.seed, "checkout", "two")
			if userBefore != f.git(f.seed, "status", "--porcelain=v1", "--branch") {
				t.Fatal("composition changed user checkout")
			}
			c = readControl(t, f, f.client())
			data, err := json.Marshal(c)
			if err != nil || strings.Contains(string(data), "reconciliation") || len(c.Revisions) != 2 {
				t.Fatal("local publication evidence leaked or revisions duplicated")
			}
		})
	}
}

func TestAutomaticDivergenceRemainsBlockedUntilManualPromotion(t *testing.T) {
	for _, branch := range []string{"one", "main"} {
		t.Run(branch, func(t *testing.T) {
			f := newFixture(t, "sha1")
			base := f.git(f.seed, "rev-parse", "main")
			if branch == "main" {
				f.write("base-new.txt", "base advance\n")
				f.commit("advance base")
			}
			f.branch("one", "main", "one.txt", "one\n")
			f.push()
			shareAutomatic(t, f, "one")
			first, _ := reconcileShared(t, f)
			requireReady(t, first)
			sha := base
			if branch == "one" {
				f.git(f.seed, "reset", "--hard", "main")
				f.write("rewritten.txt", "new history\n")
				sha = f.commit("rewrite history")
			}
			f.git(f.seed, "push", "--force", f.remote, sha+":refs/heads/"+branch)
			var blocked composition.Report
			for round := 0; round < 2; round++ {
				blocked, _ = reconcileShared(t, f)
				if blocked.State != "blocked" || !blocked.Preserved || blocked.Failure.Code != "automatic_blocked" || (round == 1 && !blocked.Reconciliation.Reused) {
					t.Fatalf("divergence bypassed on round %d: %+v", round, blocked)
				}
				if blocked.Reconciliation.Publication.PreviousRevision != first.RevisionID || len(blocked.Reconciliation.Publication.Changes) != 2 {
					t.Fatal("publication baseline evidence missing")
				}
				if f.git(f.remote, "rev-parse", "refs/heads/compose/hml-01/app") != first.ResultCommit {
					t.Fatal("blocked round changed publication")
				}
			}
			if branch == "one" {
				g := f.client()
				c := readControl(t, f, g)
				if _, err := composition.Promote(sharedContext, g, f.remote, c, blocked.RevisionID, c.Version, "approve-divergence"); err != nil {
					t.Fatal(err)
				}
				after, _ := reconcileShared(t, f)
				requireReady(t, after)
				if after.Reconciliation.Publication.State != "unchanged" {
					t.Fatal("manual decision not used as new baseline")
				}
			}
		})
	}
}

// Hooks inject races at protocol boundaries while retaining real Git CAS.
type automaticRace struct {
	*Client
	afterPreserve   func()
	beforeObserve   func()
	observations    int
	targetError     error
	unknownAncestry bool
}

func (g *automaticRace) CommitControl(ctx context.Context, remote string, c composition.Control, r *composition.Revision, target *composition.TargetUpdate) (composition.Control, error) {
	if target != nil && g.targetError != nil {
		return c, g.targetError
	}
	next, err := g.Client.CommitControl(ctx, remote, c, r, target)
	if err == nil && r != nil && g.afterPreserve != nil {
		g.afterPreserve()
	}
	return next, err
}

func (g *automaticRace) Ancestry(ctx context.Context, a, b string) (string, error) {
	if g.unknownAncestry {
		return "unknown", nil
	}
	return g.Client.Ancestry(ctx, a, b)
}

func (g *automaticRace) Observe(ctx context.Context, remote string, branches []string) (composition.Capture, error) {
	g.observations++
	if g.observations == 2 && g.beforeObserve != nil {
		g.beforeObserve()
	}
	return g.Client.Observe(ctx, remote, branches)
}

func TestAutomaticPublicationRechecksSnapshotAndControl(t *testing.T) {
	for _, race := range []string{"source", "definition", "unmanaged", "missing"} {
		t.Run(race, func(t *testing.T) {
			f := newFixture(t, "sha1")
			one := f.branch("one", "main", "one.txt", "one\n")
			f.push()
			shareAutomatic(t, f, "one")
			g := &automaticRace{Client: f.client()}
			c := readControl(t, f, g.Client)
			want := ""
			switch race {
			case "source":
				want = "snapshot_changed"
				g.beforeObserve = func() { f.git(f.remote, "update-ref", "refs/heads/one", f.git(f.seed, "rev-parse", "main")) }
			case "missing":
				want = "snapshot_changed"
				g.beforeObserve = func() { f.git(f.remote, "update-ref", "-d", "refs/heads/one") }
			case "definition":
				want = "concurrent_update"
				g.afterPreserve = func() { share(t, f, "one") }
			case "unmanaged":
				want = "unmanaged_target"
				f.git(f.remote, "update-ref", "refs/heads/compose/hml-01/app", one)
			}
			r := composition.Reconcile(sharedContext, g, c, composition.ReconcileRequest{RunID: filepath.Base(g.runDirectory), Composition: "sample", Remote: f.remote, Workspace: g.directory})
			if !r.Preserved || r.Failure == nil || r.Failure.Code != want || r.Reconciliation.Publication.State != "failed" {
				t.Fatalf("race %s: %+v", race, r)
			}
			actual := readControl(t, f, f.client())
			if len(actual.Targets) != 0 || len(actual.Revisions) != 1 {
				t.Fatal("failed promotion lost candidate or changed publication")
			}
		})
	}
}

func TestAutomaticConflictAndMissingSourceKeepPublication(t *testing.T) {
	f := newFixture(t, "sha1")
	f.branch("one", "main", "shared.txt", "one\n")
	f.branch("two", "main", "shared.txt", "two\n")
	f.push()
	shareAutomatic(t, f, "one")
	first, _ := reconcileShared(t, f)
	requireReady(t, first)
	shareAutomatic(t, f, "one", "two")
	conflict, _ := reconcileShared(t, f)
	if conflict.State != "awaiting_resolution" || !conflict.Preserved || conflict.Reconciliation.Publication != nil {
		t.Fatal("conflict was eligible")
	}
	f.git(f.remote, "update-ref", "-d", "refs/heads/two")
	before := f.git(f.remote, "show-ref")
	missing, _ := reconcileShared(t, f)
	if missing.State != "blocked" || missing.Failure.Code != "missing_branch" || before != f.git(f.remote, "show-ref") {
		t.Fatal("missing source changed refs")
	}
	if f.git(f.remote, "rev-parse", "refs/heads/compose/hml-01/app") != first.ResultCommit {
		t.Fatal("conflict/missing source changed publication")
	}
}

func TestAutomaticUnknownHistoryAndPushOutcome(t *testing.T) {
	for _, scenario := range []string{"history", "push"} {
		t.Run(scenario, func(t *testing.T) {
			f := newFixture(t, "sha1")
			f.branch("one", "main", "one.txt", "one\n")
			f.push()
			shareAutomatic(t, f, "one")
			first, _ := reconcileShared(t, f)
			requireReady(t, first)
			f.write("one.txt", "advanced\n")
			f.commit("advance source")
			f.push()
			g := &automaticRace{Client: f.client()}
			want := "automatic_blocked"
			if scenario == "history" {
				g.unknownAncestry = true
			} else {
				want = "outcome_unknown"
				g.targetError = &composition.Failure{Code: want, Message: "injected transport uncertainty"}
			}
			c := readControl(t, f, g.Client)
			r := composition.Reconcile(sharedContext, g, c, composition.ReconcileRequest{RunID: filepath.Base(g.runDirectory), Composition: "sample", Remote: f.remote, Workspace: g.directory})
			if !r.Preserved || r.Failure == nil || r.Failure.Code != want {
				t.Fatalf("unexpected %s result: %+v", scenario, r)
			}
			c = readControl(t, f, f.client())
			if len(c.Revisions) != 2 || c.Targets["compose/hml-01/app"].Commit != first.ResultCommit {
				t.Fatal("failed automatic promotion lost candidate or changed publication")
			}
		})
	}
}

func TestAutomaticTwoClientsPromoteWithCAS(t *testing.T) {
	f := newFixture(t, "sha1")
	f.branch("one", "main", "one.txt", "one\n")
	f.push()
	shareAutomatic(t, f, "one")
	_, prepared, _ := prepareShared(t, f)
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
			results <- composition.Reconcile(sharedContext, entry.git, entry.control, composition.ReconcileRequest{RunID: filepath.Base(entry.git.runDirectory), Composition: "sample", Remote: f.remote, Workspace: entry.git.directory})
		}()
	}
	close(start)
	first, second := <-results, <-results
	if first.State != "ready" {
		first, second = second, first
	}
	if first.State != "ready" || first.Reconciliation.Publication.State != "promoted" || second.Failure == nil || second.Failure.Code != "concurrent_update" {
		t.Fatalf("CAS results: %+v / %+v", first, second)
	}
	c := readControl(t, f, f.client())
	if len(c.Revisions) != 1 || c.Targets["compose/hml-01/app"].Revision != prepared.RunID {
		t.Fatal("concurrent promotion duplicated candidate or lost publication")
	}
}
