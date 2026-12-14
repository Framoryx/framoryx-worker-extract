package localstorage_test

import (
	"archive/zip"
	"bytes"
	"context"
	"io"
	"testing"
	"time"

	"github.com/Framoryx/framoryx-worker-extract/internal/adapters/localstorage"
	application "github.com/Framoryx/framoryx-worker-extract/internal/application/extraction"
	domain "github.com/Framoryx/framoryx-worker-extract/internal/domain/extraction"
)

func TestExecutorReadsLocalSourceAndSavesRecoverableZip(t *testing.T) {
	sources := newStore(t)
	archiveRoot := t.TempDir()
	archives, err := localstorage.New(archiveRoot)
	if err != nil {
		t.Fatal(err)
	}
	defer archives.Close()
	source := []byte("conteúdo do vídeo de teste")
	ref := reference()
	if _, err := sources.Import(context.Background(), ref, bytes.NewReader(source)); err != nil {
		t.Fatal(err)
	}
	job := domain.ExtractionJob{
		ID: "job-1", AttemptID: "attempt-1",
		Source: domain.VideoSource{VideoID: "video-1", Object: ref},
		Options: domain.ExtractionOptions{
			Mode: domain.ExtractionModeSampling, FrameInterval: time.Second,
			ImageFormat: domain.ImageFormatPNG, Segments: []domain.VideoSegment{{Start: 0, End: time.Second}},
		},
	}
	destination := domain.ObjectReference{Bucket: "archives", Key: "job-1/attempt-1.zip", VersionID: "one"}
	coordinator := &fixtureCoordinator{assignment: application.Assignment{Job: &job, Destination: destination}}
	processor := &fixtureProcessor{}
	executor, err := application.NewExecutor(coordinator, sources, processor, archives)
	if err != nil {
		t.Fatal(err)
	}
	outcome, err := executor.Execute(context.Background(), application.ExecutionRequest{JobID: job.ID, AcquisitionKey: "logical-acquisition"})
	if err != nil || !outcome.Confirmed || outcome.Result == nil || coordinator.accepted == nil {
		t.Fatalf("execução = %+v, erro = %v", outcome, err)
	}
	if !bytes.Equal(processor.source, source) {
		t.Fatal("processador recebeu bytes de origem diferentes")
	}
	if coordinator.accepted.Archive != destination {
		t.Fatalf("destino confirmado = %+v", coordinator.accepted.Archive)
	}
	if err := archives.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := localstorage.New(archiveRoot)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	data := content(t, reopened, destination)
	if coordinator.accepted.ArchiveSizeBytes != int64(len(data)) {
		t.Fatal("tamanho confirmado diferente do ZIP persistido")
	}
	zipReader, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	if len(zipReader.File) != 1 || zipReader.File[0].Name != "frame-fixture.png" {
		t.Fatalf("entradas do ZIP = %v", zipReader.File)
	}
	frame, err := zipReader.File[0].Open()
	if err != nil {
		t.Fatal(err)
	}
	defer frame.Close()
	actual, err := io.ReadAll(frame)
	if err != nil || !bytes.Equal(actual, source) {
		t.Fatalf("conteúdo do ZIP alterado, erro = %v", err)
	}
}

func (c *fixtureCoordinator) Acquire(context.Context, application.ExecutionRequest) (application.Assignment, error) {
	return c.assignment, nil
}

func (c *fixtureCoordinator) Complete(_ context.Context, result domain.ExtractionResult) error {
	c.accepted = &result
	return nil
}

func (p *fixtureProcessor) Process(_ context.Context, source io.Reader, _ domain.ExtractionOptions) (application.ProcessedArchive, error) {
	content, err := io.ReadAll(source)
	if err != nil {
		return application.ProcessedArchive{}, err
	}
	p.source = content
	var buffer bytes.Buffer
	writer := zip.NewWriter(&buffer)
	frame, err := writer.Create("frame-fixture.png")
	if err != nil {
		return application.ProcessedArchive{}, err
	}
	if _, err := frame.Write(content); err != nil {
		return application.ProcessedArchive{}, err
	}
	if err := writer.Close(); err != nil {
		return application.ProcessedArchive{}, err
	}
	return application.ProcessedArchive{
		Body: io.NopCloser(bytes.NewReader(buffer.Bytes())), FrameCount: 1,
		ProcessingDuration: time.Millisecond,
	}, nil
}
