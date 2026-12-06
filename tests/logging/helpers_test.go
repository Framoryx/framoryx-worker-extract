package logging_test

import (
	"bufio"
	"bytes"
	"encoding/json"
	"log/slog"
	"testing"
)

type forgedValuer func() slog.Value

func (f forgedValuer) LogValue() slog.Value {
	return f()
}

func decodeLines(t *testing.T, output *bytes.Buffer) []map[string]any {
	t.Helper()
	var entries []map[string]any
	scanner := bufio.NewScanner(bytes.NewReader(output.Bytes()))
	for scanner.Scan() {
		decoder := json.NewDecoder(bytes.NewReader(scanner.Bytes()))
		decoder.UseNumber()
		var entry map[string]any
		if err := decoder.Decode(&entry); err != nil {
			t.Fatalf("linha não é um objeto JSON: %q: %v", scanner.Text(), err)
		}
		if decoder.More() {
			t.Fatalf("mais de um objeto JSON na mesma linha: %q", scanner.Text())
		}
		entries = append(entries, entry)
	}
	if err := scanner.Err(); err != nil {
		t.Fatal(err)
	}
	return entries
}

func decodeSingle(t *testing.T, output *bytes.Buffer) map[string]any {
	t.Helper()
	entries := decodeLines(t, output)
	if len(entries) != 1 {
		t.Fatalf("esperada uma linha de log, obtidas %d: %s", len(entries), output.String())
	}
	return entries[0]
}

func topLevelKeys(t *testing.T, line []byte) []string {
	t.Helper()
	decoder := json.NewDecoder(bytes.NewReader(line))
	if token, err := decoder.Token(); err != nil || token != json.Delim('{') {
		t.Fatalf("linha não inicia um objeto JSON: %q", line)
	}
	var keys []string
	for decoder.More() {
		token, err := decoder.Token()
		if err != nil {
			t.Fatal(err)
		}
		keys = append(keys, token.(string))
		var value json.RawMessage
		if err := decoder.Decode(&value); err != nil {
			t.Fatal(err)
		}
	}
	return keys
}

func assertUniqueTopLevelKeys(t *testing.T, output *bytes.Buffer) {
	t.Helper()
	for line := range bytes.Lines(output.Bytes()) {
		seen := map[string]bool{}
		for _, key := range topLevelKeys(t, bytes.TrimSpace(line)) {
			if seen[key] {
				t.Errorf("chave duplicada %q em %s", key, line)
			}
			seen[key] = true
		}
	}
}

func assertAbsent(t *testing.T, entry map[string]any, keys ...string) {
	t.Helper()
	for _, key := range keys {
		if _, ok := entry[key]; ok {
			t.Errorf("campo %q não deveria existir: %v", key, entry)
		}
	}
}

func assertNumber(t *testing.T, entry map[string]any, key, want string) {
	t.Helper()
	number, ok := entry[key].(json.Number)
	if !ok || number.String() != want {
		t.Errorf("campo %q: obtido %#v, esperado número %s", key, entry[key], want)
	}
}
