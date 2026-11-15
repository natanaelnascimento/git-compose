package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"syscall"
	"time"

	"github.com/natanaelnascimento/git-compose/internal/composition"
	"github.com/natanaelnascimento/git-compose/internal/config"
	"github.com/natanaelnascimento/git-compose/internal/gitcli"
	"github.com/natanaelnascimento/git-compose/internal/report"
	"github.com/natanaelnascimento/git-compose/internal/workspace"
)

const usage = `Git Compose — composição e colaboração de branches

Uso:
  git-compose compose --config installation.local.yaml --definition composition.yaml [opções]
  git-compose share --config instalação.yaml --definition composição.yaml --target branch --expected absent|SHA
  git-compose inspect --config instalação.yaml --repository alias
  git-compose prepare --config instalação.yaml --repository alias --composition id
  git-compose reconcile --config instalação.yaml --repository alias --composition id
  git-compose watch --config instalação.yaml --repository alias --composition id [opções]
  git-compose promote --config instalação.yaml --repository alias --revision id --expected SHA
  git-compose resume --config instalação.yaml --repository alias --revision id --resolution-repository caminho --resolution-commit SHA

Opções de compose:
  --format text|json              Saída no terminal (padrão: text)
  --report caminho               Cópia JSON adicional; não sobrescreve arquivos
  --keep-workspace always|on-failure|never
                                 Retenção do repositório local (padrão: always)
  --timeout duração              Limite total, ex.: 5m ou 30s (padrão: 5m)

compose, prepare, reconcile e resume gravam report.json no diretório exclusivo da execução.
watch grava report.json por rodada iniciada após a leitura do controle remoto.
reconcile executa uma rodada e reutiliza snapshots existentes.
share --mode manual|automatic configura promoção (padrão: manual).
share --missing-source block|remove-integrated configura remoção (padrão: block).
reconcile/watch promovem apenas no modo automatic; prepare/resume só preservam.
watch acompanha uma composição até cancelamento; --timeout limita cada rodada.
  --interval duração             Espera entre rodadas (padrão: 30s; mínimo: 1s)
  --max-backoff duração          Teto de espera em falhas (padrão: 5m; >= intervalo)
  --jitter fração               Redução aleatória da espera (padrão: 0.2; >= 0 e < 1)
watch --format json emite um objeto por linha; consulte o modo com inspect.
compose é apenas local. share/prepare/reconcile/watch/resume/promote podem escrever no remoto selecionado.
Comandos compartilhados aceitam --format text|json e --timeout (padrão: 5m).
Saídas: 0 sucesso; 1 conflito; 2 entrada inválida; 3 falha operacional; 130 cancelado.
Comandos compartilhados: 4 exige intervenção (concorrência, destino, revisão ou entrada ausente).
`

func execute(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || (len(args) == 1 && (args[0] == "--help" || args[0] == "-h" || args[0] == "help")) {
		if _, err := io.WriteString(stdout, usage); err != nil {
			return 3
		}
		if len(args) == 0 {
			return 2
		}
		return 0
	}
	switch args[0] {
	case "watch":
		return executeWatch(ctx, args, stdout, stderr)
	case "share", "inspect", "prepare", "reconcile", "promote", "resume":
		return executeShared(ctx, args, stdout, stderr)
	}
	if args[0] != "compose" {
		fmt.Fprintln(stderr, "Comando inválido; use git-compose --help.")
		return 2
	}
	flags := flag.NewFlagSet("compose", flag.ContinueOnError)
	// flag's default error echoes unknown values, which may be secrets.
	flags.SetOutput(io.Discard)
	installationPath := flags.String("config", "", "")
	definitionPath := flags.String("definition", "", "")
	format := flags.String("format", "text", "")
	copyPath := flags.String("report", "", "")
	keep := flags.String("keep-workspace", "always", "")
	timeout := flags.Duration("timeout", 5*time.Minute, "")
	if err := flags.Parse(args[1:]); err != nil {
		if err == flag.ErrHelp {
			io.WriteString(stdout, usage)
			return 0
		}
		fmt.Fprintln(stderr, "Opções inválidas; use git-compose compose --help.")
		return 2
	}
	if flags.NArg() != 0 || *installationPath == "" || *definitionPath == "" ||
		(*format != "text" && *format != "json") ||
		(*keep != "always" && *keep != "on-failure" && *keep != "never") || *timeout <= 0 {
		fmt.Fprintln(stderr, "Informe --config e --definition e opções válidas; consulte --help.")
		return 2
	}
	if runtime.GOOS != "linux" && runtime.GOOS != "darwin" {
		fmt.Fprintln(stderr, "Esta primeira CLI suporta Linux e macOS; cancelamento no Windows ainda não é suportado.")
		return 3
	}
	installation, definition, err := config.Load(*installationPath, *definitionPath)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 2
	}
	if *copyPath != "" {
		if err := workspace.CheckPath(*copyPath); err != nil {
			fmt.Fprintln(stderr, "Destino adicional de relatório inválido.")
			return 2
		}
		if _, err := os.Lstat(*copyPath); !os.IsNotExist(err) {
			fmt.Fprintln(stderr, "Destino adicional de relatório deve ser novo.")
			return 2
		}
		if info, err := os.Stat(filepath.Dir(*copyPath)); err != nil || !info.IsDir() {
			fmt.Fprintln(stderr, "Diretório do relatório adicional deve existir.")
			return 2
		}
	}
	run, err := workspace.Create(installation.StateDirectory)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 3
	}
	ctx, cancel := context.WithTimeout(ctx, *timeout)
	defer cancel()
	r := composition.Run(ctx, gitcli.New(run.Directory), composition.Request{
		RunID: run.ID, Definition: definition, Remote: installation.Remote(definition.Repository), Workspace: run.Repository,
	})
	if *keep == "never" || (*keep == "on-failure" && r.State == "ready") {
		if err := run.RemoveRepository(); err != nil {
			r.State = "failed"
			r.Failure = &composition.Failure{Code: "cleanup", Message: err.Error()}
		}
	}
	if info, err := os.Stat(run.Repository); err == nil {
		r.WorkspaceRetained = info.IsDir()
	}
	r.ReportPath = filepath.Join(run.Directory, "report.json")
	if err := report.Save(r.ReportPath, r); err != nil {
		r.ReportPath, r.State = "", "failed"
		r.Failure = &composition.Failure{Code: "report_write", Message: "não foi possível salvar relatório local"}
	}
	copyFailed := false
	if *copyPath != "" {
		if err := report.Save(*copyPath, r); err != nil {
			fmt.Fprintln(stderr, "Não foi possível salvar cópia adicional do relatório.")
			copyFailed = true
		}
	}
	if *format == "json" {
		err = report.WriteJSON(stdout, r)
	} else {
		err = report.WriteText(stdout, r)
	}
	if err != nil || copyFailed {
		return 3
	}
	switch r.State {
	case "ready":
		return 0
	case "awaiting_resolution":
		return 1
	case "cancelled":
		return 130
	default:
		return 3
	}
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	os.Exit(execute(ctx, os.Args[1:], os.Stdout, os.Stderr))
}
