package server

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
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

func TestWebhookMigrationIdempotencyAndRecovery(t *testing.T) {
	dsn := database(t)
	ctx := context.Background()
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	// Upgrade the actual previous schema and preserve acknowledged inspection.
	if _, err = db.Exec(strings.Split(schema, "-- Additive v2 -> v3")[0]); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(`INSERT INTO git_compose_jobs (id,repository,composition,action,revision,expected,state,trigger,inspection_version)
 VALUES ('legacy-poll-123456','app','hml','reconcile','','','needs_inspection','poll','previous-control')`); err != nil {
		t.Fatal(err)
	}
	s := openTestStore(t, dsn)
	legacy, err := s.Get(ctx, "legacy-poll-123456")
	if err != nil || legacy.Trigger != "poll" || legacy.InspectionVersion != "previous-control" || legacy.RequestDigest != "" {
		t.Fatalf("migration lost previous state: %+v %v", legacy, err)
	}
	scope := hookSettings().Scopes[0]
	j := webhookJob(scope, hookUUID, "Push Hook", []byte(hookBody))
	var wg sync.WaitGroup
	results := make(chan error, 12)
	for range 12 {
		wg.Go(func() { _, err := s.EnqueueWebhook(ctx, j); results <- err })
	}
	wg.Wait()
	close(results)
	for err := range results {
		if err != nil {
			t.Fatal(err)
		}
	}
	claimed, err := s.Claim(ctx)
	if err != nil || claimed.ID != j.ID || claimed.Trigger != "webhook" || claimed.RequestDigest != j.RequestDigest {
		t.Fatalf("webhook admission: %+v %v", claimed, err)
	}
	changed := j
	changed.RequestDigest = "different-payload"
	if _, err = s.EnqueueWebhook(ctx, changed); !errors.Is(err, ErrEventConflict) {
		t.Fatalf("reused UUID accepted changed payload: %v", err)
	}
	other := webhookJob(scope, "550e8400-e29b-41d4-a716-446655440001", "Push Hook", []byte(hookBody))
	if _, err = s.EnqueueWebhook(ctx, other); !errors.Is(err, ErrBusy) {
		t.Fatalf("overlapping webhook admitted: %v", err)
	}
	// A running webhook at restart is never replayed, even under redelivery.
	s.Close()
	s = openTestStore(t, dsn)
	defer s.Close()
	duplicate, err := s.EnqueueWebhook(ctx, j)
	if err != nil || duplicate.State != "needs_inspection" {
		t.Fatalf("redelivery after restart: %+v %v", duplicate, err)
	}
	other.Composition = "other-scope"
	if _, err = s.EnqueueWebhook(ctx, other); !errors.Is(err, ErrInspectionRequired) {
		t.Fatalf("webhook bypassed inspection of another scope: %v", err)
	}
	if _, err = s.EnqueuePoll(ctx, other); !errors.Is(err, ErrInspectionRequired) {
		t.Fatalf("poll bypassed webhook inspection: %v", err)
	}
	if _, err = s.Acknowledge(ctx, j.ID, strings.Repeat("a", 40)); err != nil {
		t.Fatal(err)
	}
	if _, err = s.EnqueueWebhook(ctx, other); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Claim(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Claim(ctx); !errors.Is(err, ErrNotFound) {
		t.Fatalf("redelivery requeued interrupted webhook: %v", err)
	}
}

func TestWebhookWorkerReadsGitForDelayedEvents(t *testing.T) {
	for _, mode := range []string{"manual", "automatic"} {
		t.Run(mode, func(t *testing.T) {
			store := openTestStore(t, database(t))
			engine, scope, remote := engineFixture(t)
			hooks := hookSettings()
			engine.Settings.GitLabWebhooks = hooks.GitLabWebhooks
			engine.Settings.Installation.Repositories[0].GitLab = hooks.Installation.Repositories[0].GitLab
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
			handler := Handler(ctx, engine.Settings, store, engine)
			post := func(uuid, event, body string) string {
				t.Helper()
				w := httptest.NewRecorder()
				handler.ServeHTTP(w, hookRequest("/hooks/gitlab/app/hml", body, uuid, event, hooks.GitLabWebhooks[0].Token))
				if w.Code != 202 {
					t.Fatalf("webhook: %d %s", w.Code, w.Body)
				}
				var response map[string]string
				if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
					t.Fatal(err)
				}
				return response["id"]
			}
			done := make(chan error, 1)
			go func() { done <- Work(ctx, store, engine) }()
			t.Cleanup(func() {
				cancel()
				select {
				case err := <-done:
					if err != nil {
						t.Error(err)
					}
				case <-time.After(10 * time.Second):
					t.Error("worker did not stop")
				}
			})
			wait := func(id string) composition.Report {
				t.Helper()
				var job Job
				eventually(t, func() bool {
					var err error
					job, err = store.Get(ctx, id)
					return err == nil && (job.State == "completed" || job.State == "needs_inspection")
				})
				var report composition.Report
				if job.State != "completed" || json.Unmarshal(job.Result, &report) != nil || report.State != "ready" || !report.Preserved {
					t.Fatalf("job failed: %+v", job)
				}
				return report
			}
			initialHead := testGit(t, remote, "rev-parse", "feature/one")
			firstID := post(hookUUID, "Push Hook", hookBody)
			first := wait(firstID)
			if first.Snapshot.Inputs[1].SHA != initialHead {
				t.Fatal("trusted event SHA instead of Git")
			}
			refs := testGit(t, remote, "show-ref")
			for range 3 {
				if id := post(hookUUID, "Push Hook", hookBody); id != firstID {
					t.Fatal("duplicate delivery created new job")
				}
			}
			if testGit(t, remote, "show-ref") != refs {
				t.Fatal("duplicate changed refs")
			}
			source := filepath.Join(filepath.Dir(remote), "source")
			if err := os.WriteFile(filepath.Join(source, "one"), []byte("latest\n"), 0600); err != nil {
				t.Fatal(err)
			}
			testGit(t, source, "add", "one")
			testGit(t, source, "commit", "-m", "advance source")
			newHead := testGit(t, source, "rev-parse", "HEAD")
			testGit(t, source, "push", "origin", "feature/one")
			checkout := testGit(t, source, "status", "--porcelain=v1", "--branch")
			// Payload still describes an old/arbitrary head; the current Git
			// state must win, regardless of delivery order and event type.
			latest := wait(post("550e8400-e29b-41d4-a716-446655440001", "Push Hook", hookBody))
			if latest.Snapshot.Inputs[1].SHA != newHead || latest.RevisionID == first.RevisionID || testGit(t, remote, "show", latest.ResultCommit+":one") != "latest" {
				t.Fatal("delayed event did not reconcile current snapshot/tree")
			}
			refs = testGit(t, remote, "show-ref")
			mrBody := strings.Replace(hookBody, `"push"`, `"merge_request"`, 1)
			reused := wait(post("550e8400-e29b-41d4-a716-446655440002", "Merge Request Hook", mrBody))
			if reused.RevisionID != latest.RevisionID || testGit(t, remote, "show-ref") != refs {
				t.Fatal("out-of-order event duplicated revision/publication")
			}
			published := testGit(t, remote, "for-each-ref", "--format=%(objectname)", "refs/heads/compose/hml")
			if (mode == "manual" && published != "") || (mode == "automatic" && published != latest.ResultCommit) {
				t.Fatal("webhook overrode canonical promotion policy")
			}
			if testGit(t, remote, "rev-parse", "feature/one") != newHead || testGit(t, source, "status", "--porcelain=v1", "--branch") != checkout {
				t.Fatal("source or checkout changed")
			}
			var count int
			if err := store.db.QueryRow("SELECT count(*) FROM git_compose_jobs WHERE trigger='webhook'").Scan(&count); err != nil || count != 3 {
				t.Fatalf("unexpected job count: %d %v", count, err)
			}
		})
	}
}
