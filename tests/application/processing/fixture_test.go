package processing_test

import (
	"context"
	application "github.com/Framoryx/framoryx-worker-extract/internal/application/extraction"
	"github.com/Framoryx/framoryx-worker-extract/internal/application/processing"
	domain "github.com/Framoryx/framoryx-worker-extract/internal/domain/extraction"
	"io"
	"strings"
	"time"
)

func config() processing.Config {
	return processing.Config{ProcessingTimeout: time.Second, RenewInterval: 20 * time.Millisecond, LeaseSafetyMargin: 10 * time.Millisecond, ReconciliationTimeout: 120 * time.Millisecond, RetryInterval: 10 * time.Millisecond}
}

func fixture() *scenario {
	job := domain.ExtractionJob{ID: "job", AttemptID: "attempt", Source: domain.VideoSource{VideoID: "video", Object: domain.ObjectReference{Bucket: "videos", Key: "original"}}, Options: domain.ExtractionOptions{Mode: domain.ExtractionModeSampling, FrameInterval: time.Second, ImageFormat: domain.ImageFormatPNG, Segments: []domain.VideoSegment{{End: time.Second}}}}
	return &scenario{reservation: processing.Reservation{Assignment: application.Assignment{Job: &job, Destination: domain.ObjectReference{Bucket: "archives", Key: "job/attempt.zip"}}, LeaseExpiresAt: time.Now().Add(5 * time.Second)}}
}

func request() application.ExecutionRequest {
	return application.ExecutionRequest{JobID: "job", AcquisitionKey: "opaque-acquisition"}
}
func result() domain.ExtractionResult {
	return domain.ExtractionResult{JobID: "job", VideoID: "video", AttemptID: "attempt", Archive: domain.ObjectReference{Bucket: "archives", Key: "job/attempt.zip"}, FrameCount: 2, ArchiveSizeBytes: 3, ProcessingDuration: time.Second}
}
func recordedFailure() processing.Failure {
	return processing.Failure{JobID: "job", AttemptID: "attempt", Code: "execution_failed", Message: "Falha na execução.", RecordedAt: time.Now()}
}

// Close returns the configured cleanup result.
func (c *closer) Close() error { return c.err }

// Reserve records the request and returns its authorization.
func (s *scenario) Reserve(ctx context.Context, r application.ExecutionRequest) (processing.Reservation, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.requests = append(s.requests, r)
	return s.reservation, s.reserveErr
}

// Complete records every confirmation to check idempotence.
func (s *scenario) Complete(ctx context.Context, r domain.ExtractionResult) error {
	s.mu.Lock()
	s.results = append(s.results, r)
	s.mu.Unlock()
	if s.completeFn != nil {
		return s.completeFn(ctx, r)
	}
	return nil
}

// Renew supplies a lease extension or a controlled failure.
func (s *scenario) Renew(ctx context.Context, job, attempt string) (time.Time, error) {
	s.mu.Lock()
	s.renewals++
	s.mu.Unlock()
	if s.renewFn != nil {
		return s.renewFn(ctx)
	}
	return time.Now().Add(5 * time.Second), nil
}

// Lookup reports the durable state without granting authority.
func (s *scenario) Lookup(ctx context.Context, job string) (processing.Outcome, error) {
	if s.lookupFn != nil {
		return s.lookupFn(ctx)
	}
	return processing.Outcome{}, nil
}

// Fail records reports without exposing the original processing error.
func (s *scenario) Fail(ctx context.Context, f processing.Failure) (processing.Failure, error) {
	s.mu.Lock()
	s.reports = append(s.reports, f)
	s.mu.Unlock()
	if s.failFn != nil {
		return s.failFn(ctx, f)
	}
	f.RecordedAt = time.Now()
	return f, nil
}

// Open supplies an owned source stream.
func (s *scenario) Open(context.Context, domain.ObjectReference) (io.ReadCloser, error) {
	s.mu.Lock()
	s.opens++
	s.mu.Unlock()
	return &closer{Reader: strings.NewReader("video"), err: s.closeErr}, nil
}

// Process produces an owned archive after an optional synchronization callback.
func (s *scenario) Process(ctx context.Context, r io.Reader, o domain.ExtractionOptions) (application.ProcessedArchive, error) {
	s.mu.Lock()
	s.processes++
	s.mu.Unlock()
	if s.processFn != nil {
		if err := s.processFn(ctx); err != nil {
			return application.ProcessedArchive{}, err
		}
	}
	return application.ProcessedArchive{Body: &closer{Reader: strings.NewReader("zip")}, FrameCount: 2, ProcessingDuration: time.Second}, nil
}

// Store consumes the archive and returns its exact receipt.
func (s *scenario) Store(ctx context.Context, d domain.ObjectReference, r io.Reader) (application.UploadReceipt, error) {
	s.mu.Lock()
	s.stores++
	s.mu.Unlock()
	b, e := io.ReadAll(r)
	return application.UploadReceipt{Object: d, SizeBytes: int64(len(b))}, e
}
