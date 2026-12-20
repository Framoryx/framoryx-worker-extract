package rabbitmq_test

import (
	"context"
	"github.com/Framoryx/framoryx-worker-extract/internal/adapters/dispatch"
	broker "github.com/Framoryx/framoryx-worker-extract/internal/adapters/rabbitmq"
	"testing"
	"time"
)

func config() broker.Config {
	return broker.Config{URL: "amqps://localhost/", Queue: "work", QuarantineQueue: "quarantine", ConsumerTag: "worker", RetryDelay: time.Millisecond, DialTimeout: time.Second, PublishTimeout: time.Second}
}
func handler(context.Context, dispatch.Delivery, map[string]any) (context.Context, broker.Disposition, error) {
	return nil, broker.Accepted, nil
}

func TestConfiguration(t *testing.T) {
	cases := map[string]func(*broker.Config){
		"url":        func(c *broker.Config) { c.URL = "no-url" },
		"plaintext":  func(c *broker.Config) { c.URL = "amqp://localhost" },
		"queue":      func(c *broker.Config) { c.Queue = "" },
		"quarantine": func(c *broker.Config) { c.QuarantineQueue = c.Queue },
		"tag":        func(c *broker.Config) { c.ConsumerTag = "\n" },
		"retry":      func(c *broker.Config) { c.RetryDelay = 0 },
		"dial":       func(c *broker.Config) { c.DialTimeout = 0 },
		"publish":    func(c *broker.Config) { c.PublishTimeout = 0 },
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			c := config()
			mutate(&c)
			if _, err := broker.New(c, handler, nil); err != broker.ErrInvalidConfig {
				t.Fatalf("erro: %v", err)
			}
		})
	}
	for _, local := range []bool{false, true} {
		c := config()
		if local {
			c.URL = "amqp://localhost/"
			c.AllowInsecureLocal = true
		}
		consumer, err := broker.New(c, handler, nil)
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		if err := consumer.Run(ctx); err != context.Canceled {
			t.Fatalf("cancelamento: %v", err)
		}
	}
	if _, err := broker.New(config(), nil, nil); err != broker.ErrInvalidConfig {
		t.Fatal(err)
	}
}

func TestHeartbeat(t *testing.T) {
	for _, value := range []string{"0", "-1", "", "x", "1.5", "65536", "1&heartbeat=2", "%2B1", "1;extra=2"} {
		t.Run(value, func(t *testing.T) {
			c := config()
			c.URL += "?heartbeat=" + value
			if _, err := broker.New(c, handler, nil); err != broker.ErrInvalidConfig {
				t.Fatalf("heartbeat inválido aceito: %v", err)
			}
		})
	}
	for _, value := range []string{"1", "10", "65535"} {
		t.Run(value, func(t *testing.T) {
			c := config()
			c.URL += "?heartbeat=" + value
			if _, err := broker.New(c, handler, nil); err != nil {
				t.Fatal(err)
			}
		})
	}
}
