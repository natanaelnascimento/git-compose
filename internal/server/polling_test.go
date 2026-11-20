package server

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"
)

type pollQueue struct {
	job   Job
	err   error
	reads int
}

func (q *pollQueue) EnqueuePoll(_ context.Context, j Job) (Job, error) {
	if j.Action != "" || j.Repository != "app" || j.Composition != "hml" {
		panic("unexpected polling request")
	}
	return q.job, q.err
}
func (q *pollQueue) Get(context.Context, string) (Job, error) {
	q.reads++
	return q.job, q.err
}

func TestPollRoundWaitsForCompletionAndRespectsInspection(t *testing.T) {
	scope := Scope{Repository: "app", Composition: "hml"}
	for _, test := range []struct {
		state, result string
		err           error
		code          int
	}{
		{"completed", `{"state":"ready"}`, nil, 0},
		{"completed", `{"state":"awaiting_resolution"}`, nil, 0},
		{"completed", `{"retryable":true}`, nil, 3},
		{"needs_inspection", `{}`, nil, 0},
		{"", "", ErrBusy, 0},
		{"", "", ErrInspectionRequired, 0},
	} {
		q := &pollQueue{job: Job{State: test.state, Result: json.RawMessage(test.result)}, err: test.err}
		result, err := pollRound(context.Background(), q, scope)
		if err != nil || !result.Continue || result.ExitCode != test.code || q.reads != 0 {
			t.Fatalf("%+v: %+v %v reads=%d", test, result, err, q.reads)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	q := &pollQueue{job: Job{State: "running"}}
	if result, err := pollRound(ctx, q, scope); !errors.Is(err, context.Canceled) || result.Continue || q.reads != 0 {
		t.Fatalf("cancelled round continued: %+v %v", result, err)
	}
	q.err = errors.New("database unavailable")
	if result, err := pollRound(context.Background(), q, scope); err == nil || result.Continue {
		t.Fatalf("database failure ignored: %+v %v", result, err)
	}
}

func TestPollDisabledAndDatabaseFailure(t *testing.T) {
	for _, p := range []*PollingSettings{nil, {Enabled: false}} {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		if err := Poll(ctx, Settings{Polling: p}, &pollQueue{}); err != nil {
			t.Fatal(err)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	err := Poll(ctx, Settings{Polling: &PollingSettings{Enabled: true}, Scopes: []Scope{{Repository: "app", Composition: "hml"}}}, &pollQueue{err: errors.New("private-password")})
	if err == nil || err.Error() == "private-password" {
		t.Fatalf("database failure ignored/leaked: %v", err)
	}
}
