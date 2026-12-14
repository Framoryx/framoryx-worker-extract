package localfiles

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"

	"github.com/Framoryx/framoryx-worker-extract/internal/platform/storageprofile"
)

// ErrInvalidCommand indicates an invalid local storage invocation.
var ErrInvalidCommand = errors.New("comando de arquivos locais inválido")

// Run imports or exports bytes through the storage adapters of an explicit local profile.
func Run(ctx context.Context, args []string, getenv func(string) string, input io.Reader, output io.Writer) (err error) {
	command, err := parse(args)
	if err != nil {
		return err
	}
	if ctx == nil || input == nil || output == nil {
		return ErrInvalidCommand
	}
	runtime, err := storageprofile.Load(getenv)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, runtime.Close()) }()
	if runtime.Profile != "local" {
		return fmt.Errorf("%w: ative FRAMORYX_PROFILE=local", ErrInvalidCommand)
	}
	switch command.operation {
	case "import-source":
		_, err = runtime.Sources.Import(ctx, command.reference, input)
	case "get-source":
		err = export(ctx, runtime.Sources, command, output)
	case "get-archive":
		err = export(ctx, runtime.Archives, command, output)
	}
	return err
}

func parse(args []string) (request, error) {
	if len(args) == 0 {
		return request{}, ErrInvalidCommand
	}
	command := request{operation: args[0]}
	switch command.operation {
	case "import-source", "get-source", "get-archive":
	default:
		return request{}, ErrInvalidCommand
	}
	flags := flag.NewFlagSet("local-storage", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	flags.StringVar(&command.reference.Bucket, "bucket", "", "")
	flags.StringVar(&command.reference.Key, "key", "", "")
	flags.StringVar(&command.reference.VersionID, "version", "", "")
	if err := flags.Parse(args[1:]); err != nil || flags.NArg() != 0 {
		return request{}, ErrInvalidCommand
	}
	if err := command.reference.Validate(); err != nil {
		return request{}, errors.Join(ErrInvalidCommand, err)
	}
	return command, nil
}
