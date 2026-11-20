package server

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"time"

	"github.com/natanaelnascimento/git-compose/internal/workspace"
)

// Retention affects only successful, preserved, ready reconciliations. Request
// identities and remote Git revisions are never deleted by this collector.
type RetentionSettings struct {
	Enabled   bool   `yaml:"enabled"`
	KeepFor   string `yaml:"keepFor"`
	Interval  string `yaml:"interval"`
	BatchSize int    `yaml:"batchSize"`
}

type CapacitySettings struct {
	MaxStateBytes  int64 `yaml:"maxStateBytes"`
	MaxResultBytes int64 `yaml:"maxResultBytes"`
}

func (r RetentionSettings) options() (keep, interval time.Duration, batch int, err error) {
	keep, interval, batch = 7*24*time.Hour, time.Hour, 100
	if r.KeepFor != "" {
		keep, err = time.ParseDuration(r.KeepFor)
		if err != nil {
			return
		}
	}
	if r.Interval != "" {
		interval, err = time.ParseDuration(r.Interval)
		if err != nil {
			return
		}
	}
	if r.BatchSize != 0 {
		batch = r.BatchSize
	}
	if keep < time.Hour || interval < time.Minute || batch < 1 || batch > 1000 {
		err = fmt.Errorf("retenção exige keepFor >=1h, interval >=1m e batchSize entre 1 e 1000")
	}
	return
}

func (s Settings) validateMaintenance() error {
	if s.Retention != nil {
		if _, _, _, err := s.Retention.options(); err != nil {
			return fmt.Errorf("retenção inválida")
		}
	}
	if s.Capacity.MaxStateBytes < 0 || s.Capacity.MaxResultBytes < 0 {
		return fmt.Errorf("limites de capacidade não podem ser negativos")
	}
	return nil
}

type capacityQuery interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func (s *Store) checkCapacity(ctx context.Context, q capacityQuery) error {
	if s.capacity.MaxResultBytes > 0 {
		var size int64
		if err := q.QueryRowContext(ctx, "SELECT COALESCE(sum(octet_length(result::text)),0) FROM git_compose_jobs").Scan(&size); err != nil {
			return err
		}
		if size >= s.capacity.MaxResultBytes {
			return ErrCapacity
		}
	}
	if s.capacity.MaxStateBytes > 0 {
		size, err := stateSize(ctx, s.stateDirectory)
		if err != nil || size >= s.capacity.MaxStateBytes {
			return ErrCapacity
		}
	}
	return nil
}

// Logical regular-file bytes, not filesystem allocation; no symlink is followed.
func stateSize(ctx context.Context, root string) (int64, error) {
	if err := workspace.CheckPath(root); err != nil {
		return 0, err
	}
	r, err := os.OpenRoot(root)
	if os.IsNotExist(err) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	defer r.Close()
	var size int64
	err = fs.WalkDir(r.FS(), ".", func(path string, entry fs.DirEntry, err error) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			return err
		}
		if entry.Type()&os.ModeSymlink != 0 {
			return nil // repositories may contain application symlinks
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if info.Mode().IsRegular() {
			if info.Size() > int64(^uint64(0)>>1)-size {
				return fmt.Errorf("estado excede capacidade")
			}
			size += info.Size()
		}
		return nil
	})
	return size, err
}

const serverRunMarker = ".git-compose-server-job"

var runID = regexp.MustCompile(`^[a-f0-9]{32}$`)
var errUnownedRun = errors.New("execução anterior sem marcador de servidor")

// Only runs explicitly marked by this server and matched to a durable completed
// job may be removed. os.Root confines recursive removal, even under path races.
func removeServerRun(root, id, job string) error {
	if !runID.MatchString(id) {
		return fmt.Errorf("id de execução inválido")
	}
	if err := workspace.CheckPath(root); err != nil {
		return err
	}
	r, err := os.OpenRoot(root)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	defer r.Close()
	marker, err := r.Lstat(".git-compose-state-v1")
	if err != nil || !marker.IsDir() || marker.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("estado não gerenciado")
	}
	path := filepath.Join("runs", id)
	info, err := r.Lstat(path)
	if os.IsNotExist(err) {
		return nil
	} // retry after removal but before SQL commit
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("execução não gerenciada")
	}
	if err := workspace.CheckPath(filepath.Join(root, path, serverRunMarker)); err != nil {
		return err
	}
	dir, err := r.OpenRoot(path)
	if err != nil {
		return err
	}
	defer dir.Close()
	f, err := dir.Open(serverRunMarker)
	if os.IsNotExist(err) {
		return errUnownedRun
	}
	if err != nil {
		return err
	}
	data, err := io.ReadAll(io.LimitReader(f, 101))
	f.Close()
	if err != nil {
		return err
	}
	if string(data) != job {
		return fmt.Errorf("execução não pertence ao job")
	}
	// Keep the ownership marker until all potentially large entries are gone.
	// A crash mid-removal leaves a verifiable run for the next maintenance pass.
	entries, err := fs.ReadDir(dir.FS(), ".")
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if entry.Name() != serverRunMarker {
			if err := dir.RemoveAll(entry.Name()); err != nil {
				return err
			}
		}
	}
	if err := dir.Remove(serverRunMarker); err != nil {
		return err
	}
	return r.Remove(path)
}

// Compact makes filesystem cleanup restartable: remove an owned run first, then
// replace only the large SQL result. A crash cannot erase an idempotency key or
// turn an interrupted operation into an eligible successful one.
func (s *Store) Compact(ctx context.Context, settings Settings, cutoff time.Time, batch int) (int, error) {
	if batch < 1 || batch > 1000 {
		return 0, fmt.Errorf("lote de retenção inválido")
	}
	count := 0
	for _, scope := range settings.Scopes {
		rows, err := s.db.QueryContext(ctx, `SELECT id FROM git_compose_jobs
 WHERE repository=$1 AND composition=$2 AND state='completed' AND NOT result_compacted
 AND action='reconcile' AND result->>'state'='ready' AND result->>'preserved'='true'
 AND updated_at<$3 ORDER BY updated_at,id LIMIT $4`, scope.Repository, scope.Composition, cutoff, batch-count)
		if err != nil {
			return count, err
		}
		var ids []string
		for rows.Next() {
			var id string
			if err := rows.Scan(&id); err != nil {
				rows.Close()
				return count, err
			}
			ids = append(ids, id)
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return count, err
		}
		for _, id := range ids {
			// Read one bounded result at a time, rather than retaining up to a
			// thousand 8-MiB JSON payloads for the whole batch.
			j, err := s.Get(ctx, id)
			if err != nil {
				return count, err
			}
			if j.ResultCompacted {
				continue
			}
			if err := s.compactJob(ctx, settings.Installation.StateDirectory, j); err != nil {
				return count, err
			}
			count++
		}
		if count >= batch {
			break
		}
	}
	return count, nil
}

func (s *Store) compactJob(ctx context.Context, root string, j Job) error {
	var result map[string]json.RawMessage
	if err := json.Unmarshal(j.Result, &result); err != nil {
		return err
	}
	var id string
	if json.Unmarshal(result["runId"], &id) != nil || !runID.MatchString(id) {
		return fmt.Errorf("resultado sem execução válida")
	}
	if err := removeServerRun(root, id, j.ID); err != nil && !errors.Is(err, errUnownedRun) {
		return err
	}
	// Keep enough evidence to locate the original revision and interpret the
	// outcome. Local-only reconciliation evidence stays in SQL; full snapshots
	// and merge steps remain in the preserved Git revision.
	summary := map[string]json.RawMessage{}
	for _, key := range []string{"schemaVersion", "runId", "composition", "repository", "state", "startedAt", "finishedAt", "revisionId", "controlVersion", "preserved", "resultCommit", "resultTree", "reconciliation"} {
		if v, ok := result[key]; ok {
			summary[key] = v
		}
	}
	data, err := json.Marshal(summary)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `UPDATE git_compose_jobs SET result=$2,result_compacted=true
 WHERE id=$1 AND state='completed' AND NOT result_compacted`, j.ID, data)
	return err
}

func Maintain(ctx context.Context, settings Settings, store *Store) error {
	if settings.Retention == nil || !settings.Retention.Enabled {
		<-ctx.Done()
		return nil
	}
	keep, interval, batch, err := settings.Retention.options()
	if err != nil {
		return err
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		check, cancel := context.WithTimeout(ctx, 30*time.Second)
		_, err := store.Compact(check, settings, time.Now().Add(-keep), batch)
		cancel()
		if err != nil && !errors.Is(err, context.Canceled) {
			return fmt.Errorf("retenção interrompida; verifique banco e diretórios gerenciados")
		}
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
		}
	}
}
