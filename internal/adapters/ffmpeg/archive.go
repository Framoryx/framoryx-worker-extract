package ffmpeg

import (
	"archive/zip"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	domain "github.com/Framoryx/framoryx-worker-extract/internal/domain/extraction"
)

func removeWorkspace(path string) error { return os.RemoveAll(path) }

func packageFrames(ctx context.Context, workspace string, format domain.ImageFormat) (*os.File, error) {
	path := filepath.Join(workspace, "archive.zip")
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0600)
	if err != nil {
		return nil, errors.Join(ErrProcessing, err)
	}
	writer := zip.NewWriter(file)
	packageErr := appendSegments(ctx, writer, workspace, format)
	if err := errors.Join(packageErr, writer.Close()); err != nil {
		return nil, errors.Join(ErrProcessing, err, file.Close())
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return nil, errors.Join(ErrProcessing, err, file.Close())
	}
	return file, nil
}

func appendSegments(ctx context.Context, writer *zip.Writer, workspace string, format domain.ImageFormat) error {
	segments, err := filepath.Glob(filepath.Join(workspace, "segment-*"))
	if err != nil {
		return err
	}
	sort.Slice(segments, func(i, j int) bool {
		return sequenceIndex(filepath.Base(segments[i])) < sequenceIndex(filepath.Base(segments[j]))
	})
	for _, segment := range segments {
		entries, err := os.ReadDir(segment)
		if err != nil {
			return err
		}
		sort.Slice(entries, func(i, j int) bool { return sequenceIndex(entries[i].Name()) < sequenceIndex(entries[j].Name()) })
		for _, entry := range entries {
			if entry.IsDir() || !strings.HasSuffix(entry.Name(), "."+string(format)) {
				return ErrProcessing
			}
			name := filepath.Base(segment) + "/" + entry.Name()
			if err := appendFrame(ctx, writer, filepath.Join(segment, entry.Name()), name); err != nil {
				return err
			}
		}
		if err := os.Remove(segment); err != nil {
			return err
		}
	}
	return nil
}

func appendFrame(ctx context.Context, writer *zip.Writer, path, name string) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	target, err := writer.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Store, Modified: time.Date(1980, time.January, 1, 0, 0, 0, 0, time.UTC)})
	if err == nil {
		_, err = io.Copy(target, contextReader{ctx: ctx, reader: file})
	}
	if err := errors.Join(err, file.Close()); err != nil {
		return err
	}
	return os.Remove(path)
}

func sequenceIndex(name string) int64 {
	_, suffix, _ := strings.Cut(name, "-")
	number, _, _ := strings.Cut(suffix, ".")
	value, _ := strconv.ParseInt(number, 10, 64)
	return value
}
