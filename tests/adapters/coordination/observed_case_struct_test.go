package coordination_test

import "log/slog"

type observedCase struct {
	name      string
	reply     stubReply
	outcome   string
	event     string
	level     slog.Level
	spanError bool
}
