package coordination

import (
	"log/slog"
	"net/http"
	"time"

	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/trace"
)

// Config holds explicit client settings without product defaults.
// HTTPClient must supply any authentication; RequestTimeout and MaxResponseBytes must be positive.
// A nil Logger uses slog.Default, and nil Tracer or Meter disable the respective telemetry.
type Config struct {
	BaseURL          string
	HTTPClient       *http.Client
	RequestTimeout   time.Duration
	MaxResponseBytes int64
	Logger           *slog.Logger
	Tracer           trace.Tracer
	Meter            metric.Meter
}
