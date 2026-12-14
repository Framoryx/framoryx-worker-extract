package localfiles

import (
	"context"
	"errors"
	"io"

	application "github.com/Framoryx/framoryx-worker-extract/internal/application/extraction"
)

func export(ctx context.Context, source application.SourceStorage, command request, output io.Writer) (err error) {
	body, err := source.Open(ctx, command.reference)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, body.Close()) }()
	_, err = io.Copy(output, body)
	return err
}
