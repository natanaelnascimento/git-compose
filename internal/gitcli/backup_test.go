package gitcli

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/natanaelnascimento/git-compose/internal/composition"
)

func TestBackupBundlesPreserveReadyAndConflictSnapshots(t *testing.T) {
	for _, format := range []string{"sha1", "sha256"} {
		for _, conflict := range []bool{false, true} {
			name := format + "/ready"
			if conflict {
				name = format + "/conflict"
			}
			t.Run(name, func(t *testing.T) {
				f := newFixture(t, format)
				if conflict {
					f.branch("one", "main", "shared.txt", "one\n")
					f.branch("two", "main", "shared.txt", "two\n")
				} else {
					f.branch("one", "main", "one.txt", "one\n")
					f.branch("two", "main", "two.txt", "two\n")
				}
				f.push()
				share(t, f, "one", "two")
				control, report, _ := prepareShared(t, f)
				expectedTree := f.git(f.remote, "rev-parse", report.LastValidCommit+"^{tree}")
				bundle := filepath.Join(f.root, "backup.bundle")
				before := f.git(f.remote, "for-each-ref", "--format=%(refname) %(objectname)")
				_, refs, err := f.client().BackupBundle(sharedContext, f.remote, bundle)
				if err != nil {
					t.Fatal(err)
				}
				if before != f.git(f.remote, "for-each-ref", "--format=%(refname) %(objectname)") {
					t.Fatal("remote changed")
				}
				// The revision's durable parents retain deleted source objects.
				f.git(f.remote, "update-ref", "-d", "refs/heads/one")
				f.git(f.remote, "update-ref", "-d", "refs/heads/two")
				if err := os.Rename(f.remote, f.remote+".offline"); err != nil {
					t.Fatal(err)
				}
				verifier := f.client()
				if err := verifier.VerifyBundle(sharedContext, bundle, refs); err != nil {
					t.Fatal(err)
				}
				if tree := f.git(verifier.directory, "rev-parse", report.LastValidCommit+"^{tree}"); tree != expectedTree {
					t.Fatal(tree)
				}
				if err := verifier.RestoreRevision(sharedContext, bundle, control.Revisions[report.RunID]); err != nil {
					t.Fatal(err)
				}
				refs[composition.ControlRef] = report.LastValidCommit
				if err := f.client().VerifyBundle(sharedContext, bundle, refs); err == nil {
					t.Fatal("accepted wrong control SHA")
				}
			})
		}
	}
}
