package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/Framoryx/framoryx-worker-extract/internal/platform/logging"
	"github.com/Framoryx/framoryx-worker-extract/internal/platform/telemetry"
	"github.com/go-logr/logr"
	"go.opentelemetry.io/otel"
)

func main() {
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
