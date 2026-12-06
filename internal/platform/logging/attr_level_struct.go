package logging

import "log/slog"

type attrLevel struct {
	group     string
	groups    []string
	top       bool
	attrs     []slog.Attr
	event     string
	exception bool
}
