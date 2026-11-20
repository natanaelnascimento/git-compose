package server

import (
	"context"
	"database/sql"
	"errors"
)

type Recovery struct {
	Repository        string `json:"repository"`
	Composition       string `json:"composition"`
	BackupID          string `json:"backupId"`
	InspectionVersion string `json:"inspectionVersion,omitempty"`
}

func (s *Store) Recoveries(ctx context.Context) ([]Recovery, error) {
	return recoveries(ctx, s.db)
}

func recoveries(ctx context.Context, q interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}) ([]Recovery, error) {
	rows, err := q.QueryContext(ctx, "SELECT repository,composition,backup_id,inspection_version FROM git_compose_recovery ORDER BY repository,composition")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []Recovery{}
	for rows.Next() {
		var r Recovery
		if err = rows.Scan(&r.Repository, &r.Composition, &r.BackupID, &r.InspectionVersion); err != nil {
			return nil, err
		}
		result = append(result, r)
	}
	return result, rows.Err()
}

func (s *Store) Recovery(ctx context.Context, scope Scope) (Recovery, error) {
	r := Recovery{Repository: scope.Repository, Composition: scope.Composition}
	err := s.db.QueryRowContext(ctx, "SELECT backup_id,inspection_version FROM git_compose_recovery WHERE repository=$1 AND composition=$2", scope.Repository, scope.Composition).Scan(&r.BackupID, &r.InspectionVersion)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrNotFound
	}
	return r, err
}

// The HTTP boundary validates version against live Git. This changes only the
// recovery barrier: restored jobs remain historical and are never re-enqueued.
func (s *Store) AcknowledgeRecovery(ctx context.Context, scope Scope, version string) (Recovery, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Recovery{}, err
	}
	defer tx.Rollback()
	if err = lockRepository(ctx, tx, scope.Repository); err != nil {
		return Recovery{}, err
	}
	r := Recovery{Repository: scope.Repository, Composition: scope.Composition, InspectionVersion: version}
	err = tx.QueryRowContext(ctx, `UPDATE git_compose_recovery SET inspection_version=$3
 WHERE repository=$1 AND composition=$2 AND (inspection_version='' OR inspection_version=$3) RETURNING backup_id`, scope.Repository, scope.Composition, version).Scan(&r.BackupID)
	if errors.Is(err, sql.ErrNoRows) {
		return Recovery{}, ErrBusy
	}
	if err == nil {
		err = tx.Commit()
	}
	return r, err
}
