package coordination

import (
	"time"

	domain "github.com/Framoryx/framoryx-worker-extract/internal/domain/extraction"
)

func newObjectReferenceBody(reference domain.ObjectReference) *objectReferenceBody {
	return &objectReferenceBody{Bucket: reference.Bucket, Key: reference.Key, VersionID: reference.VersionID}
}

func (b *objectReferenceBody) reference() (domain.ObjectReference, error) {
	if b == nil {
		return domain.ObjectReference{}, errMissingField
	}
	reference := domain.ObjectReference{Bucket: b.Bucket, Key: b.Key, VersionID: b.VersionID}
	if err := reference.Validate(); err != nil {
		return domain.ObjectReference{}, err
	}
	return reference, nil
}

func newExtractionResultBody(result domain.ExtractionResult) extractionResultBody {
	frameCount := result.FrameCount
	archiveSize := result.ArchiveSizeBytes
	processingDuration := int64(result.ProcessingDuration)
	return extractionResultBody{
		JobID:                result.JobID,
		VideoID:              result.VideoID,
		AttemptID:            result.AttemptID,
		Archive:              newObjectReferenceBody(result.Archive),
		FrameCount:           &frameCount,
		ArchiveSizeBytes:     &archiveSize,
		ProcessingDurationNs: &processingDuration,
	}
}

func (b *extractionResultBody) result() (domain.ExtractionResult, error) {
	if b == nil || b.Archive == nil || b.FrameCount == nil || b.ArchiveSizeBytes == nil || b.ProcessingDurationNs == nil {
		return domain.ExtractionResult{}, errMissingField
	}
	result := domain.ExtractionResult{
		JobID:              b.JobID,
		VideoID:            b.VideoID,
		AttemptID:          b.AttemptID,
		Archive:            domain.ObjectReference{Bucket: b.Archive.Bucket, Key: b.Archive.Key, VersionID: b.Archive.VersionID},
		FrameCount:         *b.FrameCount,
		ArchiveSizeBytes:   *b.ArchiveSizeBytes,
		ProcessingDuration: time.Duration(*b.ProcessingDurationNs),
	}
	if err := result.Validate(); err != nil {
		return domain.ExtractionResult{}, err
	}
	return result, nil
}

func (b *extractionJobBody) job() (domain.ExtractionJob, error) {
	if b == nil || b.Source == nil || b.Source.Object == nil || b.Options == nil {
		return domain.ExtractionJob{}, errMissingField
	}
	options, err := b.Options.options()
	if err != nil {
		return domain.ExtractionJob{}, err
	}
	object := b.Source.Object
	job := domain.ExtractionJob{
		ID:        b.JobID,
		AttemptID: b.AttemptID,
		Source: domain.VideoSource{
			VideoID: b.Source.VideoID,
			Object:  domain.ObjectReference{Bucket: object.Bucket, Key: object.Key, VersionID: object.VersionID},
		},
		Options: options,
	}
	if err := job.Validate(); err != nil {
		return domain.ExtractionJob{}, err
	}
	return job, nil
}

func (b *extractionOptionsBody) options() (domain.ExtractionOptions, error) {
	if b.Segments == nil || b.FrameIntervalNs == nil {
		return domain.ExtractionOptions{}, errMissingField
	}
	segments := make([]domain.VideoSegment, 0, len(b.Segments))
	for _, segment := range b.Segments {
		if segment.StartNs == nil || segment.EndNs == nil {
			return domain.ExtractionOptions{}, errMissingField
		}
		segments = append(segments, domain.VideoSegment{Start: time.Duration(*segment.StartNs), End: time.Duration(*segment.EndNs)})
	}
	return domain.ExtractionOptions{
		Mode:          domain.ExtractionMode(b.Mode),
		Segments:      segments,
		FrameInterval: time.Duration(*b.FrameIntervalNs),
		ImageFormat:   domain.ImageFormat(b.ImageFormat),
	}, nil
}

func parseTimestamp(value string) (time.Time, error) {
	instant, err := time.Parse(time.RFC3339Nano, value)
	if err != nil || instant.IsZero() {
		return time.Time{}, errInvalidTimestamp
	}
	return instant, nil
}
