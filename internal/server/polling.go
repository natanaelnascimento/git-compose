package server

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/natanaelnascimento/git-compose/internal/polling"
)

type pollStore interface {
	EnqueuePoll(context.Context, Job) (Job, error)
	Get(context.Context, string) (Job, error)
}

// Poll schedules one sequential loop per scope. Only the existing worker executes
// Git operations; SQL serializes admissions with manual requests. No canonical
// definitions, revision snapshots or publication decisions live in this loop.
func Poll(ctx context.Context, settings Settings, store pollStore) error {
	if settings.Polling == nil || !settings.Polling.Enabled {
		<-ctx.Done()
		return nil
	}
	options, err := settings.Polling.Options()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	done := make(chan error, len(settings.Scopes))
	for _, scope := range settings.Scopes {
		go func() {
			var failure error
			polling.Run(ctx, options, func(ctx context.Context) polling.Result {
				result, err := pollRound(ctx, store, scope)
				if err != nil && ctx.Err() == nil {
					failure = fmt.Errorf("polling interrompido; verifique PostgreSQL e operações pendentes")
				}
				return result
			}, func(polling.Result, time.Duration) bool { return true })
			done <- failure
		}()
	}
	// A database failure stops the service; it cannot silently lose a scheduler.
	for range settings.Scopes {
		if failure := <-done; failure != nil {
			err = failure
		}
		cancel()
	}
	return err
}

func pollRound(ctx context.Context, store pollStore, scope Scope) (polling.Result, error) {
	j, err := store.EnqueuePoll(ctx, Job{ID: "poll-" + rand.Text(), Repository: scope.Repository, Composition: scope.Composition})
	if errors.Is(err, ErrBusy) || errors.Is(err, ErrInspectionRequired) || errors.Is(err, ErrCapacity) {
		// An unresolved job is durable: even a restart or another scope on this
		// repository cannot bypass it. Recheck SQL later without touching Git.
		return polling.Result{Continue: true}, nil
	}
	if err != nil {
		return polling.Result{}, err
	}
	ticker := time.NewTicker(250 * time.Millisecond)
	defer ticker.Stop()
	for {
		switch j.State {
		case "completed":
			var result struct {
				Retryable bool `json:"retryable"`
			}
			if err := json.Unmarshal(j.Result, &result); err != nil {
				return polling.Result{}, err
			}
			code := 0
			if result.Retryable {
				code = 3
			}
			return polling.Result{ExitCode: code, Continue: true}, nil
		case "needs_inspection":
			return polling.Result{Continue: true}, nil
		case "queued", "running":
		default:
			return polling.Result{}, fmt.Errorf("estado de pedido inválido")
		}
		select {
		case <-ctx.Done():
			return polling.Result{}, ctx.Err()
		case <-ticker.C:
		}
		j, err = store.Get(ctx, j.ID)
		if err != nil {
			return polling.Result{}, err
		}
	}
}
