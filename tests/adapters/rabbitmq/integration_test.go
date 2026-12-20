package rabbitmq_test

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"testing"
	"time"

	"github.com/Framoryx/framoryx-worker-extract/internal/adapters/dispatch"
	broker "github.com/Framoryx/framoryx-worker-extract/internal/adapters/rabbitmq"
	amqp "github.com/rabbitmq/amqp091-go"
)

func TestBrokerSettlement(t *testing.T) {
	url := os.Getenv("FRAMORYX_RABBITMQ_TEST_URL")
	if url == "" {
		if os.Getenv("FRAMORYX_RABBITMQ_REQUIRED") == "1" {
			t.Fatal("URL do broker de teste obrigatória")
		}
		t.Skip("broker de teste não configurado")
	}
	connection, err := amqp.Dial(url)
	if err != nil {
		t.Fatal("conectar broker de teste")
	}
	defer connection.Close()
	channel, err := connection.Channel()
	if err != nil {
		t.Fatal(err)
	}
	defer channel.Close()
	for _, disposition := range []broker.Disposition{broker.Accepted, broker.Retry, broker.Quarantine} {
		t.Run(fmt.Sprint(disposition), func(t *testing.T) {
			prefix := fmt.Sprintf("framoryx-test-%d-%d", time.Now().UnixNano(), disposition)
			work, quarantine := prefix+"-work", prefix+"-quarantine"
			for _, queue := range []string{work, quarantine} {
				if _, err := channel.QueueDeclare(queue, true, false, false, false, nil); err != nil {
					t.Fatal(err)
				}
				defer deleteQueue(connection, queue)
			}
			body := []byte(`{"schemaVersion":1,"jobId":"job"}`)
			if err := channel.Publish("", work, false, false, amqp.Publishing{MessageId: "message", Type: "notice", ContentType: "application/json", ContentEncoding: "UTF-8", DeliveryMode: 2, Body: body, Headers: amqp.Table{"x-correlation-id": "journey"}}); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			called := make(chan struct{})
			c := config()
			c.URL = url
			c.AllowInsecureLocal = true
			c.Queue = work
			c.QuarantineQueue = quarantine
			c.ConsumerTag = prefix
			events := make(chan string, 8)
			contexts := make(chan context.Context, 8)
			consumer, err := broker.New(c, func(ctx context.Context, d dispatch.Delivery, headers map[string]any) (context.Context, broker.Disposition, error) {
				if string(d.Body) != string(body) || d.MessageID != "message" || d.DeliveryMode != 2 || headers["x-correlation-id"] != "journey" {
					t.Error("propriedades divergentes")
				}
				close(called)
				if disposition == broker.Retry {
					return nil, disposition, nil
				}
				loggingCtx, cancelLog := context.WithCancel(context.WithValue(ctx, loggingKey(0), "same-journey"))
				cancelLog()
				return loggingCtx, disposition, nil
			}, slog.New(&settlementHandler{events: events, contexts: contexts}))
			if err != nil {
				t.Fatal(err)
			}
			done := make(chan error, 1)
			go func() { done <- consumer.Run(ctx) }()
			select {
			case <-called:
			case <-ctx.Done():
				t.Fatal("handler não chamado")
			}
			if disposition == broker.Retry {
				select {
				case err := <-done:
					if !errors.Is(err, broker.ErrBroker) {
						t.Fatal(err)
					}
				case <-ctx.Done():
					t.Fatal("retry não encerrou")
				}
			} else {
				expected := "worker.delivery.acknowledged"
				if disposition == broker.Quarantine {
					expected = "worker.delivery.quarantined"
				}
				settled := false
				for !settled {
					select {
					case event := <-events:
						settled = event == expected
					case <-ctx.Done():
						t.Fatal("settlement não observado")
					}
				}

				cancel()
				<-done
			}
			select {
			case logged := <-contexts:
				if disposition != broker.Retry && (logged.Value(loggingKey(0)) != "same-journey" || logged.Err() != context.Canceled) {
					t.Fatal("contexto de log retornado não preservado")
				}
				if disposition == broker.Retry && logged.Value(loggingKey(0)) != nil {
					t.Fatal("fallback contexto inesperado")
				}
			case <-time.After(time.Second):
				t.Fatal("contexto de settlement não observado")
			}
			queue := work
			if disposition == broker.Quarantine {
				queue = quarantine
			}
			d, ok, err := channel.Get(queue, true)
			if err != nil {
				t.Fatal(err)
			}
			if disposition == broker.Accepted {
				if ok {
					t.Fatal("ACK não removeu entrega")
				}
			} else if !ok || string(d.Body) != string(body) || d.MessageId != "message" {
				t.Fatal("entrega não preservada")
			}
		})
	}
}

func TestQuarantineReturnPreservesOriginal(t *testing.T) {
	url := os.Getenv("FRAMORYX_RABBITMQ_TEST_URL")
	if url == "" {
		t.Skip("broker de teste não configurado")
	}
	conn, err := amqp.Dial(url)
	if err != nil {
		t.Fatal("conectar broker de teste")
	}
	defer conn.Close()
	ch, err := conn.Channel()
	if err != nil {
		t.Fatal(err)
	}
	defer ch.Close()
	prefix := fmt.Sprintf("framoryx-return-%d", time.Now().UnixNano())
	c := config()
	c.URL = url
	c.AllowInsecureLocal = true
	c.Queue = prefix + "-work"
	c.QuarantineQueue = prefix + "-quarantine"
	c.ConsumerTag = prefix
	for _, queue := range []string{c.Queue, c.QuarantineQueue} {
		if _, err := ch.QueueDeclare(queue, true, false, false, false, nil); err != nil {
			t.Fatal(err)
		}
		defer deleteQueue(conn, queue)
	}
	if err := ch.Publish("", c.Queue, false, false, amqp.Publishing{Body: []byte("preservar")}); err != nil {
		t.Fatal(err)
	}
	consumer, err := broker.New(c, func(context.Context, dispatch.Delivery, map[string]any) (context.Context, broker.Disposition, error) {
		if _, err := ch.QueueDelete(c.QuarantineQueue, false, false, false); err != nil {
			t.Error(err)
		}
		return nil, broker.Quarantine, nil
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := consumer.Run(ctx); !errors.Is(err, broker.ErrBroker) {
		t.Fatalf("return não rejeitado: %v", err)
	}
	d, ok, err := ch.Get(c.Queue, true)
	if err != nil || !ok || string(d.Body) != "preservar" {
		t.Fatal("original foi perdido")
	}
}

func deleteQueue(connection *amqp.Connection, name string) {
	channel, err := connection.Channel()
	if err != nil {
		return
	}
	defer channel.Close()
	channel.QueueDelete(name, false, false, false)
}
