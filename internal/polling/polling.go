// Package polling schedules sequential finite reconciliations. It holds no
// canonical state and never retries a write: each round must read Git afresh.
package polling

import (
	"context"
	"fmt"
	"math"
	"math/rand/v2"
	"time"
)

type Options struct {
	Interval   time.Duration
	MaxBackoff time.Duration
	Jitter     float64
}

func (o Options) Validate() error {
	if o.Interval < time.Second || o.MaxBackoff < o.Interval || math.IsNaN(o.Jitter) || math.IsInf(o.Jitter, 0) || o.Jitter < 0 || o.Jitter >= 1 {
		return fmt.Errorf("intervalo deve ser >= 1s, backoff máximo >= intervalo e jitter >= 0 e < 1")
	}
	return nil
}

type Result struct {
	ExitCode int
	Continue bool
}

// Run starts immediately, waits after each completed round, and stops on
// cancellation or a terminal result. notify runs before the cancellable wait;
// returning false stops scheduling (for example, when output cannot be written).
func Run(ctx context.Context, options Options, round func(context.Context) Result, notify func(Result, time.Duration) bool) int {
	return run(ctx, options, round, notify, wait, rand.Float64)
}

func run(ctx context.Context, options Options, round func(context.Context) Result, notify func(Result, time.Duration) bool, pause func(context.Context, time.Duration) error, random func() float64) int {
	if options.Validate() != nil {
		return 2
	}
	backoff := options.Interval
	for {
		if ctx.Err() != nil {
			return 130
		}
		result := round(ctx)
		delay := time.Duration(0)
		if result.Continue && ctx.Err() == nil {
			if result.ExitCode == 3 {
				// Saturate before multiplication, including durations near MaxInt64.
				if backoff > options.MaxBackoff/2 {
					backoff = options.MaxBackoff
				} else {
					backoff *= 2
				}
			} else {
				backoff = options.Interval
			}
			// Subtract jitter rather than adding it: MaxBackoff is a hard cap.
			delay = backoff - time.Duration(float64(backoff)*options.Jitter*random())
			if delay < 1 {
				delay = 1
			}
		}
		if !notify(result, delay) {
			return 3
		}
		if !result.Continue {
			return result.ExitCode
		}
		if ctx.Err() != nil || pause(ctx, delay) != nil {
			return 130
		}
	}
}

func wait(ctx context.Context, delay time.Duration) error {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}
