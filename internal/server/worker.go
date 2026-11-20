package server

import (
	"context"
	"encoding/json"
	"errors"
	"time"
)

type queue interface {
	Claim(context.Context) (Job, error)
	Finish(context.Context, Job, json.RawMessage, bool) error
}
type executor interface {
	Execute(context.Context, Job) (json.RawMessage, bool)
}

func Work(ctx context.Context, store queue, engine executor) error {
	ticker := time.NewTicker(250 * time.Millisecond)
	defer ticker.Stop()
	for {
		if ctx.Err() != nil {
			return nil
		}
		job, err := store.Claim(ctx)
		if errors.Is(err, ErrNotFound) || errors.Is(err, ErrCapacity) {
			select {
			case <-ctx.Done():
				return nil
			case <-ticker.C:
				continue
			}
		}
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return err
		}
		result, inspection := engine.Execute(ctx, job)
		// Cancelled/failed work is recorded using a short independent context. If
		// DB is gone the durable 'running' row is recovered as needs_inspection.
		finish, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		err = store.Finish(finish, job, result, inspection || ctx.Err() != nil)
		cancel()
		if err != nil {
			return err
		}
	}
}
