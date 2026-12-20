import importlib.util
import json
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch


ROOT = Path(__file__).resolve().parents[2]
SPEC = importlib.util.spec_from_file_location("compose_check", ROOT / "scripts/ci/check-compose.py")
COMPOSE = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(COMPOSE)


class GoReportTests(unittest.TestCase):
    def test_report_evidence(self):
        valid_package = {"Name": "stdlib", "Version": "1.26.11"}
        cases = {
            "válido": ({"Results": [{"Type": "gobinary", "Packages": [valid_package]}]}, 0),
            "raiz inválida": ([], 1),
            "sem resultados": ({}, 1),
            "resultados inválidos": ({"Results": {}}, 1),
            "resultados vazios": ({"Results": []}, 1),
            "resultado inválido": ({"Results": ["inválido"]}, 1),
            "tipo errado": ({"Results": [{"Type": "gomod", "Packages": [valid_package]}]}, 1),
            "sem pacotes": ({"Results": [{"Type": "gobinary", "Packages": None}]}, 1),
            "pacote inválido": ({"Results": [{"Type": "gobinary", "Packages": ["inválido"]}]}, 1),
            "sem stdlib": ({"Results": [{"Type": "gobinary", "Packages": [{"Name": "outro", "Version": "1.0.0"}]}]}, 1),
        }
        for name, (data, expected) in cases.items():
            with self.subTest(name=name), tempfile.TemporaryDirectory() as directory:
                path = Path(directory) / "report.json"
                path.write_text(json.dumps(data), encoding="utf-8")
                self.assertEqual(self.run_gate(path).returncode, expected)

    def test_invalid_versions(self):
        for version in [None, "", " ", "unknown", " UNKNOWN ", "(devel)", 123]:
            with self.subTest(version=version), tempfile.TemporaryDirectory() as directory:
                package = {"Name": "stdlib", "Version": version}
                path = Path(directory) / "report.json"
                path.write_text(json.dumps({"Results": [{"Type": "gobinary", "Packages": [package]}]}))
                self.assertEqual(self.run_gate(path).returncode, 1)

    def test_unreadable_reports(self):
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory) / "report.json"
            self.assertEqual(self.run_gate(path).returncode, 1)
            for content in ["", "{inválido"]:
                with self.subTest(content=content):
                    path.write_text(content, encoding="utf-8")
                    self.assertEqual(self.run_gate(path).returncode, 1)

    def test_ffmpeg_requires_os_package_evidence(self):
        from copy import deepcopy
        valid = {"Metadata": {"OS": {"Family": "alpine", "Name": "3.25.1"}}, "Results": [
            {"Type": "gobinary", "Packages": [{"Name": "stdlib", "Version": "1.26.12"}]},
            {"Class": "os-pkgs", "Type": "alpine", "Packages": [{"Name": "ffmpeg", "Version": "9.1-r0"}]},
        ]}
        invalid = []
        missing_os = deepcopy(valid)
        missing_os.pop("Metadata")
        invalid.append(missing_os)
        expired = deepcopy(valid)
        expired["Metadata"]["OS"]["EOSL"] = True
        invalid.append(expired)
        for packages in (None, [], ["inválido"], [{"Name": "ffmpeg", "Version": "9.0-r0"}], [{"Name": "outro", "Version": "9.1-r0"}]):
            changed = deepcopy(valid)
            changed["Results"][1]["Packages"] = packages
            invalid.append(changed)
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory) / "image.json"
            for index, data in enumerate([valid, *invalid]):
                with self.subTest(index=index):
                    path.write_text(json.dumps(data))
                    self.assertEqual(self.run_gate(path, "--require-ffmpeg", "9.1-r0").returncode, 0 if index == 0 else 1)

    def test_all_busybox_packages_must_have_the_fixed_version(self):
        from copy import deepcopy
        report = {"Metadata": {"OS": {"Family": "alpine", "Name": "3.25.1"}}, "Results": [
            {"Type": "gobinary", "Packages": [{"Name": "stdlib", "Version": "1.26.12"}]},
            {"Class": "os-pkgs", "Type": "alpine", "Packages": [
                {"Name": "ffmpeg", "Version": "9.1-r0"},
                *[{"Name": name, "Version": "1.38.0-r13"} for name in ("busybox", "busybox-binsh", "ssl_client")],
            ]},
        ]}
        variants = [report]
        for index in range(1, 4):
            stale = deepcopy(report)
            stale["Results"][1]["Packages"][index]["Version"] = "1.38.0-r9"
            variants.append(stale)
        missing = deepcopy(report)
        missing["Results"][1]["Packages"].pop()
        variants.append(missing)
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory) / "image.json"
            for index, data in enumerate(variants):
                with self.subTest(index=index):
                    path.write_text(json.dumps(data))
                    self.assertEqual(self.run_gate(path, "--require-ffmpeg", "9.1-r0", "--require-busybox", "1.38.0-r13").returncode, 0 if index == 0 else 1)

    def run_gate(self, path, *arguments):
        return subprocess.run([sys.executable, str(ROOT / "scripts/ci/check-go-report.py"), str(path), *arguments], capture_output=True, text=True)


class ComposeGateTests(unittest.TestCase):
    def test_rejected_or_invalid_otlp_response(self):
        cases = [
            ("metrics", "rejectedDataPoints", {"partialSuccess": {"rejectedDataPoints": "1"}}),
            ("traces", "rejectedSpans", {"partialSuccess": {"rejectedSpans": "1"}}),
            ("metrics", "rejectedDataPoints", []),
        ]
        for signal, field, response in cases:
            with self.subTest(signal=signal, response=response), patch.object(COMPOSE, "request_json", return_value=response):
                with self.assertRaises(RuntimeError):
                    COMPOSE.send_signal("http://localhost", signal, {}, field)

    def test_cleanup_runs_after_diagnostics_timeout(self):
        commands = []
        with tempfile.TemporaryDirectory() as directory:
            with patch.object(COMPOSE, "save_diagnostics", side_effect=subprocess.TimeoutExpired("diagnóstico", 1)):
                with patch.object(COMPOSE, "command", side_effect=lambda *args, **kwargs: commands.append(args)):
                    status = COMPOSE.finish_validation(["docker", "compose", "--project-name", "framoryx-validation-test"], Path(directory), 0)
            self.assertEqual(status, 1)
            self.assertEqual(len(commands), 1)
            self.assertEqual(commands[0][-3:], ("down", "--volumes", "--remove-orphans"))
            self.assertFalse(json.loads((Path(directory) / "result.json").read_text())["success"])

    def test_cleanup_failure_blocks_success(self):
        with tempfile.TemporaryDirectory() as directory, patch.object(COMPOSE, "save_diagnostics"):
            with patch.object(COMPOSE, "command", side_effect=subprocess.CalledProcessError(1, "cleanup")):
                self.assertEqual(COMPOSE.finish_validation(["docker", "compose", "--project-name", "framoryx-validation-test"], Path(directory), 0), 1)


class LocalStorageGateTests(unittest.TestCase):
    def test_binary_round_trip_and_conflict_are_required(self):
        payload = bytes(range(256)) * 4
        for exported, conflict_code, succeeds in [(payload, 1, True), (b"alterado", 1, False), (payload, 0, False)]:
            with self.subTest(exported=exported[:8], conflict_code=conflict_code):
                replies = [
                    subprocess.CompletedProcess([], 0, b"", b""),
                    subprocess.CompletedProcess([], 0, exported, b""),
                    subprocess.CompletedProcess([], conflict_code, b"", b""),
                ]
                with patch.object(COMPOSE.subprocess, "run", side_effect=replies) as execute:
                    if succeeds:
                        COMPOSE.check_local_storage(["docker", "compose"])
                        self.assertEqual(execute.call_args_list[0].kwargs["input"], payload)
                    else:
                        with self.assertRaises(RuntimeError):
                            COMPOSE.check_local_storage(["docker", "compose"])


class LogRecordTests(unittest.TestCase):
    def test_shared_log_schema_rejects_invalid_fields(self):
        valid = {"@timestamp": "2026-12-05T12:00:00.123456789Z", "level": "INFO", "message": "Worker iniciado", "service.name": "framoryx-worker-extract", "schema.version": 1, "event": "worker.started", "event.outcome": "success"}
        self.assertTrue(COMPOSE.valid_record(valid))
        for key in ["@timestamp", "level", "message", "service.name", "schema.version", "event"]:
            invalid = {k: v for k, v in valid.items() if k != key}
            with self.subTest(missing=key):
                self.assertFalse(COMPOSE.valid_record(invalid))
        updates = [
            {"@timestamp": "not-a-date"}, {"@timestamp": "2026-99-01T00:00:00Z"},
            {"@timestamp": "2026-12-05T12:00:00-03:00"}, {"level": "info"},
            {"message": {}}, {"schema.version": True}, {"schema.version": 2},
            {"event": " \t"}, {"service.name": "other"}, {"event.outcome": "pending"},
            {"duration_ms": -1}, {"duration_ms": True}, {"duration_ms": 1.5},
            {"time": "legacy"}, {"msg": "legacy"}, {"service": "legacy"},
        ]
        for update in updates:
            with self.subTest(update=update):
                self.assertFalse(COMPOSE.valid_record({**valid, **update}))
        self.assertTrue(COMPOSE.valid_record({**valid, "level": "INFO+2", "duration_ms": 0}))

    def test_lifecycle_requires_exactly_one_event_with_expected_outcome(self):
        event = {"event": "worker.stopped", "event.outcome": "success"}
        self.assertTrue(COMPOSE.has_event([event], "worker.stopped", "success"))
        self.assertFalse(COMPOSE.has_event([], "worker.stopped", "success"))
        self.assertFalse(COMPOSE.has_event([event, event], "worker.stopped", "success"))
        self.assertFalse(COMPOSE.has_event([event, {**event, "event.outcome": "failure"}], "worker.stopped", "success"))
        self.assertFalse(COMPOSE.has_event([{**event, "event.outcome": "failure"}], "worker.stopped", "success"))


if __name__ == "__main__":
    unittest.main()
