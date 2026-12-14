package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/Framoryx/framoryx-worker-extract/internal/platform/localfiles"
	"github.com/Framoryx/framoryx-worker-extract/internal/platform/logging"
	"github.com/Framoryx/framoryx-worker-extract/internal/platform/storageprofile"
	"github.com/Framoryx/framoryx-worker-extract/internal/platform/telemetry"
	"github.com/go-logr/logr"
	"go.opentelemetry.io/otel"
)

func main() {
	if len(os.Args) > 1 {
		os.Exit(runCommand(os.Args[1:]))
	}
	slog.SetDefault(logging.NewJSON(os.Stdout, telemetry.ServiceName, nil))
	otel.SetLogger(logr.FromSlogHandler(slog.Default().Handler()))
	otel.SetErrorHandler(otel.ErrorHandlerFunc(func(err error) {
		if err != nil {
			slog.Error("Falha na telemetria", logging.Event("telemetry.failed"), logging.Outcome(logging.OutcomeFailure), logging.Error(err))
		}
	}))
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx); err != nil {
		os.Exit(1)
	}
}

func run(ctx context.Context) error {
	storage, err := storageprofile.Load(os.Getenv)
	if err != nil {
		slog.ErrorContext(ctx, "Falha ao configurar armazenamento do worker",
			logging.Event("worker.failed"), logging.Outcome(logging.OutcomeFailure), logging.Error(err))
		return err
	}
	defer func() {
		if closeErr := storage.Close(); closeErr != nil {
			slog.ErrorContext(ctx, "Falha ao fechar armazenamento local",
				logging.Event("storage.close.failed"), logging.Outcome(logging.OutcomeFailure), logging.Error(closeErr))
		}
	}()
	tel, err := telemetry.New(ctx)
	if err != nil {
		slog.Error("Falha ao inicializar o worker",
			logging.Event("worker.failed"),
			logging.Outcome(logging.OutcomeFailure),
			logging.Error(err),
		)
		return err
	}
	slog.InfoContext(ctx, "Worker iniciado; rastreabilidade inicializada e consumidor de mensagens ainda não configurado",
		logging.Event("worker.started"),
		slog.String("profile", storage.Profile),
		logging.Outcome(logging.OutcomeSuccess),
	)
	<-ctx.Done()
	slog.Info("Encerramento do worker solicitado", logging.Event("worker.stopping"))
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := tel.Shutdown(shutdownCtx); err != nil {
		slog.Error("Worker finalizado com falha",
			logging.Event("worker.stopped"),
			logging.Outcome(logging.OutcomeFailure),
			logging.Error(err),
		)
		return err
	}
	slog.Info("Worker finalizado", logging.Event("worker.stopped"), logging.Outcome(logging.OutcomeSuccess))
	return nil
}

func runCommand(args []string) int {
	logger := logging.NewJSON(os.Stderr, telemetry.ServiceName, nil)
	if len(args) == 0 || args[0] != "local-storage" {
		logger.Error("Comando do worker desconhecido", logging.Event("storage.command.failed"))
		return 1
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := localfiles.Run(ctx, args[1:], os.Getenv, os.Stdin, os.Stdout); err != nil {
		logger.ErrorContext(ctx, "Falha no comando de arquivos locais",
			logging.Event("storage.command.failed"), logging.Outcome(logging.OutcomeFailure), logging.Error(err))
		return 1
	}
	return 0
}
