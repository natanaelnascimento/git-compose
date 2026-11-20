package server

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBackupTreePreservesLinksWithoutReadingOutsideAndDetectsChanges(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	source := filepath.Join(root, "source")
	if err := os.Mkdir(source, 0700); err != nil {
		t.Fatal(err)
	}
	secret := filepath.Join(root, "external")
	if err := os.WriteFile(secret, []byte("external-secret"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(secret, filepath.Join(source, "application-link")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(source, "file"), []byte("original"), 0700); err != nil {
		t.Fatal(err)
	}
	destination := filepath.Join(root, "copy")
	if err := copyBackupTree(ctx, source, destination); err != nil {
		t.Fatal(err)
	}
	if link, err := os.Readlink(filepath.Join(destination, "application-link")); err != nil || link != secret {
		t.Fatal(link, err)
	}
	before, err := backupDigest(ctx, destination)
	if err != nil {
		t.Fatal(err)
	}
	// External target contents do not enter the backup or its checksum.
	if err := os.WriteFile(secret, []byte("different-secret"), 0600); err != nil {
		t.Fatal(err)
	}
	if after, err := backupDigest(ctx, destination); err != nil || before != after {
		t.Fatal("followed symlink", err)
	}
	if err := copyBackupTree(ctx, source, destination); err == nil {
		t.Fatal("overwrote destination")
	}
	if err := os.WriteFile(filepath.Join(destination, "file"), []byte("changed"), 0600); err != nil {
		t.Fatal(err)
	}
	if after, err := backupDigest(ctx, destination); err != nil || before == after {
		t.Fatal("missed change", err)
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := backupDigest(canceled, destination); err == nil {
		t.Fatal("ignored cancellation")
	}
	if disjointPaths(destination, filepath.Join(destination, "nested")) == nil {
		t.Fatal("nested backup allowed")
	}
	if disjointPaths(filepath.Join(destination, "nested"), destination) == nil {
		t.Fatal("nested state allowed")
	}
}

func TestIncompleteRestorePreventsServerStartup(t *testing.T) {
	s := Settings{}
	s.Installation.StateDirectory = t.TempDir()
	if err := os.WriteFile(filepath.Join(s.Installation.StateDirectory, ".restore-incomplete"), []byte("backup-id"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := Run(context.Background(), s); err == nil || !strings.Contains(err.Error(), "restauração incompleta") {
		t.Fatal(err)
	}
	if _, err := VerifyBackup(context.Background(), s.Installation.StateDirectory); err == nil {
		t.Fatal("accepted incomplete backup")
	}
}
