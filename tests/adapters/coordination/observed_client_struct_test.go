package coordination_test

import (
	"bytes"

	"github.com/Framoryx/framoryx-worker-extract/internal/adapters/coordination"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
)

type observedClient struct {
	client  *coordination.Client
	stub    *stubServer
	spans   *tracetest.SpanRecorder
	metrics *sdkmetric.ManualReader
	logs    *bytes.Buffer
}
