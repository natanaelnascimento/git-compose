package server

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/natanaelnascimento/git-compose/internal/composition"
	"github.com/natanaelnascimento/git-compose/internal/gitcli"
	"github.com/natanaelnascimento/git-compose/internal/workspace"
)

func eventually(t *testing.T, check func() bool) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		if check() {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("condition did not become true")
}

func TestPollingMigrationAdmissionAndDurableInspection(t *testing.T) {
	dsn := database(t)
	ctx := context.Background()
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	// Install exactly the previous schema, with an interrupted API operation.
	if _, err = db.Exec(strings.Split(schema, "-- Additive")[0]); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(`INSERT INTO git_compose_jobs (id,repository,composition,action,revision,expected,state)
 VALUES ('interrupted-123456','app','hml','reconcile','','','running')`); err != nil {
		t.Fatal(err)
	}
	s := openTestStore(t, dsn)
	j, err := s.Get(ctx, "interrupted-123456")
	if err != nil || j.State != "needs_inspection" || j.Trigger != "api" {
		t.Fatalf("migration lost job: %+v %v", j, err)
	}
	var version int
	if err = db.QueryRow("SELECT version FROM git_compose_schema").Scan(&version); err != nil || version != 5 {
		t.Fatalf("schema: %d %v", version, err)
	}
	poll := Job{ID: "poll-migration-123456", Repository: "app", Composition: "other"}
	if _, err = s.EnqueuePoll(ctx, poll); !errors.Is(err, ErrInspectionRequired) {
		t.Fatalf("ignored interrupted job in another scope: %v", err)
	}
	s.Close()
	s = openTestStore(t, dsn)
	if _, err = s.EnqueuePoll(ctx, poll); !errors.Is(err, ErrInspectionRequired) {
		t.Fatalf("restart bypassed inspection: %v", err)
	}
	// Explicit manual work may repair state; it never implicitly acknowledges.
	manual := Job{ID: "manual-repair-123456", Repository: "app", Composition: "hml", Action: "reconcile"}
	if _, err = s.Enqueue(ctx, manual); err != nil {
		t.Fatal(err)
	}
	claimed, err := s.Claim(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.Finish(ctx, claimed, json.RawMessage(`{"state":"ready"}`), false); err != nil {
		t.Fatal(err)
	}
	if _, err = s.EnqueuePoll(ctx, poll); !errors.Is(err, ErrInspectionRequired) {
		t.Fatalf("manual work implicitly acknowledged: %v", err)
	}
	jobs, err := s.List(ctx, "app", "hml", true)
	if err != nil || len(jobs) != 1 || jobs[0].ID != j.ID || jobs[0].Result != nil {
		t.Fatalf("pending inspection not discoverable as summary: %+v %v", jobs, err)
	}
	if _, err = s.Acknowledge(ctx, j.ID, strings.Repeat("a", 40)); err != nil {
		t.Fatal(err)
	}
	if jobs, err = s.List(ctx, "app", "hml", true); err != nil || len(jobs) != 0 {
		t.Fatalf("acknowledged job still pending: %+v %v", jobs, err)
	}
	// API and multiple polling scopes compete through the same admission path.
	var wg sync.WaitGroup
	results := make(chan error, 12)
	for i := range 12 {
		wg.Go(func() {
			request := Job{ID: fmt.Sprintf("concurrent-job-%04d", i), Repository: "app", Composition: "hml", Action: "reconcile"}
			var err error
			if i%3 == 0 {
				_, err = s.Enqueue(ctx, request)
			} else if i%3 == 1 {
				_, err = s.EnqueuePoll(ctx, request)
			} else {
				_, err = s.EnqueueWebhook(ctx, request)
			}
			results <- err
		})
	}
	wg.Wait()
	close(results)
	winners := 0
	for err := range results {
		if err == nil {
			winners++
		} else if !errors.Is(err, ErrBusy) {
			t.Fatal(err)
		}
	}
	if winners != 1 {
		t.Fatalf("overlapping API/poll jobs: %d winners", winners)
	}
	if _, err = s.EnqueuePoll(ctx, Job{ID: "separate-repo-123456", Repository: "other", Composition: "hml"}); err != nil {
		t.Fatalf("other repository blocked: %v", err)
	}
}

func acknowledge(t *testing.T, handler interface {
	ServeHTTP(http.ResponseWriter, *http.Request)
}, token, id, version string) int {
	t.Helper()
	req := httptest.NewRequest("POST", "/v1/jobs/"+id+"/acknowledge", strings.NewReader(fmt.Sprintf(`{"expected":%q}`, version)))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec.Code
}

func TestCentralPollingReusesSnapshotsAndFollowsSourceUpdates(t *testing.T) {
	for _, mode := range []string{"manual", "automatic"} {
		t.Run(mode, func(t *testing.T) {
			s := openTestStore(t, database(t))
			engine, scope, remote := engineFixture(t)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if mode == "automatic" {
				run, err := workspace.Create(engine.Settings.Installation.StateDirectory)
				if err != nil {
					t.Fatal(err)
				}
				git := gitcli.New(run.Directory)
				c, err := git.ReadControl(ctx, remote)
				if err != nil {
					t.Fatal(err)
				}
				d, err := composition.DefinitionAt(c, scope.Composition)
				if err != nil {
					t.Fatal(err)
				}
				if _, err = composition.Share(ctx, git, remote, c, d.Definition, d.Target, mode, c.Version, run.ID); err != nil {
					t.Fatal(err)
				}
			}
			zero := 0.0
			engine.Settings.Polling = &PollingSettings{Enabled: true, Interval: "1s", MaxBackoff: "4s", Jitter: &zero}
			workerDone, pollDone := make(chan error, 1), make(chan error, 1)
			go func() { workerDone <- Work(ctx, s, engine) }()
			go func() { pollDone <- Poll(ctx, engine.Settings, s) }()
			t.Cleanup(func() {
				cancel()
				for _, done := range []chan error{workerDone, pollDone} {
					select {
					case err := <-done:
						if err != nil {
							t.Error(err)
						}
					case <-time.After(10 * time.Second):
						t.Error("poll/worker shutdown timed out")
					}
				}
			})
			var first Job
			eventually(t, func() bool {
				var err error
				first, err = scanJob(s.db.QueryRow("SELECT " + jobColumns + " FROM git_compose_jobs WHERE trigger='poll' AND state='completed' ORDER BY created_at LIMIT 1"))
				return err == nil
			})
			var initial composition.Report
			if err := json.Unmarshal(first.Result, &initial); err != nil || !initial.Preserved {
				t.Fatalf("first round: %s %v", first.Result, err)
			}
			refs := testGit(t, remote, "show-ref")
			eventually(t, func() bool {
				var count int
				_ = s.db.QueryRow("SELECT count(*) FROM git_compose_jobs WHERE state='completed' AND trigger='poll'").Scan(&count)
				return count >= 2
			})
			if testGit(t, remote, "show-ref") != refs {
				t.Fatal("unchanged round changed canonical refs")
			}
			source := filepath.Join(filepath.Dir(remote), "source")
			if err := os.WriteFile(filepath.Join(source, "one"), []byte("updated\n"), 0600); err != nil {
				t.Fatal(err)
			}
			testGit(t, source, "add", "one")
			testGit(t, source, "commit", "-m", "advance source")
			head := testGit(t, source, "rev-parse", "HEAD")
			testGit(t, source, "push", "origin", "feature/one")
			var updated composition.Report
			eventually(t, func() bool {
				job, err := scanJob(s.db.QueryRow("SELECT " + jobColumns + " FROM git_compose_jobs WHERE state='completed' AND trigger='poll' ORDER BY created_at DESC LIMIT 1"))
				if err != nil || json.Unmarshal(job.Result, &updated) != nil || updated.Snapshot == nil {
					return false
				}
				return updated.Snapshot.Inputs[1].SHA == head
			})
			if updated.RevisionID == initial.RevisionID || testGit(t, remote, "show", updated.ResultCommit+":one") != "updated" {
				t.Fatal("did not reconstruct updated candidate")
			}
			if testGit(t, remote, "rev-parse", "refs/heads/feature/one") != head {
				t.Fatal("poll changed source")
			}
			published := testGit(t, remote, "for-each-ref", "--format=%(objectname)", "refs/heads/compose/hml")
			if mode == "manual" && published != "" || mode == "automatic" && published != updated.ResultCommit {
				t.Fatalf("publication policy violated: %s", published)
			}
			// Stale promotion is deliberately uncertain. Polling must pause until
			// an operator explicitly acknowledges this particular historical job.
			request := Job{ID: "stale-promotion-123456", Repository: scope.Repository, Composition: scope.Composition, Action: "promote", Revision: updated.RevisionID, Expected: strings.Repeat("0", 40)}
			eventually(t, func() bool { _, err := s.Enqueue(ctx, request); return err == nil })
			eventually(t, func() bool { j, err := s.Get(ctx, request.ID); return err == nil && j.State == "needs_inspection" })
			refs = testGit(t, remote, "show-ref")
			if _, err := s.EnqueuePoll(ctx, Job{ID: "blocked-poll-123456", Repository: scope.Repository, Composition: scope.Composition}); !errors.Is(err, ErrInspectionRequired) {
				t.Fatalf("poll bypassed CAS failure: %v", err)
			}
			handler := Handler(ctx, engine.Settings, s, engine)
			listRequest := httptest.NewRequest("GET", "/v1/repositories/app/compositions/hml/jobs?state=needs_inspection", nil)
			listRequest.Header.Set("Authorization", "Bearer "+engine.Settings.Token)
			listResponse := httptest.NewRecorder()
			handler.ServeHTTP(listResponse, listRequest)
			var pending []Job
			if listResponse.Code != 200 || json.Unmarshal(listResponse.Body.Bytes(), &pending) != nil || len(pending) != 1 || pending[0].ID != request.ID || pending[0].Result != nil {
				t.Fatalf("pending jobs API: %d %s", listResponse.Code, listResponse.Body)
			}
			if code := acknowledge(t, handler, engine.Settings.Token, request.ID, request.Expected); code != 409 {
				t.Fatalf("stale acknowledgement: %d", code)
			}
			inspection, err := engine.Inspect(ctx, scope)
			if err != nil {
				t.Fatal(err)
			}
			if code := acknowledge(t, handler, engine.Settings.Token, request.ID, inspection.Version); code != 200 {
				t.Fatalf("acknowledgement: %d", code)
			}
			if testGit(t, remote, "show-ref") != refs {
				t.Fatal("acknowledgement wrote Git")
			}
			eventually(t, func() bool {
				var count int
				_ = s.db.QueryRow("SELECT count(*) FROM git_compose_jobs WHERE trigger='poll' AND state='completed' AND created_at > (SELECT updated_at FROM git_compose_jobs WHERE id=$1)", request.ID).Scan(&count)
				return count > 0
			})
		})
	}
}

func TestPollingRetriesOnlyInitialReadFailures(t *testing.T) {
	engine, scope, remote := engineFixture(t)
	if err := os.Rename(remote, remote+".offline"); err != nil {
		t.Fatal(err)
	}
	j := Job{Repository: scope.Repository, Composition: scope.Composition, Action: "reconcile", Trigger: "poll"}
	data, inspection := engine.Execute(context.Background(), j)
	if inspection || !strings.Contains(string(data), `"retryable":true`) {
		t.Fatalf("safe read not retryable: %s inspection=%v", data, inspection)
	}
	j.Trigger = "api"
	if data, inspection = engine.Execute(context.Background(), j); !inspection {
		t.Fatalf("changed manual failure contract: %s", data)
	}
	if err := os.Rename(remote+".offline", remote); err != nil {
		t.Fatal(err)
	}
	j.Trigger = "poll"
	if data, inspection = engine.Execute(context.Background(), j); inspection || strings.Contains(string(data), `"retryable":true`) {
		t.Fatalf("read recovery failed: %s", data)
	}
}

func TestPollingScopesShareWorkerAndRecoverFromInitialReadOutage(t *testing.T) {
	s := openTestStore(t, database(t))
	engine, scope, remote := engineFixture(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	run, err := workspace.Create(engine.Settings.Installation.StateDirectory)
	if err != nil {
		t.Fatal(err)
	}
	git := gitcli.New(run.Directory)
	c, err := git.ReadControl(ctx, remote)
	if err != nil {
		t.Fatal(err)
	}
	other := Scope{Repository: scope.Repository, Composition: "other", Target: "compose/other"}
	if _, err = composition.Share(ctx, git, remote, c, composition.Definition{SchemaVersion: 1, ID: other.Composition, Repository: scope.Repository, Base: "main", Sources: []string{}}, other.Target, "manual", c.Version, run.ID); err != nil {
		t.Fatal(err)
	}
	engine.Settings.Scopes = append(engine.Settings.Scopes, other)
	zero := 0.0
	engine.Settings.Polling = &PollingSettings{Enabled: true, Interval: "1s", MaxBackoff: "2s", Jitter: &zero}
	if err = os.Rename(remote, remote+".offline"); err != nil {
		t.Fatal(err)
	}
	workerDone, pollDone := make(chan error, 1), make(chan error, 1)
	go func() { workerDone <- Work(ctx, s, engine) }()
	go func() { pollDone <- Poll(ctx, engine.Settings, s) }()
	expectFailure := false
	t.Cleanup(func() {
		cancel()
		for _, done := range []chan error{workerDone, pollDone} {
			select {
			case err := <-done:
				if err != nil && !expectFailure {
					t.Error(err)
				}
			case <-time.After(10 * time.Second):
				t.Error("scheduler/worker did not stop")
			}
		}
	})
	eventually(t, func() bool {
		var count int
		_ = s.db.QueryRow(`SELECT count(*) FROM git_compose_jobs WHERE trigger='poll' AND state='completed' AND result->>'retryable'='true'`).Scan(&count)
		return count > 0
	})
	if err = os.Rename(remote+".offline", remote); err != nil {
		t.Fatal(err)
	}
	eventually(t, func() bool {
		var scopes int
		_ = s.db.QueryRow(`SELECT count(DISTINCT composition) FROM git_compose_jobs WHERE trigger='poll' AND state='completed' AND result->>'state'='ready'`).Scan(&scopes)
		return scopes == 2
	})
	if testGit(t, remote, "for-each-ref", "--format=%(refname)", "refs/heads/compose/") != "" {
		t.Fatal("polling published manual scopes")
	}
	// Fatal scheduler SQL failure propagates; other scopes are cancelled too.
	expectFailure = true
	if err = s.db.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-pollDone:
		if err == nil {
			t.Fatal("database failure silently stopped a loop")
		}
		pollDone <- nil // already joined; cleanup still waits for the worker
	case <-time.After(10 * time.Second):
		t.Fatal("database failure did not stop execution")
	}
}
