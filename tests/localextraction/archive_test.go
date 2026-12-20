package localextraction_test

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"io"
	"testing"
)

func readArchive(t *testing.T, data []byte, format string) []archiveEntry {
	t.Helper()
	reader, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatalf("ZIP inválido: %v", err)
	}
	entries := make([]archiveEntry, 0, len(reader.File))
	for _, file := range reader.File {
		content, err := readEntry(file)
		if err != nil {
			t.Fatalf("entrada %s ilegível: %v", file.Name, err)
		}
		var picture image.Image
		if format == "png" {
			picture, err = png.Decode(bytes.NewReader(content))
		} else {
			picture, err = jpeg.Decode(bytes.NewReader(content))
		}
		if err != nil {
			t.Fatalf("entrada %s não é %s válido: %v", file.Name, format, err)
		}
		index, err := frameIndex(picture)
		if err != nil {
			t.Fatalf("entrada %s sem índice identificável: %v", file.Name, err)
		}
		entries = append(entries, archiveEntry{name: file.Name, index: index})
	}
	return entries
}

func readEntry(file *zip.File) ([]byte, error) {
	reader, err := file.Open()
	if err != nil {
		return nil, err
	}
	content, err := io.ReadAll(reader)
	return content, errors.Join(err, reader.Close())
}

func expectedEntries(format string, segments ...[]int) []archiveEntry {
	var entries []archiveEntry
	for segment, indices := range segments {
		for frame, index := range indices {
			entries = append(entries, archiveEntry{name: fmt.Sprintf("segment-%04d/frame-%06d.%s", segment+1, frame+1, format), index: index})
		}
	}
	return entries
}

func assertEntries(t *testing.T, got, want []archiveEntry) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("ZIP com %d imagens, esperado %d: %+v", len(got), len(want), got)
	}
	for index := range want {
		if got[index] != want[index] {
			t.Fatalf("imagem %d = %+v, esperado %+v", index, got[index], want[index])
		}
	}
}
