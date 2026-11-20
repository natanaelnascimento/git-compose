package server

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

func Run(ctx context.Context, s Settings) error {
	if _, err := os.Lstat(filepath.Join(s.Installation.StateDirectory, ".restore-incomplete")); !os.IsNotExist(err) {
		return fmt.Errorf("restauração incompleta; inspecione SQL e estado antes de iniciar")
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	startup, stop := context.WithTimeout(ctx, 30*time.Second)
	store, err := OpenStore(startup, s.DatabaseURL)
	stop()
	if err != nil {
		return err
	}
	defer store.Close()
	store.capacity, store.stateDirectory = s.Capacity, s.Installation.StateDirectory
	engine := Engine{Settings: s}
	for _, scope := range s.Scopes {
		if _, err = engine.Inspect(ctx, scope); err != nil {
			return fmt.Errorf("não foi possível validar acesso Git e escopos no startup")
		}
	}
	listener, err := net.Listen("tcp", s.Listen)
	if err != nil {
		return fmt.Errorf("não foi possível abrir listener HTTP")
	}
	defer listener.Close()
	httpServer := &http.Server{
		Handler:           Handler(ctx, s, store, engine),
		BaseContext:       func(net.Listener) context.Context { return ctx },
		ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second,
		WriteTimeout: s.Timeout() + 5*time.Second, IdleTimeout: 30 * time.Second,
		MaxHeaderBytes: 16 << 10,
	}
	errorsCh := make(chan error, 5)
	maintenanceDone := make(chan struct{})
	go func() { defer close(maintenanceDone); errorsCh <- Maintain(ctx, s, store) }()
	workerDone := make(chan struct{})
	go func() { defer close(workerDone); err := Work(ctx, store, engine); errorsCh <- err }()
	go func() { errorsCh <- httpServer.Serve(listener) }()
	pollingDone := make(chan struct{})
	go func() { defer close(pollingDone); errorsCh <- Poll(ctx, s, store) }()
	monitorDone := make(chan struct{})
	go func() {
		defer close(monitorDone)
		ticker := time.NewTicker(time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				check, stop := context.WithTimeout(ctx, time.Second)
				err := store.CheckLock(check)
				stop()
				if err != nil {
					errorsCh <- fmt.Errorf("conexão de coordenação PostgreSQL perdida")
					return
				}
			}
		}
	}()
	select {
	case <-ctx.Done():
	case err = <-errorsCh:
	}
	cancel() // cancels HTTP Git operations, running Git processes, and claims
	shutdown, stop := context.WithTimeout(context.Background(), 10*time.Second)
	if shutdownErr := httpServer.Shutdown(shutdown); shutdownErr != nil {
		_ = httpServer.Close()
	}
	stop()
	<-workerDone
	<-pollingDone
	<-monitorDone
	<-maintenanceDone
	if err != nil && !errors.Is(err, http.ErrServerClosed) {
		return fmt.Errorf("servidor interrompido; inspecione operações pendentes")
	}
	return nil
}
