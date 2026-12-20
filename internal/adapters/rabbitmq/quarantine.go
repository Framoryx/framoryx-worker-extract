package rabbitmq

import (
	"context"
	amqp "github.com/rabbitmq/amqp091-go"
	"time"
)

func (c *Consumer) park(ctx context.Context, connection *amqp.Connection, channel *amqp.Channel, confirms <-chan amqp.Confirmation, returns <-chan amqp.Return, delivery amqp.Delivery) error {
	publishCtx, cancel := context.WithTimeout(ctx, c.config.PublishTimeout)
	defer cancel()
	stop := context.AfterFunc(publishCtx, func() { connection.CloseDeadline(time.Now().Add(c.config.DialTimeout)) })
	defer stop()
	sequence := channel.GetNextPublishSeqNo()
	message := amqp.Publishing{Headers: delivery.Headers, ContentType: delivery.ContentType, ContentEncoding: delivery.ContentEncoding, DeliveryMode: amqp.Persistent, Priority: delivery.Priority, CorrelationId: delivery.CorrelationId, ReplyTo: delivery.ReplyTo, MessageId: delivery.MessageId, Timestamp: delivery.Timestamp, Type: delivery.Type, AppId: delivery.AppId, Body: delivery.Body}
	if err := channel.PublishWithContext(publishCtx, "", c.config.QuarantineQueue, true, false, message); err != nil {
		return ErrBroker
	}
	for {
		select {
		case <-publishCtx.Done():
			return ErrBroker
		case _, ok := <-returns:
			if !ok {
				return ErrBroker
			}
			return ErrBroker
		case confirmation, ok := <-confirms:
			if !ok || !confirmation.Ack || confirmation.DeliveryTag != sequence {
				return ErrBroker
			}
			select {
			case <-returns:
				return ErrBroker
			default:
			}
			return nil
		}
	}
}
