package polling

import (
	"context"
	"math"
	"slices"
	"testing"
	"time"
)

func TestBackoffCapsAndResetsAfterReadyConflictAndBlocked(t *testing.T) {
	options := Options{Interval: time.Second, MaxBackoff: 5 * time.Second}
	codes := []int{3, 3, 3, 3, 0, 3, 1, 3, 4, 3}
	want := []time.Duration{2, 4, 5, 5, 1, 2, 1, 2, 1, 2}
	var delays []time.Duration
	rounds := 0
	exit := run(context.Background(), options, func(context.Context) Result {
		if rounds == len(codes) {
			return Result{ExitCode: 4}
		}
		code := codes[rounds]
		rounds++
		return Result{ExitCode: code, Continue: true}
	}, func(_ Result, _ time.Duration) bool { return true }, func(_ context.Context, delay time.Duration) error {
		// No overlapping rounds: exactly one completed round per wait.
		if rounds != len(delays)+1 {
			t.Fatal("rounds overlap or were skipped")
		}
		delays = append(delays, delay/time.Second)
		return nil
	}, func() float64 { return 0 })
	if exit != 4 || !slices.Equal(delays, want) {
		t.Fatalf("exit=%d delays=%v", exit, delays)
	}
}

func TestJitterAndDurationOverflow(t *testing.T) {
	for _, options := range []Options{
		{Interval: time.Second, MaxBackoff: 4 * time.Second, Jitter: .2},
		{Interval: time.Duration(math.MaxInt64 / 2), MaxBackoff: time.Duration(math.MaxInt64), Jitter: .2},
	} {
		ctx, cancel := context.WithCancel(context.Background())
		exit := run(ctx, options, func(context.Context) Result {
			return Result{ExitCode: 3, Continue: true}
		}, func(_ Result, delay time.Duration) bool {
			upper := options.MaxBackoff
			if options.Interval <= upper/2 {
				upper = options.Interval * 2
			}
			if delay < time.Duration(float64(upper)*.8) || delay > upper {
				t.Fatalf("jitter outside bounds: %s upper=%s", delay, upper)
			}
			cancel()
			return true
		}, func(context.Context, time.Duration) error {
			t.Fatal("wait after cancellation")
			return nil
		}, func() float64 { return .5 })
		if exit != 130 {
			t.Fatalf("exit %d", exit)
		}
	}
}

func TestCancellationTerminalResultAndOutputFailure(t *testing.T) {
	options := Options{Interval: time.Hour, MaxBackoff: time.Hour}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if code := Run(ctx, options, func(context.Context) Result {
		t.Fatal("round after cancellation")
		return Result{}
	}, func(Result, time.Duration) bool { return true }); code != 130 {
		t.Fatalf("exit %d", code)
	}
	for _, code := range []int{3, 4, 130} {
		got := Run(context.Background(), options, func(context.Context) Result {
			return Result{ExitCode: code}
		}, func(_ Result, delay time.Duration) bool {
			if delay != 0 {
				t.Fatal("terminal result scheduled again")
			}
			return true
		})
		if got != code {
			t.Fatalf("exit %d want %d", got, code)
		}
	}
	if code := Run(context.Background(), options, func(context.Context) Result {
		return Result{Continue: true}
	}, func(Result, time.Duration) bool { return false }); code != 3 {
		t.Fatalf("output failure exit %d", code)
	}
	ctx, cancel = context.WithCancel(context.Background())
	if code := Run(ctx, options, func(context.Context) Result {
		return Result{Continue: true}
	}, func(Result, time.Duration) bool {
		cancel()
		return true
	}); code != 130 {
		t.Fatalf("cancelled before wait: %d", code)
	}
	if err := wait(ctx, time.Hour); err != context.Canceled {
		t.Fatalf("wait did not honor cancellation: %v", err)
	}
}

func TestInvalidOptionsDoNotStartRound(t *testing.T) {
	for _, options := range []Options{
		{}, {Interval: time.Second, MaxBackoff: time.Millisecond},
		{Interval: time.Second, MaxBackoff: time.Second, Jitter: -1},
		{Interval: time.Second, MaxBackoff: time.Second, Jitter: 1},
		{Interval: time.Second, MaxBackoff: time.Second, Jitter: math.NaN()},
		{Interval: time.Second, MaxBackoff: time.Second, Jitter: math.Inf(1)},
	} {
		if code := Run(context.Background(), options, func(context.Context) Result {
			t.Fatal("invalid options started a round")
			return Result{}
		}, func(Result, time.Duration) bool { return true }); code != 2 {
			t.Fatalf("exit %d", code)
		}
	}
}
