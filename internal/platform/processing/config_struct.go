package processing

import (
	"time"

	"github.com/Framoryx/framoryx-worker-extract/internal/adapters/coordination"
	"github.com/Framoryx/framoryx-worker-extract/internal/adapters/ffmpeg"
	"github.com/Framoryx/framoryx-worker-extract/internal/adapters/rabbitmq"
	managed "github.com/Framoryx/framoryx-worker-extract/internal/application/processing"
	"github.com/Framoryx/framoryx-worker-extract/internal/platform/mtls"
)

// Config contains the explicitly enabled local consumer configuration.
type Config struct {
	Enabled        bool
	Broker         rabbitmq.Config
	Coordination   coordination.Config
	Identity       mtls.Config
	Processor      ffmpeg.Config
	Supervision    managed.Config
	BrokerAckLimit time.Duration
}
