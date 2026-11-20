package server

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/natanaelnascimento/git-compose/internal/composition"
	"github.com/natanaelnascimento/git-compose/internal/config"
	"github.com/natanaelnascimento/git-compose/internal/gitcli"
	"github.com/natanaelnascimento/git-compose/internal/workspace"
)

func database(t *testing.T) string {
	t.Helper()
	dsn := os.Getenv("GIT_COMPOSE_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("defina GIT_COMPOSE_TEST_DATABASE_URL para PostgreSQL temporário")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatal("invalid test database")
	}
	t.Cleanup(func() { db.Close() })
	schema := fmt.Sprintf("test_%d", time.Now().UnixNano())
	if _, err = db.ExecContext(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = db.Exec("DROP SCHEMA " + schema + " CASCADE") })
	u, err := url.Parse(dsn)
	if err != nil {
		t.Fatal(err)
	}
	query := u.Query()
	query.Set("search_path", schema)
	u.RawQuery = query.Encode()
	return u.String()
}

func openTestStore(t *testing.T, dsn string) *Store {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	s, err := OpenStore(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	return s
}

func TestPostgresIdempotencyConcurrencyAndRecovery(t *testing.T) {
	dsn := database(t)
	s := openTestStore(t, dsn)
	ctx := context.Background()
	if other, err := OpenStore(ctx, dsn); err == nil {
		other.Close()
		t.Fatal("second instance acquired service lock")
	}
	j := Job{ID: "job-1234567890123456", Repository: "app", Composition: "hml", Action: "reconcile"}
	var wg sync.WaitGroup
	errorsCh := make(chan error, 12)
	for range 12 {
		wg.Go(func() { _, err := s.Enqueue(ctx, j); errorsCh <- err })
	}
	wg.Wait()
	close(errorsCh)
	for err := range errorsCh {
		if err != nil {
			t.Fatal(err)
		}
	}
	different := j
	different.ID = "another-123456789012"
	if _, err := s.Enqueue(ctx, different); !errors.Is(err, ErrBusy) {
		t.Fatalf("overlapping job accepted: %v", err)
	}
	different = j
	different.Action = "promote"
	if _, err := s.Enqueue(ctx, different); !errors.Is(err, ErrBusy) {
		t.Fatalf("key reused with different payload: %v", err)
	}
	claimed, err := s.Claim(ctx)
	if err != nil || claimed.ID != j.ID {
		t.Fatalf("claim: %+v %v", claimed, err)
	}
	queued := Job{ID: "queued-123456789012", Repository: "other", Composition: "hml", Action: "reconcile"}
	if _, err = s.Enqueue(ctx, queued); err != nil {
		t.Fatal(err)
	}
	s.Close()
	s = openTestStore(t, dsn)
	defer s.Close()
	interrupted, err := s.Get(ctx, j.ID)
	if err != nil || interrupted.State != "needs_inspection" {
		t.Fatalf("replayed interrupted operation: %+v %v", interrupted, err)
	}
	next, err := s.Claim(ctx)
	if err != nil || next.ID != queued.ID {
		t.Fatalf("queued operation not recovered: %+v %v", next, err)
	}
	if err = s.Finish(ctx, next, json.RawMessage(`{"state":"ready"}`), false); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Claim(ctx); !errors.Is(err, ErrNotFound) {
		t.Fatalf("repeated finished job: %v", err)
	}
	if _, err = s.db.Exec("UPDATE git_compose_schema SET version=999"); err != nil {
		t.Fatal(err)
	}
	s.Close()
	if incompatible, err := OpenStore(ctx, dsn); err == nil {
		incompatible.Close()
		t.Fatal("accepted future schema")
	}
}

func testGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir, "-c", "core.hooksPath=/dev/null", "-c", "commit.gpgSign=false"}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null", "GIT_AUTHOR_NAME=Test", "GIT_AUTHOR_EMAIL=test@example.com", "GIT_COMMITTER_NAME=Test", "GIT_COMMITTER_EMAIL=test@example.com")
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v %s", args, err, output)
	}
	return strings.TrimSpace(string(output))
}

func engineFixture(t *testing.T) (Engine, Scope, string) {
	t.Helper()
	root := t.TempDir()
	source := filepath.Join(root, "source")
	remote := filepath.Join(root, "remote.git")
	if err := os.Mkdir(source, 0700); err != nil {
		t.Fatal(err)
	}
	testGit(t, root, "init", "--bare", remote)
	testGit(t, source, "init", "-b", "main")
	if err := os.WriteFile(filepath.Join(source, "base"), []byte("base\n"), 0600); err != nil {
		t.Fatal(err)
	}
	testGit(t, source, "add", ".")
	testGit(t, source, "commit", "-m", "base")
	testGit(t, source, "switch", "-c", "feature/one")
	if err := os.WriteFile(filepath.Join(source, "one"), []byte("one\n"), 0600); err != nil {
		t.Fatal(err)
	}
	testGit(t, source, "add", ".")
	testGit(t, source, "commit", "-m", "one")
	testGit(t, source, "remote", "add", "origin", remote)
	testGit(t, source, "push", "origin", "main", "feature/one")
	s := Settings{TimeoutSeconds: 30, Token: strings.Repeat("t", 32), Installation: config.Installation{StateDirectory: filepath.Join(root, "state"), Repositories: []config.Repository{{ID: "app", Remote: remote}}}}
	scope := Scope{Repository: "app", Composition: "hml", Target: "compose/hml"}
	s.Scopes = []Scope{scope}
	run, err := workspace.Create(s.Installation.StateDirectory)
	if err != nil {
		t.Fatal(err)
	}
	git := gitcli.New(run.Directory)
	c, err := git.ReadControl(context.Background(), remote)
	if err != nil {
		t.Fatal(err)
	}
	_, err = composition.Share(context.Background(), git, remote, c, composition.Definition{SchemaVersion: 1, ID: "hml", Repository: "app", Base: "main", Sources: []string{"feature/one"}}, scope.Target, "manual", "absent", run.ID)
	if err != nil {
		t.Fatal(err)
	}
	return Engine{Settings: s}, scope, remote
}

func TestHTTPWorkerUsesRealGitAndSurvivesDuplicateRequests(t *testing.T) {
	for _, mode := range []string{"machine", "browser"} {
		t.Run(mode, func(t *testing.T) {
			dsn := database(t)
			store := openTestStore(t, dsn)
			defer store.Close()
			engine, scope, remote := engineFixture(t)
			before := testGit(t, remote, "rev-parse", "refs/heads/feature/one")
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if mode == "browser" {
				engine.Settings.Web = browserSettings().Web
			}
			handler := Handler(ctx, engine.Settings, store, engine)
			var cookie *http.Cookie
			var csrf string
			if mode == "browser" {
				cookie, csrf = browserLogin(t, handler, engine.Settings)
				if w := browserRequest(t, handler, "GET", "/", "", "", "", nil); w.Code != 200 {
					t.Fatal("embedded frontend unavailable", w.Code)
				}
			}
			post := func(id, action, body string) Job {
				t.Helper()
				path := "/v1/repositories/app/compositions/hml/" + action
				if mode == "browser" {
					path = "https://compose.example.com/web/api" + path
				}
				req := httptest.NewRequest("POST", path, strings.NewReader(body))
				if mode == "browser" {
					req.AddCookie(cookie)
					req.Header.Set("Origin", engine.Settings.Web.PublicOrigin)
					req.Header.Set("X-CSRF-Token", csrf)
				} else {
					req.Header.Set("Authorization", "Bearer "+engine.Settings.Token)
				}
				req.Header.Set("Content-Type", "application/json")
				req.Header.Set("Idempotency-Key", id)
				rec := httptest.NewRecorder()
				handler.ServeHTTP(rec, req)
				if rec.Code != 202 {
					t.Fatalf("POST: %d %s", rec.Code, rec.Body)
				}
				var j Job
				if err := json.Unmarshal(rec.Body.Bytes(), &j); err != nil {
					t.Fatal(err)
				}
				return j
			}
			j := post("reconcile-1234567890", "reconcile", "{}")
			duplicate := post(j.ID, "reconcile", "{}")
			if j.ID != duplicate.ID {
				t.Fatal("duplicate request created another operation")
			}
			done := make(chan error, 1)
			go func() { done <- Work(ctx, store, engine) }()
			wait := func(id string) Job {
				t.Helper()
				deadline := time.Now().Add(20 * time.Second)
				for time.Now().Before(deadline) {
					job, err := store.Get(ctx, id)
					if err != nil {
						t.Fatal(err)
					}
					if job.State == "completed" || job.State == "needs_inspection" {
						return job
					}
					time.Sleep(20 * time.Millisecond)
				}
				t.Fatal("job did not complete")
				return Job{}
			}
			prepared := wait(j.ID)
			if prepared.State != "completed" {
				t.Fatalf("reconcile: %+v", prepared)
			}
			var report composition.Report
			if err := json.Unmarshal(prepared.Result, &report); err != nil || !report.Preserved || report.State != "ready" || report.Workspace != "" {
				t.Fatalf("report: %+v %v", report, err)
			}
			if testGit(t, remote, "for-each-ref", "--format=%(refname)", "refs/heads/compose/hml") != "" {
				t.Fatal("manual reconcile published")
			}
			inspected, err := engine.Inspect(ctx, scope)
			if err != nil {
				t.Fatal(err)
			}
			body := fmt.Sprintf(`{"revision":%q,"expected":%q}`, report.RevisionID, inspected.Version)
			promotion := post("promote-123456789012", "promote", body)
			published := wait(promotion.ID)
			if published.State != "completed" {
				t.Fatalf("promote: %+v", published)
			}
			if testGit(t, remote, "rev-parse", "refs/heads/compose/hml") != report.ResultCommit || testGit(t, remote, "rev-parse", "refs/heads/feature/one") != before {
				t.Fatal("publication/source invariant violated")
			}
			if testGit(t, remote, "show", report.ResultCommit+":one") != "one" {
				t.Fatal("composed tree missing source")
			}
			stale := post("stale-promote-123456", "promote", body)
			if result := wait(stale.ID); result.State != "needs_inspection" || !strings.Contains(string(result.Result), "concurrent_update") {
				t.Fatalf("stale promotion: %+v", result)
			}
			retry := post(promotion.ID, "promote", body)
			if retry.State != "completed" {
				t.Fatal("completed promotion requeued")
			}
			cancel()
			if err := <-done; err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestEngineRejectsChangedTarget(t *testing.T) {
	engine, scope, _ := engineFixture(t)
	engine.Settings.Scopes[0].Target = "compose/unauthorized"
	data, inspection := engine.Execute(context.Background(), Job{Repository: scope.Repository, Composition: scope.Composition, Action: "reconcile"})
	if !inspection || !strings.Contains(string(data), "scope_changed") {
		t.Fatalf("changed target accepted: %s", data)
	}
}

func TestServerLifecycleAndLostDatabaseLock(t *testing.T) {
	dsn := database(t)
	engine, _, _ := engineFixture(t)
	settings := engine.Settings
	settings.Polling = &PollingSettings{Enabled: true, Interval: "1s"}
	settings.Retention = &RetentionSettings{Enabled: true}
	settings.DatabaseURL = dsn
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	settings.Listen = listener.Addr().String()
	listener.Close()
	client := &http.Client{Timeout: time.Second}
	start := func() (context.CancelFunc, chan error) {
		t.Helper()
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan error, 1)
		go func() { done <- Run(ctx, settings) }()
		t.Cleanup(cancel)
		deadline := time.Now().Add(10 * time.Second)
		for time.Now().Before(deadline) {
			response, err := client.Get("http://" + settings.Listen + "/readyz")
			if err == nil {
				response.Body.Close()
				if response.StatusCode == 200 {
					return cancel, done
				}
			}
			select {
			case err := <-done:
				t.Fatalf("startup failed: %v", err)
			default:
			}
			time.Sleep(20 * time.Millisecond)
		}
		t.Fatal("server did not become ready")
		return nil, nil
	}
	cancel, done := start()
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("graceful shutdown: %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("shutdown timed out")
	}
	_, done = start()
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var pid int
	if err := db.QueryRow(`SELECT pid FROM pg_locks WHERE locktype='advisory' AND objid=1734961817
 AND database=(SELECT oid FROM pg_database WHERE datname=current_database())`).Scan(&pid); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("SELECT pg_terminate_backend($1)", pid); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("lost lock did not fail the server")
		}
	case <-time.After(10 * time.Second):
		t.Fatal("lost lock left server running")
	}
}

func TestEngineFiltersControlAndRejectsAnotherCompositionRevision(t *testing.T) {
	engine, scope, remote := engineFixture(t)
	ctx := context.Background()
	run, err := workspace.Create(engine.Settings.Installation.StateDirectory)
	if err != nil {
		t.Fatal(err)
	}
	git := gitcli.New(run.Directory)
	control, err := git.ReadControl(ctx, remote)
	if err != nil {
		t.Fatal(err)
	}
	control, err = composition.Share(ctx, git, remote, control, composition.Definition{SchemaVersion: 1, ID: "other", Repository: "app", Base: "main", Sources: []string{}}, "compose/other", "manual", control.Version, run.ID)
	if err != nil {
		t.Fatal(err)
	}
	request := composition.ReconcileRequest{RunID: run.ID, Composition: "other", Remote: remote, Workspace: run.Repository}
	prepared := composition.Reconcile(ctx, git, control, request)
	if !prepared.Preserved {
		t.Fatalf("failed fixture: %+v", prepared)
	}
	inspection, err := engine.Inspect(ctx, scope)
	if err != nil || len(inspection.State.Definitions) != 1 || len(inspection.State.Revisions) != 0 || inspection.State.Definitions["other"].Version != "" {
		t.Fatalf("leaked unscoped metadata: %+v %v", inspection, err)
	}
	for ref := range inspection.ObservedRefs {
		if strings.Contains(ref, "other") || strings.Contains(ref, run.ID) {
			t.Fatal("leaked unscoped ref")
		}
	}
	result, needsInspection := engine.Execute(ctx, Job{Repository: "app", Composition: scope.Composition, Action: "promote", Revision: prepared.RevisionID, Expected: prepared.ControlVersion})
	if !needsInspection || !strings.Contains(string(result), "not_ready") {
		t.Fatalf("promoted unscoped revision: %s", result)
	}
}
