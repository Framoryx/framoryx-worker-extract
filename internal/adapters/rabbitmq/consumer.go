package rabbitmq

import (
	"context"
	"errors"
	"log/slog"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/Framoryx/framoryx-worker-extract/internal/adapters/dispatch"
	"github.com/Framoryx/framoryx-worker-extract/internal/platform/logging"
	amqp "github.com/rabbitmq/amqp091-go"
)

// ErrInvalidConfig indicates incomplete or unsafe broker settings.
var ErrInvalidConfig = errors.New("configuração do consumidor inválida")

// ErrBroker indicates an unavailable broker or unsettled delivery.
var ErrBroker = errors.New("sessão do consumidor interrompida; entrega não confirmada")

// New validates settings without connecting to the broker.
func New(config Config, handler Handler, logger *slog.Logger) (*Consumer, error) {
	uri, err := amqp.ParseURI(config.URL)
	if err != nil || uri.Host == "" || !validHeartbeat(config.URL) || (uri.Scheme != "amqps" && !(uri.Scheme == "amqp" && config.AllowInsecureLocal)) || strings.ContainsAny(config.URL, "\r\n") {
		return nil, ErrInvalidConfig
	}
	for _, value := range []string{config.Queue, config.QuarantineQueue, config.ConsumerTag} {
		if strings.TrimSpace(value) == "" || len(value) > 255 || strings.ContainsAny(value, "\x00\r\n") {
			return nil, ErrInvalidConfig
		}
	}
	if config.Queue == config.QuarantineQueue || handler == nil || config.RetryDelay <= 0 || config.DialTimeout <= 0 || config.PublishTimeout <= 0 {
		return nil, ErrInvalidConfig
	}
	return &Consumer{config: config, handler: handler, logger: logger}, nil
}

// Run opens one session and never reconnects or requeues in a tight loop.
func (c *Consumer) Run(ctx context.Context) error {
	if ctx == nil {
		return ErrInvalidConfig
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	connection, err := amqp.DialConfig(c.config.URL, amqp.Config{Dial: amqp.DefaultDial(c.config.DialTimeout)})
	if err != nil {
		return ErrBroker
	}
	session, cancel := context.WithCancel(ctx)
	defer cancel()
	defer func() { connection.CloseDeadline(time.Now().Add(c.config.DialTimeout)) }()
	stopped := make(chan struct{})
	closed := connection.NotifyClose(make(chan *amqp.Error, 1))
	go func() {
		defer close(stopped)
		select {
		case <-session.Done():
		case <-closed:
			cancel()
		}
		connection.CloseDeadline(time.Now().Add(c.config.DialTimeout))
	}()
	defer func() { cancel(); <-stopped }()
	channel, err := connection.Channel()
	if err != nil {
		return ErrBroker
	}
	channelClosed := channel.NotifyClose(make(chan *amqp.Error, 1))
	channelWatcherDone := make(chan struct{})
	go func() {
		defer close(channelWatcherDone)
		select {
		case <-session.Done():
		case <-channelClosed:
			cancel()
		}
	}()
	defer func() { cancel(); <-channelWatcherDone }()
	return c.consume(session, connection, channel, ctx)
}

func (c *Consumer) consume(session context.Context, connection *amqp.Connection, channel *amqp.Channel, parent context.Context) error {
	for _, queue := range []string{c.config.Queue, c.config.QuarantineQueue} {
		if _, err := channel.QueueDeclarePassive(queue, true, false, false, false, nil); err != nil {
			return ErrBroker
		}
	}
	if err := channel.Qos(1, 0, false); err != nil {
		return ErrBroker
	}
	publisher, err := connection.Channel()
	if err != nil {
		return ErrBroker
	}
	if err := publisher.Confirm(false); err != nil {
		return ErrBroker
	}
	confirms := publisher.NotifyPublish(make(chan amqp.Confirmation, 1))
	returns := publisher.NotifyReturn(make(chan amqp.Return, 1))
	deliveries, err := channel.ConsumeWithContext(session, c.config.Queue, c.config.ConsumerTag, false, false, false, false, nil)
	if err != nil {
		return ErrBroker
	}
	c.log(session, "Consumidor conectado", "worker.consumer.started")
	for {
		select {
		case <-session.Done():
			if parent.Err() != nil {
				return parent.Err()
			}
			return ErrBroker
		case delivery, ok := <-deliveries:
			if !ok {
				return ErrBroker
			}
			logContext, disposition, handlerErr := c.handler(session, dispatch.Delivery{MessageID: delivery.MessageId, Type: delivery.Type, ContentType: delivery.ContentType, ContentEncoding: delivery.ContentEncoding, DeliveryMode: delivery.DeliveryMode, Body: delivery.Body}, map[string]any(delivery.Headers))
			if logContext == nil {
				logContext = session
			}
			if session.Err() != nil {
				return session.Err()
			}
			if handlerErr != nil && disposition == Accepted {
				disposition = Retry
			}
			switch disposition {
			case Accepted:
				if err := delivery.Ack(false); err != nil {
					return ErrBroker
				}
				c.log(logContext, "Desfecho durável confirmado no broker", "worker.delivery.acknowledged")
			case Quarantine:
				if err := c.park(session, connection, publisher, confirms, returns, delivery); err != nil {
					return err
				}
				if session.Err() != nil {
					return session.Err()
				}
				if err := delivery.Ack(false); err != nil {
					return ErrBroker
				}
				c.log(logContext, "Entrega preservada na quarentena", "worker.delivery.quarantined")
			default:
				c.log(logContext, "Entrega não confirmada; aguardando antes de encerrar sessão", "worker.delivery.deferred")
				timer := time.NewTimer(c.config.RetryDelay)
				select {
				case <-session.Done():
					timer.Stop()
					return session.Err()
				case <-timer.C:
					return ErrBroker
				}
			}
		}
	}
}

func (c *Consumer) log(ctx context.Context, message, event string) {
	if c.logger != nil {
		c.logger.InfoContext(ctx, message, logging.Event(event))
	}
}

func validHeartbeat(raw string) bool {
	parsed, err := url.Parse(raw)
	if err != nil {
		return false
	}
	query, err := url.ParseQuery(parsed.RawQuery)
	if err != nil {
		return false
	}
	values, present := query["heartbeat"]
	if !present {
		return true
	}
	if len(values) != 1 || values[0] == "" {
		return false
	}
	for _, digit := range values[0] {
		if digit < '0' || digit > '9' {
			return false
		}
	}
	heartbeat, err := strconv.ParseUint(values[0], 10, 16)
	return err == nil && heartbeat > 0
}
