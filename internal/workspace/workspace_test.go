package workspace

import (
	"os"
	"path/filepath"
	"sync"
	"testing"
)

func TestConcurrentInitializationAndBoundedCleanup(t *testing.T) {
	root := filepath.Join(t.TempDir(), "state")
	var wg sync.WaitGroup
	runs := make([]Run, 10)
	errors := make([]error, 10)
	for i := range runs {
		wg.Add(1)
		go func(i int) { defer wg.Done(); runs[i], errors[i] = Create(root) }(i)
	}
	wg.Wait()
	ids := map[string]bool{}
	for i, run := range runs {
		if errors[i] != nil {
			t.Fatal(errors[i])
		}
		if ids[run.ID] {
			t.Fatal("duplicate run ID")
		}
		ids[run.ID] = true
		if err := os.Mkdir(run.Repository, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(run.Directory, "report.json"), []byte("report"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := runs[0].RemoveRepository(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(runs[0].Repository); !os.IsNotExist(err) {
		t.Fatal("workspace not removed")
	}
	if _, err := os.Stat(runs[0].Directory + "/report.json"); err != nil {
		t.Fatal("report removed")
	}
	if _, err := os.Stat(runs[1].Repository); err != nil {
		t.Fatal("other run removed")
	}
}

func TestRefusesUnmanagedPathsAndSymlinkCleanup(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "user.txt"), []byte("user"), 0600)
	if _, err := Create(dir); err == nil {
		t.Fatal("adopted unmanaged directory")
	}
	root := filepath.Join(t.TempDir(), "state")
	run, err := Create(root)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(dir, run.Repository); err != nil {
		t.Fatal(err)
	}
	if err := run.RemoveRepository(); err == nil {
		t.Fatal("cleaned symlink workspace")
	}
	if _, err := os.Stat(filepath.Join(dir, "user.txt")); err != nil {
		t.Fatal("user file removed")
	}
	if err := (Run{Directory: dir, Repository: filepath.Join(dir, "repository")}).RemoveRepository(); err == nil {
		t.Fatal("cleaned forged workspace")
	}
	link := filepath.Join(t.TempDir(), "linked")
	os.Symlink(root, link)
	if _, err := Create(link); err == nil {
		t.Fatal("accepted symlink state directory")
	}
}
