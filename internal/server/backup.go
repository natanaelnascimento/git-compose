package server

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/natanaelnascimento/git-compose/internal/gitcli"
	"github.com/natanaelnascimento/git-compose/internal/workspace"
	"go.yaml.in/yaml/v3"
)

type RepositoryBackup struct {
	Repository string            `json:"repository"`
	Remote     string            `json:"remote"`
	Bundle     string            `json:"bundle"`
	Refs       map[string]string `json:"refs"`
}

// BackupManifest is a versioned application-level backup, not a PostgreSQL dump.
// It includes every operational job, including secrets-free request identities.
type BackupManifest struct {
	Format       int                `json:"format"`
	ID           string             `json:"id"`
	CreatedAt    time.Time          `json:"createdAt"`
	Schema       int                `json:"databaseSchema"`
	Scopes       []Scope            `json:"scopes"`
	Recovery     []Recovery         `json:"recovery,omitempty"`
	Repositories []RepositoryBackup `json:"repositories"`
	Digest       string             `json:"payloadSHA256"`
}

type backupJob struct {
	Job
	Digest string `json:"requestDigest"` // Internal idempotency evidence is required.
}

// Backup requires the server and CLI users of this state directory to be stopped.
// The instance lock excludes the server; a repeatable-read transaction fixes SQL.
func Backup(ctx context.Context, s Settings, output string) (manifest BackupManifest, err error) {
	defer func() {
		if err != nil {
			err = fmt.Errorf("backup não concluído; verifique acesso, estado e destinos; nenhum manifesto válido foi publicado")
		}
	}()
	output, err = filepath.Abs(output)
	if err != nil || disjointPaths(output, s.Installation.StateDirectory) != nil || workspace.CheckPath(output) != nil {
		return manifest, fmt.Errorf("destino inválido")
	}
	if _, guardErr := os.Lstat(filepath.Join(s.Installation.StateDirectory, ".restore-incomplete")); !os.IsNotExist(guardErr) {
		return manifest, fmt.Errorf("estado incompleto")
	}
	marker := filepath.Join(s.Installation.StateDirectory, ".git-compose-state-v1")
	if workspace.CheckPath(marker) != nil {
		return manifest, fmt.Errorf("estado não gerenciado")
	}
	if info, markerErr := os.Stat(marker); markerErr != nil || !info.IsDir() {
		return manifest, fmt.Errorf("estado não gerenciado")
	}
	store, err := openLockedStore(ctx, s.DatabaseURL)
	if err != nil {
		return manifest, err
	}
	defer store.Close()
	tx, err := store.lock.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return manifest, err
	}
	defer tx.Rollback()
	if err = tx.QueryRowContext(ctx, "SELECT version FROM git_compose_schema WHERE singleton").Scan(&manifest.Schema); err != nil || (manifest.Schema != 4 && manifest.Schema != 5) {
		return manifest, fmt.Errorf("backup exige schema v4 ou v5")
	}
	if err = os.Mkdir(output, 0700); err != nil {
		return manifest, err
	}
	// A failed capture remains visibly incomplete; never overwrite a destination.
	manifest.Format, manifest.ID, manifest.CreatedAt = 1, rand.Text(), time.Now().UTC()
	manifest.Scopes = slices.Clone(s.Scopes)
	if manifest.Schema == 5 {
		manifest.Recovery, err = recoveries(ctx, tx)
		if err != nil {
			return manifest, err
		}
	}
	jobs, err := os.OpenFile(filepath.Join(output, "jobs.jsonl"), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return manifest, err
	}
	err = exportJobs(ctx, tx, jobs)
	closeErr := jobs.Close()
	if err != nil || closeErr != nil {
		return manifest, fmt.Errorf("exportação SQL incompleta")
	}
	if err = tx.Commit(); err != nil {
		return manifest, err
	}
	if err = copyBackupTree(ctx, s.Installation.StateDirectory, filepath.Join(output, "state")); err != nil {
		return manifest, err
	}
	// Generated YAML contains environment variable names, never resolved tokens/DSN.
	for name, value := range map[string]any{"server.yaml": s, "installation.yaml": s.Installation} {
		data, marshalErr := yaml.Marshal(value)
		if marshalErr != nil {
			return manifest, marshalErr
		}
		if err = os.WriteFile(filepath.Join(output, name), data, 0600); err != nil {
			return manifest, err
		}
	}
	seen := map[string]bool{}
	for _, scope := range s.Scopes {
		if seen[scope.Repository] {
			continue
		}
		seen[scope.Repository] = true
		scratch, createErr := os.MkdirTemp(output, ".git-capture-")
		if createErr != nil {
			return manifest, createErr
		}
		bundle := fmt.Sprintf("repository-%d.bundle", len(manifest.Repositories))
		git := gitcli.New(scratch)
		control, refs, captureErr := git.BackupBundle(ctx, s.Installation.Remote(scope.Repository), filepath.Join(output, bundle))
		if captureErr == nil {
			for _, required := range s.Scopes {
				if required.Repository == scope.Repository {
					if captureErr = validateScope(control, required); captureErr != nil {
						break
					}
				}
			}
		}
		cleanupErr := os.RemoveAll(scratch)
		if captureErr != nil || cleanupErr != nil {
			return manifest, fmt.Errorf("captura Git incompleta")
		}
		if err = os.Chmod(filepath.Join(output, bundle), 0600); err != nil {
			return manifest, err
		}
		manifest.Repositories = append(manifest.Repositories, RepositoryBackup{scope.Repository, s.Installation.Remote(scope.Repository), bundle, refs})
	}
	manifest.Digest, err = backupDigest(ctx, output)
	if err != nil {
		return manifest, err
	}
	if err = store.CheckLock(ctx); err != nil {
		return manifest, err
	}
	data, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil || len(data) > 1<<20 {
		return manifest, fmt.Errorf("manifesto excede 1 MiB")
	}
	err = os.WriteFile(filepath.Join(output, "manifest.json"), data, 0600)
	return manifest, err
}

func exportJobs(ctx context.Context, tx *sql.Tx, w io.Writer) error {
	rows, err := tx.QueryContext(ctx, "SELECT "+jobColumns+" FROM git_compose_jobs ORDER BY id")
	if err != nil {
		return err
	}
	defer rows.Close()
	encoder := json.NewEncoder(w)
	for rows.Next() {
		j, err := scanJob(rows)
		if err != nil {
			return err
		}
		if err = encoder.Encode(backupJob{j, j.RequestDigest}); err != nil {
			return err
		}
	}
	return rows.Err()
}

// VerifyBackup checks the payload digest and proves that Git bundles are usable
// without the original remote. It never opens a database or modifies the backup.
func VerifyBackup(ctx context.Context, source string) (manifest BackupManifest, err error) {
	defer func() {
		if err != nil {
			err = fmt.Errorf("backup inválido, incompleto ou incompatível")
		}
	}()
	source, err = filepath.Abs(source)
	if err != nil || workspace.CheckPath(source) != nil {
		return manifest, fmt.Errorf("origem inválida")
	}
	for _, name := range []string{"manifest.json", "jobs.jsonl", "server.yaml", "installation.yaml"} {
		info, statErr := os.Lstat(filepath.Join(source, name))
		if statErr != nil || !info.Mode().IsRegular() {
			return manifest, fmt.Errorf("arquivo obrigatório inválido")
		}
	}
	if workspace.CheckPath(filepath.Join(source, "state", ".git-compose-state-v1")) != nil {
		return manifest, fmt.Errorf("estado inválido")
	}
	if info, statErr := os.Stat(filepath.Join(source, "state", ".git-compose-state-v1")); statErr != nil || !info.IsDir() {
		return manifest, fmt.Errorf("marcador de estado ausente")
	}
	if _, guardErr := os.Lstat(filepath.Join(source, "state", ".restore-incomplete")); !os.IsNotExist(guardErr) {
		return manifest, fmt.Errorf("estado incompleto")
	}
	f, err := os.Open(filepath.Join(source, "manifest.json"))
	if err != nil {
		return manifest, err
	}
	defer f.Close()
	decoder := json.NewDecoder(io.LimitReader(f, (1<<20)+1))
	decoder.DisallowUnknownFields()
	if err = decoder.Decode(&manifest); err != nil || manifest.Format != 1 || (manifest.Schema != 4 && manifest.Schema != 5) || manifest.ID == "" || len(manifest.Scopes) == 0 || len(manifest.Repositories) == 0 {
		return manifest, fmt.Errorf("manifesto inválido")
	}
	var extra any
	if decoder.Decode(&extra) != io.EOF {
		return manifest, fmt.Errorf("manifesto excede limite")
	}
	digest, err := backupDigest(ctx, source)
	if err != nil || digest != manifest.Digest {
		return manifest, fmt.Errorf("conteúdo alterado")
	}
	scratch, err := os.MkdirTemp("", "git-compose-backup-verify-")
	if err != nil {
		return manifest, err
	}
	defer os.RemoveAll(scratch)
	seen := map[string]bool{}
	for i, repository := range manifest.Repositories {
		if repository.Bundle != fmt.Sprintf("repository-%d.bundle", i) || seen[repository.Repository] {
			return manifest, fmt.Errorf("bundle inválido")
		}
		if info, statErr := os.Lstat(filepath.Join(source, repository.Bundle)); statErr != nil || !info.Mode().IsRegular() {
			return manifest, fmt.Errorf("bundle inválido")
		}
		seen[repository.Repository] = true
		dir := filepath.Join(scratch, fmt.Sprint(i))
		if err = os.Mkdir(dir, 0700); err != nil {
			return manifest, err
		}
		if err = gitcli.New(dir).VerifyBundle(ctx, filepath.Join(source, repository.Bundle), repository.Refs); err != nil {
			return manifest, err
		}
	}
	for _, scope := range manifest.Scopes {
		if !seen[scope.Repository] {
			return manifest, fmt.Errorf("repositório ausente")
		}
	}
	return manifest, nil
}

// Restore imports only into an empty SQL schema and a nonexistent state path.
// Git is never rewound. All scopes are quarantined, and queued/running jobs are
// converted to historical needs_inspection records rather than replayed.
func Restore(ctx context.Context, s Settings, source string) (err error) {
	defer func() {
		if err != nil {
			err = fmt.Errorf("restauração não concluída; inspecione destinos parciais antes de usar novos destinos vazios")
		}
	}()
	source, err = filepath.Abs(source)
	if err != nil || disjointPaths(source, s.Installation.StateDirectory) != nil || workspace.CheckPath(s.Installation.StateDirectory) != nil {
		return fmt.Errorf("destino inválido")
	}
	manifest, err := VerifyBackup(ctx, source)
	if err != nil {
		return err
	}
	if !sameScopes(s.Scopes, manifest.Scopes) {
		return fmt.Errorf("scopes incompatíveis")
	}
	for _, repository := range manifest.Repositories {
		if repository.Remote != s.Installation.Remote(repository.Repository) {
			return fmt.Errorf("remoto incompatível")
		}
	}
	if _, err = os.Lstat(s.Installation.StateDirectory); !os.IsNotExist(err) {
		return fmt.Errorf("estado de destino já existe")
	}
	store, err := openLockedStore(ctx, s.DatabaseURL)
	if err != nil {
		return err
	}
	defer store.Close()
	tx, err := store.lock.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// No DROP, overwrite, arbitrary SQL or execution from the backup is accepted.
	var tables int
	if err = tx.QueryRowContext(ctx, "SELECT count(*) FROM pg_class WHERE relnamespace=current_schema()::regnamespace AND relkind IN ('r','p','v','m','f','S')").Scan(&tables); err != nil || tables != 0 {
		return fmt.Errorf("schema de destino não está vazio")
	}
	if _, err = tx.ExecContext(ctx, schema); err != nil {
		return err
	}
	root, err := os.OpenRoot(source)
	if err != nil {
		return err
	}
	defer root.Close()
	f, err := root.Open("jobs.jsonl")
	if err != nil {
		return err
	}
	defer f.Close()
	decoder := json.NewDecoder(f)
	decoder.DisallowUnknownFields()
	for {
		var row backupJob
		if err = decoder.Decode(&row); err == io.EOF {
			break
		} else if err != nil {
			return err
		}
		j := row.Job
		if j.State == "running" || j.State == "queued" {
			j.State, j.InspectionVersion = "needs_inspection", ""
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO git_compose_jobs (`+jobColumns+`) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14)`,
			j.ID, j.Repository, j.Composition, j.Action, j.Revision, j.Expected, j.State, []byte(j.Result), j.CreatedAt, j.UpdatedAt, j.Trigger, j.InspectionVersion, row.Digest, j.ResultCompacted); err != nil {
			return err
		}
	}
	for _, scope := range manifest.Scopes {
		if err = insertRecovery(ctx, tx, scope.Repository, scope.Composition, manifest.ID); err != nil {
			return err
		}
	}
	for _, recovery := range manifest.Recovery {
		if err = insertRecovery(ctx, tx, recovery.Repository, recovery.Composition, manifest.ID); err != nil {
			return err
		}
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO git_compose_recovery (repository,composition,backup_id)
 SELECT DISTINCT repository,composition,$1 FROM git_compose_jobs ON CONFLICT DO NOTHING`, manifest.ID); err != nil {
		return err
	}
	if err = copyBackupTree(ctx, filepath.Join(source, "state"), s.Installation.StateDirectory, manifest.ID); err != nil {
		return err
	}
	guard := filepath.Join(s.Installation.StateDirectory, ".restore-incomplete")
	if err = tx.Commit(); err != nil {
		return err // The guard prevents startup if commit confirmation was lost.
	}
	return os.Remove(guard)
}

func insertRecovery(ctx context.Context, tx *sql.Tx, repository, composition, backup string) error {
	_, err := tx.ExecContext(ctx, "INSERT INTO git_compose_recovery (repository,composition,backup_id) VALUES ($1,$2,$3) ON CONFLICT DO NOTHING", repository, composition, backup)
	return err
}

func sameScopes(a, b []Scope) bool {
	x, y := map[Scope]bool{}, map[Scope]bool{}
	for _, scope := range a {
		x[scope] = true
	}
	for _, scope := range b {
		y[scope] = true
	}
	return maps.Equal(x, y)
}

func disjointPaths(a, b string) error {
	a, err := filepath.Abs(a)
	if err != nil {
		return err
	}
	b, err = filepath.Abs(b)
	if err != nil {
		return err
	}
	if a == b || strings.HasPrefix(a, b+string(os.PathSeparator)) || strings.HasPrefix(b, a+string(os.PathSeparator)) {
		return fmt.Errorf("backup e estado não podem conter um ao outro")
	}
	return nil
}

// copyBackupTree preserves application symlinks as links, never following them.
// Private destination roots and os.Root confine regular-file reads and writes.
func copyBackupTree(ctx context.Context, source, target string, guard ...string) error {
	if workspace.CheckPath(source) != nil || workspace.CheckPath(target) != nil {
		return fmt.Errorf("caminho inválido")
	}
	src, err := os.OpenRoot(source)
	if err != nil {
		return err
	}
	defer src.Close()
	if err = os.Mkdir(target, 0700); err != nil {
		return err
	}
	dst, err := os.OpenRoot(target)
	if err != nil {
		return err
	}
	defer dst.Close()
	if len(guard) > 0 {
		if err = dst.WriteFile(".restore-incomplete", []byte(guard[0]), 0600); err != nil {
			return err
		}
	}
	return fs.WalkDir(src.FS(), ".", func(path string, entry fs.DirEntry, err error) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil || path == "." {
			return err
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		switch {
		case info.IsDir():
			return dst.Mkdir(path, 0700)
		case info.Mode()&os.ModeSymlink != 0:
			link, err := src.Readlink(path)
			if err != nil {
				return err
			}
			return dst.Symlink(link, path)
		case info.Mode().IsRegular():
			in, err := src.Open(path)
			if err != nil {
				return err
			}
			defer in.Close()
			out, err := dst.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600|info.Mode().Perm()&0100)
			if err != nil {
				return err
			}
			_, err = io.Copy(out, &contextReader{ctx, in})
			closeErr := out.Close()
			if err != nil {
				return err
			}
			return closeErr
		default:
			return fmt.Errorf("arquivo especial no estado")
		}
	})
}

type contextReader struct {
	ctx context.Context
	r   io.Reader
}

func (r *contextReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.r.Read(p)
}

// Hash a deterministic stream of paths, types, modes, sizes and contents.
// The manifest is excluded; symlink text, not its destination, is hashed.
func backupDigest(ctx context.Context, directory string) (string, error) {
	r, err := os.OpenRoot(directory)
	if err != nil {
		return "", err
	}
	defer r.Close()
	hash := sha256.New()
	err = fs.WalkDir(r.FS(), ".", func(path string, entry fs.DirEntry, err error) error {
		if err != nil || path == "." || path == "manifest.json" {
			return err
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		header, _ := json.Marshal([]any{path, info.Mode().String()})
		_, _ = hash.Write(append(header, '\n'))
		if info.Mode().IsRegular() {
			fmt.Fprintf(hash, "%d\n", info.Size())
			f, err := r.Open(path)
			if err != nil {
				return err
			}
			defer f.Close()
			_, err = io.Copy(hash, &contextReader{ctx, f})
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			link, err := r.Readlink(path)
			if err != nil {
				return err
			}
			data, _ := json.Marshal(link)
			_, err = hash.Write(append(data, '\n'))
			return err
		}
		if !info.IsDir() {
			return fmt.Errorf("arquivo especial no backup")
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}
