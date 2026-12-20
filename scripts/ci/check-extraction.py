#!/usr/bin/env python3
import argparse
import io
import json
import re
import signal
import struct
import subprocess
import sys
import time
import uuid
import zipfile
import zlib
from contextlib import contextmanager

WORKER = "/usr/local/bin/framoryx-worker-extract"
FFMPEG = "/usr/bin/ffmpeg"
FFPROBE = "/usr/bin/ffprobe"
SMOKE_ROOT = "/tmp/framoryx-extraction-smoke"
STORAGE_ROOT = "/tmp/framoryx"
LABEL_KEY = "framoryx.validation"
LABEL_VALUE = "extraction"
EXPECTED_IDENTITY = "uid=65532 gid=65532"
EXPECTED_VERSION = "9.1"
COMMAND_TIMEOUT = 120
INSPECT_TIMEOUT = 30
CLEANUP_TIMEOUT = 60
STARTUP_TIMEOUT = 60
FRAME_WIDTH = 32
FRAME_HEIGHT = 24
FRAME_COLORS = [(255, 0, 0), (0, 255, 0), (0, 0, 255), (255, 255, 0)]
RECEIPT_FIELDS = {"bucket", "key", "frameCount", "archiveSizeBytes", "processingDurationMs"}
CONTAINER_NAME = re.compile(r"^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,127}$")
KUBERNETES_NAME = re.compile(r"^[a-z0-9]([-a-z0-9]{0,61}[a-z0-9])?$")
KIND_CONTEXT = re.compile(r"^kind-[a-z0-9]([-a-z0-9]{0,61}[a-z0-9])?$")
PNG_SIGNATURE = b"\x89PNG\r\n\x1a\n"
MATROSKA_MAGIC = b"\x1a\x45\xdf\xa3"
JPEG_FRAME_MARKERS = {0xC0, 0xC1, 0xC2, 0xC3, 0xC5, 0xC6, 0xC7, 0xC9, 0xCA, 0xCB, 0xCD, 0xCE, 0xCF}


class ValidationError(Exception):
    pass


class UsageError(Exception):
    pass


class Interrupted(BaseException):
    pass


def run_process(command, input_bytes=None, timeout=COMMAND_TIMEOUT):
    return subprocess.run(command, input=b"" if input_bytes is None else input_bytes, capture_output=True, timeout=timeout, check=False)


def text(data):
    return data.decode("utf-8", errors="replace").strip()


def raise_interrupted(signum, frame):
    raise Interrupted(signal.Signals(signum).name)


@contextmanager
def interruptible():
    previous = {sig: signal.signal(sig, raise_interrupted) for sig in (signal.SIGINT, signal.SIGTERM)}
    try:
        yield
    finally:
        for sig, handler in previous.items():
            signal.signal(sig, handler)


@contextmanager
def shielded():
    received = []
    previous = {sig: signal.signal(sig, lambda signum, frame: received.append(signum)) for sig in (signal.SIGINT, signal.SIGTERM)}
    try:
        yield
    finally:
        for sig, handler in previous.items():
            signal.signal(sig, handler)
    if received:
        raise Interrupted(signal.Signals(received[0]).name)


def png_chunk(kind, data):
    return struct.pack(">I", len(data)) + kind + data + struct.pack(">I", zlib.crc32(kind + data) & 0xFFFFFFFF)


def solid_png(color, width=FRAME_WIDTH, height=FRAME_HEIGHT):
    row = b"\x00" + bytes(color) * width
    header = struct.pack(">IIBBBBB", width, height, 8, 2, 0, 0, 0)
    return PNG_SIGNATURE + png_chunk(b"IHDR", header) + png_chunk(b"IDAT", zlib.compress(row * height)) + png_chunk(b"IEND", b"")


def png_dimensions(data):
    if not data.startswith(PNG_SIGNATURE) or len(data) < 33:
        raise ValidationError("Imagem PNG sem assinatura válida.")
    length, kind = struct.unpack(">I4s", data[8:16])
    body = data[16:16 + length]
    crc = struct.unpack(">I", data[16 + length:20 + length])[0]
    if kind != b"IHDR" or length != 13 or zlib.crc32(kind + body) & 0xFFFFFFFF != crc:
        raise ValidationError("Cabeçalho IHDR do PNG inválido.")
    if not data.endswith(png_chunk(b"IEND", b"")):
        raise ValidationError("PNG sem bloco IEND final.")
    return struct.unpack(">II", body[:8])


def jpeg_dimensions(data):
    if not data.startswith(b"\xff\xd8") or not data.rstrip(b"\x00").endswith(b"\xff\xd9"):
        raise ValidationError("Imagem JPEG sem marcadores SOI/EOI.")
    position = 2
    while position + 4 <= len(data):
        if data[position] != 0xFF:
            raise ValidationError("Estrutura de segmentos JPEG inválida.")
        marker = data[position + 1]
        if marker == 0xFF:
            position += 1
            continue
        length = struct.unpack(">H", data[position + 2:position + 4])[0]
        if marker in JPEG_FRAME_MARKERS:
            if length < 7 or position + 9 > len(data):
                raise ValidationError("Segmento SOF do JPEG truncado.")
            height, width = struct.unpack(">HH", data[position + 5:position + 9])
            return width, height
        if marker == 0xDA:
            break
        position += 2 + length
    raise ValidationError("JPEG sem segmento SOF.")


def validate_archive(data, image_format, count):
    try:
        archive = zipfile.ZipFile(io.BytesIO(data))
    except zipfile.BadZipFile as error:
        raise ValidationError(f"ZIP ilegível: {error}") from error
    with archive:
        damaged = archive.testzip()
        if damaged is not None:
            raise ValidationError(f"CRC inválido na entrada {damaged}.")
        expected = [f"segment-0001/frame-{index:06d}.{image_format}" for index in range(1, count + 1)]
        names = archive.namelist()
        if names != expected:
            raise ValidationError(f"Entradas do ZIP {names}, esperado {expected}.")
        measure = png_dimensions if image_format == "png" else jpeg_dimensions
        for name in names:
            if measure(archive.read(name)) != (FRAME_WIDTH, FRAME_HEIGHT):
                raise ValidationError(f"Dimensões inesperadas em {name}.")


def validate_receipt(stdout, bucket, key, version, frames, archive):
    if not stdout.endswith(b"\n") or stdout.count(b"\n") != 1:
        raise ValidationError("O recibo deve ser uma única linha JSON.")
    try:
        receipt = json.loads(stdout)
    except json.JSONDecodeError as error:
        raise ValidationError(f"Recibo JSON inválido: {error}") from error
    expected_fields = RECEIPT_FIELDS | ({"versionId"} if version else set())
    if not isinstance(receipt, dict) or set(receipt) != expected_fields:
        raise ValidationError(f"Campos do recibo {sorted(receipt) if isinstance(receipt, dict) else receipt}, esperado {sorted(expected_fields)}.")
    expected = {"bucket": bucket, "key": key, "frameCount": frames, "archiveSizeBytes": len(archive)}
    if version:
        expected["versionId"] = version
    for field, value in expected.items():
        if receipt[field] != value or type(receipt[field]) is not type(value):
            raise ValidationError(f"Recibo com {field}={receipt[field]!r}, esperado {value!r}.")
    duration = receipt["processingDurationMs"]
    if type(duration) is not int or duration < 0:
        raise ValidationError("processingDurationMs deve ser inteiro não negativo.")


def validate_logs(stderr, event):
    events = []
    for line in stderr.splitlines():
        if not line.strip():
            continue
        try:
            entry = json.loads(line)
        except json.JSONDecodeError as error:
            raise ValidationError(f"Log do worker não é JSON: {text(line)[:200]}") from error
        if not isinstance(entry, dict) or not {"level", "message", "service.name"} <= set(entry):
            raise ValidationError("Log do worker sem campos level, message e service.name.")
        events.append(entry.get("event"))
    if event not in events:
        raise ValidationError(f"Evento {event} ausente dos logs do worker.")


class ExecTransport:
    def __init__(self, prefix, runner=run_process):
        self.prefix = list(prefix)
        self.runner = runner

    def run(self, command, input_bytes=None, timeout=COMMAND_TIMEOUT):
        result = self.runner([*self.prefix, *command], input_bytes, timeout)
        if self.prefix[0] == "kubectl" and result.returncode > 0:
            trailer = f"command terminated with exit code {result.returncode}\n".encode()
            if result.stderr.endswith(trailer):
                return subprocess.CompletedProcess(result.args, result.returncode, result.stdout, result.stderr[:-len(trailer)])
        return result


class ExtractionValidator:
    def __init__(self, transport, run_id=None):
        self.transport = transport
        self.run_id = run_id or uuid.uuid4().hex[:12]
        if not re.fullmatch(r"[a-zA-Z0-9-]+", self.run_id):
            raise UsageError("Identificador de validação inválido.")
        self.smoke_root = SMOKE_ROOT + "/" + self.run_id
        self.workspace = self.smoke_root + "/scratch"
        self.source = ("smoke-videos", f"{self.run_id}/video.mkv", "v1")
        self.invalid_source = ("smoke-videos", f"{self.run_id}/invalido.mkv", "v1")
        self.archive_bucket = "smoke-archives"

    def archive_key(self, name):
        return f"{self.run_id}/{name}.zip"

    def execute(self, command, input_bytes=None, description="comando"):
        result = self.transport.run(command, input_bytes)
        if result.returncode != 0:
            raise ValidationError(f"Falha ao {description} (código {result.returncode}): {text(result.stderr)[:500]}")
        return result

    def expect_failure(self, command, description, input_bytes=None):
        result = self.transport.run(command, input_bytes)
        if result.returncode == 0:
            raise ValidationError(f"{description} deveria falhar.")
        if result.stdout:
            raise ValidationError(f"{description} escreveu recibo ou dados na saída.")
        return result

    def storage(self, operation, reference):
        bucket, key, version = reference
        command = [WORKER, "local-storage", operation, "--bucket", bucket, "--key", key]
        return command + (["--version", version] if version else [])

    def extract_command(self, archive_key, mode, image_format, segment, source=None, version=None):
        bucket, key, source_version = source or self.source
        command = [WORKER, "local-extract", "--source-bucket", bucket, "--source-key", key, "--source-version", source_version,
                   "--archive-bucket", self.archive_bucket, "--archive-key", archive_key]
        if version:
            command += ["--archive-version", version]
        command += ["--mode", mode]
        if mode == "sampling":
            command += ["--frame-interval", "500ms"]
        return command + ["--image-format", image_format, "--segment", segment, "--ffmpeg", FFMPEG, "--ffprobe", FFPROBE,
                          "--workspace", self.workspace, "--max-input-bytes", "16777216", "--max-frames", "100", "--timeout", "90s"]

    def archive(self, key, version=None):
        return self.execute(self.storage("get-archive", (self.archive_bucket, key, version)), description=f"recuperar ZIP {key}").stdout

    def assert_archive_absent(self, key):
        result = self.transport.run(self.storage("get-archive", (self.archive_bucket, key, None)))
        if result.returncode == 0:
            raise ValidationError(f"ZIP {key} publicado apesar da falha.")

    def run(self):
        try:
            self.check_identity()
            self.check_versions()
            self.execute(["/bin/mkdir", "-p", self.workspace], description="criar workspace")
            video = self.make_video()
            self.import_source(self.source, video)
            sampling = self.check_sampling()
            self.check_all_frames()
            self.check_conflict(sampling)
            self.check_failures()
            self.check_workspace_empty()
        finally:
            result = self.transport.run(["/bin/rm", "-rf", self.smoke_root], timeout=CLEANUP_TIMEOUT)
            if result.returncode != 0:
                raise ValidationError(f"Falha ao remover {self.smoke_root}: {text(result.stderr)[:300]}")
        print("Extração real validada: PNG/JPEG, recibos, ZIPs, conflito, falhas sem publicação e workspace limpo.", flush=True)

    def check_identity(self):
        identity = text(self.execute(["/usr/bin/id"], description="consultar identidade").stdout)
        if not identity.startswith(EXPECTED_IDENTITY):
            raise ValidationError(f"Identidade {identity!r}, esperado {EXPECTED_IDENTITY}.")

    def check_versions(self):
        for name, path in (("ffmpeg", FFMPEG), ("ffprobe", FFPROBE)):
            first = text(self.execute([path, "-hide_banner", "-version"], description=f"consultar {name}").stdout).splitlines()
            if not first or not re.match(rf"^{name} version {re.escape(EXPECTED_VERSION)}(?![0-9])", first[0]):
                raise ValidationError(f"Versão inesperada de {name}: {first[:1]}.")

    def make_video(self):
        frames = b"".join(solid_png(color) for color in FRAME_COLORS)
        command = [FFMPEG, "-nostdin", "-v", "error", "-f", "image2pipe", "-framerate", "4", "-c:v", "png", "-i", "pipe:0",
                   "-c:v", "ffv1", "-f", "matroska", "pipe:1"]
        video = self.execute(command, frames, "gerar vídeo FFV1 no runtime").stdout
        if not video.startswith(MATROSKA_MAGIC):
            raise ValidationError("Vídeo gerado não é Matroska.")
        return video

    def import_source(self, reference, data):
        result = self.execute(self.storage("import-source", reference), data, "importar vídeo")
        if result.stdout:
            raise ValidationError("Importação escreveu dados na saída.")
        exported = self.execute(self.storage("get-source", reference), description="recuperar vídeo").stdout
        if exported != data:
            raise ValidationError("Vídeo recuperado difere do importado.")

    def check_sampling(self):
        key, version = self.archive_key("amostragem"), "zip-v1"
        result = self.execute(self.extract_command(key, "sampling", "png", "0s:1s", version=version), description="extrair amostragem PNG")
        validate_logs(result.stderr, "worker.command.succeeded")
        archive = self.archive(key, version)
        validate_receipt(result.stdout, self.archive_bucket, key, version, 2, archive)
        validate_archive(archive, "png", 2)
        return archive

    def check_all_frames(self):
        key = self.archive_key("todos")
        result = self.execute(self.extract_command(key, "all_frames", "jpeg", "0s:1s"), description="extrair todos os frames JPEG")
        archive = self.archive(key)
        validate_receipt(result.stdout, self.archive_bucket, key, None, 4, archive)
        validate_archive(archive, "jpeg", 4)

    def check_conflict(self, previous):
        key, version = self.archive_key("amostragem"), "zip-v1"
        self.expect_failure(self.extract_command(key, "all_frames", "jpeg", "0s:1s", version=version), "Extração com destino ocupado")
        if self.archive(key, version) != previous:
            raise ValidationError("Conflito alterou o ZIP existente.")

    def check_failures(self):
        beyond = self.archive_key("alem-do-fim")
        self.expect_failure(self.extract_command(beyond, "sampling", "png", "0s:5s"), "Trecho além do fim")
        self.assert_archive_absent(beyond)
        self.import_source(self.invalid_source, b"framoryx-video-invalido" * 64)
        invalid = self.archive_key("video-invalido")
        self.expect_failure(self.extract_command(invalid, "sampling", "png", "0s:1s", source=self.invalid_source), "Vídeo inválido")
        self.assert_archive_absent(invalid)
        default = self.archive_key("perfil-padrao")
        result = self.expect_failure(["/usr/bin/env", "FRAMORYX_PROFILE=default", *self.extract_command(default, "sampling", "png", "0s:1s")],
                                     "Perfil padrão")
        validate_logs(result.stderr, "worker.command.failed")
        self.assert_archive_absent(default)

    def check_workspace_empty(self):
        listing = text(self.execute(["/bin/ls", "-A", self.workspace], description="listar workspace").stdout)
        if listing:
            raise ValidationError(f"Workspace não ficou vazio: {listing.split()}")


class DockerBackend:
    def __init__(self, image, name=None, runner=run_process):
        if not image:
            raise UsageError("Informe a imagem com --image.")
        self.image = image
        self.name = name or f"framoryx-extraction-{uuid.uuid4().hex}"
        if not CONTAINER_NAME.match(self.name):
            raise UsageError(f"Nome de container inválido: {self.name}")
        self.runner = runner
        self.owned = False

    def exists(self):
        result = self.runner(["docker", "container", "inspect", "--format", "{{.Id}}", self.name], None, INSPECT_TIMEOUT)
        if result.returncode == 0:
            return True
        if "no such" in text(result.stderr).lower():
            return False
        raise ValidationError(f"Não foi possível consultar o Docker: {text(result.stderr)[:300]}")

    def start(self):
        if self.exists():
            raise ValidationError(f"O container {self.name} já existe e não será alterado.")
        self.owned = True
        command = ["docker", "run", "--detach", "--name", self.name, "--label", f"{LABEL_KEY}={LABEL_VALUE}",
                   "--read-only", "--network", "none", "--cap-drop", "ALL", "--security-opt", "no-new-privileges:true",
                   "--user", "65532:65532", "--tmpfs", "/tmp:uid=65532,gid=65532,mode=0700,size=128m",
                   "--env", "FRAMORYX_PROFILE=local", "--env", f"FRAMORYX_LOCAL_STORAGE_ROOT={STORAGE_ROOT}", self.image]
        result = self.runner(command, None, COMMAND_TIMEOUT)
        if result.returncode != 0:
            raise ValidationError(f"Falha ao iniciar o container: {text(result.stderr)[:500]}")
        deadline = time.monotonic() + STARTUP_TIMEOUT
        while True:
            state = self.runner(["docker", "container", "inspect", "--format", "{{.State.Running}}", self.name], None, INSPECT_TIMEOUT)
            if state.returncode == 0 and text(state.stdout) == "true":
                return ExecTransport(["docker", "exec", "-i", self.name], self.runner)
            if time.monotonic() >= deadline:
                raise ValidationError("O container de validação não ficou em execução.")
            time.sleep(0.5)

    def cleanup(self):
        if not self.owned:
            return
        with shielded():
            label = self.runner(["docker", "container", "inspect", "--format", "{{index .Config.Labels \"" + LABEL_KEY + "\"}}", self.name],
                                None, INSPECT_TIMEOUT)
            if label.returncode != 0:
                if "no such" in text(label.stderr).lower():
                    self.owned = False
                    return
                raise ValidationError(f"Não foi possível consultar o container {self.name}: {text(label.stderr)[:300]}")
            if text(label.stdout) != LABEL_VALUE:
                raise ValidationError(f"O container {self.name} não possui o rótulo de validação; remoção recusada.")
            removed = self.runner(["docker", "rm", "--force", "--volumes", self.name], None, CLEANUP_TIMEOUT)
            if removed.returncode != 0:
                raise ValidationError(f"Falha ao remover o container {self.name}: {text(removed.stderr)[:300]}")
            if self.exists():
                raise ValidationError(f"O container {self.name} continua existindo após a remoção.")
            self.owned = False


class KubernetesBackend:
    def __init__(self, context, namespace, pod, runner=run_process):
        if not context or not KIND_CONTEXT.match(context):
            raise UsageError("O backend Kubernetes aceita somente contexto kind- explícito.")
        if not namespace or not KUBERNETES_NAME.match(namespace):
            raise UsageError("Namespace Kubernetes inválido.")
        if not pod or not KUBERNETES_NAME.match(pod):
            raise UsageError("Pod Kubernetes inválido.")
        self.base = ["kubectl", "--context", context, "--namespace", namespace]
        self.pod = pod
        self.runner = runner

    def transport(self):
        phase = self.runner([*self.base, "get", "pod", self.pod, "--output", "jsonpath={.status.phase}"], None, INSPECT_TIMEOUT)
        if phase.returncode != 0 or text(phase.stdout) != "Running":
            raise ValidationError(f"Pod {self.pod} indisponível: {text(phase.stdout) or text(phase.stderr)[:300]}")
        return ExecTransport([*self.base, "exec", "-i", self.pod, "-c", "worker", "--"], self.runner)


def parse_args(argv):
    parser = argparse.ArgumentParser(description="Validar a extração real dentro da imagem do worker.")
    parser.add_argument("--backend", choices=["docker", "kubernetes"], required=True)
    parser.add_argument("--image")
    parser.add_argument("--container-name")
    parser.add_argument("--context")
    parser.add_argument("--namespace")
    parser.add_argument("--pod")
    args = parser.parse_args(argv)
    if args.backend == "docker" and (args.context or args.namespace or args.pod):
        parser.error("--context, --namespace e --pod pertencem ao backend kubernetes.")
    if args.backend == "kubernetes" and (args.image or args.container_name):
        parser.error("--image e --container-name pertencem ao backend docker.")
    return args


def validate(args, runner):
    if args.backend == "kubernetes":
        ExtractionValidator(KubernetesBackend(args.context, args.namespace, args.pod, runner).transport()).run()
        return
    backend = DockerBackend(args.image, args.container_name, runner)
    try:
        ExtractionValidator(backend.start()).run()
    finally:
        backend.cleanup()


def describe(error):
    messages = [str(error) or type(error).__name__]
    context = error.__context__
    while context is not None:
        messages.append(str(context) or type(context).__name__)
        context = context.__context__
    return " | ".join(messages)


def main(argv=None, runner=run_process):
    args = parse_args(argv)
    try:
        with interruptible():
            validate(args, runner)
    except Interrupted as error:
        print(f"Validação interrompida por {error}; recursos próprios removidos.", file=sys.stderr, flush=True)
        return 130
    except UsageError as error:
        print(str(error), file=sys.stderr, flush=True)
        return 2
    except (ValidationError, subprocess.TimeoutExpired, OSError) as error:
        print(f"Validação de extração reprovada: {describe(error)}", file=sys.stderr, flush=True)
        return 1
    return 0


if __name__ == "__main__":
    sys.exit(main())
