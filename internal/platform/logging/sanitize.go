package logging

import (
	"fmt"
	"log/slog"
	"reflect"
	"slices"
	"strings"
)

func (h *Handler) sanitize(level *attrLevel, attrs []slog.Attr) []slog.Attr {
	var clean []slog.Attr
	for _, attr := range attrs {
		clean = h.appendSanitized(level, clean, attr)
	}
	return clean
}

func (h *Handler) appendSanitized(level *attrLevel, clean []slog.Attr, attr slog.Attr) []slog.Attr {
	attr.Value = attr.Value.Resolve()
	if h.replace != nil && attr.Value.Kind() != slog.KindGroup {
		attr = h.replace(slices.Clone(level.groups), attr)
		attr.Value = attr.Value.Resolve()
	}
	if emptyAttr(attr) {
		return clean
	}
	if attr.Value.Kind() == slog.KindGroup {
		return h.appendGroup(level, clean, attr)
	}
	if level.top && attr.Key == eventKey {
		if attr.Value.Kind() == slog.KindString && strings.TrimSpace(attr.Value.String()) != "" {
			level.event = attr.Value.String()
		}
		return clean
	}
	if h.reserved(level, attr.Key) {
		return clean
	}
	if err := errorValue(attr); err != nil {
		return level.appendError(clean, attr.Key, err)
	}
	return append(clean, attr)
}

func (h *Handler) appendGroup(level *attrLevel, clean []slog.Attr, attr slog.Attr) []slog.Attr {
	if attr.Key == "" {
		for _, child := range attr.Value.Group() {
			clean = h.appendSanitized(level, clean, child)
		}
		return clean
	}
	if h.reserved(level, attr.Key) {
		return clean
	}
	nested := &attrLevel{groups: append(slices.Clone(level.groups), attr.Key)}
	children := h.sanitize(nested, attr.Value.Group())
	if len(children) == 0 {
		return clean
	}
	return append(clean, slog.Attr{Key: attr.Key, Value: slog.GroupValue(children...)})
}

func (h *Handler) reserved(level *attrLevel, key string) bool {
	if identityKey(key) {
		return true
	}
	return level.top && h.topLevelKey(key)
}

func (h *Handler) topLevelKey(key string) bool {
	switch key {
	case timestampKey, levelKey, messageKey, schemaVersionKey, eventKey,
		exceptionTypeKey, exceptionMessageKey, stackTraceKey,
		slog.TimeKey, slog.MessageKey, legacyServiceKey:
		return true
	case slog.SourceKey:
		return h.addSource
	default:
		return false
	}
}

func identityKey(key string) bool {
	switch key {
	case serviceNameKey, traceIDKey, spanIDKey, correlationIDKey, requestIDKey, journalIDKey, sessionIDKey:
		return true
	default:
		return false
	}
}

func (l *attrLevel) appendError(clean []slog.Attr, key string, err error) []slog.Attr {
	message := errorMessage(err)
	if l.exception {
		return append(clean, slog.String(key, message))
	}
	l.exception = true
	return append(clean, slog.String(exceptionTypeKey, fmt.Sprintf("%T", err)), slog.String(exceptionMessageKey, message))
}

func errorValue(attr slog.Attr) error {
	if (attr.Key != errorKey && attr.Key != exceptionKey && attr.Key != "err") || attr.Value.Kind() != slog.KindAny {
		return nil
	}
	err, _ := attr.Value.Any().(error)
	return err
}

func errorMessage(err error) (message string) {
	defer func() {
		if recovered := recover(); recovered != nil {
			if value := reflect.ValueOf(err); value.Kind() == reflect.Pointer && value.IsNil() {
				message = "<nil>"
				return
			}
			message = "Não foi possível obter a descrição do erro."
		}
	}()
	return err.Error()
}

func emptyAttr(attr slog.Attr) bool {
	return attr.Key == "" && attr.Value.Kind() == slog.KindAny && attr.Value.Any() == nil
}
