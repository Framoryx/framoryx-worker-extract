package localextraction_test

import (
	"bytes"
	"encoding/json"
	"math"
	"slices"
	"strings"
	"testing"
)

func decodeReport(t *testing.T, output []byte) map[string]any {
	t.Helper()
	if !bytes.HasSuffix(output, []byte("\n")) || bytes.Count(output, []byte("\n")) != 1 {
		t.Fatalf("saída deve ser uma única linha JSON: %q", output)
	}
	decoder := json.NewDecoder(bytes.NewReader(output))
	decoder.UseNumber()
	var report map[string]any
	if err := decoder.Decode(&report); err != nil {
		t.Fatalf("relatório JSON inválido %q: %v", output, err)
	}
	return report
}

func assertReport(t *testing.T, report map[string]any, version string, frames int, archive []byte) {
	t.Helper()
	keys := make([]string, 0, len(report))
	for key := range report {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	want := []string{"archiveSizeBytes", "bucket", "frameCount", "key", "processingDurationMs"}
	if version != "" {
		want = append(want, "versionId")
		slices.Sort(want)
	}
	if strings.Join(keys, ",") != strings.Join(want, ",") {
		t.Fatalf("campos do relatório = %v, esperado %v", keys, want)
	}
	expectString(t, report, "bucket", archiveBucket)
	expectString(t, report, "key", archiveKey)
	if version != "" {
		expectString(t, report, "versionId", version)
	}
	expectInteger(t, report, "frameCount", int64(frames))
	expectInteger(t, report, "archiveSizeBytes", int64(len(archive)))
	duration := integer(t, report, "processingDurationMs")
	if duration < 0 || duration > math.MaxInt32 {
		t.Fatalf("processingDurationMs fora da faixa: %d", duration)
	}
}

func expectString(t *testing.T, report map[string]any, key, want string) {
	t.Helper()
	if got, ok := report[key].(string); !ok || got != want {
		t.Fatalf("%s = %#v, esperado %q", key, report[key], want)
	}
}

func expectInteger(t *testing.T, report map[string]any, key string, want int64) {
	t.Helper()
	if got := integer(t, report, key); got != want {
		t.Fatalf("%s = %d, esperado %d", key, got, want)
	}
}

func integer(t *testing.T, report map[string]any, key string) int64 {
	t.Helper()
	number, ok := report[key].(json.Number)
	if !ok {
		t.Fatalf("%s não é número: %#v", key, report[key])
	}
	value, err := number.Int64()
	if err != nil {
		t.Fatalf("%s não é inteiro: %v", key, number)
	}
	return value
}
