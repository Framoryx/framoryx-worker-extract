import importlib.util
import io
import json
import os
import signal
import struct
import subprocess
import unittest
import zipfile
import zlib
from contextlib import redirect_stderr, redirect_stdout
from pathlib import Path
from unittest.mock import patch


ROOT = Path(__file__).resolve().parents[2]
SPEC = importlib.util.spec_from_file_location("extraction_check", ROOT / "scripts/ci/check-extraction.py")
SMOKE = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(SMOKE)


def completed(command, returncode=0, stdout=b"", stderr=b""):
    return subprocess.CompletedProcess(command, returncode, stdout, stderr)


def minimal_jpeg(width, height):
    sof = struct.pack(">HBHHB", 11, 8, height, width, 1) + b"\x01\x11\x00"
    return b"\xff\xd8" + b"\xff\xc0" + sof + b"\xff\xda\x00\x02" + b"\x00" * 8 + b"\xff\xd9"


def log_line(event):
    return json.dumps({"level": "INFO", "message": "teste", "service.name": "framoryx-worker-extract", "event": event}).encode() + b"\n"


def option(command, name):
    return command[command.index(name) + 1] if name in command else None


class FakeWorker:
    def __init__(self):
        self.sources = {}
        self.archives = {}
        self.workspace = []
        self.identity = b"uid=65532 gid=65532 groups=65532\n"
        self.overwrite_conflicts = False
        self.publish_on_failure = False
        self.leave_workspace_file = False

    def handle(self, command, input_bytes):
        if command == ["/usr/bin/id"]:
            return completed(command, stdout=self.identity)
        if command[0] in (SMOKE.FFMPEG, SMOKE.FFPROBE) and command[1:] == ["-hide_banner", "-version"]:
            return completed(command, stdout=f"{Path(command[0]).name} version 9.1 Copyright\nbuilt\n".encode())
        if command[:2] == ["/bin/rm", "-rf"]:
            self.workspace = []
            return completed(command)
        if command[:2] == ["/bin/mkdir", "-p"]:
            return completed(command)
        if command[:2] == ["/bin/ls", "-A"]:
            return completed(command, stdout="\n".join(self.workspace).encode())
        if command[0] == SMOKE.FFMPEG and "image2pipe" in command:
            if input_bytes.count(SMOKE.PNG_SIGNATURE) != 4:
                return completed(command, 1, stderr=b"entrada inesperada")
            return completed(command, stdout=SMOKE.MATROSKA_MAGIC + zlib.compress(input_bytes))
        if command[:2] == ["/usr/bin/env", "FRAMORYX_PROFILE=default"]:
            if self.publish_on_failure:
                self.archives[(option(command, "--archive-bucket"), option(command, "--archive-key"), None)] = b"parcial"
            return completed(command, 1, stderr=log_line("worker.command.failed"))
        if command[0] == SMOKE.WORKER and command[1] == "local-storage":
            return self.storage(command, input_bytes)
        if command[0] == SMOKE.WORKER and command[1] == "local-extract":
            return self.extract(command)
        return completed(command, 127, stderr=b"comando desconhecido")

    def storage(self, command, input_bytes):
        reference = (option(command, "--bucket"), option(command, "--key"), option(command, "--version"))
        operation = command[2]
        if operation == "import-source":
            if reference in self.sources and self.sources[reference] != input_bytes:
                return completed(command, 1, stderr=log_line("storage.command.failed"))
            self.sources[reference] = input_bytes
            return completed(command)
        store = self.sources if operation == "get-source" else self.archives
        if reference not in store:
            return completed(command, 1, stderr=log_line("storage.command.failed"))
        return completed(command, stdout=store[reference])

    def extract(self, command):
        source = (option(command, "--source-bucket"), option(command, "--source-key"), option(command, "--source-version"))
        destination = (option(command, "--archive-bucket"), option(command, "--archive-key"), option(command, "--archive-version"))
        fail = completed(command, 1, stderr=log_line("worker.command.failed"))
        if self.leave_workspace_file:
            self.workspace = ["source.video"]
        video = self.sources.get(source)
        start, end = option(command, "--segment").split(":")
        if video is None or not video.startswith(SMOKE.MATROSKA_MAGIC) or end != "1s":
            if self.publish_on_failure:
                self.archives[destination] = b"parcial"
            return fail
        image_format = option(command, "--image-format")
        frames = 2 if option(command, "--mode") == "sampling" else 4
        buffer = io.BytesIO()
        with zipfile.ZipFile(buffer, "w") as archive:
            for index in range(1, frames + 1):
                data = SMOKE.solid_png((index, 0, 0)) if image_format == "png" else minimal_jpeg(32, 24)
                archive.writestr(f"segment-0001/frame-{index:06d}.{image_format}", data)
        body = buffer.getvalue()
        if destination in self.archives and self.archives[destination] != body and not self.overwrite_conflicts:
            return fail
        self.archives[destination] = body
        receipt = {"bucket": destination[0], "key": destination[1], "frameCount": frames, "archiveSizeBytes": len(body), "processingDurationMs": 12}
        if destination[2]:
            receipt["versionId"] = destination[2]
        return completed(command, stdout=json.dumps(receipt).encode() + b"\n", stderr=log_line("worker.command.succeeded"))


class FakeDocker:
    def __init__(self, worker=None):
        self.worker = worker or FakeWorker()
        self.containers = {}
        self.calls = []
        self.remove_fails = False
        self.interrupt_on = None
        self.signal_on = None
        self.timeout_on = None

    def __call__(self, command, input_bytes=None, timeout=None):
        self.calls.append(list(command))
        if timeout is None or timeout <= 0:
            raise AssertionError("subprocesso sem timeout")
        if command[0] == "kubectl":
            return self.kubectl(command, input_bytes)
        if command[:3] == ["docker", "container", "inspect"]:
            name, fmt = command[-1], command[4]
            if name not in self.containers:
                return completed(command, 1, stderr=f"Error: No such container: {name}".encode())
            if fmt == "{{.State.Running}}":
                return completed(command, stdout=b"true\n")
            if "Labels" in fmt:
                return completed(command, stdout=self.containers[name].encode() + b"\n")
            return completed(command, stdout=b"id\n")
        if command[:2] == ["docker", "run"]:
            name = option(command, "--name")
            self.containers[name] = option(command, "--label").split("=", 1)[1]
            return completed(command, stdout=b"id\n")
        if command[:2] == ["docker", "rm"]:
            if self.remove_fails:
                return completed(command, 1, stderr=b"falha simulada")
            self.containers.pop(command[-1], None)
            return completed(command)
        if command[:3] == ["docker", "exec", "-i"]:
            return self.exec(command[4:], input_bytes)
        raise AssertionError(f"comando inesperado: {command}")

    def exec(self, command, input_bytes):
        if self.interrupt_on and self.interrupt_on in command:
            raise SMOKE.Interrupted("SIGINT")
        if self.signal_on and self.signal_on in command:
            os.kill(os.getpid(), signal.SIGTERM)
        if self.timeout_on and self.timeout_on in command:
            raise subprocess.TimeoutExpired(command, 1)
        return self.worker.handle(command, input_bytes)

    def kubectl(self, command, input_bytes):
        verb = command[5]
        if verb == "get":
            return completed(command, stdout=b"Running")
        if verb == "exec":
            result = self.exec(command[command.index("--") + 1:], input_bytes)
            if result.returncode > 0:
                result.stderr += f"command terminated with exit code {result.returncode}\n".encode()
            return result
        raise AssertionError(f"kubectl inesperado: {command}")

    def docker_verbs(self, verb):
        return [call for call in self.calls if call[:2] == ["docker", verb]]


class ExtractionSmokeTests(unittest.TestCase):
    def run_main(self, argv, runner):
        output, errors = io.StringIO(), io.StringIO()
        with redirect_stdout(output), redirect_stderr(errors):
            code = SMOKE.main(argv, runner)
        return code, output.getvalue() + errors.getvalue()

    def test_docker_success_uses_isolated_container_and_removes_it(self):
        fake = FakeDocker()
        code, output = self.run_main(["--backend", "docker", "--image", "worker:teste"], fake)
        self.assertEqual(code, 0, output)
        run = fake.docker_verbs("run")
        self.assertEqual(len(run), 1)
        name = option(run[0], "--name")
        self.assertRegex(name, r"^framoryx-extraction-[0-9a-f]{32}$")
        for flag in ["--read-only", "--detach"]:
            self.assertIn(flag, run[0])
        expected = {"--network": "none", "--cap-drop": "ALL", "--security-opt": "no-new-privileges:true", "--user": "65532:65532",
                    "--tmpfs": "/tmp:uid=65532,gid=65532,mode=0700,size=128m", "--label": "framoryx.validation=extraction"}
        for flag, value in expected.items():
            self.assertEqual(option(run[0], flag), value)
        self.assertEqual(run[0][-1], "worker:teste")
        self.assertNotIn("--publish", run[0])
        self.assertNotIn("--volume", run[0])
        self.assertNotIn("--entrypoint", run[0])
        self.assertEqual(fake.docker_verbs("rm"), [["docker", "rm", "--force", "--volumes", name]])
        self.assertEqual(fake.containers, {})

    def test_preexisting_container_is_refused_and_preserved(self):
        fake = FakeDocker()
        fake.containers["alheio"] = "outro"
        code, _ = self.run_main(["--backend", "docker", "--image", "worker:teste", "--container-name", "alheio"], fake)
        self.assertEqual(code, 1)
        self.assertEqual(fake.docker_verbs("run"), [])
        self.assertEqual(fake.docker_verbs("rm"), [])
        self.assertEqual(fake.containers, {"alheio": "outro"})

    def test_validation_failure_still_removes_own_container(self):
        fake = FakeDocker()
        fake.worker.identity = b"uid=0(root) gid=0(root)\n"
        code, output = self.run_main(["--backend", "docker", "--image", "worker:teste", "--container-name", "proprio"], fake)
        self.assertEqual(code, 1)
        self.assertIn("Identidade", output)
        self.assertEqual(fake.docker_verbs("rm"), [["docker", "rm", "--force", "--volumes", "proprio"]])
        self.assertEqual(fake.containers, {})

    def test_cleanup_failure_fails_validation(self):
        fake = FakeDocker()
        fake.remove_fails = True
        code, output = self.run_main(["--backend", "docker", "--image", "worker:teste", "--container-name", "proprio"], fake)
        self.assertEqual(code, 1)
        self.assertIn("Falha ao remover o container", output)

    def test_cleanup_failure_is_reported_with_validation_error(self):
        fake = FakeDocker()
        fake.remove_fails = True
        fake.worker.identity = b"uid=0\n"
        code, output = self.run_main(["--backend", "docker", "--image", "worker:teste"], fake)
        self.assertEqual(code, 1)
        self.assertIn("Falha ao remover", output)
        self.assertIn("Identidade", output)

    def test_label_mismatch_refuses_removal(self):
        fake = FakeDocker()
        original = fake.worker.handle

        def relabel(command, input_bytes):
            for name in fake.containers:
                fake.containers[name] = "outro"
            return original(command, input_bytes)

        fake.worker.handle = relabel
        code, output = self.run_main(["--backend", "docker", "--image", "worker:teste"], fake)
        self.assertEqual(code, 1)
        self.assertIn("remoção recusada", output)
        self.assertEqual(fake.docker_verbs("rm"), [])

    def test_interruption_triggers_cleanup(self):
        fake = FakeDocker()
        fake.interrupt_on = "local-extract"
        code, _ = self.run_main(["--backend", "docker", "--image", "worker:teste"], fake)
        self.assertEqual(code, 130)
        self.assertEqual(len(fake.docker_verbs("rm")), 1)
        self.assertEqual(fake.containers, {})

    def test_real_sigterm_triggers_cleanup_and_restores_handlers(self):
        previous = signal.getsignal(signal.SIGTERM)
        fake = FakeDocker()
        fake.signal_on = "/usr/bin/id"
        code, output = self.run_main(["--backend", "docker", "--image", "worker:teste"], fake)
        self.assertEqual(code, 130, output)
        self.assertIn("SIGTERM", output)
        self.assertEqual(fake.containers, {})
        self.assertIs(signal.getsignal(signal.SIGTERM), previous)

    def test_command_timeout_fails_and_cleans_up(self):
        fake = FakeDocker()
        fake.timeout_on = "image2pipe"
        code, _ = self.run_main(["--backend", "docker", "--image", "worker:teste"], fake)
        self.assertEqual(code, 1)
        self.assertEqual(fake.containers, {})

    def test_detects_worker_contract_violations(self):
        for attribute in ["overwrite_conflicts", "publish_on_failure", "leave_workspace_file"]:
            with self.subTest(attribute=attribute):
                fake = FakeDocker()
                setattr(fake.worker, attribute, True)
                code, _ = self.run_main(["--backend", "docker", "--image", "worker:teste"], fake)
                self.assertEqual(code, 1)
                self.assertEqual(fake.containers, {})

    def test_kubernetes_uses_explicit_kind_context_without_mutations(self):
        fake = FakeDocker()
        code, output = self.run_main(["--backend", "kubernetes", "--context", "kind-framoryx", "--namespace", "framoryx-worker", "--pod", "worker-abc"], fake)
        self.assertEqual(code, 0, output)
        self.assertTrue(fake.calls)
        for call in fake.calls:
            self.assertEqual(call[:5], ["kubectl", "--context", "kind-framoryx", "--namespace", "framoryx-worker"])
            self.assertIn(call[5], {"get", "exec"})
            if call[5] == "exec":
                self.assertEqual(call[5:11], ["exec", "-i", "worker-abc", "-c", "worker", "--"])
                self.assertNotIn("-t", call)
        self.assertEqual(fake.containers, {})

    def test_kubernetes_rejects_non_local_contexts(self):
        for context in ["producao", "kind-", "kind-Maiusculo", "arn:aws:eks:kind-x", ""]:
            with self.subTest(context=context):
                fake = FakeDocker()
                code, _ = self.run_main(["--backend", "kubernetes", "--context", context, "--namespace", "ns", "--pod", "pod"], fake)
                self.assertEqual(code, 2)
                self.assertEqual(fake.calls, [])

    def test_transport_removes_only_matching_final_kubectl_exit_trailer(self):
        log = log_line("worker.command.failed")
        trailer = b"command terminated with exit code 1\n"
        cases = [
            ("kubectl", 1, log + trailer, log),
            ("kubectl", 2, log + b"command terminated with exit code 2\n", log),
            ("docker", 1, log + trailer, log + trailer),
            ("kubectl", 0, log + trailer, log + trailer),
            ("kubectl", 2, log + trailer, log + trailer),
            ("kubectl", 1, trailer + log, trailer + log),
            ("kubectl", 1, log + b"erro adicional\n" + trailer, log + b"erro adicional\n"),
        ]
        for backend, code, stderr, expected in cases:
            with self.subTest(backend=backend, code=code, stderr=stderr):
                transport = SMOKE.ExecTransport([backend], lambda command, data, timeout: completed(command, code, b"bytes", stderr))
                result = transport.run(["worker"])
                self.assertEqual(result.returncode, code)
                self.assertEqual(result.stdout, b"bytes")
                self.assertEqual(result.stderr, expected)

    def test_kubernetes_requires_running_pod(self):
        fake = FakeDocker()
        fake.kubectl = lambda command, input_bytes: completed(command, stdout=b"Pending")
        code, _ = self.run_main(["--backend", "kubernetes", "--context", "kind-x", "--namespace", "ns", "--pod", "pod"], fake)
        self.assertEqual(code, 1)

    def test_rejects_mixed_backend_arguments(self):
        for argv in [["--backend", "docker", "--image", "i", "--pod", "p"], ["--backend", "kubernetes", "--context", "kind-x", "--namespace", "n", "--pod", "p", "--image", "i"]]:
            with self.subTest(argv=argv), redirect_stderr(io.StringIO()), self.assertRaises(SystemExit) as raised:
                SMOKE.main(argv, FakeDocker())
            self.assertEqual(raised.exception.code, 2)

    def test_docker_requires_image_and_valid_name(self):
        for argv in [["--backend", "docker"], ["--backend", "docker", "--image", "i", "--container-name", "nome inválido"]]:
            with self.subTest(argv=argv):
                fake = FakeDocker()
                code, _ = self.run_main(argv, fake)
                self.assertEqual(code, 2)
                self.assertEqual(fake.calls, [])

    def test_run_process_always_sets_timeout(self):
        with patch.object(SMOKE.subprocess, "run", return_value=completed(["x"])) as run:
            SMOKE.run_process(["x"], b"dados")
        _, kwargs = run.call_args
        self.assertEqual(kwargs["timeout"], SMOKE.COMMAND_TIMEOUT)
        self.assertTrue(kwargs["capture_output"])
        self.assertEqual(kwargs["input"], b"dados")


class DecoderTests(unittest.TestCase):
    def test_generated_png_is_valid_solid_color(self):
        data = SMOKE.solid_png((10, 20, 30))
        self.assertEqual(SMOKE.png_dimensions(data), (32, 24))
        length = struct.unpack(">I", data[33:37])[0]
        rows = zlib.decompress(data[41:41 + length])
        self.assertEqual(rows, (b"\x00" + bytes((10, 20, 30)) * 32) * 24)

    def test_png_validation_rejects_corruption(self):
        data = bytearray(SMOKE.solid_png((1, 2, 3)))
        data[20] ^= 0xFF
        with self.assertRaises(SMOKE.ValidationError):
            SMOKE.png_dimensions(bytes(data))
        with self.assertRaises(SMOKE.ValidationError):
            SMOKE.png_dimensions(SMOKE.solid_png((1, 2, 3))[:-4])

    def test_jpeg_dimensions(self):
        self.assertEqual(SMOKE.jpeg_dimensions(minimal_jpeg(32, 24)), (32, 24))
        for data in [b"\xff\xd8\xff\xd9", minimal_jpeg(32, 24)[:-2], b"nao"]:
            with self.subTest(data=data[:8]), self.assertRaises(SMOKE.ValidationError):
                SMOKE.jpeg_dimensions(data)

    def archive(self, names, payload=None):
        buffer = io.BytesIO()
        with zipfile.ZipFile(buffer, "w") as archive:
            for name in names:
                archive.writestr(name, payload or SMOKE.solid_png((0, 0, 0)))
        return buffer.getvalue()

    def test_archive_validation(self):
        names = ["segment-0001/frame-000001.png", "segment-0001/frame-000002.png"]
        SMOKE.validate_archive(self.archive(names), "png", 2)
        cases = {
            "ordem": self.archive(list(reversed(names))),
            "quantidade": self.archive(names[:1]),
            "dimensão": self.archive(names, SMOKE.solid_png((0, 0, 0), 16, 16)),
            "não ZIP": b"PK-falso",
        }
        for name, data in cases.items():
            with self.subTest(name=name), self.assertRaises(SMOKE.ValidationError):
                SMOKE.validate_archive(data, "png", 2)
        damaged = bytearray(self.archive(names))
        offset = damaged.index(SMOKE.PNG_SIGNATURE) + 40
        damaged[offset] ^= 0xFF
        with self.assertRaises(SMOKE.ValidationError):
            SMOKE.validate_archive(bytes(damaged), "png", 2)

    def test_receipt_validation(self):
        archive = b"zip" * 10
        valid = {"bucket": "b", "key": "k", "frameCount": 2, "archiveSizeBytes": 30, "processingDurationMs": 0}
        SMOKE.validate_receipt(json.dumps(valid).encode() + b"\n", "b", "k", None, 2, archive)
        invalid = {
            "campo extra": dict(valid, extra=1),
            "versão ausente esperada": valid,
            "tamanho": dict(valid, archiveSizeBytes=29),
            "booleano": dict(valid, frameCount=True),
            "duração negativa": dict(valid, processingDurationMs=-1),
        }
        for name, receipt in invalid.items():
            version = "v1" if name == "versão ausente esperada" else None
            with self.subTest(name=name), self.assertRaises(SMOKE.ValidationError):
                SMOKE.validate_receipt(json.dumps(receipt).encode() + b"\n", "b", "k", version, 2, archive)
        with self.assertRaises(SMOKE.ValidationError):
            SMOKE.validate_receipt(json.dumps(valid).encode(), "b", "k", None, 2, archive)

    def test_log_validation(self):
        SMOKE.validate_logs(log_line("worker.command.succeeded"), "worker.command.succeeded")
        for stderr in [b"texto livre\n", json.dumps({"message": "x"}).encode(), log_line("outro")]:
            with self.subTest(stderr=stderr), self.assertRaises(SMOKE.ValidationError):
                SMOKE.validate_logs(stderr, "worker.command.succeeded")


if __name__ == "__main__":
    unittest.main()
