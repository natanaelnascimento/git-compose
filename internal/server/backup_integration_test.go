package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/natanaelnascimento/git-compose/internal/composition"
)

func TestBackupRestorePreservesObjectsRequestsAndRequiresLiveInspection(t *testing.T) {
	ctx := context.Background()
	sourceDSN := database(t)
	store := openTestStore(t, sourceDSN)
	engine, scope, remote := engineFixture(t)
	s := engine.Settings
	s.DatabaseURL = sourceDSN
	s.Token = strings.Repeat("private-token", 4)
	root := t.TempDir()
	backup := filepath.Join(root, "backup")
	if _, err := Backup(ctx, s, backup); err == nil {
		t.Fatal("backed up active server")
	}
	job := Job{ID: "backup-ready-123456", Repository: scope.Repository, Composition: scope.Composition, Action: "reconcile"}
	if _, err := store.Enqueue(ctx, job); err != nil {
		t.Fatal(err)
	}
	claimed, err := store.Claim(ctx)
	if err != nil {
		t.Fatal(err)
	}
	result, inspection := engine.Execute(ctx, claimed)
	if inspection {
		t.Fatal(string(result))
	}
	if err := store.Finish(ctx, claimed, result, false); err != nil {
		t.Fatal(err)
	}
	var report composition.Report
	if err := json.Unmarshal(result, &report); err != nil {
		t.Fatal(err)
	}
	payload, inspection := engine.Execute(ctx, Job{ID: "backup-promotion", Repository: scope.Repository, Composition: scope.Composition, Action: "promote", Revision: report.RevisionID, Expected: report.ControlVersion})
	if inspection {
		t.Fatal(string(payload))
	}
	// Include a compacted webhook identity and an old queued request. Neither may
	// be re-executed after restoration, even if the remote advanced after capture.
	hook := webhookJob(scope, hookUUID, "Push Hook", []byte(hookBody))
	if _, err = store.EnqueueWebhook(ctx, hook); err != nil {
		t.Fatal(err)
	}
	hookClaim, err := store.Claim(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err = store.Finish(ctx, hookClaim, json.RawMessage(`{"state":"ready","proof":"retained"}`), false); err != nil {
		t.Fatal(err)
	}
	if _, err = store.db.Exec("UPDATE git_compose_jobs SET result_compacted=true WHERE id=$1", hook.ID); err != nil {
		t.Fatal(err)
	}
	queued := Job{ID: "backup-queued-123456", Repository: scope.Repository, Composition: scope.Composition, Action: "reconcile"}
	if _, err = store.Enqueue(ctx, queued); err != nil {
		t.Fatal(err)
	}
	localEvidence := filepath.Join(s.Installation.StateDirectory, "pending-resolution")
	if err := os.WriteFile(localEvidence, []byte("resolution-evidence"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("pending-resolution", filepath.Join(s.Installation.StateDirectory, "evidence-link")); err != nil {
		t.Fatal(err)
	}
	store.Close()
	// v4 remains capturable without migration or running->inspection mutation.
	raw, err := openLockedStore(ctx, sourceDSN)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = raw.db.Exec("DROP TABLE git_compose_recovery; UPDATE git_compose_schema SET version=4"); err != nil {
		t.Fatal(err)
	}
	raw.Close()
	before := testGit(t, remote, "for-each-ref", "--format=%(refname) %(objectname)")
	manifest, err := Backup(ctx, s, backup)
	if err != nil {
		t.Fatal(err)
	}
	if manifest.Schema != 4 {
		t.Fatal(manifest.Schema)
	}
	if before != testGit(t, remote, "for-each-ref", "--format=%(refname) %(objectname)") {
		t.Fatal("backup changed remote")
	}
	if _, err := VerifyBackup(ctx, backup); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"manifest.json", "server.yaml", "installation.yaml", "jobs.jsonl"} {
		data, err := os.ReadFile(filepath.Join(backup, name))
		if err != nil || strings.Contains(string(data), s.Token) || strings.Contains(string(data), sourceDSN) {
			t.Fatal("credential leaked", name, err)
		}
	}
	if _, err := Backup(ctx, s, backup); err == nil {
		t.Fatal("overwrote backup")
	}
	// A separate client changes Git after the SQL backup; restore must not rewind.
	advanceBase(t, remote)
	afterAdvance := testGit(t, remote, "for-each-ref", "--format=%(refname) %(objectname)")
	restored := s
	restored.DatabaseURL = database(t)
	restored.Installation.StateDirectory = filepath.Join(root, "restored-state")
	if err := Restore(ctx, restored, backup); err != nil {
		t.Fatal(err)
	}
	if err := Restore(ctx, restored, backup); err == nil {
		t.Fatal("overwrote restored state")
	}
	if afterAdvance != testGit(t, remote, "for-each-ref", "--format=%(refname) %(objectname)") {
		t.Fatal("restore rewound remote")
	}
	data, err := os.ReadFile(filepath.Join(restored.Installation.StateDirectory, "pending-resolution"))
	if err != nil || string(data) != "resolution-evidence" {
		t.Fatal(string(data), err)
	}
	if link, err := os.Readlink(filepath.Join(restored.Installation.StateDirectory, "evidence-link")); err != nil || link != "pending-resolution" {
		t.Fatal(link, err)
	}
	db := openTestStore(t, restored.DatabaseURL)
	duplicate, err := db.Enqueue(ctx, job)
	if err != nil || duplicate.State != "completed" || string(duplicate.Result) == "" {
		t.Fatal(duplicate, err)
	}
	hookDuplicate, err := db.EnqueueWebhook(ctx, hook)
	if err != nil || !hookDuplicate.ResultCompacted || hookDuplicate.RequestDigest != hook.RequestDigest {
		t.Fatal(hookDuplicate, err)
	}
	changed := hook
	changed.RequestDigest = strings.Repeat("a", 64)
	if _, err = db.EnqueueWebhook(ctx, changed); !errors.Is(err, ErrEventConflict) {
		t.Fatal("lost webhook digest", err)
	}
	if pending, err := db.Get(ctx, queued.ID); err != nil || pending.State != "needs_inspection" {
		t.Fatal(pending, err)
	}
	if _, err = db.Claim(ctx); !errors.Is(err, ErrNotFound) {
		t.Fatal("replayed restored queue", err)
	}
	newJob := job
	newJob.ID = "after-restore-123456"
	if _, err = db.Enqueue(ctx, newJob); !errors.Is(err, ErrInspectionRequired) {
		t.Fatal("API bypassed recovery", err)
	}
	if _, err = db.EnqueuePoll(ctx, newJob); !errors.Is(err, ErrInspectionRequired) {
		t.Fatal("poll bypassed recovery", err)
	}
	newJob.RequestDigest = "new-digest"
	if _, err = db.EnqueueWebhook(ctx, newJob); !errors.Is(err, ErrInspectionRequired) {
		t.Fatal("webhook bypassed recovery", err)
	}
	// Restart preserves quarantine. An API acknowledgement needs current Git,
	// not a SHA from the backup or a user-supplied approximation.
	db.Close()
	db = openTestStore(t, restored.DatabaseURL)
	restoredEngine := Engine{Settings: restored}
	observed, err := restoredEngine.Inspect(ctx, scope)
	if err != nil {
		t.Fatal(err)
	}
	handler := Handler(ctx, restored, db, restoredEngine)
	ack := func(expected string) int {
		r := httptest.NewRequest("POST", "/v1/repositories/app/compositions/hml/recovery/acknowledge", strings.NewReader(`{"expected":"`+expected+`"}`))
		r.Header.Set("Authorization", "Bearer "+restored.Token)
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w.Code
	}
	if status := ack(strings.Repeat("a", 40)); status != 409 {
		t.Fatal(status)
	}
	if _, err = db.Enqueue(ctx, newJob); !errors.Is(err, ErrInspectionRequired) {
		t.Fatal(err)
	}
	if status := ack(observed.Version); status != 200 {
		t.Fatal(status)
	}
	newJob.RequestDigest = ""
	if _, err = db.Enqueue(ctx, newJob); err != nil {
		t.Fatal("explicit operation remained blocked", err)
	}
	if next, err := db.Claim(ctx); err != nil || next.ID != newJob.ID {
		t.Fatal(next, err)
	}
	// Verify object recovery without the original remote; the bundles retain
	// exact commit/tree identities, including removed source history.
	if err := os.Rename(remote, remote+".offline"); err != nil {
		t.Fatal(err)
	}
	if _, err := VerifyBackup(ctx, backup); err != nil {
		t.Fatal("bundle depends on remote", err)
	}
	clone := filepath.Join(root, "recovered.git")
	testGit(t, root, "clone", "--bare", filepath.Join(backup, manifest.Repositories[0].Bundle), clone)
	if tree := testGit(t, clone, "rev-parse", report.LastValidCommit+"^{tree}"); tree != report.ResultTree {
		t.Fatal(tree, report.ResultTree)
	}
	// Payload corruption is detected before opening or changing destinations.
	if err := os.WriteFile(filepath.Join(backup, "jobs.jsonl"), []byte("corrupt"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := VerifyBackup(ctx, backup); err == nil {
		t.Fatal("accepted corrupt payload")
	}
}

func advanceBase(t *testing.T, remote string) {
	t.Helper()
	clone := filepath.Join(t.TempDir(), "client")
	testGit(t, filepath.Dir(clone), "clone", remote, clone)
	testGit(t, clone, "checkout", "main")
	if err := os.WriteFile(filepath.Join(clone, "post-backup"), []byte("new"), 0600); err != nil {
		t.Fatal(err)
	}
	testGit(t, clone, "add", "post-backup")
	testGit(t, clone, "commit", "-m", "advance after backup")
	testGit(t, clone, "push", "origin", "main")
}

func TestV5BackupRestoreRejectsOccupiedDatabaseAndRetainsRunningEvidence(t *testing.T) {
	ctx := context.Background()
	dsn := database(t)
	store := openTestStore(t, dsn)
	engine, scope, _ := engineFixture(t)
	s := engine.Settings
	s.DatabaseURL = dsn
	job := Job{ID: "running-before-backup", Repository: scope.Repository, Composition: scope.Composition, Action: "reconcile"}
	if _, err := store.Enqueue(ctx, job); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Claim(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := store.db.Exec("INSERT INTO git_compose_recovery (repository,composition,backup_id,inspection_version) VALUES ('app','historical','older-backup','old-sha')"); err != nil {
		t.Fatal(err)
	}
	store.Close()
	root := t.TempDir()
	backup := filepath.Join(root, "backup")
	manifest, err := Backup(ctx, s, backup)
	if err != nil || manifest.Schema != 5 || len(manifest.Recovery) != 1 {
		t.Fatal(manifest, err)
	}
	raw, err := openLockedStore(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	if j, err := raw.Get(ctx, job.ID); err != nil || j.State != "running" {
		t.Fatal("backup mutated source", j, err)
	}
	raw.Close()
	destination := s
	destination.DatabaseURL = database(t)
	destination.Installation.StateDirectory = filepath.Join(root, "restored")
	occupied, err := openLockedStore(ctx, destination.DatabaseURL)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := occupied.db.Exec("CREATE TABLE unrelated (id int)"); err != nil {
		t.Fatal(err)
	}
	occupied.Close()
	if err := Restore(ctx, destination, backup); err == nil {
		t.Fatal("overwrote occupied SQL schema")
	}
	if _, err := os.Stat(destination.Installation.StateDirectory); !os.IsNotExist(err) {
		t.Fatal("touched state before checking SQL", err)
	}
	destination.DatabaseURL = database(t)
	if err := Restore(ctx, destination, backup); err != nil {
		t.Fatal(err)
	}
	restored := openTestStore(t, destination.DatabaseURL)
	j, err := restored.Get(ctx, job.ID)
	if err != nil || j.State != "needs_inspection" || j.InspectionVersion != "" {
		t.Fatal(j, err)
	}
	barriers, err := restored.Recoveries(ctx)
	if err != nil || len(barriers) != 2 {
		t.Fatal(barriers, err)
	}
	for _, r := range barriers {
		if r.InspectionVersion != "" || r.BackupID != manifest.ID {
			t.Fatal(r)
		}
	}
	// An overlooked queued row also cannot pass the recovery fence.
	if _, err := restored.db.Exec("UPDATE git_compose_jobs SET state='queued' WHERE id=$1", job.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := restored.Claim(ctx); !errors.Is(err, ErrNotFound) {
		t.Fatal("worker bypassed recovery", err)
	}
}
