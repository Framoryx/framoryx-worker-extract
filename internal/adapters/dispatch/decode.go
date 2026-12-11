package dispatch

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/Framoryx/framoryx-worker-extract/internal/adapters/internal/wirejson"
)

// ErrInvalidDelivery indicates that the notification does not match the publisher contract.
var ErrInvalidDelivery = errors.New("mensagem de extração inválida")

// Decode validates a v1 notification and preserves both opaque identifiers.
func Decode(delivery Delivery) (Notice, error) {
	if !utf8.ValidString(delivery.MessageID) || !nonBlank(delivery.MessageID) || len(delivery.MessageID) > 255 {
		return Notice{}, fmt.Errorf("%w: message_id inválido", ErrInvalidDelivery)
	}
	if delivery.Type != "framoryx.extraction.requested.v1" || delivery.DeliveryMode != 2 ||
		!strings.EqualFold(delivery.ContentType, "application/json") || !strings.EqualFold(delivery.ContentEncoding, "UTF-8") {
		return Notice{}, fmt.Errorf("%w: propriedades AMQP incompatíveis", ErrInvalidDelivery)
	}
	job, ok := readJob(delivery.Body)
	if !ok {
		return Notice{}, fmt.Errorf("%w: corpo incompatível com a versão 1", ErrInvalidDelivery)
	}
	return Notice{MessageID: delivery.MessageID, JobID: job}, nil
}

func readJob(body []byte) (string, bool) {
	if !wirejson.ValidText(body) {
		return "", false
	}
	reader := json.NewDecoder(bytes.NewReader(body))
	reader.UseNumber()
	if first, err := reader.Token(); err != nil || first != json.Delim('{') {
		return "", false
	}

	var job string
	var versionSeen bool
	for reader.More() {
		key, err := reader.Token()
		if err != nil {
			return "", false
		}
		value, err := reader.Token()
		if err != nil {
			return "", false
		}
		switch key {
		case "schemaVersion":
			number, ok := value.(json.Number)
			if versionSeen || !ok || !versionOne(string(number)) {
				return "", false
			}
			versionSeen = true
		case "jobId":
			id, ok := value.(string)
			if job != "" || !ok || !nonBlank(id) {
				return "", false
			}
			job = id
		default:
			return "", false
		}
	}
	if end, err := reader.Token(); err != nil || end != json.Delim('}') {
		return "", false
	}
	_, err := reader.Token()
	return job, err == io.EOF && versionSeen && job != ""
}

func versionOne(number string) bool {
	if number == "1" {
		return true
	}
	mantissa := number
	exponent := 0
	if i := strings.IndexAny(number, "eE"); i >= 0 {
		var err error
		mantissa = number[:i]
		exponent, err = strconv.Atoi(number[i+1:])
		if err != nil {
			return false
		}
	}
	whole, fraction, _ := strings.Cut(mantissa, ".")
	digits := strings.TrimLeft(whole+fraction, "0")
	return strings.TrimRight(digits, "0") == "1" && exponent == len(fraction)-(len(digits)-1)
}

func nonBlank(value string) bool {
	return strings.ContainsFunc(value, func(r rune) bool {
		return !unicode.Is(unicode.Z, r) && !(r >= 0x09 && r <= 0x0d) && !(r >= 0x1c && r <= 0x1f)
	})
}
