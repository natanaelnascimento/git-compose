package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"runtime"
	"time"

	"github.com/natanaelnascimento/git-compose/internal/composition"
	"github.com/natanaelnascimento/git-compose/internal/config"
	"github.com/natanaelnascimento/git-compose/internal/polling"
	"github.com/natanaelnascimento/git-compose/internal/report"
)

// watchEvent is local output only, never canonical shared metadata. JSON mode
// emits one complete object per line, including failures before control is read.
type watchEvent struct {
	Round     int                  `json:"round"`
	ExitCode  int                  `json:"exitCode"`
	NextDelay string               `json:"nextDelay,omitempty"`
	Report    *composition.Report  `json:"report,omitempty"`
	Failure   *composition.Failure `json:"failure,omitempty"`
}

func executeWatch(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("watch", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	configPath := flags.String("config", "", "")
	repository := flags.String("repository", "", "")
	compositionID := flags.String("composition", "", "")
	format := flags.String("format", "text", "")
	timeout := flags.Duration("timeout", 5*time.Minute, "")
	interval := flags.Duration("interval", 30*time.Second, "")
	maxBackoff := flags.Duration("max-backoff", 5*time.Minute, "")
	jitter := flags.Float64("jitter", 0.2, "")
	if err := flags.Parse(args[1:]); err != nil {
		if err == flag.ErrHelp {
			if _, err := io.WriteString(stdout, usage); err != nil {
				return 3
			}
			return 0
		}
		fmt.Fprintln(stderr, "Opções inválidas; consulte --help.")
		return 2
	}
	options := polling.Options{Interval: *interval, MaxBackoff: *maxBackoff, Jitter: *jitter}
	if flags.NArg() != 0 || *configPath == "" || !composition.ValidID(*repository) || !composition.ValidID(*compositionID) || (*format != "text" && *format != "json") || *timeout <= 0 || options.Validate() != nil {
		fmt.Fprintln(stderr, "Informe argumentos válidos; intervalo >= 1s, backoff máximo >= intervalo e jitter >= 0 e < 1; consulte --help.")
		return 2
	}
	if runtime.GOOS != "linux" && runtime.GOOS != "darwin" {
		fmt.Fprintln(stderr, "Esta CLI suporta Linux e macOS.")
		return 3
	}
	installation, err := config.LoadInstallation(*configPath)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 2
	}
	if installation.Remote(*repository) == "" {
		fmt.Fprintln(stderr, "Repositório não pertence ao catálogo.")
		return 2
	}
	var event watchEvent
	return polling.Run(ctx, options, func(ctx context.Context) polling.Result {
		event = watchEvent{Round: event.Round + 1}
		run, r, err := reconcileRound(ctx, installation, *repository, *compositionID, *timeout)
		if err != nil {
			event.Failure = watchFailure(err)
			event.ExitCode = sharedErrorCode(err)
		} else {
			r, err = persistSharedReport(run, r)
			event.Report = &r
			if err != nil {
				event.Failure = &composition.Failure{Code: "report_write", Message: err.Error()}
				event.ExitCode = 3
			} else {
				event.ExitCode = sharedReportCode(r)
				event.Failure = r.Failure
			}
		}
		return polling.Result{ExitCode: event.ExitCode, Continue: continueWatching(event)}
	}, func(result polling.Result, delay time.Duration) bool {
		if delay > 0 {
			event.NextDelay = delay.String()
		}
		if *format == "json" {
			return json.NewEncoder(stdout).Encode(event) == nil
		}
		if event.Report != nil {
			if report.WriteText(stdout, *event.Report) != nil {
				return false
			}
		}
		if event.Failure != nil && (event.Report == nil || event.Failure != event.Report.Failure) {
			if _, err := fmt.Fprintf(stdout, "Erro [%s]: %s\n", event.Failure.Code, event.Failure.Message); err != nil {
				return false
			}
		}
		if delay > 0 {
			_, err = fmt.Fprintf(stdout, "Rodada %d; saída %d; próxima rodada em %s.\n", event.Round, result.ExitCode, delay)
		} else {
			_, err = fmt.Fprintf(stdout, "Rodada %d; saída %d; acompanhamento encerrado.\n", event.Round, result.ExitCode)
		}
		return err == nil
	})
}

func watchFailure(err error) *composition.Failure {
	var failure *composition.Failure
	if errors.As(err, &failure) {
		return failure
	}
	if errors.Is(err, context.Canceled) {
		return &composition.Failure{Code: "cancelled", Message: "acompanhamento cancelado"}
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return &composition.Failure{Code: "timeout", Message: "tempo limite da rodada excedido"}
	}
	return &composition.Failure{Code: "local_failure", Message: "não foi possível iniciar rodada; verifique o diretório de estado"}
}

func continueWatching(event watchEvent) bool {
	if event.ExitCode == 0 || event.ExitCode == 1 {
		return true
	}
	if event.Failure == nil {
		return false
	}
	switch event.Failure.Code {
	case "missing_branch", "missing_definition", "git_failed", "timeout", "snapshot_changed":
		return true
	default:
		// CAS failure, altered metadata and unknown push outcomes need explicit
		// inspection. No scheduler retry may bypass this intervention.
		return false
	}
}
