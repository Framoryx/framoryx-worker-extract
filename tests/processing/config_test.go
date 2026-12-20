package processing_test

import (
	"context"
	"errors"
	platform "github.com/Framoryx/framoryx-worker-extract/internal/platform/processing"
	"strings"
	"testing"
	"time"
)

func environment() map[string]string {
	return map[string]string{
		"FRAMORYX_CONSUMER_ENABLED": "true", "FRAMORYX_PROFILE": "local",
		"FRAMORYX_BROKER_URL": "amqp://user:secret@127.0.0.1:5672/", "FRAMORYX_BROKER_QUEUE": "jobs", "FRAMORYX_BROKER_QUARANTINE_QUEUE": "quarantine", "FRAMORYX_BROKER_CONSUMER_TAG": "worker",
		"FRAMORYX_BROKER_RETRY_DELAY": "1s", "FRAMORYX_BROKER_DIAL_TIMEOUT": "1s", "FRAMORYX_BROKER_PUBLISH_TIMEOUT": "1s", "FRAMORYX_BROKER_ACK_TIMEOUT": "1m",
		"FRAMORYX_COORDINATION_BASE_URL": "https://media.local", "FRAMORYX_COORDINATION_REQUEST_TIMEOUT": "1s", "FRAMORYX_COORDINATION_MAX_RESPONSE_BYTES": "65536",
		"FRAMORYX_COORDINATION_CA_FILE": "/tls/ca.pem", "FRAMORYX_COORDINATION_CERT_FILE": "/tls/client.pem", "FRAMORYX_COORDINATION_KEY_FILE": "/tls/key.pem",
		"FRAMORYX_FFMPEG_EXECUTABLE": "/usr/bin/ffmpeg", "FRAMORYX_FFPROBE_EXECUTABLE": "/usr/bin/ffprobe", "FRAMORYX_PROCESSING_WORKSPACE": "/tmp",
		"FRAMORYX_PROCESSING_MAX_INPUT_BYTES": "1048576", "FRAMORYX_PROCESSING_MAX_FRAMES": "100", "FRAMORYX_PROCESSING_TIMEOUT": "10s", "FRAMORYX_PROCESSING_RENEW_INTERVAL": "1s", "FRAMORYX_PROCESSING_LEASE_MARGIN": "1s", "FRAMORYX_RECONCILIATION_TIMEOUT": "5s", "FRAMORYX_RECONCILIATION_RETRY_INTERVAL": "100ms",
	}
}
func TestDisabledConsumerDoesNotRequireSettings(t *testing.T) {
	for _, value := range []string{"", "false"} {
		t.Run(value, func(t *testing.T) {
			config, err := platform.Load(func(name string) string {
				if name == "FRAMORYX_CONSUMER_ENABLED" {
					return value
				}
				return "inválido"
			})
			if err != nil || config.Enabled {
				t.Fatalf("desabilitado: %+v %v", config, err)
			}
		})
	}
	if _, err := platform.Load(nil); !errors.Is(err, platform.ErrInvalidConfig) {
		t.Fatalf("getenv ausente: %v", err)
	}
}
func TestExplicitLocalConfiguration(t *testing.T) {
	env := environment()
	c, err := platform.Load(func(n string) string { return env[n] })
	if err != nil {
		t.Fatal(err)
	}
	if !c.Enabled || !c.Broker.AllowInsecureLocal || c.Processor.MaxFrames != 100 || c.Supervision.ProcessingTimeout != 10*time.Second || c.BrokerAckLimit != time.Minute || c.Identity.ClientKeyFile != "/tls/key.pem" {
		t.Fatalf("configuração alterada: %+v", c)
	}
}
func TestRejectsInvalidConsumerSettingsWithoutCredentials(t *testing.T) {
	cases := map[string]string{"FRAMORYX_CONSUMER_ENABLED": "TRUE", "FRAMORYX_PROFILE": "default", "FRAMORYX_BROKER_RETRY_DELAY": "0s", "FRAMORYX_BROKER_DIAL_TIMEOUT": "-1s", "FRAMORYX_BROKER_PUBLISH_TIMEOUT": "secret", "FRAMORYX_COORDINATION_REQUEST_TIMEOUT": "", "FRAMORYX_COORDINATION_MAX_RESPONSE_BYTES": "9223372036854775808", "FRAMORYX_PROCESSING_MAX_INPUT_BYTES": "-1", "FRAMORYX_PROCESSING_MAX_FRAMES": "0", "FRAMORYX_PROCESSING_TIMEOUT": "secret", "FRAMORYX_PROCESSING_RENEW_INTERVAL": "0s", "FRAMORYX_PROCESSING_LEASE_MARGIN": "-1s", "FRAMORYX_RECONCILIATION_TIMEOUT": "0s", "FRAMORYX_RECONCILIATION_RETRY_INTERVAL": "0s", "FRAMORYX_BROKER_ACK_TIMEOUT": "19s"}
	for name, value := range cases {
		t.Run(name, func(t *testing.T) {
			env := environment()
			env[name] = value
			_, err := platform.Load(func(n string) string { return env[n] })
			if !errors.Is(err, platform.ErrInvalidConfig) {
				t.Fatalf("valor inválido aceito: %v", err)
			}
			if strings.Contains(err.Error(), "user:secret") || strings.Contains(err.Error(), "secret") {
				t.Fatal("erro revelou valor de configuração")
			}
		})
	}
}
func TestRejectsOverflowAndExactAckBoundary(t *testing.T) {
	for _, value := range []string{"19s", "2562047h47m16.854775807s"} {
		t.Run(value, func(t *testing.T) {
			env := environment()
			if value == "19s" {
				env["FRAMORYX_BROKER_ACK_TIMEOUT"] = value
			} else {
				env["FRAMORYX_PROCESSING_TIMEOUT"] = value
			}
			_, err := platform.Load(func(n string) string { return env[n] })
			if !errors.Is(err, platform.ErrInvalidConfig) {
				t.Fatalf("orçamento inválido aceito: %v", err)
			}
		})
	}
}
func TestDisabledRunEndsOnCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := platform.Run(ctx, nil, nil, func(string) string { return "" }); err != nil {
		t.Fatal(err)
	}
}
func TestEnabledRunRequiresLocalStorageBeforeNetwork(t *testing.T) {
	env := environment()
	if err := platform.Run(context.Background(), nil, nil, func(n string) string { return env[n] }); !errors.Is(err, platform.ErrInvalidConfig) {
		t.Fatalf("dependências ausentes: %v", err)
	}
}
