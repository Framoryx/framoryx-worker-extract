package coordination

import (
	"fmt"
	"strings"
	"unicode/utf8"

	domain "github.com/Framoryx/framoryx-worker-extract/internal/domain/extraction"
)

func requireIdentifiers(values ...string) error {
	for _, value := range values {
		if strings.TrimSpace(value) == "" {
			return fmt.Errorf("%w: %w", ErrInvalidInput, domain.ErrInvalidID)
		}
	}
	return requireText(values...)
}

func requireText(values ...string) error {
	for _, value := range values {
		if !utf8.ValidString(value) {
			return fmt.Errorf("%w: texto deve ser UTF-8 válido para não ser alterado na serialização", ErrInvalidInput)
		}
	}
	return nil
}

func validateResult(result domain.ExtractionResult) error {
	if err := result.Validate(); err != nil {
		return fmt.Errorf("%w: %w", ErrInvalidInput, err)
	}
	return requireText(result.JobID, result.VideoID, result.AttemptID, result.Archive.Bucket, result.Archive.Key, result.Archive.VersionID)
}

func validateFailure(report FailureReport) error {
	if err := requireIdentifiers(report.JobID, report.AttemptID, report.Code); err != nil {
		return err
	}
	if report.Message == "" {
		return fmt.Errorf("%w: mensagem da falha ausente", ErrInvalidInput)
	}
	return requireText(report.Message)
}
