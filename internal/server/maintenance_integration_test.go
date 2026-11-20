package server

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/natanaelnascimento/git-compose/internal/composition"
	"github.com/natanaelnascimento/git-compose/internal/workspace"
)

func TestRetentionPreservesGitIdempotencyAndProtectedJobs(t *testing.T) {
	store := openTestStore(t, database(t))
	engine, scope, remote := engineFixture(t)
	ctx := context.Background()
	job := Job{ID: "retention-ready-123456", Repository: scope.Repository, Composition: scope.Composition, Action: "reconcile"}
	if _, err := store.Enqueue(ctx, job); err != nil {
		t.Fatal(err)
	}
	claimed, err := store.Claim(ctx)
	if err != nil {
		t.Fatal(err)
	}
	data, inspection := engine.Execute(ctx, claimed)
	if inspection {
		t.Fatal(string(data))
	}
	if err := store.Finish(ctx, claimed, data, false); err != nil {
		t.Fatal(err)
	}
	var report composition.Report
	if err := json.Unmarshal(data, &report); err != nil {
		t.Fatal(err)
	}
	promoted, needsInspection := engine.Execute(ctx, Job{ID: "retention-promotion", Repository: scope.Repository, Composition: scope.Composition, Action: "promote", Revision: report.RevisionID, Expected: report.ControlVersion})
	if needsInspection {
		t.Fatal(string(promoted))
	}
	// Local-only evidence must survive compaction, including source removal and
	// automatic-publication diagnostics that are not in preserved revision JSON.
	var full map[string]any
	if err := json.Unmarshal(data, &full); err != nil {
		t.Fatal(err)
	}
	full["reconciliation"] = map[string]any{"sourceRemoval": map[string]any{"state": "preserved", "evidence": []string{"proof"}}}
	data, err = json.Marshal(full)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.db.Exec(`UPDATE git_compose_jobs SET result=$2,updated_at=now()-interval '8 days' WHERE id=$1`, job.ID, data); err != nil {
		t.Fatal(err)
	}
	// Include failed/acknowledged, unresolved, active and out-of-scope jobs.
	protected := []struct{ state, outcome, scope, ack string }{
		{"needs_inspection", "failed", "hml", ""}, {"needs_inspection", "ready", "hml", "checked"},
		{"completed", "awaiting_resolution", "hml", ""}, {"running", "ready", "hml", ""},
		{"queued", "ready", "hml", ""}, {"completed", "ready", "not-authorized", ""},
	}
	for i, p := range protected {
		run, err := workspace.Create(engine.Settings.Installation.StateDirectory)
		if err != nil {
			t.Fatal(err)
		}
		id := fmt.Sprintf("protected-job-%04d", i)
		if err := os.WriteFile(filepath.Join(run.Directory, serverRunMarker), []byte(id), 0600); err != nil {
			t.Fatal(err)
		}
		payload := fmt.Sprintf(`{"state":%q,"runId":%q,"preserved":true}`, p.outcome, run.ID)
		if _, err := store.db.Exec(`INSERT INTO git_compose_jobs (id,repository,composition,action,revision,expected,state,result,inspection_version,updated_at)
 VALUES ($1,$2,$3,'reconcile','','',$4,$5,$6,now()-interval '8 days')`, id, fmt.Sprintf("protected-%d", i), p.scope, p.state, []byte(payload), p.ack); err != nil {
			t.Fatal(err)
		}
		engine.Settings.Scopes = append(engine.Settings.Scopes, Scope{Repository: fmt.Sprintf("protected-%d", i), Composition: "hml", Target: "compose/hml"})
		t.Cleanup(func() {
			if _, err := os.Stat(run.Directory); err != nil {
				t.Error("protected run removed", err)
			}
		})
	}
	before := testGit(t, remote, "for-each-ref", "--format=%(refname) %(objectname)")
	count, err := store.Compact(ctx, engine.Settings, time.Now().Add(-7*24*time.Hour), 100)
	if err != nil || count != 1 {
		t.Fatal(count, err)
	}
	if _, err := os.Stat(filepath.Join(engine.Settings.Installation.StateDirectory, "runs", report.RunID)); !os.IsNotExist(err) {
		t.Fatal("successful workspace retained", err)
	}
	duplicate, err := store.Enqueue(ctx, job)
	if err != nil || duplicate.State != "completed" || !duplicate.ResultCompacted {
		t.Fatal("idempotency lost", duplicate, err)
	}
	if strings.Contains(string(duplicate.Result), `"snapshot"`) || strings.Contains(string(duplicate.Result), `"steps"`) || !strings.Contains(string(duplicate.Result), `"proof"`) {
		t.Fatal("incorrect compacted result", string(duplicate.Result))
	}
	job.Action = "promote"
	if _, err := store.Enqueue(ctx, job); !errors.Is(err, ErrBusy) {
		t.Fatal("different payload reused key", err)
	}
	if testGit(t, remote, "for-each-ref", "--format=%(refname) %(objectname)") != before {
		t.Fatal("collector wrote remote Git")
	}
	if testGit(t, remote, "show", report.ResultCommit+":one") != "one" {
		t.Fatal("candidate objects lost")
	}
	if testGit(t, remote, "rev-parse", "refs/heads/"+scope.Target) != report.ResultCommit {
		t.Fatal("published revision lost")
	}
	if count, err := store.Compact(ctx, engine.Settings, time.Now(), 100); err != nil || count != 0 {
		t.Fatal("non-idempotent cleanup", count, err)
	}
}

func TestRetentionV3MigrationCapacityAndWebhookRedelivery(t *testing.T) {
	dsn := database(t)
	ctx := context.Background()
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(strings.Split(schema, "-- Additive v3 -> v4")[0]); err != nil {
		t.Fatal(err)
	}
	store := openTestStore(t, dsn)
	var version int
	if err := db.QueryRow("SELECT version FROM git_compose_schema").Scan(&version); err != nil || version != 5 {
		t.Fatal(version, err)
	}
	engine, scope, _ := engineFixture(t)
	job := webhookJob(scope, hookUUID, "Push Hook", []byte(hookBody))
	if _, err := store.EnqueueWebhook(ctx, job); err != nil {
		t.Fatal(err)
	}
	j, err := store.Claim(ctx)
	if err != nil {
		t.Fatal(err)
	}
	data, inspection := engine.Execute(ctx, j)
	if inspection {
		t.Fatal(string(data))
	}
	if err := store.Finish(ctx, j, data, false); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("UPDATE git_compose_jobs SET updated_at=now()-interval '8 days'"); err != nil {
		t.Fatal(err)
	}
	var originalBytes int64
	if err := db.QueryRow("SELECT sum(octet_length(result::text)) FROM git_compose_jobs").Scan(&originalBytes); err != nil {
		t.Fatal(err)
	}
	store.capacity = CapacitySettings{MaxResultBytes: originalBytes}
	if _, err := store.db.Exec(`INSERT INTO git_compose_jobs(id,repository,composition,action,revision,expected,state) VALUES ('queued-for-capacity','queued-alias','hml','reconcile','','','queued')`); err != nil {
		t.Fatal(err)
	}
	if _, err := store.EnqueuePoll(ctx, Job{ID: "new-poll-123456789", Repository: "another", Composition: "hml"}); !errors.Is(err, ErrCapacity) {
		t.Fatal("capacity not enforced", err)
	}
	if _, err := store.Claim(ctx); !errors.Is(err, ErrCapacity) {
		t.Fatal("worker capacity not enforced", err)
	}
	if count, err := store.Compact(ctx, engine.Settings, time.Now(), 100); err != nil || count != 1 {
		t.Fatal(count, err)
	}
	var compactedBytes int64
	if err := db.QueryRow("SELECT sum(octet_length(result::text)) FROM git_compose_jobs").Scan(&compactedBytes); err != nil || compactedBytes >= originalBytes {
		t.Fatal("result bytes not released", originalBytes, compactedBytes, err)
	}
	// Old webhook remains deduplicated even while capacity blocks new work.
	store.capacity = CapacitySettings{MaxResultBytes: 1}
	old, err := store.EnqueueWebhook(ctx, job)
	if err != nil || !old.ResultCompacted || old.State != "completed" {
		t.Fatal("redelivery requeued", old, err)
	}
	changed := job
	changed.RequestDigest = "different"
	if _, err := store.EnqueueWebhook(ctx, changed); !errors.Is(err, ErrEventConflict) {
		t.Fatal(err)
	}
	store.capacity = CapacitySettings{MaxStateBytes: 1}
	store.stateDirectory = engine.Settings.Installation.StateDirectory
	if _, err := store.Enqueue(ctx, Job{ID: "disk-limited-123456", Repository: "another", Composition: "hml", Action: "reconcile"}); !errors.Is(err, ErrCapacity) {
		t.Fatal("state limit not enforced", err)
	}
	store.capacity = CapacitySettings{MaxResultBytes: originalBytes}
	if _, err := store.Enqueue(ctx, Job{ID: "admitted-after-recovery", Repository: "another", Composition: "hml", Action: "reconcile"}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Claim(ctx); err != nil {
		t.Fatal("worker did not resume after capacity recovery", err)
	}
	store.Close()
	store = openTestStore(t, dsn)
	old, err = store.EnqueueWebhook(ctx, job)
	if err != nil || !old.ResultCompacted || old.State != "completed" {
		t.Fatal("restart lost identity", old, err)
	}
}

func TestRetentionAgeBatchLegacyAndInterruptedCleanup(t *testing.T) {
	store := openTestStore(t, database(t))
	engine, scope, _ := engineFixture(t)
	ctx := context.Background()
	root := engine.Settings.Installation.StateDirectory
	for i := range 3 {
		run, err := workspace.Create(root)
		if err != nil {
			t.Fatal(err)
		}
		id := fmt.Sprintf("batch-retention-%03d", i)
		if i != 1 {
			if err := os.WriteFile(filepath.Join(run.Directory, serverRunMarker), []byte(id), 0600); err != nil {
				t.Fatal(err)
			}
		}
		// A legacy workspace is kept while its SQL payload can be compacted.
		if i == 1 {
			if err := os.WriteFile(filepath.Join(run.Directory, "keep"), []byte("legacy"), 0600); err != nil {
				t.Fatal(err)
			}
		}
		payload := fmt.Sprintf(`{"state":"ready","runId":%q,"preserved":true,"snapshot":{"large":"payload"}}`, run.ID)
		if _, err := store.db.Exec(`INSERT INTO git_compose_jobs(id,repository,composition,action,revision,expected,state,result,updated_at)
   VALUES ($1,$2,$3,'reconcile','','','completed',$4,$5)`, id, scope.Repository, scope.Composition, []byte(payload), time.Now().Add(time.Duration(i-2)*24*time.Hour)); err != nil {
			t.Fatal(err)
		}
		if i == 0 { // filesystem removed, but SQL commit was lost before compaction
			if err := removeServerRun(root, run.ID, id); err != nil {
				t.Fatal(err)
			}
		}
		if i > 0 {
			t.Cleanup(func() {
				if _, err := os.Stat(run.Directory); err != nil {
					t.Error("legacy/recent run removed", err)
				}
			})
		}
	}
	cutoff := time.Now().Add(-time.Hour)
	for range 2 {
		if count, err := store.Compact(ctx, engine.Settings, cutoff, 1); err != nil || count != 1 {
			t.Fatal(count, err)
		}
	}
	if count, err := store.Compact(ctx, engine.Settings, cutoff, 100); err != nil || count != 0 {
		t.Fatal("recent job compacted", count, err)
	}
	jobs, err := store.List(ctx, scope.Repository, scope.Composition, false)
	if err != nil || len(jobs) != 3 {
		t.Fatal(jobs, err)
	}
	for _, j := range jobs {
		if j.ResultCompacted != (j.ID != "batch-retention-002") {
			t.Fatal(j)
		}
	}
}
