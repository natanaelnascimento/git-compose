package server

import (
	"context"
	"database/sql"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	_ "github.com/jackc/pgx/v5/stdlib"
)

//go:embed schema.sql
var schema string

var ErrBusy = errors.New("operação ativa ou chave de idempotência incompatível")
var ErrNotFound = errors.New("operação ausente")
var ErrInspectionRequired = errors.New("repositório aguarda inspeção explícita")
var ErrEventConflict = errors.New("UUID de evento reutilizado com outro conteúdo")
var ErrCapacity = errors.New("capacidade operacional excedida ou indisponível")

type Job struct {
	ID                string          `json:"id"`
	Repository        string          `json:"repository"`
	Composition       string          `json:"composition"`
	Action            string          `json:"action"`
	Revision          string          `json:"revision,omitempty"`
	Expected          string          `json:"expected,omitempty"`
	State             string          `json:"state"`
	Result            json.RawMessage `json:"result,omitempty"`
	CreatedAt         time.Time       `json:"createdAt"`
	UpdatedAt         time.Time       `json:"updatedAt"`
	Trigger           string          `json:"trigger"`
	InspectionVersion string          `json:"inspectionVersion,omitempty"`
	RequestDigest     string          `json:"-"`
	ResultCompacted   bool            `json:"resultCompacted,omitempty"`
}

type Store struct {
	db             *sql.DB
	lock           *sql.Conn
	capacity       CapacitySettings
	stateDirectory string
}

// The dedicated connection owns the single-service lock until shutdown. Another
// instance cannot migrate or recover jobs while this process owns the database.
func OpenStore(ctx context.Context, url string) (*Store, error) {
	s, err := openLockedStore(ctx, url)
	if err != nil {
		return nil, err
	}
	db := s.db
	var tx *sql.Tx
	fail := func() (*Store, error) {
		if tx != nil {
			_ = tx.Rollback()
		}
		s.Close()
		return nil, fmt.Errorf("PostgreSQL indisponível ou schema incompatível")
	}
	tx, err = db.BeginTx(ctx, nil)
	if err != nil {
		return fail()
	}
	defer tx.Rollback()
	// Check the version before touching an existing schema.
	var exists bool
	if err = tx.QueryRowContext(ctx, "SELECT to_regclass('git_compose_schema') IS NOT NULL").Scan(&exists); err != nil {
		return fail()
	}
	var version int
	if exists {
		if tx.QueryRowContext(ctx, "SELECT version FROM git_compose_schema WHERE singleton").Scan(&version) != nil || (version < 1 || version > 5) {
			return fail()
		}
	}
	if _, err = tx.ExecContext(ctx, schema); err != nil {
		return fail()
	}
	// A lost response after Git push is never replayed during recovery.
	if _, err = tx.ExecContext(ctx, "UPDATE git_compose_jobs SET state='needs_inspection', updated_at=now() WHERE state='running'"); err != nil {
		return fail()
	}
	if tx.Commit() != nil {
		return fail()
	}
	return s, nil
}

// Maintenance takes the same lock without migrating or recovering any jobs.
func openLockedStore(ctx context.Context, url string) (*Store, error) {
	db, err := sql.Open("pgx", url)
	if err != nil {
		return nil, fmt.Errorf("configuração PostgreSQL inválida")
	}
	db.SetMaxOpenConns(5)
	db.SetMaxIdleConns(5)
	s := &Store{db: db}
	fail := func() (*Store, error) {
		s.Close()
		return nil, fmt.Errorf("PostgreSQL indisponível, schema incompatível ou servidor já ativo")
	}
	s.lock, err = db.Conn(ctx)
	if err != nil {
		return fail()
	}
	var locked bool
	if s.lock.QueryRowContext(ctx, "SELECT pg_try_advisory_lock(1734961817)").Scan(&locked) != nil || !locked {
		return fail()
	}
	return s, nil
}

func (s *Store) Close() {
	if s.lock != nil {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		_, _ = s.lock.ExecContext(ctx, "SELECT pg_advisory_unlock(1734961817)")
		cancel()
		_ = s.lock.Close()
	}
	if s.db != nil {
		_ = s.db.Close()
	}
}

func (s *Store) Ping(ctx context.Context) error      { return s.db.PingContext(ctx) }
func (s *Store) CheckLock(ctx context.Context) error { return s.lock.PingContext(ctx) }

const jobColumns = "id, repository, composition, action, revision, expected, state, result, created_at, updated_at, trigger, inspection_version, request_digest, result_compacted"

type scanner interface{ Scan(...any) error }

func scanJob(row scanner) (Job, error) {
	var j Job
	var result []byte
	err := row.Scan(&j.ID, &j.Repository, &j.Composition, &j.Action, &j.Revision, &j.Expected, &j.State, &result, &j.CreatedAt, &j.UpdatedAt, &j.Trigger, &j.InspectionVersion, &j.RequestDigest, &j.ResultCompacted)
	j.Result = result
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrNotFound
	}
	return j, err
}

func (s *Store) Get(ctx context.Context, id string) (Job, error) {
	return scanJob(s.db.QueryRowContext(ctx, "SELECT "+jobColumns+" FROM git_compose_jobs WHERE id=$1", id))
}

// List returns bounded summaries; large reconciliation results remain available
// only through Get. Pending inspection is queried separately so old blockers
// remain discoverable even after many explicit manual operations.
func (s *Store) List(ctx context.Context, repository, composition string, pending bool) ([]Job, error) {
	query := `SELECT id,repository,composition,action,revision,expected,state,NULL,created_at,updated_at,trigger,inspection_version,request_digest,result_compacted
 FROM git_compose_jobs WHERE repository=$1 AND composition=$2`
	if pending {
		query += " AND state='needs_inspection' AND inspection_version='' ORDER BY created_at,id LIMIT 50"
	} else {
		query += " ORDER BY created_at DESC,id DESC LIMIT 50"
	}
	rows, err := s.db.QueryContext(ctx, query, repository, composition)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	jobs := []Job{}
	for rows.Next() {
		j, err := scanJob(rows)
		if err != nil {
			return nil, err
		}
		jobs = append(jobs, j)
	}
	return jobs, rows.Err()
}

func (s *Store) Enqueue(ctx context.Context, j Job) (Job, error) {
	return s.enqueue(ctx, j, "api")
}

func (s *Store) EnqueuePoll(ctx context.Context, j Job) (Job, error) {
	j.Action, j.Revision, j.Expected = "reconcile", "", ""
	return s.enqueue(ctx, j, "poll")
}

func (s *Store) EnqueueWebhook(ctx context.Context, j Job) (Job, error) {
	j.Action, j.Revision, j.Expected = "reconcile", "", ""
	return s.enqueue(ctx, j, "webhook")
}

func (s *Store) enqueue(ctx context.Context, j Job, trigger string) (Job, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Job{}, err
	}
	defer tx.Rollback()
	// Serialize automatic admissions with API admissions and job completion. The
	// unique index still enforces one active operation per repository alias.
	if err = lockRepository(ctx, tx, j.Repository); err != nil {
		return Job{}, err
	}
	// A redelivery returns its durable result even if that job now requires
	// inspection. It never creates new work or clears an inspection barrier.
	existing, err := scanJob(tx.QueryRowContext(ctx, "SELECT "+jobColumns+" FROM git_compose_jobs WHERE id=$1", j.ID))
	if err == nil {
		if existing.Repository != j.Repository || existing.Composition != j.Composition || existing.Action != j.Action || existing.Revision != j.Revision || existing.Expected != j.Expected || existing.Trigger != trigger || existing.RequestDigest != j.RequestDigest {
			if trigger == "webhook" {
				return Job{}, ErrEventConflict
			}
			return Job{}, ErrBusy
		}
		return existing, tx.Commit()
	}
	if !errors.Is(err, ErrNotFound) {
		return Job{}, err
	}
	var recovering bool
	if err = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM git_compose_recovery WHERE repository=$1 AND inspection_version='')", j.Repository).Scan(&recovering); err != nil {
		return Job{}, err
	}
	if recovering {
		return Job{}, ErrInspectionRequired
	}
	if err = s.checkCapacity(ctx, tx); err != nil {
		return Job{}, err
	}
	if trigger != "api" {
		var blocked bool
		err = tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM git_compose_jobs
 WHERE repository=$1 AND state='needs_inspection' AND inspection_version='')`, j.Repository).Scan(&blocked)
		if err != nil {
			return Job{}, err
		}
		if blocked {
			return Job{}, ErrInspectionRequired
		}
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO git_compose_jobs (id,repository,composition,action,revision,expected,state,trigger,request_digest)
 VALUES ($1,$2,$3,$4,$5,$6,'queued',$7,$8) ON CONFLICT (id) DO NOTHING`, j.ID, j.Repository, j.Composition, j.Action, j.Revision, j.Expected, trigger, j.RequestDigest)
	if err != nil {
		var pg *pgconn.PgError
		if errors.As(err, &pg) && pg.Code == "23505" {
			return Job{}, ErrBusy
		}
		return Job{}, err
	}
	existing, err = scanJob(tx.QueryRowContext(ctx, "SELECT "+jobColumns+" FROM git_compose_jobs WHERE id=$1", j.ID))
	if err == nil && (existing.Repository != j.Repository || existing.Composition != j.Composition || existing.Action != j.Action || existing.Revision != j.Revision || existing.Expected != j.Expected || existing.Trigger != trigger || existing.RequestDigest != j.RequestDigest) {
		err = ErrBusy
		if trigger == "webhook" {
			err = ErrEventConflict
		}
	}
	if err == nil {
		err = tx.Commit()
	}
	return existing, err
}

func lockRepository(ctx context.Context, tx *sql.Tx, repository string) error {
	_, err := tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(1734961818, hashtext($1))", repository)
	return err
}

// Acknowledgement records an operator decision, never rewrites the job's result
// or replays it. The HTTP boundary verifies the supplied control SHA against Git.
func (s *Store) Acknowledge(ctx context.Context, id, version string) (Job, error) {
	j, err := s.Get(ctx, id)
	if err != nil {
		return Job{}, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Job{}, err
	}
	defer tx.Rollback()
	if err = lockRepository(ctx, tx, j.Repository); err != nil {
		return Job{}, err
	}
	j, err = scanJob(tx.QueryRowContext(ctx, `UPDATE git_compose_jobs SET inspection_version=$2,updated_at=now()
 WHERE id=$1 AND state='needs_inspection' AND (inspection_version='' OR inspection_version=$2)
 RETURNING `+jobColumns, id, version))
	if errors.Is(err, ErrNotFound) {
		err = ErrBusy
	}
	if err == nil {
		err = tx.Commit()
	}
	return j, err
}

func (s *Store) Claim(ctx context.Context) (Job, error) {
	if s.capacity.MaxStateBytes > 0 || s.capacity.MaxResultBytes > 0 {
		var queued bool
		if err := s.db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM git_compose_jobs WHERE state='queued')").Scan(&queued); err != nil {
			return Job{}, err
		}
		if !queued {
			return Job{}, ErrNotFound
		}
		if err := s.checkCapacity(ctx, s.db); err != nil {
			return Job{}, err
		}
	}
	return scanJob(s.db.QueryRowContext(ctx, `UPDATE git_compose_jobs SET state='running', updated_at=now()
 WHERE id=(SELECT id FROM git_compose_jobs j WHERE state='queued'
 AND NOT EXISTS(SELECT 1 FROM git_compose_recovery r WHERE r.repository=j.repository AND r.inspection_version='')
 ORDER BY created_at,id LIMIT 1 FOR UPDATE SKIP LOCKED)
 RETURNING `+jobColumns))
}

func (s *Store) Finish(ctx context.Context, j Job, result json.RawMessage, inspection bool) error {
	state := "completed"
	if inspection {
		state = "needs_inspection"
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = lockRepository(ctx, tx, j.Repository); err != nil {
		return err
	}
	updated, err := tx.ExecContext(ctx, "UPDATE git_compose_jobs SET state=$2,result=$3,updated_at=now() WHERE id=$1 AND state='running'", j.ID, state, []byte(result))
	if err != nil {
		return err
	}
	count, err := updated.RowsAffected()
	if err == nil && count != 1 {
		return ErrBusy
	}
	if err == nil {
		err = tx.Commit()
	}
	return err
}
