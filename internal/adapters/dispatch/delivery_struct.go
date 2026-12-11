package dispatch

// Delivery holds the AMQP properties and bytes of an extraction notification.
type Delivery struct {
	MessageID       string
	Type            string
	ContentType     string
	ContentEncoding string
	DeliveryMode    uint8
	Body            []byte
}
