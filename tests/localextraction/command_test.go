package localextraction_test

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/Framoryx/framoryx-worker-extract/internal/adapters/ffmpeg"
	domain "github.com/Framoryx/framoryx-worker-extract/internal/domain/extraction"
	"github.com/Framoryx/framoryx-worker-extract/internal/platform/localextraction"
	"github.com/Framoryx/framoryx-worker-extract/internal/platform/storageprofile"
)

func assertUntouched(t *testing.T, e environment, output *bytes.Buffer) {
	t.Helper()
	if output.Len() != 0 {
		t.Fatalf("falha escreveu na saída: %q", output.String())
	}
	assertEmptyDirectory(t, e.root, "raiz do armazenamento local")
	assertEmptyDirectory(t, e.workspace, "workspace")
}

func TestRunRejectsInvalidArguments(t *testing.T) {
	e := newEnvironment(t, missingTools(t))
	base := e.args()
	invalid := invalidErrors()
	cases := []invalidCase{
		{name: "sem argumentos", args: nil, want: invalid},
		{name: "argumento posicional", args: append(e.args(), "extra"), want: invalid},
		{name: "flag desconhecida", args: append(e.args(), "--quality", "alta"), want: invalid},
		{name: "bucket de origem ausente", args: withoutFlag(base, "--source-bucket"), want: append(invalidErrors(), domain.ErrInvalidObjectReference)},
		{name: "chave de origem em branco", args: withFlag(base, "--source-key", "  "), want: append(invalidErrors(), domain.ErrInvalidObjectReference)},
		{name: "bucket do arquivo ausente", args: withoutFlag(base, "--archive-bucket"), want: append(invalidErrors(), domain.ErrInvalidObjectReference)},
		{name: "chave do arquivo ausente", args: withoutFlag(base, "--archive-key"), want: append(invalidErrors(), domain.ErrInvalidObjectReference)},
		{name: "modo ausente", args: withoutFlag(base, "--mode"), want: append(invalidErrors(), domain.ErrInvalidMode)},
		{name: "modo desconhecido", args: withFlag(base, "--mode", "keyframes"), want: append(invalidErrors(), domain.ErrInvalidMode)},
		{name: "amostragem sem intervalo", args: withoutFlag(base, "--frame-interval"), want: append(invalidErrors(), domain.ErrInvalidInterval)},
		{name: "amostragem com intervalo negativo", args: withFlag(base, "--frame-interval", "-1s"), want: append(invalidErrors(), domain.ErrInvalidInterval)},
		{name: "todos os frames com intervalo", args: withFlag(base, "--mode", "all_frames"), want: append(invalidErrors(), domain.ErrInvalidInterval)},
		{name: "intervalo ilegível", args: withFlag(base, "--frame-interval", "um segundo"), want: invalid},
		{name: "formato ausente", args: withoutFlag(base, "--image-format"), want: append(invalidErrors(), domain.ErrInvalidImageFormat)},
		{name: "formato desconhecido", args: withFlag(base, "--image-format", "gif"), want: append(invalidErrors(), domain.ErrInvalidImageFormat)},
		{name: "sem trechos", args: withoutFlag(base, "--segment"), want: append(invalidErrors(), domain.ErrInvalidSegments)},
		{name: "trecho sem separador", args: withFlag(base, "--segment", "2s"), want: invalid},
		{name: "trecho ilegível", args: withFlag(base, "--segment", "0s:fim"), want: invalid},
		{name: "trecho invertido", args: withFlag(base, "--segment", "2s:1s"), want: append(invalidErrors(), domain.ErrInvalidSegments)},
		{name: "trecho negativo", args: withFlag(base, "--segment", "-1s:1s"), want: append(invalidErrors(), domain.ErrInvalidSegments)},
		{name: "trechos sobrepostos", args: append(e.args(), "--segment", "500ms:2s"), want: append(invalidErrors(), domain.ErrInvalidSegments)},
		{name: "trechos fora de ordem", args: append(withFlag(base, "--segment", "2s:3s"), "--segment", "0s:1s"), want: append(invalidErrors(), domain.ErrInvalidSegments)},
		{name: "workspace ausente", args: withoutFlag(base, "--workspace"), want: invalid},
		{name: "workspace relativo", args: withFlag(base, "--workspace", "scratch"), want: invalid},
		{name: "limite de bytes ausente", args: withoutFlag(base, "--max-input-bytes"), want: invalid},
		{name: "limite de bytes zero", args: withFlag(base, "--max-input-bytes", "0"), want: invalid},
		{name: "limite de bytes negativo", args: withFlag(base, "--max-input-bytes", "-1"), want: invalid},
		{name: "limite de bytes ilegível", args: withFlag(base, "--max-input-bytes", "64MiB"), want: invalid},
		{name: "limite de frames ausente", args: withoutFlag(base, "--max-frames"), want: invalid},
		{name: "limite de frames zero", args: withFlag(base, "--max-frames", "0"), want: invalid},
		{name: "timeout ausente", args: withoutFlag(base, "--timeout"), want: invalid},
		{name: "timeout zero", args: withFlag(base, "--timeout", "0s"), want: invalid},
		{name: "timeout negativo", args: withFlag(base, "--timeout", "-1s"), want: invalid},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var output bytes.Buffer
			err := localextraction.Run(context.Background(), tc.args, e.getenv, &output)
			for _, want := range tc.want {
				if !errors.Is(err, want) {
					t.Fatalf("erro = %v, esperado %v", err, want)
				}
			}
			assertUntouched(t, e, &output)
		})
	}
}

func invalidErrors() []error {
	return []error{localextraction.ErrInvalidCommand}
}

func TestRunRejectsMissingDependencies(t *testing.T) {
	e := newEnvironment(t, missingTools(t))
	var output bytes.Buffer
	if err := localextraction.Run(nil, e.args(), e.getenv, &output); !errors.Is(err, localextraction.ErrInvalidCommand) {
		t.Fatalf("contexto nulo: %v", err)
	}
	if err := localextraction.Run(context.Background(), e.args(), nil, &output); !errors.Is(err, localextraction.ErrInvalidCommand) {
		t.Fatalf("ambiente nulo: %v", err)
	}
	if err := localextraction.Run(context.Background(), e.args(), e.getenv, nil); !errors.Is(err, localextraction.ErrInvalidCommand) {
		t.Fatalf("saída nula: %v", err)
	}
	assertUntouched(t, e, &output)
}

func TestRunPreservesCanceledContextWithoutEffects(t *testing.T) {
	e := newEnvironment(t, missingTools(t))
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	var output bytes.Buffer
	err := localextraction.Run(ctx, e.args(), e.getenv, &output)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("erro = %v, esperado context.Canceled", err)
	}
	assertUntouched(t, e, &output)
}

func TestRunRequiresExplicitLocalProfile(t *testing.T) {
	for name, profile := range map[string]string{"padrão implícito": "", "padrão explícito": "default", "desconhecido": "s3"} {
		t.Run(name, func(t *testing.T) {
			e := newEnvironment(t, missingTools(t))
			e.profile = profile
			var output bytes.Buffer
			err := localextraction.Run(context.Background(), e.args(), e.getenv, &output)
			if !errors.Is(err, localextraction.ErrInvalidCommand) || !errors.Is(err, storageprofile.ErrInvalidProfile) {
				t.Fatalf("erro = %v, esperado ErrInvalidCommand e ErrInvalidProfile", err)
			}
			assertUntouched(t, e, &output)
		})
	}
}

func TestRunRejectsUnavailableToolsAsInvalidCommand(t *testing.T) {
	cases := map[string]func(environment) []string{
		"ffmpeg inexistente":  func(e environment) []string { return e.args() },
		"ffprobe inexistente": func(e environment) []string { return withFlag(e.args(), "--ffmpeg", os.Args[0]) },
		"workspace inexistente": func(e environment) []string {
			return withFlag(e.args(), "--workspace", filepath.Join(e.workspace, "ausente"))
		},
	}
	for name, args := range cases {
		t.Run(name, func(t *testing.T) {
			e := newEnvironment(t, missingTools(t))
			var output bytes.Buffer
			err := localextraction.Run(context.Background(), args(e), e.getenv, &output)
			if !errors.Is(err, localextraction.ErrInvalidCommand) || !errors.Is(err, ffmpeg.ErrInvalidConfig) {
				t.Fatalf("erro = %v, esperado ErrInvalidCommand e ErrInvalidConfig", err)
			}
			assertUntouched(t, e, &output)
		})
	}
}

func TestRunUsesToolNamesFromPathByDefault(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	e := newEnvironment(t, missingTools(t))
	args := withoutFlag(withoutFlag(e.args(), "--ffmpeg"), "--ffprobe")
	var output bytes.Buffer
	err := localextraction.Run(context.Background(), args, e.getenv, &output)
	if !errors.Is(err, localextraction.ErrInvalidCommand) || !errors.Is(err, ffmpeg.ErrInvalidConfig) {
		t.Fatalf("erro = %v, esperado ferramentas padrão ausentes no PATH", err)
	}
	assertUntouched(t, e, &output)
}
