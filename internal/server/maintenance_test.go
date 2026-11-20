package server

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/natanaelnascimento/git-compose/internal/workspace"
)

func TestMaintenanceSettings(t *testing.T) {
	keep, interval, batch, err := (RetentionSettings{}).options()
	if err != nil || keep != 7*24*time.Hour || interval != time.Hour || batch != 100 {
		t.Fatal(keep, interval, batch, err)
	}
	for _, r := range []RetentionSettings{{KeepFor: "bad"}, {KeepFor: "0s"}, {KeepFor: "30m"}, {Interval: "bad"}, {Interval: "10s"}, {BatchSize: -1}, {BatchSize: 1001}} {
		if _, _, _, err := r.options(); err == nil {
			t.Fatalf("accepted %+v", r)
		}
	}
	for _, c := range []CapacitySettings{{MaxStateBytes: -1}, {MaxResultBytes: -1}} {
		if (Settings{Capacity: c}).validateMaintenance() == nil {
			t.Fatal("negative capacity accepted")
		}
	}
}

func TestOwnedRunCleanupIsConfinedAndRestartable(t *testing.T) {
	root := filepath.Join(t.TempDir(), "state")
	run, err := workspace.Create(root)
	if err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(run.Directory, serverRunMarker)
	if err := os.WriteFile(marker, []byte("owner"), 0600); err != nil {
		t.Fatal(err)
	}
	outside := t.TempDir()
	canary := filepath.Join(outside, "canary")
	if err := os.WriteFile(canary, []byte("untouched"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(run.Directory, "link")); err != nil {
		t.Fatal(err)
	}
	if err := removeServerRun(root, run.ID, "another-job"); err == nil {
		t.Fatal("removed another job")
	}
	if err := removeServerRun(root, "../escape", "owner"); err == nil {
		t.Fatal("invalid ID accepted")
	}
	if err := removeServerRun(root, run.ID, "owner"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(run.Directory); !os.IsNotExist(err) {
		t.Fatal("run retained")
	}
	if data, err := os.ReadFile(canary); err != nil || string(data) != "untouched" {
		t.Fatal("followed symlink")
	}
	if err := removeServerRun(root, run.ID, "owner"); err != nil {
		t.Fatal("retry:", err)
	}
	legacy, err := workspace.Create(root)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(legacy.Directory, "keep"), []byte("legacy"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := removeServerRun(root, legacy.ID, "owner"); !errors.Is(err, errUnownedRun) {
		t.Fatal("legacy run not protected", err)
	}
	// A symlink replacing the run itself never authorizes recursive removal.
	if err := os.RemoveAll(legacy.Directory); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, legacy.Directory); err != nil {
		t.Fatal(err)
	}
	if err := removeServerRun(root, legacy.ID, "owner"); err == nil {
		t.Fatal("run symlink accepted")
	}
	if _, err := os.Stat(canary); err != nil {
		t.Fatal("outside data lost")
	}
}

func TestStateSizeAndCancellation(t *testing.T) {
	ctx := context.Background()
	root := filepath.Join(t.TempDir(), "state")
	if size, err := stateSize(ctx, root); err != nil || size != 0 {
		t.Fatal(size, err)
	}
	if err := os.Mkdir(root, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "payload"), make([]byte, 1234), 0600); err != nil {
		t.Fatal(err)
	}
	if size, err := stateSize(ctx, root); err != nil || size != 1234 {
		t.Fatal(size, err)
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := stateSize(canceled, root); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if err := os.Symlink(t.TempDir(), filepath.Join(root, "link")); err != nil {
		t.Fatal(err)
	}
	if size, err := stateSize(ctx, root); err != nil || size != 1234 {
		t.Fatal("followed symlink", size, err)
	}
}

func TestInspectionReleasesScratchWorkspace(t *testing.T) {
	engine, scope, _ := engineFixture(t)
	root := filepath.Join(engine.Settings.Installation.StateDirectory, "runs")
	before, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	for range 3 {
		if _, err := engine.Inspect(context.Background(), scope); err != nil {
			t.Fatal(err)
		}
	}
	after, err := os.ReadDir(root)
	if err != nil || len(after) != len(before) {
		t.Fatal("inspection leaked workspaces", len(before), len(after), err)
	}
}
