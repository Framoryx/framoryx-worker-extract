package processing

import (
	"context"
	"log/slog"

	"github.com/Framoryx/framoryx-worker-extract/internal/adapters/coordination"
	"github.com/Framoryx/framoryx-worker-extract/internal/adapters/ffmpeg"
	"github.com/Framoryx/framoryx-worker-extract/internal/adapters/rabbitmq"
	managed "github.com/Framoryx/framoryx-worker-extract/internal/application/processing"
	"github.com/Framoryx/framoryx-worker-extract/internal/platform/mtls"
	"github.com/Framoryx/framoryx-worker-extract/internal/platform/storageprofile"
	"github.com/Framoryx/framoryx-worker-extract/internal/platform/telemetry"
	"go.opentelemetry.io/otel"
)

// Run keeps the consumer disabled unless explicitly configured for local storage.
func Run(ctx context.Context, storage *storageprofile.Runtime, tel *telemetry.Telemetry, getenv func(string) string) error {
	config, err := Load(getenv)
	if err != nil {
		return err
	}
	if !config.Enabled {
		<-ctx.Done()
		return nil
	}
	if storage == nil || storage.Profile != "local" || storage.Sources == nil || storage.Archives == nil || tel == nil {
		return ErrInvalidConfig
	}
	client, err := mtls.NewClient(config.Identity)
	if err != nil {
		return err
	}
	defer client.CloseIdleConnections()
	config.Coordination.HTTPClient = client
	config.Coordination.Logger = slog.Default()
	config.Coordination.Tracer = tel.Tracer()
	config.Coordination.Meter = otel.Meter(telemetry.ServiceName)
	remote, err := coordination.New(config.Coordination)
	if err != nil {
		return err
	}
	supervisor, err := coordination.NewSupervisor(remote)
	if err != nil {
		return err
	}
	processor, err := ffmpeg.New(config.Processor)
	if err != nil {
		return err
	}
	handler, err := managed.New(config.Supervision, supervisor, storage.Sources, processor, storage.Archives)
	if err != nil {
		return err
	}
	deliveryHandler, err := NewDeliveryHandler(handler, tel)
	if err != nil {
		return err
	}
	consumer, err := rabbitmq.New(config.Broker, deliveryHandler, slog.Default())
	if err != nil {
		return err
	}
	err = consumer.Run(ctx)
	if ctx.Err() != nil {
		return nil
	}
	return err
}
