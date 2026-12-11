package wirejson

import (
	"strconv"
	"unicode/utf8"
)

// ValidText reports whether JSON text preserves Unicode scalar values when decoded.
func ValidText(body []byte) bool {
	if !utf8.Valid(body) {
		return false
	}
	for i := 0; i < len(body); i++ {
		if body[i] != '\\' {
			continue
		}
		i++
		if i >= len(body) {
			return false
		}
		if body[i] != 'u' {
			continue
		}
		value, valid := escapedCodePoint(body, i+1)
		if !valid {
			return false
		}
		i += 4
		if value >= 0xDC00 && value <= 0xDFFF {
			return false
		}
		if value >= 0xD800 && value <= 0xDBFF {
			if i+2 >= len(body) || body[i+1] != '\\' || body[i+2] != 'u' {
				return false
			}
			low, valid := escapedCodePoint(body, i+3)
			if !valid || low < 0xDC00 || low > 0xDFFF {
				return false
			}
			i += 6
		}
	}
	return true
}

func escapedCodePoint(body []byte, start int) (uint64, bool) {
	if start+4 > len(body) {
		return 0, false
	}
	value, err := strconv.ParseUint(string(body[start:start+4]), 16, 16)
	return value, err == nil
}
