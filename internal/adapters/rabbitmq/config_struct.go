package rabbitmq

import "time"

// Config supplies explicit connection, routing and timeout settings.
type Config struct {
	URL                string
	Queue              string
	QuarantineQueue    string
	ConsumerTag        string
	RetryDelay         time.Duration
	DialTimeout        time.Duration
	PublishTimeout     time.Duration
	AllowInsecureLocal bool
}
