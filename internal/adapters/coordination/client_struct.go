package coordination

import (
	"log/slog"
	"net/http"
	"time"

	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/trace"
)

// Client calls the coordination service over HTTP and implements the application Coordinator port.
type Client struct {
	httpClient       *http.Client
	endpoints        map[string]string
	timeout          time.Duration
	maxResponseBytes int64
	logger           *slog.Logger
	tracer           trace.Tracer
	requests         metric.Int64Counter
	duration         metric.Float64Histogram
}
