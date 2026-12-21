package processing

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"time"
)

// ErrInvalidConfig indicates incomplete consumer settings or incompatible budgets.
var ErrInvalidConfig = errors.New("configuração do processamento integrado inválida")

// Load requires explicit operational budgets when the local consumer is enabled.
func Load(getenv func(string) string) (Config, error) {
	var config Config
	if getenv == nil {
		return config, ErrInvalidConfig
	}
	value := getenv("FRAMORYX_CONSUMER_ENABLED")
	if value == "" || value == "false" {
		return config, nil
	}
	if value != "true" || getenv("FRAMORYX_PROFILE") != "local" {
		return config, fmt.Errorf("%w: consumidor exige habilitação explícita no perfil local", ErrInvalidConfig)
	}
	config.Enabled = true
	var invalid error
	duration := func(name string) time.Duration {
		parsed, err := time.ParseDuration(getenv(name))
		if err != nil || parsed <= 0 {
			invalid = errors.Join(invalid, fmt.Errorf("%w: %s deve ser uma duração positiva", ErrInvalidConfig, name))
		}
		return parsed
	}
	integer := func(name string) int64 {
		parsed, err := strconv.ParseInt(getenv(name), 10, 64)
		if err != nil || parsed <= 0 {
			invalid = errors.Join(invalid, fmt.Errorf("%w: %s deve ser um inteiro positivo", ErrInvalidConfig, name))
		}
		return parsed
	}
	config.Broker.URL = getenv("FRAMORYX_BROKER_URL")
	config.Broker.Queue = getenv("FRAMORYX_BROKER_QUEUE")
	config.Broker.QuarantineQueue = getenv("FRAMORYX_BROKER_QUARANTINE_QUEUE")
	config.Broker.ConsumerTag = getenv("FRAMORYX_BROKER_CONSUMER_TAG")
	config.Broker.AllowInsecureLocal = true
	config.Broker.RetryDelay = duration("FRAMORYX_BROKER_RETRY_DELAY")
	config.Broker.DialTimeout = duration("FRAMORYX_BROKER_DIAL_TIMEOUT")
	config.Broker.PublishTimeout = duration("FRAMORYX_BROKER_PUBLISH_TIMEOUT")
	config.BrokerAckLimit = duration("FRAMORYX_BROKER_ACK_TIMEOUT")
	config.Coordination.BaseURL = getenv("FRAMORYX_COORDINATION_BASE_URL")
	config.Coordination.RequestTimeout = duration("FRAMORYX_COORDINATION_REQUEST_TIMEOUT")
	config.Coordination.MaxResponseBytes = integer("FRAMORYX_COORDINATION_MAX_RESPONSE_BYTES")
	config.Identity.ServerCAFile = getenv("FRAMORYX_COORDINATION_CA_FILE")
	config.Identity.ClientCertificateFile = getenv("FRAMORYX_COORDINATION_CERT_FILE")
	config.Identity.ClientKeyFile = getenv("FRAMORYX_COORDINATION_KEY_FILE")
	config.Processor.Executable = getenv("FRAMORYX_FFMPEG_EXECUTABLE")
	config.Processor.ProbeExecutable = getenv("FRAMORYX_FFPROBE_EXECUTABLE")
	config.Processor.Workspace = getenv("FRAMORYX_PROCESSING_WORKSPACE")
	config.Processor.MaxInputBytes = integer("FRAMORYX_PROCESSING_MAX_INPUT_BYTES")
	config.Processor.MaxFrames = integer("FRAMORYX_PROCESSING_MAX_FRAMES")
	config.Supervision.ProcessingTimeout = duration("FRAMORYX_PROCESSING_TIMEOUT")
	config.Supervision.RenewInterval = duration("FRAMORYX_PROCESSING_RENEW_INTERVAL")
	config.Supervision.LeaseSafetyMargin = duration("FRAMORYX_PROCESSING_LEASE_MARGIN")
	config.Supervision.ReconciliationTimeout = duration("FRAMORYX_RECONCILIATION_TIMEOUT")
	config.Supervision.RetryInterval = duration("FRAMORYX_RECONCILIATION_RETRY_INTERVAL")
	if invalid != nil {
		return Config{}, invalid
	}
	if err := config.validateAckBudget(); err != nil {
		return Config{}, err
	}
	return config, nil
}

func (c Config) validateAckBudget() error {
	var total time.Duration
	for _, part := range []time.Duration{c.Coordination.RequestTimeout, c.Supervision.ProcessingTimeout,
		c.Supervision.ReconciliationTimeout, c.Broker.RetryDelay, c.Broker.PublishTimeout, c.Supervision.LeaseSafetyMargin} {
		if part > time.Duration(math.MaxInt64)-total {
			return fmt.Errorf("%w: orçamento de execução excede a representação de duração", ErrInvalidConfig)
		}
		total += part
	}
	if total >= c.BrokerAckLimit {
		return fmt.Errorf("%w: orçamento de processamento e confirmação deve ser menor que o timeout de ACK configurado no broker", ErrInvalidConfig)
	}
	return nil
}
