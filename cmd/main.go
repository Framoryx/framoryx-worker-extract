package main

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/Framoryx/framoryx-worker-extract/internal/platform/localextraction"
	"github.com/Framoryx/framoryx-worker-extract/internal/platform/localfiles"
	"github.com/Framoryx/framoryx-worker-extract/internal/platform/logging"
	"github.com/Framoryx/framoryx-worker-extract/internal/platform/processing"
	"github.com/Framoryx/framoryx-worker-extract/internal/platform/storageprofile"
	"github.com/Framoryx/framoryx-worker-extract/internal/platform/telemetry"
	"github.com/Framoryx/framoryx-worker-extract/internal/platform/tracecontext"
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
	slog.InfoContext(ctx, "Worker iniciado; rastreabilidade inicializada",
		logging.Event("worker.started"),
		slog.String("profile", storage.Profile),
		logging.Outcome(logging.OutcomeSuccess),
	)
	runErr := processing.Run(ctx, storage, tel, os.Getenv)
	slog.Info("Encerramento do worker solicitado", logging.Event("worker.stopping"))
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := errors.Join(runErr, tel.Shutdown(shutdownCtx)); err != nil {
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
	slog.SetDefault(logger)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	ctx = tracecontext.NewAttempt(ctx)
	started := time.Now()
	event := "worker.command"
	if len(args) > 0 && args[0] == "local-storage" {
		event = "storage.command"
	}
	logger.DebugContext(ctx, "Comando local iniciado", logging.Event(event+".started"))
	if err := dispatchCommand(ctx, args); err != nil {
		logger.ErrorContext(ctx, "Falha no comando local", logging.Event(event+".failed"), logging.Outcome(logging.OutcomeFailure), logging.Duration(time.Since(started)), logging.Error(err))
		return 1
	}
	logger.InfoContext(ctx, "Comando local concluído", logging.Event(event+".succeeded"), logging.Outcome(logging.OutcomeSuccess), logging.Duration(time.Since(started)))
	return 0
}

func dispatchCommand(ctx context.Context, args []string) error {
	if len(args) == 0 {
		return errors.New("comando do worker ausente")
	}
	switch args[0] {
	case "local-storage":
		return localfiles.Run(ctx, args[1:], os.Getenv, os.Stdin, os.Stdout)
	case "local-extract":
		return localextraction.Run(ctx, args[1:], os.Getenv, os.Stdout)
	default:
		return errors.New("comando do worker desconhecido")
	}
}
