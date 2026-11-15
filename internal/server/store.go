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

type Job struct {
	ID          string          `json:"id"`
	Repository  string          `json:"repository"`
	Composition string          `json:"composition"`
	Action      string          `json:"action"`
	Revision    string          `json:"revision,omitempty"`
	Expected    string          `json:"expected,omitempty"`
	State       string          `json:"state"`
	Result      json.RawMessage `json:"result,omitempty"`
	CreatedAt   time.Time       `json:"createdAt"`
	UpdatedAt   time.Time       `json:"updatedAt"`
}

type Store struct {
	db   *sql.DB
	lock *sql.Conn
}

// The dedicated connection owns the single-service lock until shutdown. Another
// instance cannot migrate or recover jobs while this process owns the database.
func OpenStore(ctx context.Context, url string) (*Store, error) {
	db, err := sql.Open("pgx", url)
	if err != nil {
		return nil, fmt.Errorf("configuração PostgreSQL inválida")
	}
	db.SetMaxOpenConns(5)
	db.SetMaxIdleConns(5)
	s := &Store{db: db}
	var tx *sql.Tx
	fail := func() (*Store, error) {
		if tx != nil {
			_ = tx.Rollback()
		}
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
		if tx.QueryRowContext(ctx, "SELECT version FROM git_compose_schema WHERE singleton").Scan(&version) != nil || version != 1 {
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

const jobColumns = "id, repository, composition, action, revision, expected, state, result, created_at, updated_at"

type scanner interface{ Scan(...any) error }

func scanJob(row scanner) (Job, error) {
	var j Job
	var result []byte
	err := row.Scan(&j.ID, &j.Repository, &j.Composition, &j.Action, &j.Revision, &j.Expected, &j.State, &result, &j.CreatedAt, &j.UpdatedAt)
	j.Result = result
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrNotFound
	}
	return j, err
}

func (s *Store) Get(ctx context.Context, id string) (Job, error) {
	return scanJob(s.db.QueryRowContext(ctx, "SELECT "+jobColumns+" FROM git_compose_jobs WHERE id=$1", id))
}

func (s *Store) Enqueue(ctx context.Context, j Job) (Job, error) {
	_, err := s.db.ExecContext(ctx, `INSERT INTO git_compose_jobs (id,repository,composition,action,revision,expected,state)
 VALUES ($1,$2,$3,$4,$5,$6,'queued') ON CONFLICT (id) DO NOTHING`, j.ID, j.Repository, j.Composition, j.Action, j.Revision, j.Expected)
	if err != nil {
		var pg *pgconn.PgError
		if errors.As(err, &pg) && pg.Code == "23505" {
			return Job{}, ErrBusy
		}
		return Job{}, err
	}
	existing, err := s.Get(ctx, j.ID)
	if err == nil && (existing.Repository != j.Repository || existing.Composition != j.Composition || existing.Action != j.Action || existing.Revision != j.Revision || existing.Expected != j.Expected) {
		err = ErrBusy
	}
	return existing, err
}

func (s *Store) Claim(ctx context.Context) (Job, error) {
	return scanJob(s.db.QueryRowContext(ctx, `UPDATE git_compose_jobs SET state='running', updated_at=now()
 WHERE id=(SELECT id FROM git_compose_jobs WHERE state='queued' ORDER BY created_at,id LIMIT 1 FOR UPDATE SKIP LOCKED)
 RETURNING `+jobColumns))
}

func (s *Store) Finish(ctx context.Context, j Job, result json.RawMessage, inspection bool) error {
	state := "completed"
	if inspection {
		state = "needs_inspection"
	}
	updated, err := s.db.ExecContext(ctx, "UPDATE git_compose_jobs SET state=$2,result=$3,updated_at=now() WHERE id=$1 AND state='running'", j.ID, state, []byte(result))
	if err != nil {
		return err
	}
	count, err := updated.RowsAffected()
	if err == nil && count != 1 {
		return ErrBusy
	}
	return err
}
