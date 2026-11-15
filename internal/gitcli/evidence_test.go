package gitcli

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/natanaelnascimento/git-compose/internal/composition"
)

type requestProvider func(context.Context, string, string) ([]composition.MergeRequest, error)

func (p requestProvider) MergedRequests(ctx context.Context, source, target string) ([]composition.MergeRequest, error) {
	return p(ctx, source, target)
}

func TestMergeRequestEvidenceNeverChangesMissingSourceOrPublication(t *testing.T) {
	for _, scenario := range []string{"squash", "rebase", "merge", "wrong_snapshot", "non_ancestor", "missing_result", "no_result", "not_found", "outage", "base_missing", "no_snapshot", "cancelled"} {
		t.Run(scenario, func(t *testing.T) {
			f := newFixture(t, "sha1")
			source := f.branch("one", "main", "one.txt", "one\n")
			f.push()
			share(t, f, "one")
			if scenario != "no_snapshot" {
				first, _ := reconcileShared(t, f)
				requireReady(t, first)
				g := f.client()
				c := readControl(t, f, g)
				if _, err := composition.Promote(sharedContext, g, f.remote, c, first.RevisionID, c.Version, "publish"); err != nil {
					t.Fatal(err)
				}
			}
			f.git(f.seed, "checkout", "main")
			var result string
			switch scenario {
			case "merge":
				f.git(f.seed, "merge", "--no-ff", "--no-edit", "one")
				result = f.git(f.seed, "rev-parse", "HEAD")
			case "rebase":
				f.write("base.txt", "base advanced\n")
				f.commit("base advanced")
				f.git(f.seed, "cherry-pick", source)
				result = f.git(f.seed, "rev-parse", "HEAD")
			default:
				f.git(f.seed, "merge", "--squash", "one")
				result = f.commit("squash")
			}
			f.push()
			f.git(f.remote, "update-ref", "-d", "refs/heads/one")
			if scenario == "base_missing" {
				f.git(f.remote, "update-ref", "-d", "refs/heads/main")
			}
			before, checkout := f.git(f.remote, "show-ref"), f.git(f.seed, "status", "--porcelain=v1", "--branch")
			calls := 0
			ctx, cancel := context.WithCancel(sharedContext)
			defer cancel()
			provider := requestProvider(func(_ context.Context, from, to string) ([]composition.MergeRequest, error) {
				calls++
				if from != "one" || to != "main" {
					t.Fatal("wrong branches sent to provider")
				}
				mr := composition.MergeRequest{Project: "team/app", Number: 7, SourceSHA: source, SquashCommit: result}
				switch scenario {
				case "rebase":
					mr.SquashCommit, mr.MergeCommit = "", result
				case "wrong_snapshot":
					mr.SourceSHA = result
				case "non_ancestor":
					mr.SquashCommit = source
				case "missing_result":
					mr.SquashCommit = strings.Repeat("e", 40)
				case "no_result":
					mr.SquashCommit = ""
				case "not_found":
					return nil, nil
				case "outage":
					return nil, errors.New("PRIVATE-TOKEN")
				case "cancelled":
					cancel()
					return nil, ctx.Err()
				}
				return []composition.MergeRequest{mr}, nil
			})
			g := f.client()
			c := readControl(t, f, g)
			r := composition.Reconcile(ctx, g, c, composition.ReconcileRequest{RunID: filepath.Base(g.runDirectory), Composition: "sample", Remote: f.remote, Workspace: g.directory, MergeRequests: provider})
			if scenario == "cancelled" {
				if r.State != "cancelled" {
					t.Fatalf("cancellation ignored: %+v", r.Failure)
				}
			} else if r.State != "blocked" || r.Failure.Code != "missing_branch" || r.Preserved || r.Snapshot != nil {
				t.Fatalf("missing source became composable: %+v", r)
			}
			if before != f.git(f.remote, "show-ref") || checkout != f.git(f.seed, "status", "--porcelain=v1", "--branch") {
				t.Fatal("diagnostic changed refs or user checkout")
			}
			change := r.Reconciliation.Changes[1]
			if scenario == "merge" || scenario == "base_missing" || scenario == "no_snapshot" {
				if calls != 0 || change.MergeRequests != nil {
					t.Fatal("unnecessary provider lookup")
				}
				return
			}
			want := map[string]string{"squash": "integrated", "rebase": "integrated", "wrong_snapshot": "not_found", "non_ancestor": "unproven", "missing_result": "unknown", "no_result": "unknown", "not_found": "not_found", "outage": "unavailable", "cancelled": "unavailable"}[scenario]
			if calls != 1 || change.MergeRequests == nil || change.MergeRequests.State != want {
				t.Fatalf("wrong evidence: %+v; calls=%d", change.MergeRequests, calls)
			}
			if (scenario == "squash" || scenario == "rebase") && change.Integration != "integrated" {
				t.Fatal("correlated integration not reported")
			}
			data, err := json.Marshal(r)
			if err != nil || strings.Contains(string(data), "PRIVATE-TOKEN") {
				t.Fatal("provider error leaked into report")
			}
			shared, err := json.Marshal(readControl(t, f, f.client()))
			if err != nil || strings.Contains(string(shared), "mergeRequests") {
				t.Fatal("local evidence entered canonical control")
			}
		})
	}
}
