package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/signal"
	"runtime"
	"syscall"
	"time"

	"github.com/natanaelnascimento/git-compose/internal/server"
)

func main() {
	flags := flag.NewFlagSet("git-compose-server", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	path := flags.String("config", "", "configuração YAML do servidor")
	backup := flags.String("backup", "", "backup offline para diretório novo")
	restore := flags.String("restore", "", "restaura backup offline em destinos vazios")
	verify := flags.String("verify-backup", "", "verifica backup sem banco ou remoto")
	health := flags.String("healthcheck", "", "consulta somente /readyz na URL local informada")
	if err := flags.Parse(os.Args[1:]); err != nil {
		if err == flag.ErrHelp {
			fmt.Fprintln(os.Stdout, "Uso: git-compose-server --config server.local.yaml [--backup DIRETORIO | --restore DIRETORIO]\n     git-compose-server --verify-backup DIRETORIO")
			return
		}
		fmt.Fprintln(os.Stderr, "Opções inválidas; use --help.")
		os.Exit(2)
	}
	operations := 0
	for _, value := range []string{*health, *backup, *restore, *verify} {
		if value != "" {
			operations++
		}
	}
	if operations > 1 || flags.NArg() != 0 {
		fmt.Fprintln(os.Stderr, "Selecione somente uma operação; use --help.")
		os.Exit(2)
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	if *verify != "" {
		if _, err := server.VerifyBackup(ctx, *verify); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		fmt.Fprintln(os.Stdout, "Backup verificado; remoto não alterado.")
		return
	}
	if *health != "" {
		client := &http.Client{Timeout: 2 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
		response, err := client.Get(*health)
		if err != nil {
			os.Exit(1)
		}
		response.Body.Close()
		if response.StatusCode != 200 {
			os.Exit(1)
		}
		return
	}
	if *path == "" || flags.NArg() != 0 || (runtime.GOOS != "linux" && runtime.GOOS != "darwin") {
		fmt.Fprintln(os.Stderr, "Use git-compose-server --config server.local.yaml em Linux/macOS.")
		os.Exit(2)
	}
	s, err := server.LoadSettings(*path)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	if *backup != "" {
		_, err = server.Backup(ctx, s, *backup)
	} else if *restore != "" {
		err = server.Restore(ctx, s, *restore)
	} else {
		err = server.Run(ctx, s)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if *backup != "" || *restore != "" {
		fmt.Fprintln(os.Stdout, "Operação concluída; após restauração, inspecione Git e reconheça cada composição pela API.")
	}
}
